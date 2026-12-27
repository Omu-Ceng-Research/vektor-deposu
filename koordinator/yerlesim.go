package koordinator

import (
	"context" // Context, WithTimeout
	"errors"  // New
	"fmt"     // Errorf
	"slices"  // Contains
	"sync"    // Mutex, WaitGroup
	"time"    // Second

	"vektordeposu/kumepb" // KaydetIstek, GetirIstek, AraIstek
	"vektordeposu/vektor" // Sonuc, EnIyiK
)

// Yerlesim, kayıtların hangi düğümlerde saklanacağına karar veren ve kayıtları
// o düğümlerden geri toplayan katmandır. İstemci sunucusu (sunucu.go) yalnızca
// bu arayüzü kullanmaktadır; kume.conf'taki YERLESIM değeriyle seçilmektedir:
//
//	YERLESIM=basit   BasitYerlesim (basit_yerlesim.go): hazır, geçici
//	YERLESIM=shard   ShardYerlesim (aşağıda): ★ sizin yazacağınız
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

// ★★★ BURADAN SONRASI SİZİN YAZACAĞINIZ KISIMDIR (Görev B: shard koordinasyonu) ★★★
//
// ShardYerlesim, kayıtları shard'lara bölmekte ve her shard'ı R düğümde
// saklamaktadır. Ayrıntılar ödev dokümanının "Görev B" bölümündedir. Özet:
//
//   - Shard haritası: hangi shard hangi düğümlerde? Shard sayısını, id → shard
//     eşlemesini ve yeni katılan düğümlerin nasıl kullanılacağını kurgulayınız.
//     Yük dengesi ölçütü: 10.000 ADD sonrasında her düğümdeki kayıt sayısı
//     ortalamanın ±%20'si içinde olmalıdır.
//   - Ekle: id katalogda varsa ErrVar. Aynı id için eşzamanlı iki Ekle'den yalnızca
//     biri başarılı olmalıdır. R düğüme Kaydet isteklerini PARALEL gönderiniz
//     (zaman aşımı 3 sn); başarısız olanların yerine başka canlı düğüm deneyiniz.
//     R onay toplanamazsa ErrYetersizKopya. R onay geldiyse katalog.log'a ekleyiniz
//     → fsync → nil.
//   - Katalog: katalog.log yalnızca sona ekleme ile yazılmaktadır, biçimi sizin
//     tasarımınızdır. Koordinatör kill -9 ile öldürülüp yeniden başlatıldığında
//     katalog diskten yüklenmelidir. Katalogda olmayan bir id, bir düğümde bulunsa
//     bile hiçbir cevapta görünmemelidir.
//   - Getir: kopyaları sırayla deneyiniz (canlılar önce, her biri 1 sn zaman aşımı).
//     Hiçbiri cevap vermezse ErrErisilemez.
//   - Sor: bütün canlı düğümlere PARALEL sorunuz (zaman aşımı 2 sn), sonuçları
//     birleştiriniz, aynı id'yi bir kez sayınız, katalogda olmayanları atınız,
//     en iyi k taneyi döndürünüz (vektor.EnIyiK hazırdır).
//
// Düğümlerin listesi ve onlara gRPC istemcisi kume.go'dadır:
// kume.CanliUyeler(), kume.Uye(id), kume.Istemci(id).

const (
	// shardSayisi: 64 sabit shard, 3-8 düğümlü kümelerde kayıtları neredeyse
	// eşit dağıtır (ör. 5 düğüm, R=2 iken her düğüme 25 veya 26 shard düşer).
	shardSayisi = 64

	// Ödev metninde belirtilen gRPC zaman aşımları (Bölüm 6.2, 6.4, 6.5).
	kaydetZamanAsimi = 3 * time.Second
	getirZamanAsimi  = 1 * time.Second
	araZamanAsimi    = 2 * time.Second
)

type ShardYerlesim struct {
	kume    *Kume
	kopya   int            // R: her kaydın tutulacağı farklı düğüm sayısı
	veri    string         // katalog.log'un klasörü
	katalog *Katalog       // id -> kopya düğüm ID'leri
	harita  *ShardHaritasi // shard -> yeni kayıtların yazılacağı düğümler

	yazilanMu sync.Mutex          // eşzamanlı aynı id eklemelerini engeller
	yazilan   map[uint64]struct{} // şu an düğümlere yazılmakta olan id'ler
}

// YeniShardYerlesim, katalogu açıp shard tabanlı yerleşimi hazırlar.
func YeniShardYerlesim(kume *Kume, kopya int, veri string) (*ShardYerlesim, error) {
	if kopya < 1 {
		return nil, fmt.Errorf("kopya sayısı en az 1 olmalıdır: %d", kopya)
	}
	katalog, err := YeniKatalog(veri)
	if err != nil {
		return nil, err
	}
	harita, err := YeniShardHaritasi(veri)
	if err != nil {
		return nil, err
	}
	return &ShardYerlesim{
		kume:    kume,
		kopya:   kopya,
		veri:    veri,
		katalog: katalog,
		harita:  harita,
		yazilan: make(map[uint64]struct{}),
	}, nil
}

