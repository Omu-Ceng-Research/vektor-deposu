package dugum

// DiskDepo, bir düğümün kayıtlarını diskte saklar. Her kayıt iki dosyaya,
// iki dosyada da aynı sırayla, sona eklenerek yazılır:
//
//	metin.dat : ID (8 bayt) | metin uzunluğu (4) | CRC32 (4) | metin
//	vektor.dat: ID (8 bayt) | 384 adet float32 (1536 bayt)
//
// Sayılar little-endian'dır. Metinlerin boyu değişir, vektör kayıtlarının
// boyu ise sabittir (1544 bayt). Bu yüzden n. vektörün yeri hesapla bulunur.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"

	"vektordeposu/vektor"
)

const (
	metinBaslikBoyu = 16              // ID + uzunluk + CRC32
	vektorKayitBoyu = 8 + vektor.Bayt // ID + sayılar

	// vektor.dat belleğe tek seferde değil, parçalar halinde eşlenir.
	// mmap bir dosyayı ancak sayfa sınırından başlayarak eşleyebilir.
	// 32768 kayıtlık parçalar her zaman sayfa sınırında başlar.
	parcaKayitSayisi = 32_768
	parcaBoyu        = parcaKayitSayisi * vektorKayitBoyu
)

// vektorParcasi, vektor.dat'ın belleğe eşlenmiş bir bölümüdür.
//
// kullananSayisi, bu eşlemeyi kaç yerin kullandığını sayar: deponun kendisi 1,
// süren her arama da 1. Sayaç sıfır olunca eşleme kaldırılır (munmap).
// Böylece bir arama okurken eşleme altından çekilmez.
// Sayaç yalnızca depo.kilit yazma kilidi altında değiştirilir.
type vektorParcasi struct {
	baytlar        []byte
	kullananSayisi int
}

func (p *vektorParcasi) birak() error {
	p.kullananSayisi--
	if p.kullananSayisi > 0 {
		return nil
	}
	return unix.Munmap(p.baytlar)
}

// metinYeri, bir ID'nin metninin metin.dat içinde nerede olduğunu söyler.
type metinYeri struct {
	baslangic int64 // metnin ilk baytı (başlıktan sonrası)
	uzunluk   uint32
	crc       uint32
}

type DiskDepo struct {
	kilit         sync.RWMutex         // aşağıdaki alanları korur
	metinDosyasi  *os.File             // metin.dat
	vektorDosyasi *os.File             // vektor.dat
	metinYerleri  map[uint64]metinYeri // ID -> metnin yeri (yalnızca bellekte)
	metinBoyu     int64                // metin.dat'taki sağlam verinin boyu; yeni kayıt buradan başlar
	yazmaHatasi   error                // bir yazma başarısız olduysa burada kalır
	parcalar      []*vektorParcasi
	kapali        bool
}

// AcDiskDepo klasördeki dosyaları açar (yoksa oluşturur), çökmeden kalan
// yarım kaydı temizler ve indeksi yeniden kurar.
func AcDiskDepo(klasor string) (*DiskDepo, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	metinYolu := filepath.Join(klasor, "metin.dat")
	vektorYolu := filepath.Join(klasor, "vektor.dat")
	if err := dosyalariKontrolEt(metinYolu, vektorYolu); err != nil {
		return nil, err
	}

	// O_APPEND: her Write dosyanın sonuna ekler.
	const acmaSecenekleri = os.O_CREATE | os.O_RDWR | os.O_APPEND
	metinDosyasi, err := os.OpenFile(metinYolu, acmaSecenekleri, 0o600)
	if err != nil {
		return nil, err
	}
	vektorDosyasi, err := os.OpenFile(vektorYolu, acmaSecenekleri, 0o600)
	if err != nil {
		metinDosyasi.Close()
		return nil, err
	}
	depo := &DiskDepo{metinDosyasi: metinDosyasi, vektorDosyasi: vektorDosyasi, metinYerleri: make(map[uint64]metinYeri)}

	// Sırayla: klasörü diske eşitle, kayıtları doğrula, vektörleri eşle.
	err = klasoruDiskeIsle(klasor)
	if err == nil {
		err = depo.kayitlariYukle()
	}
	if err == nil {
		err = depo.parcalariGuncelle()
	}
	if err != nil {
		return nil, errors.Join(err, depo.Kapat())
	}
	return depo, nil
}

