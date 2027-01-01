package koordinator

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	"vektordeposu/dugum"
	"vektordeposu/kumepb"
	"vektordeposu/vektor"
)

// testDugum, aynı süreçte çalışan gerçek bir gRPC düğümüdür (BellekDepo ile).
type testDugum struct {
	depo   dugum.Depo
	sunucu *grpc.Server
}

// kumeKur, n düğümlü bir küme ve ona bağlı bir ShardYerlesim hazırlamaktadır.
func kumeKur(t *testing.T, n, kopya int) (*ShardYerlesim, map[uint32]*testDugum) {
	t.Helper()
	klasor := t.TempDir()
	kume, err := YeniKume(klasor)
	if err != nil {
		t.Fatal(err)
	}
	y, err := YeniShardYerlesim(kume, kopya, klasor)
	if err != nil {
		t.Fatal(err)
	}
	dugumler := map[uint32]*testDugum{}
	for i := 1; i <= n; i++ {
		dugumler[uint32(i)] = dugumEkle(t, y, uint32(i))
	}
	return y, dugumler
}

func dugumEkle(t *testing.T, y *ShardYerlesim, id uint32) *testDugum {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &testDugum{depo: dugum.YeniBellekDepo(), sunucu: grpc.NewServer()}
	kumepb.RegisterDugumServer(d.sunucu, &dugum.Sunucu{Depo: d.depo})
	go d.sunucu.Serve(ln)
	t.Cleanup(d.sunucu.Stop)
	if _, err := y.kume.UyeOl(context.Background(), &kumepb.UyeOlIstek{DugumId: id, Adres: ln.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	return d
}

// vektorYap, yalnızca ilk iki sayısı dolu olan, sonucu kolay hesaplanan bir vektördür.
func vektorYap(a, b float32) []byte {
	v := make([]float32, vektor.Boyut)
	v[0], v[1] = a, b
	return vektor.Kodla(v)
}

func TestDengele(t *testing.T) {
	uyeler := []Uye{{ID: 1, Canli: true}, {ID: 2, Canli: true}, {ID: 3, Canli: true}, {ID: 4, Canli: true}, {ID: 5, Canli: true}}
	harita := dengele(nil, uyeler, 2)
	kontrol := func(beklenen int) {
		t.Helper()
		yuk := map[uint32]int{}
		for s, d := range harita {
			if len(d) != 2 || d[0] == d[1] {
				t.Fatalf("shard %d iki farklı düğümde olmalı: %v", s, d)
			}
			yuk[d[0]]++
			yuk[d[1]]++
		}
		for _, u := range uyeler {
			if yuk[u.ID] != beklenen {
				t.Fatalf("dugum-%d için %d shard bekleniyordu: %v", u.ID, beklenen, yuk)
			}
		}
	}
	kontrol(48) // 120 × 2 / 5
	if d := dengele(harita, uyeler, 2); len(d) != 0 {
		t.Fatalf("dengeli harita değişmemeliydi: %v", d)
	}
	uyeler = append(uyeler, Uye{ID: 6, Canli: true}) // sonradan katılan düğüm
	degisen := dengele(harita, uyeler, 2)
	if len(degisen) != 40 {
		t.Fatalf("yalnızca 40 shard değişmeliydi: %d", len(degisen))
	}
	for s, d := range degisen {
		harita[s] = d
	}
	kontrol(40) // 120 × 2 / 6
	if d := dengele(harita, []Uye{{ID: 1}, {ID: 2}}, 2); len(d) != 0 {
		t.Fatalf("canlı düğüm yokken harita değişmemeliydi: %v", d)
	}
}

func TestEkleGetirSor(t *testing.T) {
	y, dugumler := kumeKur(t, 5, 2)
	ctx := context.Background()
	for i := uint64(0); i < 500; i++ {
		if err := y.Ekle(ctx, i, fmt.Sprintf("metin %d", i), vektorYap(float32(i)/1000, 0)); err != nil {
			t.Fatal(err)
		}
	}
	if err := y.Ekle(ctx, 7, "ikinci kez", vektorYap(1, 0)); !errors.Is(err, ErrVar) {
		t.Fatalf("ErrVar bekleniyordu: %v", err)
	}
	if _, err := y.Getir(ctx, 999); !errors.Is(err, ErrBulunamadi) {
		t.Fatalf("ErrBulunamadi bekleniyordu: %v", err)
	}
	once, cevap, sorgulanan, _ := y.Sor(ctx, vektorYap(1, 0), 10)
	if cevap != 5 || sorgulanan != 5 || len(once) != 10 || once[0].ID != 499 {
		t.Fatalf("beklenmeyen sonuç: %d/%d %v", cevap, sorgulanan, once)
	}

	dugumler[3].sunucu.Stop() // bir düğüm ölür, kalp atışı süresi daha dolmamıştır
	for i := uint64(0); i < 500; i++ {
		if m, err := y.Getir(ctx, i); err != nil || m != fmt.Sprintf("metin %d", i) {
			t.Fatalf("id %d: %q %v", i, m, err)
		}
	}
	sonra, cevap, sorgulanan, _ := y.Sor(ctx, vektorYap(1, 0), 10)
	if cevap != 4 || sorgulanan != 5 || !slices.Equal(once, sonra) {
		t.Fatalf("sonuçlar aynı kalmalıydı: %d/%d\n%v\n%v", cevap, sorgulanan, once, sonra)
	}
	for i := uint64(500); i < 600; i++ { // yedek düğümler devreye girmeli
		if err := y.Ekle(ctx, i, "yeni", vektorYap(0, 1)); err != nil {
			t.Fatal(err)
		}
		if d, _ := y.katalog.Bul(i); len(d) != 2 || slices.Contains(d, 3) {
			t.Fatalf("id %d canlı iki düğümde olmalı: %v", i, d)
		}
	}
}

// Başarısız ADD id'yi geri bırakmalı ve hiçbir cevapta görünmemelidir.
func TestEkleYetersizKopya(t *testing.T) {
	y, _ := kumeKur(t, 1, 2)
	ctx := context.Background()
	if err := y.Ekle(ctx, 1, "a", vektorYap(1, 0)); !errors.Is(err, ErrYetersizKopya) {
		t.Fatalf("ErrYetersizKopya bekleniyordu: %v", err)
	}
	dugumEkle(t, y, 2)
	if err := y.Ekle(ctx, 1, "a", vektorYap(1, 0)); err != nil {
		t.Fatalf("aynı id yeniden eklenebilmeliydi: %v", err)
	}
}

// Yarım kalmış eski bir ADD, düğümde aynı id ile başka metin bırakmış olsun.
func TestEkleEskiMetin(t *testing.T) {
	y, dugumler := kumeKur(t, 5, 2)
	ctx := context.Background()
	sira, err := y.adaylar(42)
	if err != nil {
		t.Fatal(err)
	}
	eski := sira[0]
	dugumler[eski].depo.Kaydet(42, "ESKİ", vektorYap(1, 0))

	if s, _, _, _ := y.Sor(ctx, vektorYap(1, 0), 5); len(s) != 0 {
		t.Fatalf("katalogda olmayan kayıt görünmemeliydi: %v", s)
	}
	if err := y.Ekle(ctx, 42, "YENİ", vektorYap(0, 1)); err != nil {
		t.Fatal(err)
	}
	if d, _ := y.katalog.Bul(42); len(d) != 2 || slices.Contains(d, eski) {
		t.Fatalf("eski metni tutan dugum-%d katalogda olmamalıydı: %v", eski, d)
	}
	if m, _ := y.Getir(ctx, 42); m != "YENİ" {
		t.Fatalf("GET yanlış metin döndürdü: %q", m)
	}
	if s, _, _, _ := y.Sor(ctx, vektorYap(1, 0), 5); len(s) != 1 || s[0].Metin != "YENİ" {
		t.Fatalf("ASK yanlış metin döndürdü: %v", s)
	}
}

func TestEkleAyniAnda(t *testing.T) {
	y, _ := kumeKur(t, 3, 2)
	var tamam atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if y.Ekle(context.Background(), 5, fmt.Sprint(i), vektorYap(1, 0)) == nil {
				tamam.Add(1)
			}
		}()
	}
	wg.Wait()
	if tamam.Load() != 1 {
		t.Fatalf("yalnızca 1 ADD başarılı olmalıydı: %d", tamam.Load())
	}
}