// idShard, kayıt kimliğini 0..(shardSayisi-1) aralığında bir shard'a eşler.
// Düz "id % shardSayisi" yerine SplitMix64 karıştırması kullanılır; böylece
// ardışık veya hep belirli bir katta gelen ID'ler bile tüm shard'lara dengeli
// dağılır.
func idShard(id uint64) uint64 {
	x := id + 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	x = x ^ (x >> 31)
	return x % shardSayisi
}

// idAyir, aynı id için eşzamanlı iki Ekle çağrısından yalnızca birinin
// ilerlemesine izin verir. Id katalogda zaten varsa veya şu an yazılıyorsa
// false döner.
func (y *ShardYerlesim) idAyir(id uint64) bool {
	y.yazilanMu.Lock()
	defer y.yazilanMu.Unlock()
	if y.katalog.VarMi(id) {
		return false
	}
	if _, isleniyor := y.yazilan[id]; isleniyor {
		return false
	}
	y.yazilan[id] = struct{}{}
	return true
}

func (y *ShardYerlesim) idBirak(id uint64) {
	y.yazilanMu.Lock()
	delete(y.yazilan, id)
	y.yazilanMu.Unlock()
}

// dugumeKaydet, tek bir düğüme 3 sn zaman aşımıyla gRPC Kaydet isteği atar,
// sonra metni geri okuyup karşılaştırır. Karşılaştırma gerekli: Kaydet
// idempotent olduğu için, yarım kalmış bir ADD'den aynı id'yi tutan düğüm yeni
// metni yazmadan "başarılı" döner. Metin farklıysa düğüm başarısız sayılır.
func (y *ShardYerlesim) dugumeKaydet(ctx context.Context, dugumID uint32, id uint64, metin string, v []byte) error {
	istemci, err := y.kume.Istemci(dugumID)
	if err != nil {
		return err
	}
	istekCtx, iptal := context.WithTimeout(ctx, kaydetZamanAsimi)
	defer iptal()
	if _, err := istemci.Kaydet(istekCtx, &kumepb.KaydetIstek{Id: id, Metin: metin, Vektor: v}); err != nil {
		return err
	}
	cevap, err := istemci.Getir(istekCtx, &kumepb.GetirIstek{Id: id})
	if err != nil {
		return err
	}
	if !cevap.Bulundu || cevap.Metin != metin {
		return fmt.Errorf("dugum-%d: id %d için farklı metin duruyor", dugumID, id)
	}
	return nil
}

// paralelKaydet, verilen hedef düğümlere aynı anda Kaydet gönderir ve onay
// veren düğümlerin ID'lerini döndürür.
func (y *ShardYerlesim) paralelKaydet(ctx context.Context, hedefler []uint32, id uint64, metin string, v []byte) []uint32 {
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		onaylanan = make([]uint32, 0, len(hedefler))
	)
	for _, dugumID := range hedefler {
		wg.Add(1)
		go func(hedef uint32) {
			defer wg.Done()
			if err := y.dugumeKaydet(ctx, hedef, id, metin, v); err == nil {
				mu.Lock()
				onaylanan = append(onaylanan, hedef)
				mu.Unlock()
			}
		}(dugumID)
	}
	wg.Wait()
	return onaylanan
}

// Ekle, kaydı R farklı düğüme paralel olarak yazar. Başarısız olan düğüm olursa
// yerine henüz denenmemiş başka canlı (yedek) düğümler denenir. R onay
// toplanamazsa ErrYetersizKopya döner ve kataloga yazılmaz.
func (y *ShardYerlesim) Ekle(ctx context.Context, id uint64, metin string, v []byte) error {
	if !y.idAyir(id) {
		return ErrVar
	}
	defer y.idBirak(id)

	canlilar := y.kume.CanliUyeler()
	if len(canlilar) < y.kopya {
		return ErrYetersizKopya
	}

	// 1. adım: shard haritasındaki R düğümden canlı olanlara paralel yaz.
	// Ölü düğümün yerini 2. adımda bir yedek alır.
	haritadaki, err := y.harita.Dugumler(idShard(id), canlilar, y.kopya)
	if err != nil {
		return err
	}
	denenen := make(map[uint32]bool, len(canlilar))
	var hedefler []uint32
	for _, d := range haritadaki {
		denenen[d] = true
		if u, ok := y.kume.Uye(d); ok && u.Canli {
			hedefler = append(hedefler, d)
		}
	}
	onaylanan := y.paralelKaydet(ctx, hedefler, id, metin, v)

	// 2. adım: eksik kopya varsa henüz denenmemiş canlı düğümleri yedek olarak dene.
	for len(onaylanan) < y.kopya {
		eksik := y.kopya - len(onaylanan)
		var yedekler []uint32
		for _, u := range y.kume.CanliUyeler() {
			if !denenen[u.ID] {
				denenen[u.ID] = true
				yedekler = append(yedekler, u.ID)
				if len(yedekler) == eksik {
					break
				}
			}
		}
		if len(yedekler) == 0 {
			break // denenebilecek başka canlı düğüm kalmadı
		}
		onaylanan = append(onaylanan, y.paralelKaydet(ctx, yedekler, id, metin, v)...)
	}

	if len(onaylanan) < y.kopya {
		return ErrYetersizKopya
	}

	// 3. adım: R onay toplandı, kaydı kataloga işle.
	return y.katalog.Kaydet(id, onaylanan)
}

