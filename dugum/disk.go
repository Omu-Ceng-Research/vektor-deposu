package dugum

// DiskDepo, Depo arayüzünü (depo.go) diske yazarak gerçekleştirmektedir.
//
//	metin.dat   [id: uint64][uzunluk: uint32][crc32: uint32][metin: uzunluk bayt]
//	vektor.dat  [id: uint64][384 × float32]            (sabit 1544 bayt)
//
// İki dosya da yalnızca sona ekleme ile yazılmaktadır, sayılar little-endian'dır.
// Çökme sonrası kurtarma kurtarma.go dosyasındadır.

import (
	"encoding/binary" // LittleEndian
	"errors"          // New
	"fmt"             // Errorf
	"hash/crc32"      // ChecksumIEEE
	"os"              // OpenFile, File
	"path/filepath"   // Join
	"sync"            // Mutex, RWMutex
	"unsafe"          // Pointer, Slice

	"golang.org/x/sys/unix" // Mmap, Munmap

	"vektordeposu/vektor" // Bayt, Boyut, IcCarpim, EnIyiK, Sonuc
)

const (
	metinBaslik = 8 + 4 + 4       // id + uzunluk + crc32
	vektorKayit = 8 + vektor.Bayt // 1544
	maksMetin   = 4096            // ödevdeki en uzun metin (bayt)
	adaySiniri  = 1024            // Tara'nın tuttuğu en fazla aday sayısı
)

// ilkEsleme, ilk mmap alanının bayt boyudur. Testte küçültülebilsin diye değişkendir.
var ilkEsleme = 64 << 20

var errKapali = errors.New("depo kapalı")

type DiskDepo struct {
	metin  *os.File
	vektor *os.File

	// yaz: aynı anda tek bir Kaydet çalışmaktadır. Alttaki üç alanı korumaktadır.
	yaz         sync.Mutex
	metinSon    int64 // metin.dat'ın boyu, yani sıradaki kaydın ofseti
	yazmaHatasi error // ilk yazma hatası; doluysa yeni kayıt kabul edilmemektedir
	fsyncYok    bool  // yalnızca ölçüm için (olcum.go); düğümde her zaman false

	// mu: Kaydet'in değiştirdiği, Getir ve Ara'nın okuduğu alanları korumaktadır.
	mu       sync.RWMutex
	ofsetler map[uint64]int64 // id → metin.dat'taki ofset
	adet     int              // onaylanmış kayıt sayısı
	harita   []byte           // vektor.dat'ın şu anki mmap alanı
	eskiler  [][]byte         // büyütmeden önceki alanlar, Kapat'ta bırakılmaktadır

	// acik: Getir ve Ara sürerken Kapat'ın munmap yapmasını önlemektedir.
	acik   sync.RWMutex
	kapali bool
}

// AcDiskDepo, klasördeki dosyaları açmakta (yoksa oluşturmakta), kurtarma
// adımlarını uygulamakta ve depoyu kullanıma hazırlamaktadır.
func AcDiskDepo(klasor string) (*DiskDepo, error) {
	d := &DiskDepo{}
	if err := d.ac(klasor); err != nil {
		if d.metin != nil {
			d.metin.Close()
		}
		if d.vektor != nil {
			d.vektor.Close()
		}
		return nil, err
	}
	return d, nil
}

func (d *DiskDepo) ac(klasor string) error {
	const bayrak = os.O_RDWR | os.O_CREATE | os.O_APPEND
	var err error
	if d.metin, err = os.OpenFile(filepath.Join(klasor, "metin.dat"), bayrak, 0o644); err != nil {
		return err
	}
	if d.vektor, err = os.OpenFile(filepath.Join(klasor, "vektor.dat"), bayrak, 0o644); err != nil {
		return err
	}
	// Yeni oluşan dosyaların adı klasörde durmaktadır; klasör de diske yazılmaktadır.
	if err := klasoruEsitle(klasor); err != nil {
		return err
	}
	if d.ofsetler, d.adet, err = kurtar(d.metin, d.vektor); err != nil {
		return fmt.Errorf("kurtarma: %w", err)
	}
	bilgi, err := d.metin.Stat() // → fstat
	if err != nil {
		return err
	}
	d.metinSon = bilgi.Size()
	return d.yerAc(d.adet)
}

func klasoruEsitle(klasor string) error {
	k, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.Sync() // → fsync (klasör)
}

