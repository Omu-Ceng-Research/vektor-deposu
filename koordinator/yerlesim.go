package koordinator

import (
	"context" // Context, WithTimeout
	"errors"  // New
	"fmt"     // Errorf, Fprintf
	"log"     // Printf
	"sort"    // Slice
	"strings" // Builder
	"sync"    // RWMutex
	"time"    // Second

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


// ─── Tasarım ────────────────────────────────────────────────────────────────
//
// İki ayrı tablo tutulmaktadır:
//
//   - Shard haritası (harita): shard → R düğüm. YENİ bir kaydın nereye yazılacağını
//     söyler. ShardSayisi sabittir; id → shard eşlemesi id'nin karıştırılmış
//     (splitmix64) değerinin ShardSayisi'na göre kalanıdır, böylece ardışık id'ler
//     de rastgele id'ler de shard'lara eşit dağılır.
//   - Katalog (katalog): id → kaydın GERÇEKTEN yazıldığı düğümler. GET buna bakar.
//
// Bu ayrım sayesinde harita değiştiğinde (yeni düğüm katıldı, bir shard başka
// düğüme verildi) eski kayıtlar taşınmadan okunabilmeye devam eder. Bir düğüm
// ölünce harita değişmez (düğüm geri dönebilir); o anda yazılan kayıtlar için
// shard'ın ölü düğümü yerine başka bir canlı düğüm seçilir ve katalog bunu kaydeder.
//
// Harita ilk ADD'de, o anki canlı düğümlerle kurulur: her shard'ın R yuvası en az
// yuvası olan düğümlere verilir. Canlı üye kümesi değiştiğinde (ör. sonradan bir
// düğüm katıldı) haritaGuncelle en yüklü düğümden en az yüklü canlı düğüme yuva
// taşıyarak farkı en çok 1 yuvaya indirir; böylece yeni düğümler yeni kayıtları
// almaya başlar. Haritanın her değişikliği katalog.log'a 'H' kaydı olarak yazılır.

const (
	ShardSayisi = 128

	kaydetZamanAsimi = 3 * time.Second
	getirZamanAsimi  = 1 * time.Second
	sorZamanAsimi    = 2 * time.Second
)

type ShardYerlesim struct {
	kume  *Kume
	kopya int    // R
	veri  string // katalog.log'un klasörü

	dosya *katalogDosyasi

	mu       sync.RWMutex
	katalog  map[uint64][]uint32 // id → kaydın yazıldığı düğümler
	bekleyen map[uint64]struct{} // Ekle'si sürmekte olan id'ler (eşzamanlı aynı id koruması)
	harita   [ShardSayisi][]uint32
	sonDurum string // haritaGuncelle'nin en son gördüğü canlı üye kümesi
}

// YeniShardYerlesim, katalogu diskten yükleyip yerleşimi hazırlamaktadır.
func YeniShardYerlesim(kume *Kume, kopya int, veri string) (*ShardYerlesim, error) {
	if kopya < 1 || kopya > 255 {
		return nil, fmt.Errorf("KOPYA 1 ile 255 arasında olmalıdır: %d", kopya)
	}
	dosya, katalog, harita, err := katalogAc(veri)
	if err != nil {
		return nil, err
	}
	y := &ShardYerlesim{kume: kume, kopya: kopya, veri: veri, dosya: dosya,
		katalog: katalog, bekleyen: map[uint64]struct{}{}}
	for s, d := range harita {
		if s < ShardSayisi {
			y.harita[s] = d
		}
	}
	log.Printf("katalog.log yüklendi: %d kayıt, %d shard atanmış (R=%d, %d shard)",
		len(katalog), len(harita), kopya, ShardSayisi)
	return y, nil
}

// shardBul, id'yi splitmix64 ile karıştırıp shard'a eşlemektedir.
func shardBul(id uint64) uint32 {
	x := id
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return uint32(x % ShardSayisi)
}

func iceriyor(l []uint32, d uint32) bool {
	for _, x := range l {
		if x == d {
			return true
		}
	}
	return false
}

// haritaGuncelle, canlı üye kümesi değiştiyse haritayı tamamlayıp dengelemektedir.
// y.mu yazma kilidi tutulurken çağrılmalıdır.
func (y *ShardYerlesim) haritaGuncelle() error {
	uyeler := y.kume.Uyeler()
	var canli []uint32
	var durum strings.Builder
	for _, u := range uyeler {
		if u.Canli {
			canli = append(canli, u.ID)
			fmt.Fprintf(&durum, "%d,", u.ID)
		}
	}
	if durum.String() == y.sonDurum || len(canli) < y.kopya {
		return nil
	}

	// Her düğümün kaç shard yuvası var? (ölüler ve artık tanınmayanlar dahil)
	yuk := map[uint32]int{}
	for _, u := range uyeler {
		yuk[u.ID] = 0
	}
	for s := range ShardSayisi {
		for _, d := range y.harita[s] {
			yuk[d]++
		}
	}
	enAz := func(haric []uint32) uint32 { // en az yuvası olan, haric'te olmayan canlı düğüm
		var en uint32
		for _, d := range canli {
			if !iceriyor(haric, d) && (en == 0 || yuk[d] < yuk[en]) {
				en = d
			}
		}
		return en
	}
	degisen := map[uint32]bool{}

	// 1) Eksik yuvaları doldur (ilk kurulum ya da R artırıldıysa).
	for s := range uint32(ShardSayisi) {
		for len(y.harita[s]) < y.kopya {
			d := enAz(y.harita[s])
			y.harita[s] = append(y.harita[s], d)
			yuk[d]++
			degisen[s] = true
		}
	}

	// 2) Dengele: en yüklü düğümden en az yüklü canlı düğüme yuva taşı.
	tumu := make([]uint32, 0, len(yuk))
	for d := range yuk {
		tumu = append(tumu, d)
	}
	sort.Slice(tumu, func(i, j int) bool { return tumu[i] < tumu[j] })
	for range ShardSayisi * y.kopya {
		var enCok uint32
		for _, d := range tumu {
			if enCok == 0 || yuk[d] > yuk[enCok] {
				enCok = d
			}
		}
		enAzD := enAz(nil)
		if yuk[enCok]-yuk[enAzD] <= 1 {
			break
		}
		tasindi := false
		for s := range uint32(ShardSayisi) {
			h := y.harita[s]
			if iceriyor(h, enCok) && !iceriyor(h, enAzD) {
				for i := range h {
					if h[i] == enCok {
						h[i] = enAzD
					}
				}
				yuk[enCok]--
				yuk[enAzD]++
				degisen[s] = true
				tasindi = true
				break
			}
		}
		if !tasindi {
			break
		}
	}

	if len(degisen) > 0 {
		var b []byte
		for s := range uint32(ShardSayisi) {
			if degisen[s] {
				b = append(b, haritaKaydi(s, y.harita[s])...)
			}
		}
		if err := y.dosya.yaz(b); err != nil {
			return err
		}
		var ozet strings.Builder
		for _, d := range tumu {
			fmt.Fprintf(&ozet, " dugum-%d:%d", d, yuk[d])
		}
		log.Printf("shard haritası güncellendi (%d shard değişti), yuva sayıları:%s", len(degisen), ozet.String())
	}
	y.sonDurum = durum.String()
	return nil
}

// adaylar, kaydın yazılabileceği canlı düğümleri tercih sırasıyla döndürmektedir:
// önce shard'ın haritadaki canlı düğümleri, sonra yedek olarak diğer canlı
// düğümler (yük yayılsın diye shard numarasına göre döndürülmüş sırayla).
// y.mu tutulurken çağrılmalıdır.
func (y *ShardYerlesim) adaylar(id uint64) []uint32 {
	s := shardBul(id)
	var canli []uint32
	for _, u := range y.kume.CanliUyeler() {
		canli = append(canli, u.ID)
	}
	var l []uint32
	for _, d := range y.harita[s] {
		if len(l) < y.kopya && iceriyor(canli, d) {
			l = append(l, d)
		}
	}
	for i := range canli {
		d := canli[(int(s)+i)%len(canli)]
		if !iceriyor(l, d) {
			l = append(l, d)
		}
	}
	return l
}

// Ekle: Adım 2. Id katalogda ya da Ekle'si sürüyorsa ErrVar; adaylar'ın ilk R
// düğümüne paralel Kaydet (3 sn), başarısız olanın yerine sıradaki aday; R onay
// gelince katalog.log'a 'K' kaydı → fsync → nil.
func (y *ShardYerlesim) Ekle(ctx context.Context, id uint64, metin string, v []byte) error {
	// TODO
	return ErrYapilmadi
}

// Getir: Adım 3. Katalogdaki kopyalar sırayla denenecek (canlılar önce,
// her biri 1 sn zaman aşımı); hiçbiri cevap vermezse ErrErisilemez.
func (y *ShardYerlesim) Getir(ctx context.Context, id uint64) (string, error) {
	// TODO
	return "", ErrYapilmadi
}

// Sor: Adım 3. Bütün canlı düğümlere paralel sorulacak (zaman aşımı
// 2 sn); aynı id bir kez sayılacak, katalogda olmayanlar atılacak.
func (y *ShardYerlesim) Sor(ctx context.Context, v []byte, k int) ([]vektor.Sonuc, int, int, error) {
	// TODO
	return nil, 0, 0, ErrYapilmadi
}

func (y *ShardYerlesim) Toplam() int {
	y.mu.RLock()
	defer y.mu.RUnlock()
	return len(y.katalog)
}
