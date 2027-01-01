package koordinator

import (
	"context"         // Context, WithTimeout
	"encoding/binary" // LittleEndian
	"errors"          // New
	"hash/fnv"        // New64a
	"log"             // Printf
	"slices"          // Contains, Index, Clone
	"sync"            // Mutex
	"time"            // Second, Sleep

	"vektordeposu/kumepb" // KaydetIstek, GetirIstek, AraIstek
	"vektordeposu/vektor" // Sonuc, EnIyiK
)

// Yerlesim, kayıtların hangi düğümlerde saklanacağına karar veren ve kayıtları
// o düğümlerden geri toplayan katmandır. İstemci sunucusu (sunucu.go) yalnızca
// bu arayüzü kullanmaktadır; kume.conf'taki YERLESIM değeriyle seçilmektedir:
//
//	YERLESIM=basit   BasitYerlesim (basit_yerlesim.go): hazır, geçici
//	YERLESIM=shard   ShardYerlesim (aşağıda)
type Yerlesim interface {
	// Ekle, kaydı R düğüme yazmaktadır. nil döndüyse kayıt R düğümde fsync ile
	// yazılmış ve katalog da diske fsync ile yazılmıştır ("OK bir sözdür").
	// Hatalar: ErrVar, ErrYetersizKopya.
	Ekle(ctx context.Context, id uint64, metin string, v []byte) error

	// Getir, kaydın metnini kopyaların bulunduğu düğümlerden okumaktadır.
	// Hatalar: ErrBulunamadi (katalogda yok), ErrErisilemez (bütün kopyalar ölü).
	Getir(ctx context.Context, id uint64) (string, error)

	// Sor, soru vektörüne en yakın k kaydı bulmaktadır. cevapVeren/sorgulanan,
	// istemciye "RESULTS n 4/5" biçiminde bildirilmektedir.
	Sor(ctx context.Context, v []byte, k int) (sonuclar []vektor.Sonuc, cevapVeren, sorgulanan int, err error)

	// Toplam, katalogdaki kayıt sayısıdır (STATS çıktısının TOPLAM satırı).
	Toplam() int
}

var (
	ErrVar           = errors.New("VAR")
	ErrYetersizKopya = errors.New("YETERSIZ_KOPYA")
	ErrBulunamadi    = errors.New("NOT_FOUND")
	ErrErisilemez    = errors.New("ERISILEMEZ")
	ErrYapilmadi     = errors.New("henüz yazılmadı")
)

const (
	shardSayisi = 120 // 2, 3, 4, 5, 6 ve 8 düğüme kalansız bölünür

	kaydetSuresi = 3 * time.Second // ödev metni 6.2
	getirSuresi  = 1 * time.Second // ödev metni 6.4
	araSuresi    = 2 * time.Second // ödev metni 6.5
	canliBekleme = 3 * time.Second // koordinatör yeni açıldıysa ilk kalp atışları beklenir
	araPayi      = 20              // Sor, düğümlerden k yerine k+20 sonuç ister
)

// ShardYerlesim, kayıtları shard'lara bölmekte ve her kaydı R düğümde saklamaktadır.
//
//	shard haritası   YENİ bir kaydın hangi düğümlere gideceğini söyler, zamanla değişebilir
//	katalog          var olan bir kaydın GERÇEKTEN hangi düğümlerde olduğunu söyler, değişmez
type ShardYerlesim struct {
	kume    *Kume
	kopya   int // R
	katalog *Katalog

	shardMu sync.Mutex // shard haritasını aynı anda tek ADD değiştirebilir
}

// YeniShardYerlesim, katalogu diskten yükleyip yerleşimi hazırlamaktadır.
func YeniShardYerlesim(kume *Kume, kopya int, veri string) (*ShardYerlesim, error) {
	katalog, err := AcKatalog(veri)
	if err != nil {
		return nil, err
	}
	return &ShardYerlesim{kume: kume, kopya: kopya, katalog: katalog}, nil
}

