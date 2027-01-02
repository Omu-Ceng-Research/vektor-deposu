package dugum

// ★★★ BU DOSYA SİZİN YAZACAĞINIZ KISIMDIR (Görev A: sistem çağrılarıyla diske yazma) ★★★
//
// DiskDepo, Depo arayüzünü (depo.go) diske yazarak gerçekleştirmektedir. Düğüm
// "-depo disk" parametresiyle (docker-compose.yml'de DEPO=disk) bu depoyu kullanmaktadır.
// Bütün ayrıntılar ödev dokümanının "Görev A" bölümündedir. Özet:
//
// DOSYALAR (veri klasöründe, ikisi de yalnızca sona ekleme ile yazılmaktadır):
//
//	metin.dat   [id: uint64][uzunluk: uint32][crc32: uint32][metin: uzunluk bayt]
//	vektor.dat  [id: uint64][384 × float32]            (sabit 1544 bayt)
//
//	Bütün sayılar little-endian'dır. crc32, metin baytlarının IEEE CRC32 değeridir.
//
// KAYDET (yazma sırası değiştirilmemelidir):
//
//  1. metin.dat sonuna ekleyiniz → fsync
//  2. vektor.dat sonuna ekleyiniz → fsync
//  3. Ancak bundan sonra nil döndürünüz.
//
//	Aynı id ikinci kez gelirse diske yazmadan nil döndürünüz.
//
// AÇILIŞ (kill -9 sonrası kurtarma):
//
//  1. metin.dat'ı baştan okuyunuz, her kaydın CRC'sini doğrulayınız ve bellekte
//     id → dosya ofseti haritasını kurunuz. Sondaki yarım ya da bozuk kaydı
//     ftruncate ile kesiniz.
//  2. vektor.dat boyutu 1544'ün katı değilse sondaki yarım kaydı kesiniz.
//     (metin.dat'ta olmayan id'lerin vektörleri ne olacak? Kurgulayınız.)
//  3. vektor.dat'ı mmap ile belleğe eşleyiniz.
//
// ARA:
//
//	mmap edilmiş vektor.dat üzerinde brute-force iç çarpım yapınız (vektor.IcCarpim,
//	vektor.EnIyiK hazırdır). Dosya büyüdükçe eşlemenin nasıl genişletileceğini
//	kurgulayınız ve README'de açıklayınız. Ara sürerken Kaydet gelebilmektedir.
//
// Kullanılabilecek paketler: os, syscall, golang.org/x/sys/unix, encoding/binary,
// hash/crc32, sync. Hazır veritabanı kütüphanesi kullanılamaz.

import (
	"os"
	"sync"
	"path/filepath"
	"golang.org/x/sys/unix"
	"encoding/binary"
	"hash/crc32"
	"errors"
	
	"vektordeposu/vektor" // Sonuc
)

const  metinsabitboyutu = 16
const  vektorboyutu = 1536
const  vektorkayitboyutu = 1544


type DiskDepo struct {
	klasor string
	mu sync.RWMutex
	metindosya int
	vektordosya int
	metinsonu int64
	vektorsonu int64
	indeks map[uint64]int64
	// TODO: açık dosyalar, id → ofset haritası, mmap edilmiş bölge, kilitler...
}