// canliOncelikliSirala, kopya düğümleri canlı olanlar başa gelecek şekilde
// iki gruba ayırır. Ölü görünen düğümler de sonda tutulur (kalp atışı henüz
// güncellenmemişse son çare olarak denenebilir).
func (y *ShardYerlesim) canliOncelikliSirala(kopyalar []uint32) []uint32 {
	canlilar := make([]uint32, 0, len(kopyalar))
	oluler := make([]uint32, 0, len(kopyalar))
	for _, dugumID := range kopyalar {
		if u, ok := y.kume.Uye(dugumID); ok && u.Canli {
			canlilar = append(canlilar, dugumID)
		} else {
			oluler = append(oluler, dugumID)
		}
	}
	return append(canlilar, oluler...)
}

// Getir, kaydın metnini katalogdaki kopyalardan sırayla dener (canlılar önce,
// her biri 1 sn zaman aşımı). Hiçbir kopyadan cevap alınamazsa ErrErisilemez döner.
func (y *ShardYerlesim) Getir(ctx context.Context, id uint64) (string, error) {
	kopyalar, ok := y.katalog.Kopyalar(id)
	if !ok {
		return "", ErrBulunamadi
	}

	for _, dugumID := range y.canliOncelikliSirala(kopyalar) {
		istemci, err := y.kume.Istemci(dugumID)
		if err != nil {
			continue
		}
		istekCtx, iptal := context.WithTimeout(ctx, getirZamanAsimi)
		cevap, err := istemci.Getir(istekCtx, &kumepb.GetirIstek{Id: id})
		iptal()
		if err == nil && cevap.Bulundu {
			return cevap.Metin, nil
		}
	}
	return "", ErrErisilemez
}

// Sor (scatter-gather), soru vektörünü bütün canlı düğümlere paralel gönderir
// (2 sn zaman aşımı). Gelen sonuçlardan katalogda olmayanlar atılır, farklı
// kopyalardan gelen aynı ID'ler tekilleştirilir ve en iyi k sonuç döndürülür.
func (y *ShardYerlesim) Sor(ctx context.Context, v []byte, k int) ([]vektor.Sonuc, int, int, error) {
	canlilar := y.kume.CanliUyeler()
	sorgulanan := len(canlilar)
	if sorgulanan == 0 {
		return nil, 0, 0, nil
	}

	// Scatter: bütün canlı düğümlere aynı anda Ara gönder.
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		cevapVeren int
		gorulen    = make(map[uint64]vektor.Sonuc)
	)
	for _, uye := range canlilar {
		wg.Add(1)
		go func(dugumID uint32) {
			defer wg.Done()
			istemci, err := y.kume.Istemci(dugumID)
			if err != nil {
				return
			}
			istekCtx, iptal := context.WithTimeout(ctx, araZamanAsimi)
			defer iptal()
			cevap, err := istemci.Ara(istekCtx, &kumepb.AraIstek{Vektor: v, K: uint32(k)})
			if err != nil {
				return
			}

			mu.Lock()
			cevapVeren++
			for _, s := range cevap.Sonuclar {
				// Yarım kalmış bir ADD'den düğümde kalmış, katalogda olmayan
				// kayıtlar asla kullanıcıya gösterilmez.
				// Kopya listesinde olmayan bir düğümde aynı id'nin eski metni
				// durabilir; o düğümün sonucu da alınmaz.
				kopyalar, ok := y.katalog.Kopyalar(s.Id)
				if !ok || !slices.Contains(kopyalar, dugumID) {
					continue
				}
				// Aynı kayıt R kopyadan dönebilir; her ID yalnızca bir kez sayılır.
				if _, var_ := gorulen[s.Id]; !var_ {
					gorulen[s.Id] = vektor.Sonuc{ID: s.Id, Skor: s.Skor, Metin: s.Metin}
				}
			}
			mu.Unlock()
		}(uye.ID)
	}
	wg.Wait()

	// Gather: tekilleştirilmiş sonuçları skora göre sıralayıp ilk k taneyi döndür.
	sonuclar := make([]vektor.Sonuc, 0, len(gorulen))
	for _, s := range gorulen {
		sonuclar = append(sonuclar, s)
	}
	return vektor.EnIyiK(sonuclar, k), cevapVeren, sorgulanan, nil
}

// Toplam, katalogdaki kayıt sayısını döndürür.
func (y *ShardYerlesim) Toplam() int {
	return y.katalog.Sayi()
}