// ------------------------------------------------------------------ shard haritası

// shardBul, id'nin shard numarasıdır. Id önce hash'lenmektedir; böylece id'ler
// 10, 20, 30... diye gitse bile shard'lara eşit dağılır.
func shardBul(id uint64) int {
	h := fnv.New64a()
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], id)
	h.Write(b[:])
	return int(h.Sum64() % shardSayisi)
}

// dengele, shard haritasının yeni hâlini hesaplamaktadır ve yalnızca değişen
// shard'ları döndürmektedir. Diske ya da kümeye dokunmaz. uyeler id sırasıyladır.
//
//  1. R düğümü olmayan shard'lara en az yüklü canlı düğümler eklenir.
//  2. En yüklü düğümden en az yüklü canlı düğüme, fark en fazla 1 kalana kadar shard aktarılır.
func dengele(harita map[int][]uint32, uyeler []Uye, kopya int) map[int][]uint32 {
	yuk := map[uint32]int{} // düğüm → kaç shard'ı var
	for _, dugumler := range harita {
		for _, d := range dugumler {
			yuk[d]++
		}
	}
	degisen := map[int][]uint32{}
	simdiki := func(s int) []uint32 {
		if yeni, ok := degisen[s]; ok {
			return yeni
		}
		return harita[s]
	}
	// enAz, "haric" içinde olmayan canlı düğümlerden en az yüklü olanıdır (yoksa 0).
	enAz := func(haric []uint32) uint32 {
		var secilen uint32
		for _, u := range uyeler {
			if u.Canli && !slices.Contains(haric, u.ID) && (secilen == 0 || yuk[u.ID] < yuk[secilen]) {
				secilen = u.ID
			}
		}
		return secilen
	}

	// 1. Eksikleri tamamla. slices.Clone: katalogdaki dilim yerinde değiştirilmesin.
	for s := 0; s < shardSayisi; s++ {
		for len(simdiki(s)) < kopya {
			d := enAz(simdiki(s))
			if d == 0 {
				break // yeterli canlı düğüm yok
			}
			degisen[s] = append(slices.Clone(simdiki(s)), d)
			yuk[d]++
		}
	}

	// 2. Yükü eşitle.
	for {
		az := enAz(nil)
		if az == 0 {
			return degisen // hiç canlı düğüm yok
		}
		cok := az
		for _, u := range uyeler {
			if yuk[u.ID] > yuk[cok] {
				cok = u.ID
			}
		}
		if yuk[cok]-yuk[az] <= 1 {
			return degisen
		}
		for s := 0; s < shardSayisi; s++ {
			i := slices.Index(simdiki(s), cok)
			if i >= 0 && !slices.Contains(simdiki(s), az) {
				yeni := slices.Clone(simdiki(s))
				yeni[i] = az
				degisen[s] = yeni
				break
			}
		}
		yuk[cok]--
		yuk[az]++
	}
}

// adaylar, kaydın denenecek canlı düğümlerini sırayla döndürmektedir: önce
// shard'ın kendi düğümleri, sonra yedek olarak diğer canlı düğümler.
func (y *ShardYerlesim) adaylar(id uint64) ([]uint32, error) {
	y.shardMu.Lock()
	defer y.shardMu.Unlock()
	uyeler := y.kume.Uyeler()
	harita := y.katalog.Shardlar()
	if degisen := dengele(harita, uyeler, y.kopya); len(degisen) > 0 {
		if err := y.katalog.ShardYaz(degisen); err != nil {
			return nil, err
		}
		for s, dugumler := range degisen {
			harita[s] = dugumler
		}
		log.Printf("shard haritası değişti: %d shard yeniden atandı", len(degisen))
	}

	shard := shardBul(id)
	var asil, yedek []uint32
	for i := range uyeler {
		u := uyeler[(i+shard)%len(uyeler)] // yedekler hep aynı düğümden başlamasın
		if !u.Canli {
			continue
		}
		if slices.Contains(harita[shard], u.ID) {
			asil = append(asil, u.ID)
		} else {
			yedek = append(yedek, u.ID)
		}
	}
	return append(asil, yedek...), nil
}