// dosyalariKontrolEt, dosyalardan yalnızca biri kaybolmuşsa açılışı durdurur.
// Kayıp dosyayı boş oluştursaydık kurtarma, diğer dosyadaki bütün kayıtları
// "eşi yok" diye silerdi. İlk açılışta ikisinin de olmaması normaldir.
func dosyalariKontrolEt(metinYolu, vektorYolu string) error {
	metinBilgi, err := os.Stat(metinYolu)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	vektorBilgi, err := os.Stat(vektorYolu)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Dosya yoksa Stat'ın döndürdüğü bilgi nil olur.
	if metinBilgi == nil && vektorBilgi != nil && vektorBilgi.Size() > 0 {
		return errors.New("metin.dat eksik, vektor.dat korunuyor")
	}
	if vektorBilgi == nil && metinBilgi != nil && metinBilgi.Size() > 0 {
		return errors.New("vektor.dat eksik, metin.dat korunuyor")
	}
	return nil
}

// Yeni oluşturulan bir dosyanın adı klasörde tutulur. Elektrik kesilirse
// dosya kaybolmasın diye klasör de fsync edilir.
func klasoruDiskeIsle(klasor string) error {
	dizin, err := os.Open(klasor)
	if err != nil {
		return err
	}
	if err := errors.Join(dizin.Sync(), dizin.Close()); err != nil {
		return fmt.Errorf("veri klasörü eşitlenemedi: %w", err)
	}
	return nil
}

// kayitlariYukle iki dosyayı baştan sona birlikte okur: n. metin ile n. vektör
// aynı kayıttır.
//
// Kural:
//   - Sondaki yarım kayıt ya da eşi yazılamamış kayıt kesilir. Kaydet o
//     kayıt için hiç "başarılı" dememiştir, kaybolan bir söz yoktur.
//   - CRC'si bozuk SON kayıt kesilir (ödev 5.3).
//   - Ortadaki bozulmada ya da iki dosyadaki ID'ler farklıysa hiçbir şey
//     silinmez, açılış hata verir. Buna insanın bakması gerekir.
func (depo *DiskDepo) kayitlariYukle() error {
	metinBilgi, err := depo.metinDosyasi.Stat()
	if err != nil {
		return err
	}
	vektorBilgi, err := depo.vektorDosyasi.Stat()
	if err != nil {
		return err
	}

	var vektorOfset int64
	// İki dosyada da okunacak bir başlık ve tam bir vektör kaldıkça devam et.
	for depo.metinBoyu+metinBaslikBoyu <= metinBilgi.Size() && vektorOfset+vektorKayitBoyu <= vektorBilgi.Size() {
		var baslik [metinBaslikBoyu]byte
		if _, err := depo.metinDosyasi.ReadAt(baslik[:], depo.metinBoyu); err != nil {
			return err
		}
		var vektorKimligi [8]byte
		if _, err := depo.vektorDosyasi.ReadAt(vektorKimligi[:], vektorOfset); err != nil {
			return err
		}

		id := binary.LittleEndian.Uint64(baslik[0:8])
		yer := metinYeri{
			baslangic: depo.metinBoyu + metinBaslikBoyu,
			uzunluk:   binary.LittleEndian.Uint32(baslik[8:12]),
			crc:       binary.LittleEndian.Uint32(baslik[12:16]),
		}
		metinSonu := yer.baslangic + int64(yer.uzunluk)

		if id != binary.LittleEndian.Uint64(vektorKimligi[:]) {
			return fmt.Errorf("metin ve vektör ID uyuşmazlığı: metin ofseti %d", depo.metinBoyu)
		}
		if _, varMi := depo.metinYerleri[id]; varMi {
			return fmt.Errorf("tekrarlanan kayıt: %d", id)
		}

		sonVektorMu := vektorOfset+vektorKayitBoyu == vektorBilgi.Size()
		if metinSonu > metinBilgi.Size() {
			// Metin yarım. Arkasında başka vektör varsa bu son kayıt değildir.
			if !sonVektorMu {
				return fmt.Errorf("geçersiz metin uzunluğu: id %d", id)
			}
			break
		}

		metin := make([]byte, yer.uzunluk)
		if _, err := depo.metinDosyasi.ReadAt(metin, yer.baslangic); err != nil {
			return err
		}
		if crc32.ChecksumIEEE(metin) != yer.crc {
			if sonVektorMu && metinSonu == metinBilgi.Size() {
				break
			}
			return fmt.Errorf("metin CRC hatası: id %d", id)
		}

		// Kayıt sağlam: indekse ekle ve sıradakine geç.
		depo.metinYerleri[id] = yer
		depo.metinBoyu = metinSonu
		vektorOfset += vektorKayitBoyu
	}

	// Sağlam kayıtlardan sonra artan baytlar varsa kes. Önce vektör kesilir:
	// kurtarma da yarıda kalırsa metin yine vektörden önde olur.
	if vektorOfset < vektorBilgi.Size() {
		if err := dosyaSonunuKes(depo.vektorDosyasi, vektorOfset); err != nil {
			return err
		}
	}
	if depo.metinBoyu < metinBilgi.Size() {
		return dosyaSonunuKes(depo.metinDosyasi, depo.metinBoyu)
	}
	return nil
}

