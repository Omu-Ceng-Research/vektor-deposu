package koordinator

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"vektordeposu/dugum"
	"vektordeposu/kumepb"
	"vektordeposu/vektor"
)

// sahteDugum, testlerde gerçek gRPC üzerinden konuşan hafif bir depolama düğümüdür.
type sahteDugum struct {
	kumepb.UnimplementedDugumServer
	depo       *dugum.BellekDepo
	kaydetHata bool          // true ise Kaydet isteği hata döner (yedek düğüm testi için)
	araGecikme time.Duration // >0 ise Ara isteği bu kadar bekler (zaman aşımı testi için)
	sunucu     *grpc.Server
	adres      string
	dugumID    uint32
}

func yeniSahteDugum(t *testing.T, kume *Kume) *sahteDugum {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("dinleme açılamadı: %v", err)
	}
	d := &sahteDugum{
		depo:   dugum.YeniBellekDepo(),
		sunucu: grpc.NewServer(),
		adres:  ln.Addr().String(),
	}
	kumepb.RegisterDugumServer(d.sunucu, d)
	go d.sunucu.Serve(ln)
	t.Cleanup(func() { d.sunucu.Stop() })

	cevap, err := kume.UyeOl(context.Background(), &kumepb.UyeOlIstek{Adres: d.adres})
	if err != nil {
		t.Fatalf("kümeye katılım başarısız: %v", err)
	}
	d.dugumID = cevap.DugumId
	return d
}

func (d *sahteDugum) Kaydet(ctx context.Context, r *kumepb.KaydetIstek) (*kumepb.KaydetCevap, error) {
	if d.kaydetHata {
		return nil, status.Error(codes.Internal, "test hatası")
	}
	if err := d.depo.Kaydet(r.Id, r.Metin, r.Vektor); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &kumepb.KaydetCevap{}, nil
}

func (d *sahteDugum) Getir(ctx context.Context, r *kumepb.GetirIstek) (*kumepb.GetirCevap, error) {
	m, ok, err := d.depo.Getir(r.Id)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &kumepb.GetirCevap{Bulundu: ok, Metin: m}, nil
}