// ------------------------------------------------------------------ ADD

// Ekle, kaydı R düğüme ve ardından kataloga yazmaktadır.
func (y *ShardYerlesim) Ekle(ctx context.Context, id uint64, metin string, v []byte) error {
	if !y.katalog.Ayir(id) {
		return ErrVar
	}
	defer y.katalog.Birak(id) // hangi yoldan çıkılırsa çıkılsın id geri bırakılır

	y.canliBekle()
	sira, err := y.adaylar(id) // denenecek düğümler: önce asıllar, sonra yedekler
	if err != nil {
		return err
	}
	var yazan []uint32 // kaydı diske yazdığını onaylayan düğümler
	for len(yazan) < y.kopya {
		eksik := y.kopya - len(yazan)
		if len(sira) < eksik {
			return ErrYetersizKopya // kalan düğümler R'yi tamamlamaya yetmiyor
		}
		grup := sira[:eksik]
		sira = sira[eksik:]
		yazan = append(yazan, y.paralelKaydet(ctx, grup, id, metin, v)...)
	}
	return y.katalog.Yaz(id, yazan) // → write + fsync; nil dönerse istemci OK alır
}

// canliBekle, R canlı düğüm yoksa en fazla 3 saniye beklemektedir. Koordinatör
// yeniden başladığında düğümler ilk kalp atışına (2 sn) kadar OLU görünür.
func (y *ShardYerlesim) canliBekle() {
	son := time.Now().Add(canliBekleme)
	for len(y.kume.CanliUyeler()) < y.kopya && time.Now().Before(son) {
		time.Sleep(100 * time.Millisecond)
	}
}

// paralelKaydet, kaydı gruptaki düğümlere aynı anda göndermekte ve başarılı
// olanları döndürmektedir.
func (y *ShardYerlesim) paralelKaydet(ctx context.Context, grup []uint32, id uint64, metin string, v []byte) []uint32 {
	hatalar := make([]error, len(grup)) // her goroutine yalnızca kendi gözüne yazar
	var wg sync.WaitGroup
	for i, d := range grup {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hatalar[i] = y.kaydet(ctx, d, id, metin, v)
		}()
	}
	wg.Wait()
	var yazan []uint32
	for i, d := range grup {
		if hatalar[i] != nil {
			log.Printf("id %d dugum-%d'e yazılamadı: %v", id, d, hatalar[i])
			continue
		}
		yazan = append(yazan, d)
	}
	return yazan
}

// kaydet, kaydı tek bir düğüme yazdırmakta ve düğümdeki metni geri okuyup
// karşılaştırmaktadır. Düğüm, id kendisinde zaten varsa yazmadan "tamam" der.
// Yarım kalmış eski bir ADD aynı id ile BAŞKA bir metin bırakmışsa bu
// karşılaştırma yakalar; o düğüm başarısız sayılır ve yedek düğüm denenir.
func (y *ShardYerlesim) kaydet(ctx context.Context, dugum uint32, id uint64, metin string, v []byte) error {
	c, err := y.kume.Istemci(dugum)
	if err != nil {
		return err
	}
	kctx, iptal := context.WithTimeout(ctx, kaydetSuresi)
	defer iptal()
	if _, err := c.Kaydet(kctx, &kumepb.KaydetIstek{Id: id, Metin: metin, Vektor: v}); err != nil {
		return err
	}
	eski, err := y.dugumdenOku(ctx, dugum, id)
	if err != nil {
		return err
	}
	if eski != metin {
		return errors.New("düğümde bu id ile başka bir metin var")
	}
	return nil
}