// AcDiskDepo, klasördeki dosyaları açmakta (yoksa oluşturmakta), kurtarma
// adımlarını uygulamakta ve depoyu kullanıma hazırlamaktadır.
func AcDiskDepo(klasor string) (*DiskDepo, error) {
	// TODO
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}

	metinYol := filepath.Join(klasor, "metin.dat")
	vektorYol := filepath.Join(klasor, "vektor.dat")

	metindosya, err := unix.Open(metinYol, unix.O_CREAT|unix.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}

	vektordosya, err := unix.Open(vektorYol, unix.O_CREAT|unix.O_RDWR, 0o644)
	if err != nil {
		unix.Close(metindosya)
		return nil, err
	}
	

	var metinStat unix.Stat_t
	if err := unix.Fstat(metindosya, &metinStat); err != nil {
		unix.Close(metindosya)
		unix.Close(vektordosya)
		return nil, err
	}

	var vektorStat unix.Stat_t
	if err := unix.Fstat(vektordosya, &vektorStat); err != nil {
		unix.Close(metindosya)
		unix.Close(vektordosya)
		return nil, err
	}

	metinsonu := metinStat.Size
	vektorsonu := vektorStat.Size

	// metin.dat dosyasını baştan tara, CRC32 doğrula ve indeks kur
	indeks := make(map[uint64]int64)
	var ofset int64
	baslik := make([]byte, metinsabitboyutu)
	bozuk := false

	for ofset < metinsonu {
		// 1) Kalan bayt 16'lık başlığa bile yetmiyorsa yarım kayıt vardır
		if metinsonu-ofset < metinsabitboyutu {
			bozuk = true
			break
		}

		n, err := unix.Pread(metindosya, baslik, ofset)
		if err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		if n != metinsabitboyutu {
			bozuk = true
			break
		}

		// [id: uint64][uzunluk: uint32][crc32: uint32] (little-endian)
		id := binary.LittleEndian.Uint64(baslik[0:8])
		uzunluk := binary.LittleEndian.Uint32(baslik[8:12])
		beklenenCRC := binary.LittleEndian.Uint32(baslik[12:16])

		// 2) Metnin tamamı dosyada yoksa yarım kayıt vardır
		if metinsonu-(ofset+metinsabitboyutu) < int64(uzunluk) {
			bozuk = true
			break
		}

		metinBayt := make([]byte, uzunluk)
		if uzunluk > 0 {
			n, err = unix.Pread(metindosya, metinBayt, ofset+metinsabitboyutu)
			if err != nil {
				unix.Close(metindosya)
				unix.Close(vektordosya)
				return nil, err
			}
			if n != int(uzunluk) {
				bozuk = true
				break
			}
		}

		// 3) CRC32 uyuşmuyorsa kayıt bozulmuştur
		if crc32.ChecksumIEEE(metinBayt) != beklenenCRC {
			bozuk = true
			break
		}

		indeks[id] = ofset
		ofset += metinsabitboyutu + int64(uzunluk)
	}

	if bozuk {
		if err := unix.Ftruncate(metindosya, ofset); err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		if err := unix.Fsync(metindosya); err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		metinsonu = ofset
	}

	// 1) vektor.dat boyutu 1544'ün katı değilse sondaki yarım kaydı kes
	if kalan := vektorsonu % vektorkayitboyutu; kalan != 0 {
		yeniBoyut := vektorsonu - kalan
		if err := unix.Ftruncate(vektordosya, yeniBoyut); err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		if err := unix.Fsync(vektordosya); err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		vektorsonu = yeniBoyut
	}

	// 2) vektor.dat'taki mevcut id'leri topla (her kaydın ilk 8 baytı id'dir)
	vektorIDler := make(map[uint64]bool)
	idBuf := make([]byte, 8)
	for vOfset := int64(0); vOfset < vektorsonu; vOfset += vektorkayitboyutu {
		n, err := unix.Pread(vektordosya, idBuf, vOfset)
		if err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		if n != 8 {
			break
		}
		id := binary.LittleEndian.Uint64(idBuf)
		vektorIDler[id] = true
	}

	// 3) metin.dat'taki son kayıt vektor.dat'ta yoksa onu geri al
	// (metin.dat'ın sonundan geriye doğru en son ofseti olan id'yi kontrol eder)
	for len(indeks) > 0 {
		var sonID uint64
		var sonOfset int64 = -1
		for id, o := range indeks {
			if o > sonOfset {
				sonOfset = o
				sonID = id
			}
		}
		if vektorIDler[sonID] {
			break // son kayıt iki dosyada da var, dosyalar tutarlı
		}

		// Sonda vektörü olmayan kayıt bulundu: indeksten sil ve metin.dat'tan kes
		delete(indeks, sonID)
		if err := unix.Ftruncate(metindosya, sonOfset); err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		if err := unix.Fsync(metindosya); err != nil {
			unix.Close(metindosya)
			unix.Close(vektordosya)
			return nil, err
		}
		metinsonu = sonOfset
	}

	// 4) Depoyu kullanıma hazır hâlde döndür
	return &DiskDepo{
		klasor:      klasor,
		metindosya:  metindosya,
		vektordosya: vektordosya,
		metinsonu:   metinsonu,
		vektorsonu:  vektorsonu,
		indeks:      indeks,
	}, nil
}