// Kaydet, kaydı önce metin.dat'a, sonra vektor.dat'a yazmaktadır. Her iki yazmadan
// sonra fsync yapılmakta, kayıt ancak ondan sonra okuyuculara gösterilmektedir.
func (d *DiskDepo) Kaydet(id uint64, metin string, v []byte) error {
	if len(metin) == 0 || len(metin) > maksMetin {
		return fmt.Errorf("metin 1-%d bayt olmalıdır", maksMetin)
	}
	if len(v) != vektor.Bayt {
		return vektor.ErrBoyut
	}
	d.yaz.Lock()
	defer d.yaz.Unlock()
	if d.yazmaHatasi != nil {
		return fmt.Errorf("depo yazmaya kapalı: %w", d.yazmaHatasi)
	}

	// Aynı id daha önce yazıldıysa dosyalara dokunulmamaktadır (idempotent). Metnin aynı
	// olup olmadığına koordinatördeki Ekle bakmaktadır: onaydan sonra Getir ile karşılaştırır.
	// ofsetler'i yalnızca Kaydet değiştirdiği için burada mu kilidi gerekmemektedir.
	if _, var_ := d.ofsetler[id]; var_ {
		return nil
	}

	// Alan dosyaya yazmadan önce açılmaktadır: mmap başarısız olursa dosyalar temiz kalır.
	if err := d.yerAc(d.adet + 1); err != nil {
		return err
	}

	m := make([]byte, metinBaslik+len(metin))
	binary.LittleEndian.PutUint64(m[0:], id)
	binary.LittleEndian.PutUint32(m[8:], uint32(len(metin)))
	binary.LittleEndian.PutUint32(m[12:], crc32.ChecksumIEEE([]byte(metin)))
	copy(m[metinBaslik:], metin)
	if err := d.ekle(d.metin, m); err != nil {
		d.yazmaHatasi = err
		return err
	}

	k := make([]byte, vektorKayit)
	binary.LittleEndian.PutUint64(k, id)
	copy(k[8:], v)
	if err := d.ekle(d.vektor, k); err != nil {
		d.yazmaHatasi = err
		return err
	}

	// İki dosya da diskte. Kayıt şimdi Getir ve Ara'ya görünür olmaktadır.
	d.mu.Lock()
	d.ofsetler[id] = d.metinSon
	d.adet++
	d.mu.Unlock()
	d.metinSon += int64(len(m))
	return nil
}

// ekle, baytları dosyanın sonuna yazıp diske inmesini beklemektedir.
func (d *DiskDepo) ekle(f *os.File, b []byte) error {
	if _, err := f.Write(b); err != nil { // → write (O_APPEND: her zaman sona)
		return err
	}
	if d.fsyncYok {
		return nil
	}
	return f.Sync() // → fsync
}

// yerAc, mmap alanını en az adet kayıt sığacak hâle getirmektedir. Alan dosyadan büyük
// açılmaktadır; dosya uzadıkça yeni kayıtlar aynı alanda kendiliğinden görünmektedir.
// Yalnızca dosyanın içinde kalan kısma dokunulmalıdır, ötesi SIGBUS verir.
func (d *DiskDepo) yerAc(adet int) error {
	gereken := adet * vektorKayit
	if gereken <= len(d.harita) {
		return nil
	}
	yeni, err := unix.Mmap(int(d.vektor.Fd()), 0, max(ilkEsleme, 2*gereken), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return fmt.Errorf("mmap: %w", err)
	}
	d.mu.Lock()
	if d.harita != nil {
		d.eskiler = append(d.eskiler, d.harita) // süren bir Ara hâlâ okuyor olabilir
	}
	d.harita = yeni
	d.mu.Unlock()
	return nil
}

// Getir, id'ye ait metni metin.dat'tan okumaktadır.
func (d *DiskDepo) Getir(id uint64) (string, bool, error) {
	d.acik.RLock()
	defer d.acik.RUnlock()
	if d.kapali {
		return "", false, errKapali
	}
	return d.metniBul(id)
}