// ------------------------------------------------------------------ GET

// Getir, katalogdaki kopyaları sırayla denemektedir: önce CANLI, sonra OLU görünenler.
func (y *ShardYerlesim) Getir(ctx context.Context, id uint64) (string, error) {
	dugumler, ok := y.katalog.Bul(id)
	if !ok {
		return "", ErrBulunamadi
	}
	var canli, olu []uint32
	for _, d := range dugumler {
		if u, _ := y.kume.Uye(d); u.Canli {
			canli = append(canli, d)
		} else {
			olu = append(olu, d)
		}
	}
	for _, d := range append(canli, olu...) {
		metin, err := y.dugumdenOku(ctx, d, id)
		if err == nil {
			return metin, nil
		}
		log.Printf("id %d dugum-%d'den okunamadı: %v", id, d, err)
	}
	return "", ErrErisilemez
}

// dugumdenOku, kaydın metnini tek bir düğümden okumaktadır (zaman aşımı 1 sn).
func (y *ShardYerlesim) dugumdenOku(ctx context.Context, dugum uint32, id uint64) (string, error) {
	c, err := y.kume.Istemci(dugum)
	if err != nil {
		return "", err
	}
	ctx, iptal := context.WithTimeout(ctx, getirSuresi)
	defer iptal()
	g, err := c.Getir(ctx, &kumepb.GetirIstek{Id: id})
	if err != nil {
		return "", err
	}
	if !g.Bulundu {
		return "", errors.New("kayıt düğümde yok")
	}
	return g.Metin, nil
}

// ------------------------------------------------------------------ ASK

// Sor, soruyu bütün canlı düğümlere aynı anda göndermekte (scatter) ve cevapları
// birleştirmektedir (gather).
func (y *ShardYerlesim) Sor(ctx context.Context, v []byte, k int) ([]vektor.Sonuc, int, int, error) {
	canlilar := y.kume.CanliUyeler()
	ctx, iptal := context.WithTimeout(ctx, araSuresi) // bütün düğümler için ortak süre
	defer iptal()

	// Scatter. Katalogda olmayan kayıtlar sonradan atılacağı için k'dan fazla istenir.
	istek := &kumepb.AraIstek{Vektor: v, K: uint32(min(k+araPayi, 100))}
	cevaplar := make([]*kumepb.AraCevap, len(canlilar)) // nil: düğüm cevap vermedi
	var wg sync.WaitGroup
	for i, u := range canlilar {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := y.kume.Istemci(u.ID)
			if err != nil {
				return
			}
			cevap, err := c.Ara(ctx, istek)
			if err != nil {
				log.Printf("dugum-%d aramaya cevap vermedi: %v", u.ID, err)
				return
			}
			cevaplar[i] = cevap
		}()
	}
	wg.Wait()

	// Gather.
	var hepsi []vektor.Sonuc
	goruldu := map[uint64]bool{}
	cevapVeren := 0
	for i, cevap := range cevaplar {
		if cevap == nil {
			continue
		}
		cevapVeren++
		for _, s := range cevap.Sonuclar {
			// Yalnızca katalogda BU düğümde görünen kayıtlar kabul edilir. Yarım
			// kalmış bir ADD'den kalan kopya (belki eski metinle) böylece elenir.
			dugumler, _ := y.katalog.Bul(s.Id)
			if goruldu[s.Id] || !slices.Contains(dugumler, canlilar[i].ID) {
				continue
			}
			goruldu[s.Id] = true
			hepsi = append(hepsi, vektor.Sonuc{ID: s.Id, Skor: s.Skor, Metin: s.Metin})
		}
	}
	return vektor.EnIyiK(hepsi, k), cevapVeren, len(canlilar), nil
}

// Toplam, katalogdaki kayıt sayısıdır.
func (y *ShardYerlesim) Toplam() int { return y.katalog.Sayi() }