// dosyaSonunuKes dosyayı verilen boya kısaltır (ftruncate) ve diske eşitler.
func dosyaSonunuKes(f *os.File, boy int64) error {
	if err := f.Truncate(boy); err != nil {
		return err
	}
	return f.Sync()
}

// yazVeDiskeIsle veriyi dosyanın sonuna yazar. Write veriyi yalnızca işletim
// sisteminin önbelleğine koyar. Sync (fsync) diske ulaşmasını bekler.
func yazVeDiskeIsle(f *os.File, kayit []byte) error {
	if _, err := f.Write(kayit); err != nil {
		return err
	}
	return f.Sync()
}

// Kaydet bir kaydı kalıcı olarak yazar. nil dönmesi "kayıt diskte" demektir.
func (depo *DiskDepo) Kaydet(id uint64, metin string, vektorVerisi []byte) error {
	depo.kilit.Lock() // aynı anda yalnızca bir yazma
	defer depo.kilit.Unlock()
	if depo.kapali {
		return os.ErrClosed
	}
	// Koordinatör aynı isteği tekrar gönderirse ikinci kopya yazma.
	if _, varMi := depo.metinYerleri[id]; varMi {
		return nil
	}
	// Daha önce bir yazma başarısız olduysa dosyanın sonu yarım olabilir.
	// Arkasına ekleme yapma. Düğüm yeniden açılınca kurtarma temizler.
	if depo.yazmaHatasi != nil {
		return depo.yazmaHatasi
	}
	if len(vektorVerisi) != vektor.Bayt {
		return vektor.ErrBoyut
	}
	if uint64(len(metin)) > math.MaxUint32 {
		return errors.New("metin uzunluğu uint32 sınırını aşıyor")
	}

	crc := crc32.ChecksumIEEE([]byte(metin))
	metinKaydi := make([]byte, metinBaslikBoyu+len(metin))
	binary.LittleEndian.PutUint64(metinKaydi[0:8], id)
	binary.LittleEndian.PutUint32(metinKaydi[8:12], uint32(len(metin)))
	binary.LittleEndian.PutUint32(metinKaydi[12:16], crc)
	copy(metinKaydi[metinBaslikBoyu:], metin)

	vektorKaydi := make([]byte, vektorKayitBoyu)
	binary.LittleEndian.PutUint64(vektorKaydi[0:8], id)
	copy(vektorKaydi[8:], vektorVerisi)

	// Sıra önemli: önce metin, sonra vektör (ödev 5.2). Arada çökülürse
	// açılışta vektörü olmayan son metin kesilir.
	if err := yazVeDiskeIsle(depo.metinDosyasi, metinKaydi); err != nil {
		depo.yazmaHatasi = err
		return err
	}
	if err := yazVeDiskeIsle(depo.vektorDosyasi, vektorKaydi); err != nil {
		depo.yazmaHatasi = err
		return err
	}

	// İkisi de diske ulaştı. Kayıt ancak şimdi okuyanlara görünür.
	depo.metinYerleri[id] = metinYeri{baslangic: depo.metinBoyu + metinBaslikBoyu, uzunluk: uint32(len(metin)), crc: crc}
	depo.metinBoyu += int64(len(metinKaydi))
	return nil
}