func (d *sahteDugum) Ara(ctx context.Context, r *kumepb.AraIstek) (*kumepb.AraCevap, error) {
	if d.araGecikme > 0 {
		select {
		case <-time.After(d.araGecikme):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	sorgu, err := vektor.Coz(r.Vektor)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	sonuclar, err := d.depo.Ara(sorgu, int(r.K))
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	c := &kumepb.AraCevap{}
	for _, s := range sonuclar {
		c.Sonuclar = append(c.Sonuclar, &kumepb.Sonuc{Id: s.ID, Skor: s.Skor, Metin: s.Metin})
	}
	return c, nil
}

// birimVektor, belirli bir eksende 1 olan geçerli 1536 baytlık test vektörü üretir.
func birimVektor(eksen int) []byte {
	v := make([]float32, vektor.Boyut)
	v[eksen%vektor.Boyut] = 1.0
	return vektor.Kodla(v)
}

func TestShardDengesi(t *testing.T) {
	const (
		dugumSayisi = 5
		kopya       = 2
		kayitSayisi = 10_000
	)
	uyeler := make([]Uye, dugumSayisi)
	for i := range uyeler {
		uyeler[i] = Uye{ID: uint32(i + 1), Canli: true}
	}

	var harita [shardSayisi][]uint32
	dengele(&harita, uyeler, kopya)

	sayac := make(map[uint32]int, dugumSayisi)
	for id := uint64(1_000_000); id < 1_000_000+kayitSayisi; id++ {
		secilen := harita[idShard(id)]
		if len(secilen) != kopya || secilen[0] == secilen[1] {
			t.Fatalf("geçersiz kopya seçimi: %v", secilen)
		}
		for _, d := range secilen {
			sayac[d]++
		}
	}

	ortalama := float64(kayitSayisi*kopya) / float64(dugumSayisi)
	alt, ust := ortalama*0.8, ortalama*1.2
	for _, u := range uyeler {
		n := float64(sayac[u.ID])
		if n < alt || n > ust {
			t.Errorf("dugum-%d dengesiz: %.0f kayıt (beklenen %.0f..%.0f)", u.ID, n, alt, ust)
		}
	}
}

func TestEkleVeGetirFailover(t *testing.T) {
	kume, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dugumler := map[uint32]*sahteDugum{}
	for range 3 {
		d := yeniSahteDugum(t, kume)
		dugumler[d.dugumID] = d
	}

	y, err := YeniShardYerlesim(kume, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := y.Ekle(ctx, 10, "merhaba dünya", birimVektor(0)); err != nil {
		t.Fatalf("Ekle başarısız: %v", err)
	}
	if y.Toplam() != 1 {
		t.Fatalf("Toplam = %d, beklenen 1", y.Toplam())
	}

	kopyalar, ok := y.katalog.Kopyalar(10)
	if !ok || len(kopyalar) != 2 {
		t.Fatalf("katalogda 2 kopya bekleniyordu: %v", kopyalar)
	}

	// İlk kopyayı öldür: ikinci kopyadan metin yine okunabilmeli.
	dugumler[kopyalar[0]].sunucu.Stop()
	metin, err := y.Getir(ctx, 10)
	if err != nil || metin != "merhaba dünya" {
		t.Fatalf("failover Getir başarısız: metin=%q err=%v", metin, err)
	}

	// İkinci kopyayı da öldür: artık ErrErisilemez dönmeli.
	dugumler[kopyalar[1]].sunucu.Stop()
	if _, err := y.Getir(ctx, 10); !errors.Is(err, ErrErisilemez) {
		t.Fatalf("ErrErisilemez bekleniyordu, gelen: %v", err)
	}

	// Katalogda olmayan kayıt: ErrBulunamadi.
	if _, err := y.Getir(ctx, 999); !errors.Is(err, ErrBulunamadi) {
		t.Fatalf("ErrBulunamadi bekleniyordu, gelen: %v", err)
	}
}

func TestEkleYedekDugum(t *testing.T) {
	kume, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d1 := yeniSahteDugum(t, kume)
	d2 := yeniSahteDugum(t, kume)
	yeniSahteDugum(t, kume)

	// Bir düğüm arızalı: Ekle diğer iki sağlam düğüme yazıp başarılı olmalı.
	d1.kaydetHata = true

	y, err := YeniShardYerlesim(kume, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := y.Ekle(ctx, 42, "yedekli kayıt", birimVektor(1)); err != nil {
		t.Fatalf("yedek düğümle Ekle başarısız: %v", err)
	}
	metin, err := y.Getir(ctx, 42)
	if err != nil || metin != "yedekli kayıt" {
		t.Fatalf("Getir başarısız: %q, %v", metin, err)
	}

	// İkinci düğüm de arızalanırsa R=2 toplanamaz -> ErrYetersizKopya.
	d2.kaydetHata = true
	if err := y.Ekle(ctx, 43, "yazılamamalı", birimVektor(2)); !errors.Is(err, ErrYetersizKopya) {
		t.Fatalf("ErrYetersizKopya bekleniyordu, gelen: %v", err)
	}
	if y.Toplam() != 1 {
		t.Fatalf("başarısız kayıt kataloga girmemeliydi, Toplam=%d", y.Toplam())
	}
}

func TestEkleEszamanliAyniID(t *testing.T) {
	kume, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	yeniSahteDugum(t, kume)
	yeniSahteDugum(t, kume)

	y, err := YeniShardYerlesim(kume, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	const istekSayisi = 10
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		basarili  int
		varHatasi int
	)
	for range istekSayisi {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := y.Ekle(context.Background(), 77, "eşzamanlı kayıt", birimVektor(3))
			mu.Lock()
			if err == nil {
				basarili++
			} else if errors.Is(err, ErrVar) {
				varHatasi++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if basarili != 1 || varHatasi != istekSayisi-1 {
		t.Fatalf("basarili=%d varHatasi=%d (beklenen 1 ve %d)", basarili, varHatasi, istekSayisi-1)
	}
}

func TestSorScatterGatherTekillestirmeVeFiltre(t *testing.T) {
	kume, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d1 := yeniSahteDugum(t, kume)
	yeniSahteDugum(t, kume)
	yeniSahteDugum(t, kume)

	y, err := YeniShardYerlesim(kume, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := y.Ekle(ctx, 1, "birinci", birimVektor(0)); err != nil {
		t.Fatal(err)
	}
	if err := y.Ekle(ctx, 2, "ikinci", birimVektor(1)); err != nil {
		t.Fatal(err)
	}

	// Katalogda olmayan "hayalet" kayıt (yarım kalmış ADD simülasyonu):
	// doğrudan d1 deposuna yazıyoruz, kataloga eklemiyoruz.
	if err := d1.depo.Kaydet(999, "hayalet", birimVektor(0)); err != nil {
		t.Fatal(err)
	}

	sonuclar, cevapVeren, sorgulanan, err := y.Sor(ctx, birimVektor(0), 5)
	if err != nil {
		t.Fatalf("Sor hatası: %v", err)
	}
	if cevapVeren != 3 || sorgulanan != 3 {
		t.Fatalf("cevapVeren/sorgulanan = %d/%d, beklenen 3/3", cevapVeren, sorgulanan)
	}
	if len(sonuclar) != 2 {
		t.Fatalf("2 tekil sonuç bekleniyordu, gelen: %+v", sonuclar)
	}
	if sonuclar[0].ID != 1 {
		t.Fatalf("en iyi sonuç ID=1 olmalıydı, gelen: %+v", sonuclar)
	}
	for _, s := range sonuclar {
		if s.ID == 999 {
			t.Fatalf("katalogda olmayan 999 sonuçlara karıştı")
		}
	}
}

func TestSorZamanAsimi(t *testing.T) {
	kume, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	yavas := yeniSahteDugum(t, kume)
	yavas.araGecikme = 4 * time.Second // 2 sn zaman aşımını aşar
	yeniSahteDugum(t, kume)

	y, err := YeniShardYerlesim(kume, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := y.Ekle(context.Background(), 5, "test", birimVektor(0)); err != nil {
		t.Fatal(err)
	}

	basla := time.Now()
	sonuclar, cevapVeren, sorgulanan, err := y.Sor(context.Background(), birimVektor(0), 5)
	sure := time.Since(basla)

	if err != nil {
		t.Fatalf("Sor hatası: %v", err)
	}
	if cevapVeren != 1 || sorgulanan != 2 {
		t.Fatalf("cevapVeren/sorgulanan = %d/%d, beklenen 1/2", cevapVeren, sorgulanan)
	}
	if len(sonuclar) != 1 || sonuclar[0].ID != 5 {
		t.Fatalf("beklenen sonuç ID=5, gelen: %+v", sonuclar)
	}
	if sure > 3500*time.Millisecond {
		t.Fatalf("zaman aşımı çok uzun sürdü: %v", sure)
	}
}

// Yarım kalmış bir ADD'den düğümde eski metin kaldıysa, aynı id yeni metinle
// eklenirken o düğüm kopya sayılmamalıdır.
func TestEkleEskiMetinliDugum(t *testing.T) {
	kume, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d1 := yeniSahteDugum(t, kume)
	yeniSahteDugum(t, kume)
	y, err := YeniShardYerlesim(kume, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := d1.depo.Kaydet(5, "eski metin", birimVektor(0)); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := y.Ekle(ctx, 5, "yeni metin", birimVektor(0)); !errors.Is(err, ErrYetersizKopya) {
		t.Fatalf("ErrYetersizKopya bekleniyordu, gelen: %v", err)
	}

	// Üçüncü düğüm gelince iki sağlam kopya bulunur.
	yeniSahteDugum(t, kume)
	if err := y.Ekle(ctx, 5, "yeni metin", birimVektor(0)); err != nil {
		t.Fatalf("Ekle başarısız: %v", err)
	}
	kopyalar, _ := y.katalog.Kopyalar(5)
	if slices.Contains(kopyalar, d1.dugumID) {
		t.Fatalf("eski metinli düğüm kopya sayılmamalıydı: %v", kopyalar)
	}

	// d1 Ara'da eski metni döndürse de sonuca girmemelidir.
	for range 20 {
		sonuclar, _, _, err := y.Sor(ctx, birimVektor(0), 5)
		if err != nil || len(sonuclar) != 1 || sonuclar[0].Metin != "yeni metin" {
			t.Fatalf("beklenmeyen sonuç: %+v, %v", sonuclar, err)
		}
	}
}

func TestShardHaritasiKaliciVeDengeli(t *testing.T) {
	klasor := t.TempDir()
	uyeler := []Uye{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}}

	oku := func(canlilar []Uye) [shardSayisi][]uint32 {
		h, err := YeniShardHaritasi(klasor) // her seferinde diskten: yeniden başlatma
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Dugumler(0, canlilar, 2); err != nil {
			t.Fatal(err)
		}
		return h.dugumler
	}
	ayni := func(a, b [shardSayisi][]uint32) bool {
		for s := range a {
			if !slices.Equal(a[s], b[s]) {
				return false
			}
		}
		return true
	}

	ilk := oku(uyeler)
	// Bir düğüm ölürse harita değişmez.
	if !ayni(ilk, oku(uyeler[:4])) {
		t.Fatal("düğüm ölünce harita değişmemeliydi")
	}

	// Altıncı düğüm katılınca shard devralır; her düğümde 21 veya 22 shard olur.
	sonra := oku(append(slices.Clone(uyeler), Uye{ID: 6}))
	yuk := map[uint32]int{}
	for _, dugumler := range sonra {
		if len(dugumler) != 2 || dugumler[0] == dugumler[1] {
			t.Fatalf("geçersiz kopya listesi: %v", dugumler)
		}
		for _, d := range dugumler {
			yuk[d]++
		}
	}
	for d := uint32(1); d <= 6; d++ {
		if yuk[d] < 21 || yuk[d] > 22 {
			t.Fatalf("dugum-%d üzerinde %d shard var: %v", d, yuk[d], yuk)
		}
	}
}