func tamYaz(fd int, veri []byte, ofset int64) error {
	yazilan := 0
	for yazilan < len(veri) {
		n, err := unix.Pwrite(fd, veri[yazilan:], ofset+int64(yazilan))
		if err != nil {
			return err
		}
		yazilan += n
	}
	return nil
}

func (d *DiskDepo) Kaydet(id uint64, metin string, v []byte) error {
	if len(v) != vektorboyutu {
		return errors.New("gecersiz vektor boyutu")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	// 1) Idempotent kontrolü: aynı id zaten varsa diske yazmadan nil dön
	if _, varMi := d.indeks[id]; varMi {
		return nil
	}

	// 2) metin.dat kaydını hazırla: [id:8][uzunluk:4][crc32:4][metin:uzunluk]
	metinBayt := []byte(metin)
	metinKayit := make([]byte, metinsabitboyutu+len(metinBayt))
	binary.LittleEndian.PutUint64(metinKayit[0:8], id)
	binary.LittleEndian.PutUint32(metinKayit[8:12], uint32(len(metinBayt)))
	binary.LittleEndian.PutUint32(metinKayit[12:16], crc32.ChecksumIEEE(metinBayt))
	copy(metinKayit[metinsabitboyutu:], metinBayt)

	// Önce metin.dat sonuna yaz ve fsync yap
	metinOfset := d.metinsonu
	if err := tamYaz(d.metindosya, metinKayit, metinOfset); err != nil {
		return err
	}
	if err := unix.Fsync(d.metindosya); err != nil {
		return err
	}

	// 3) vektor.dat kaydını hazırla: [id:8][vektor:1536]
	vektorKayit := make([]byte, vektorkayitboyutu)
	binary.LittleEndian.PutUint64(vektorKayit[0:8], id)
	copy(vektorKayit[8:], v)

	// Sonra vektor.dat sonuna yaz ve fsync yap
	vektorOfset := d.vektorsonu
	if err := tamYaz(d.vektordosya, vektorKayit, vektorOfset); err != nil {
		return err
	}
	if err := unix.Fsync(d.vektordosya); err != nil {
		return err
	}

	// 4) İki dosya da fsync ile mühürlendi; bellek durumunu güncelle
	d.indeks[id] = metinOfset
	d.metinsonu += int64(len(metinKayit))
	d.vektorsonu += vektorkayitboyutu

	return nil
}



func tamOku(fd int, buf []byte, ofset int64) error {
	okunan := 0
	for okunan < len(buf) {
		n, err := unix.Pread(fd, buf[okunan:], ofset+int64(okunan))
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("beklenmeyen dosya sonu")
		}
		okunan += n
	}
	return nil
}

func (d *DiskDepo) Getir(id uint64) (string, bool, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	ofset, varMi := d.indeks[id]
	if !varMi {
		return "", false, nil
	}

	// Başlığı oku: [id:8][uzunluk:4][crc32:4]
	baslik := make([]byte, metinsabitboyutu)
	if err := tamOku(d.metindosya, baslik, ofset); err != nil {
		return "", false, err
	}

	uzunluk := binary.LittleEndian.Uint32(baslik[8:12])
	metinBayt := make([]byte, uzunluk)
	if uzunluk > 0 {
		if err := tamOku(d.metindosya, metinBayt, ofset+metinsabitboyutu); err != nil {
			return "", false, err
		}
	}

	return string(metinBayt), true, nil
}


func (d *DiskDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	// TODO
	return nil, ErrYapilmadi
}

func (d *DiskDepo) Sayi() int {
	// TODO
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.indeks)
	
}

func (d *DiskDepo) Kapat() error {
	// TODO: munmap, close
	d.mu.Lock()
	defer d.mu.Unlock()

	err1 := unix.Close(d.metindosya)
	err2 := unix.Close(d.vektordosya)
	if err1 != nil {
		return err1
	}
	return err2
	
}