func (d *DiskDepo) metniBul(id uint64) (string, bool, error) {
	d.mu.RLock()
	ofset, bulundu := d.ofsetler[id]
	d.mu.RUnlock()
	if !bulundu {
		return "", false, nil
	}
	// Yazılmış bir kayıt bir daha değişmediği için dosya kilitsiz okunmaktadır.
	baslik := make([]byte, metinBaslik)
	if _, err := d.metin.ReadAt(baslik, ofset); err != nil { // → pread64
		return "", false, err
	}
	uzunluk := binary.LittleEndian.Uint32(baslik[8:])
	if binary.LittleEndian.Uint64(baslik) != id || uzunluk > maksMetin {
		return "", false, fmt.Errorf("metin.dat bozuk: id %d", id)
	}
	b := make([]byte, uzunluk)
	if _, err := d.metin.ReadAt(b, ofset+metinBaslik); err != nil { // → pread64
		return "", false, err
	}
	if crc32.ChecksumIEEE(b) != binary.LittleEndian.Uint32(baslik[12:]) {
		return "", false, fmt.Errorf("metin.dat bozuk: id %d", id)
	}
	return string(b), true, nil
}

// Ara, sorguya en yakın k kaydı döndürmektedir. Kilit yalnızca alanın ve kayıt
// sayısının o anki değerini alırken tutulmaktadır; tarama Kaydet'i bekletmemektedir.
func (d *DiskDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	if len(sorgu) != vektor.Boyut {
		return nil, vektor.ErrBoyut
	}
	if k < 1 {
		return nil, errors.New("k en az 1 olmalıdır")
	}
	d.acik.RLock()
	defer d.acik.RUnlock()
	if d.kapali {
		return nil, errKapali
	}
	d.mu.RLock()
	kayitlar := d.harita[:d.adet*vektorKayit]
	d.mu.RUnlock()

	sonuclar := vektor.EnIyiK(Tara(nil, kayitlar, sorgu, k), k)
	for i := range sonuclar {
		metin, bulundu, err := d.metniBul(sonuclar[i].ID)
		if err != nil {
			return nil, err
		}
		if !bulundu {
			return nil, fmt.Errorf("vektor.dat'taki id %d metin.dat'ta yok", sonuclar[i].ID)
		}
		sonuclar[i].Metin = metin
	}
	return sonuclar, nil
}

// Tara, art arda duran vektor.dat kayıtlarını sorguyla karşılaştırıp iyi adayları
// listeye eklemektedir. Liste adaySiniri'na ulaşınca en iyi k aday bırakılmakta ve
// k'ıncı adayın skoru eşik olmaktadır; eşiğin altındaki kayıtlar listeye girmemektedir.
func Tara(adaylar []vektor.Sonuc, kayitlar []byte, sorgu []float32, k int) []vektor.Sonuc {
	esik := float32(-2) // birim vektörlerin iç çarpımı -1'den küçük olamaz
	for len(kayitlar) >= vektorKayit {
		// Vektör kopyalanmadan, olduğu yerde []float32 olarak okunmaktadır. amd64 ve
		// arm64 little-endian'dır; 8. bayt da float32 için hizalıdır.
		v := unsafe.Slice((*float32)(unsafe.Pointer(&kayitlar[8])), vektor.Boyut)
		if skor := vektor.IcCarpim(sorgu, v); skor >= esik {
			adaylar = append(adaylar, vektor.Sonuc{ID: binary.LittleEndian.Uint64(kayitlar), Skor: skor})
			if len(adaylar) >= adaySiniri+k {
				adaylar = vektor.EnIyiK(adaylar, k)
				esik = adaylar[k-1].Skor
			}
		}
		kayitlar = kayitlar[vektorKayit:]
	}
	return adaylar
}

func (d *DiskDepo) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.adet
}

// Kapat, süren işlemlerin bitmesini bekleyip alanları ve dosyaları bırakmaktadır.
func (d *DiskDepo) Kapat() error {
	d.yaz.Lock()
	defer d.yaz.Unlock()
	d.acik.Lock()
	defer d.acik.Unlock()
	if d.kapali {
		return nil
	}
	d.kapali = true
	if d.yazmaHatasi == nil {
		d.yazmaHatasi = errKapali // bundan sonraki Kaydet'ler reddedilsin
	}
	hatalar := []error{d.metin.Sync(), d.vektor.Sync()}
	for _, h := range append(d.eskiler, d.harita) {
		hatalar = append(hatalar, unix.Munmap(h)) // → munmap
	}
	hatalar = append(hatalar, d.metin.Close(), d.vektor.Close())
	return errors.Join(hatalar...)
}