// Getir bir ID'nin metnini diskten okur. İkinci dönüş değeri "bulundu mu".
func (depo *DiskDepo) Getir(id uint64) (string, bool, error) {
	depo.kilit.RLock() // okuyanlar birbirini beklemez
	defer depo.kilit.RUnlock()
	if depo.kapali {
		return "", false, os.ErrClosed
	}
	yer, ok := depo.metinYerleri[id]
	if !ok {
		return "", false, nil
	}
	// ReadAt (pread) verilen yerden okur, dosyanın ortak konumunu oynatmaz.
	// Bu yüzden birden çok okuyan aynı dosyayı güvenle kullanabilir.
	metin := make([]byte, yer.uzunluk)
	if _, err := depo.metinDosyasi.ReadAt(metin, yer.baslangic); err != nil {
		return "", false, err
	}
	if crc32.ChecksumIEEE(metin) != yer.crc {
		return "", false, fmt.Errorf("metin CRC hatası: id %d", id)
	}
	return string(metin), true, nil
}

// parcalariGuncelle, vektor.dat'taki kalıcı kayıtların hepsini belleğe eşler.
// Dosya büyüdüyse son (dolmamış) parça yeniden, yeni parçalar ilk kez eşlenir.
// Çağıran depo.kilit yazma kilidini tutmalıdır (açılışta depo henüz paylaşılmamıştır).
func (depo *DiskDepo) parcalariGuncelle() error {
	toplam := int64(len(depo.metinYerleri)) * vektorKayitBoyu
	for i := 0; int64(i)*parcaBoyu < toplam; i++ {
		baslangic := int64(i) * parcaBoyu
		boy := int(min(toplam-baslangic, parcaBoyu))
		if i < len(depo.parcalar) && len(depo.parcalar[i].baytlar) == boy {
			continue // bu parça güncel
		}

		baytlar, err := unix.Mmap(int(depo.vektorDosyasi.Fd()), baslangic, boy, unix.PROT_READ, unix.MAP_SHARED)
		if err != nil {
			return fmt.Errorf("vektor.dat mmap (ofset %d): %w", baslangic, err)
		}
		yeni := &vektorParcasi{baytlar: baytlar, kullananSayisi: 1}

		if i == len(depo.parcalar) {
			depo.parcalar = append(depo.parcalar, yeni)
			continue
		}
		// Eski eşlemeyi depo artık kullanmıyor. Onu okuyan arama varsa
		// eşleme, son arama bitene kadar açık kalır.
		eski := depo.parcalar[i]
		depo.parcalar[i] = yeni
		if err := eski.birak(); err != nil {
			return err
		}
	}
	return nil
}

// parcalariAl aramaya o anki parçaların listesini verir ve her birinin
// sayacını artırır. Arama bitince aynı liste parcalariBirak'a verilmelidir.
func (depo *DiskDepo) parcalariAl() ([]*vektorParcasi, error) {
	depo.kilit.Lock()
	defer depo.kilit.Unlock()
	if depo.kapali {
		return nil, os.ErrClosed
	}
	if err := depo.parcalariGuncelle(); err != nil {
		return nil, err
	}
	// Listenin kopyasını al: depo.parcalar sonradan değişebilir.
	parcalar := append([]*vektorParcasi(nil), depo.parcalar...)
	for _, p := range parcalar {
		p.kullananSayisi++
	}
	return parcalar, nil
}

