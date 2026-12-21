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
	"encoding/binary" // LittleEndian
	"fmt"				  // Errorf
	"encoding/binary" // LittleEndian
	"os"				  // OpenFile,MkdirAll,File
	"path/filepath"		  // Join
	"sync"                // RWMutex
	"vektordeposu/vektor" // Sonuc
)

type DiskDepo struct {
	klasor string
	mu sync.RWMutex

	metinDosya  *os.File
	vektorDosya *os.File
	vektorBoyut int64
	metinBoyut int64

	ofset map[uint64]int64

	harita []byte
	vsayi  int}
// AcDiskDepo, klasördeki dosyaları açmakta (yoksa oluşturmakta), kurtarma
// adımlarını uygulamakta ve depoyu kullanıma hazırlamaktadır.

func AcDiskDepo(klasor string) (*DiskDepo, error) {
	//  Klasör yoksa oluştur
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, fmt.Errorf("klasör oluşturulamadı: %w", err)
	}

	//  Dosyaları aç
	flags := os.O_RDWR | os.O_CREATE | os.O_APPEND

	mf, err := os.OpenFile(filepath.Join(klasor, "metin.dat"), flags, 0o644)
	if err != nil {
		return nil, fmt.Errorf("metin.dat açılamadı: %w", err)
	}
	vf, err := os.OpenFile(filepath.Join(klasor, "vektor.dat"), flags, 0o644)
	if err != nil {
		mf.Close()
		return nil, fmt.Errorf("vektor.dat açılamadı: %w", err)
	}

	// Klasörü fsync et
	if err := klasoruSenkronla(klasor); err != nil {
		mf.Close()
		vf.Close()
		return nil, err
	}

	// Yapıyı doldur
	d := &DiskDepo{
		klasor:      klasor,
		metinDosya:  mf,
		vektorDosya: vf,
		ofset:       make(map[uint64]int64),
	}

	// Dosyanın boyutunu al
	bilgi, err := mf.Stat()
	if err != nil {
		d.Kapat()
		return nil, err
	}
	d.metinBoyut = bilgi.Size()
	vbilgi, err := vf.Stat()
	if err != nil {
		d.Kapat()
		return nil, err
	}
	d.vektorBoyut = vbilgi.Size()
	return d, nil
}
func klasoruSenkronla(klasor string) error {
	k, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.Sync()
}
func (d *DiskDepo) Kaydet(id uint64, metin string, v []byte) error {
	// (a) Girdi kontrolü
	if len(v) != vektor.Bayt {
		return vektor.ErrBoyut
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	// Aynı id daha önce kaydedildiyse hiçbir şey yazma
	if _, var_ := d.ofset[id]; var_ {
		return nil
	}

	//  metin.dat kaydını hazırla
	m := []byte(metin)
	mk := make([]byte, metinBaslik+len(m))
	binary.LittleEndian.PutUint64(mk[0:8], id)
	binary.LittleEndian.PutUint32(mk[8:12], uint32(len(m)))
	binary.LittleEndian.PutUint32(mk[12:16], crc32.ChecksumIEEE(m))
	copy(mk[16:], m)

	//  1. metni yaz → fsync
	if _, err := d.metinDosya.Write(mk); err != nil {
		d.geriAl()
		return fmt.Errorf("metin yazılamadı: %w", err)
	}
	if err := d.metinDosya.Sync(); err != nil {
		d.geriAl()
		return fmt.Errorf("metin fsync: %w", err)
	}

	// vektor.dat kaydını hazırla
	vk := make([]byte, vektorKayit)
	binary.LittleEndian.PutUint64(vk[0:8], id)
	copy(vk[8:], v)

	//  2. vektörü yaz → fsync
	if _, err := d.vektorDosya.Write(vk); err != nil {
		d.geriAl()
		return fmt.Errorf("vektör yazılamadı: %w", err)
	}
	if err := d.vektorDosya.Sync(); err != nil {
		d.geriAl()
		return fmt.Errorf("vektör fsync: %w", err)
	}

	//  3. ikisi de diskte: bellekteki bilgileri güncelle, onay ver
	d.ofset[id] = d.metinBoyut
	d.metinBoyut += int64(len(mk))
	d.vektorBoyut += vektorKayit
	return nil
}
func (d *DiskDepo) geriAl() {
	d.metinDosya.Truncate(d.metinBoyut)
	d.vektorDosya.Truncate(d.vektorBoyut)
}

func (d *DiskDepo) Getir(id uint64) (string, bool, error) {
	// TODO: id → ofset haritasından metin.dat'taki yeri bulunuz (pread kullanılabilir).
	return "", false, ErrYapilmadi
}

func (d *DiskDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	
	return nil, ErrYapilmadi
}

func (d *DiskDepo) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.ofset)
}

func (d *DiskDepo) Kapat() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	var ilkHata error
	if d.metinDosya != nil {
		if err := d.metinDosya.Close(); err != nil && ilkHata == nil {
			ilkHata = err
		}
		d.metinDosya = nil
	}
	if d.vektorDosya != nil {
		if err := d.vektorDosya.Close(); err != nil && ilkHata == nil {
			ilkHata = err
		}
		d.vektorDosya = nil
	}
	return ilkHata
}