// donukDepo, hiç cevap vermeyen (donmuş) bir düğümü taklit etmektedir.
type donukDepo struct{ dugum.Depo }

func (donukDepo) Ara([]float32, int) ([]vektor.Sonuc, error) { select {} }

func TestSorZamanAsimi(t *testing.T) {
	y, _ := kumeKur(t, 2, 2)
	y.Ekle(context.Background(), 1, "a", vektorYap(1, 0))
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	g := grpc.NewServer()
	kumepb.RegisterDugumServer(g, &dugum.Sunucu{Depo: donukDepo{}})
	go g.Serve(ln)
	y.kume.UyeOl(context.Background(), &kumepb.UyeOlIstek{DugumId: 3, Adres: ln.Addr().String()})

	basla := time.Now()
	s, cevap, sorgulanan, err := y.Sor(context.Background(), vektorYap(1, 0), 5)
	if err != nil || len(s) != 1 || cevap != 2 || sorgulanan != 3 {
		t.Fatalf("2/3 cevap ve 1 sonuç bekleniyordu: %v %d/%d %v", s, cevap, sorgulanan, err)
	}
	if gecen := time.Since(basla); gecen > 3*time.Second {
		t.Fatalf("zaman aşımı 2 sn olmalıydı: %v", gecen)
	}
}