// parcalariBirak sayaçları azaltır. Çağıran depo.kilit yazma kilidini tutmalıdır.
func parcalariBirak(parcalar []*vektorParcasi) error {
	var hata error
	for _, p := range parcalar {
		hata = errors.Join(hata, p.birak())
	}
	return hata
}

// Ara, sorguya en çok benzeyen k kaydı döndürür. Bütün vektörlere tek tek
// bakar (brute force).
func (depo *DiskDepo) Ara(sorgu []float32, k int) (sonuclar []vektor.Sonuc, hata error) {
	if len(sorgu) != vektor.Boyut {
		return nil, vektor.ErrBoyut
	}
	if k <= 0 {
		return nil, errors.New("k pozitif olmalıdır")
	}

	// Kilit yalnızca parça listesini alırken tutulur. Tarama sürerken
	// Kaydet çalışabilir.
	parcalar, err := depo.parcalariAl()
	if err != nil {
		return nil, err
	}
	defer func() {
		depo.kilit.Lock()
		defer depo.kilit.Unlock()
		hata = errors.Join(hata, parcalariBirak(parcalar))
	}()

	// 1. adım: her parçanın en iyi k kaydını aday olarak topla. Bir kayıt
	// kendi parçasında ilk k'de değilse genelde de ilk k'ye giremez.
	var adaylar []vektor.Sonuc
	for _, parca := range parcalar {
		enIyiler, err := parcayiTara(parca.baytlar, sorgu, k)
		if err != nil {
			return nil, err
		}
		adaylar = append(adaylar, enIyiler...)
	}

	// 2. adım: adayların en iyi k'sini seç ve yalnızca onların metnini oku.
	return depo.metinleriEkle(vektor.EnIyiK(adaylar, k))
}

// parcayiTara, vektor.dat'tan alınmış bir bayt dizisindeki her kaydı puanlar ve
// en iyi k tanesini döndürür.
func parcayiTara(baytlar []byte, sorgu []float32, k int) ([]vektor.Sonuc, error) {
	puanlar := make([]vektor.Sonuc, 0, len(baytlar)/vektorKayitBoyu)
	for ofset := 0; ofset < len(baytlar); ofset += vektorKayitBoyu {
		kayit := baytlar[ofset : ofset+vektorKayitBoyu]
		id := binary.LittleEndian.Uint64(kayit[0:8])
		sayilar, err := vektor.Coz(kayit[8:])
		if err != nil {
			return nil, err
		}
		puanlar = append(puanlar, vektor.Sonuc{ID: id, Skor: vektor.IcCarpim(sorgu, sayilar)})
	}
	return vektor.EnIyiK(puanlar, k), nil
}

// metinleriEkle, seçilen sonuçların metinlerini diskten okuyup doldurur.
func (depo *DiskDepo) metinleriEkle(sonuclar []vektor.Sonuc) ([]vektor.Sonuc, error) {
	for i := range sonuclar {
		metin, bulundu, err := depo.Getir(sonuclar[i].ID)
		if err != nil {
			return nil, err
		}
		if !bulundu {
			return nil, fmt.Errorf("vektörün metni bulunamadı: id %d", sonuclar[i].ID)
		}
		sonuclar[i].Metin = metin
	}
	return sonuclar, nil
}

// Sayi depodaki kayıt sayısını döndürür.
func (depo *DiskDepo) Sayi() int {
	depo.kilit.RLock()
	defer depo.kilit.RUnlock()
	return len(depo.metinYerleri)
}

// Kapat dosyaları kapatır ve deponun eşlemelerini bırakır.
func (depo *DiskDepo) Kapat() error {
	depo.kilit.Lock()
	defer depo.kilit.Unlock()
	if depo.kapali {
		return os.ErrClosed
	}
	depo.kapali = true
	err := parcalariBirak(depo.parcalar)
	depo.parcalar = nil
	return errors.Join(err, depo.metinDosyasi.Close(), depo.vektorDosyasi.Close())
}
