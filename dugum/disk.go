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
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"

	"vektordeposu/vektor"
)

const (
	metinBaslik = 16
	vektorKayit = 8 + vektor.Bayt
	parcaKayit  = 32_768
	parcaBayt   = parcaKayit * vektorKayit
)

// Her eşlemenin bir depo referansı ve okuyucu başına bir referansı vardır.
// Sayaçlar d.mu altında güncellenir. Eşlenmiş baytlar salt okunurdur.
type vektorParcasi struct {
	veri     []byte
	referans int
}

func (p *vektorParcasi) birak() error {
	p.referans--
	if p.referans != 0 {
		return nil
	}
	return unix.Munmap(p.veri)
}

type metinKonumu struct {
	ofset   int64 // Metnin ilk baytı, başlıktan sonra.
	uzunluk uint32
	crc     uint32
}

type DiskDepo struct {
	mu            sync.RWMutex
	metin, vektor *os.File
	indeks        map[uint64]metinKonumu
	son           int64 // metin.dat içindeki ilk boş ofset
	yazmaHatasi   error
	parcalar      []*vektorParcasi
	kapali        bool
}

// Go'nun File.Sync metodu macOS'ta F_FULLFSYNC (ENOTSUP durumunda
// fsync), Linux'ta fsync çağırır.
func kaliciYap(f *os.File) error {
	return f.Sync()
}

func AcDiskDepo(klasor string) (*DiskDepo, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	ac := func(ad string) (*os.File, error) {
		return os.OpenFile(filepath.Join(klasor, ad), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	}
	m, err := ac("metin.dat")
	if err != nil {
		return nil, err
	}
	v, err := ac("vektor.dat")
	if err != nil {
		m.Close()
		return nil, err
	}
	d := &DiskDepo{metin: m, vektor: v, indeks: make(map[uint64]metinKonumu)}
	// Yeni dosya adlarını da kalıcı kıl. Önceki açılış yarıda kalmış
	// olabileceğinden iki dosya da mevcut olsa bile klasörü eşitle.
	dizin, err := os.Open(klasor)
	if err != nil {
		return nil, errors.Join(err, d.Kapat())
	}
	if err := errors.Join(kaliciYap(dizin), dizin.Close()); err != nil {
		return nil, errors.Join(fmt.Errorf("veri klasörü eşitlenemedi: %w", err), d.Kapat())
	}
	if err := d.indeksiKur(); err != nil {
		return nil, errors.Join(err, d.Kapat())
	}
	if err := d.eslemeyiGuncelle(); err != nil {
		return nil, errors.Join(err, d.Kapat())
	}
	return d, nil
}

// Açılışta ve her yeni okuma öncesinde, yalnızca kalıcı kayıtları eşle.
// Böylece iki okuma arasındaki yazmalar tek güncellemede görünür olur.
// Çağıran d.mu yazma kilidini tutar veya depo henüz paylaşılmamıştır.
func (d *DiskDepo) eslemeyiGuncelle() error {
	toplam := int64(len(d.indeks)) * vektorKayit
	i := len(d.parcalar)
	if i > 0 && len(d.parcalar[i-1].veri) < parcaBayt {
		i--
	}
	for ofset := int64(i) * parcaBayt; ofset < toplam; ofset += parcaBayt {
		// 32768 * 1544 bayt, 4, 16 ve 64 KiB sayfalara hizalıdır.
		boy := int(min(toplam-ofset, int64(parcaBayt)))
		if i < len(d.parcalar) && len(d.parcalar[i].veri) == boy {
			return nil
		}
		veri, err := unix.Mmap(int(d.vektor.Fd()), ofset, boy, unix.PROT_READ, unix.MAP_SHARED)
		if err != nil {
			return fmt.Errorf("vektor.dat mmap (ofset %d): %w", ofset, err)
		}
		yeni := &vektorParcasi{veri: veri, referans: 1}
		if i == len(d.parcalar) {
			d.parcalar = append(d.parcalar, yeni)
		} else {
			eski := d.parcalar[i]
			d.parcalar[i] = yeni
			if err := eski.birak(); err != nil {
				return err
			}
		}
		i++
	}
	return nil
}

// parcalariAl sabit bir görünüm döndürür. Okuyucu kilit tutmadan tarar
// ve işi bittiğinde dönen bırakma fonksiyonunu bir kez çağırır.
func (d *DiskDepo) parcalariAl() ([][]byte, func() error, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.kapali {
		return nil, nil, os.ErrClosed
	}
	if err := d.eslemeyiGuncelle(); err != nil {
		return nil, nil, err
	}
	parcalar := append([]*vektorParcasi(nil), d.parcalar...)
	gorunum := make([][]byte, len(parcalar))
	for i, p := range parcalar {
		p.referans++
		gorunum[i] = p.veri
	}
	birak := sync.OnceValue(func() error {
		d.mu.Lock()
		defer d.mu.Unlock()
		return parcalariBirak(parcalar)
	})
	return gorunum, birak, nil
}

func parcalariBirak(parcalar []*vektorParcasi) error {
	var hata error
	for _, p := range parcalar {
		hata = errors.Join(hata, p.birak())
	}
	return hata
}

// Yalnızca aynı sıradaki tam metin-vektör çiftlerini kabul et.
// Ortadaki bozulmalarda sonraki kayıtları silmeden açılışı durdur.
func (d *DiskDepo) indeksiKur() error {
	m, err := d.metin.Stat()
	if err != nil {
		return err
	}
	v, err := d.vektor.Stat()
	if err != nil {
		return err
	}
	var baslik [metinBaslik]byte
	var kimlik [8]byte
	var vo int64
	buf := make([]byte, 32*1024)
	crc := crc32.NewIEEE()
	for vo+vektorKayit <= v.Size() && d.son+metinBaslik <= m.Size() {
		if _, err := d.metin.ReadAt(baslik[:], d.son); err != nil {
			return err
		}
		if _, err := d.vektor.ReadAt(kimlik[:], vo); err != nil {
			return err
		}
		id := binary.LittleEndian.Uint64(baslik[:8])
		if id != binary.LittleEndian.Uint64(kimlik[:]) {
			return fmt.Errorf("metin ve vektör ID uyuşmazlığı: metin ofseti %d", d.son)
		}
		if _, varMi := d.indeks[id]; varMi {
			return fmt.Errorf("tekrarlanan kayıt: %d", id)
		}
		k := metinKonumu{
			ofset:   d.son + metinBaslik,
			uzunluk: binary.LittleEndian.Uint32(baslik[8:12]),
			crc:     binary.LittleEndian.Uint32(baslik[12:]),
		}
		son := k.ofset + int64(k.uzunluk)
		if son > m.Size() {
			if vo+vektorKayit < v.Size() {
				return fmt.Errorf("geçersiz metin uzunluğu: id %d", id)
			}
			break
		}
		crc.Reset()
		n, err := io.CopyBuffer(crc, io.NewSectionReader(d.metin, k.ofset, int64(k.uzunluk)), buf)
		if err != nil {
			return err
		}
		if n != int64(k.uzunluk) {
			return io.ErrUnexpectedEOF
		}
		if crc.Sum32() != k.crc {
			if son < m.Size() || vo+vektorKayit < v.Size() {
				return fmt.Errorf("metin CRC hatası: id %d", id)
			}
			break
		}
		d.indeks[id] = k
		d.son = son
		vo += vektorKayit
	}
	// Önce vektörü kes. Kurtarma da yarıda kalırsa metin yine önde olur.
	if vo != v.Size() {
		if err := kuyruguKes(d.vektor, vo); err != nil {
			return err
		}
	}
	if d.son != m.Size() {
		return kuyruguKes(d.metin, d.son)
	}
	return nil
}

func kuyruguKes(f *os.File, son int64) error {
	if err := f.Truncate(son); err != nil {
		return err
	}
	return kaliciYap(f)
}

func ekleVeEsitle(f *os.File, kayit []byte) error {
	if _, err := f.Write(kayit); err != nil {
		return err
	}
	return kaliciYap(f)
}

func (d *DiskDepo) Kaydet(id uint64, metin string, v []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, varMi := d.indeks[id]; varMi {
		return nil
	}
	// Yarım yazılmış olabilecek bir kaydın arkasına yeni kayıt ekleme.
	if d.yazmaHatasi != nil {
		return d.yazmaHatasi
	}
	if len(v) != vektor.Bayt {
		return vektor.ErrBoyut
	}
	if uint64(len(metin)) > uint64(^uint32(0)) {
		return errors.New("metin uzunluğu uint32 sınırını aşıyor")
	}

	m := make([]byte, metinBaslik+len(metin))
	copy(m[metinBaslik:], metin)
	crc := crc32.ChecksumIEEE(m[metinBaslik:])
	binary.LittleEndian.PutUint64(m[:8], id)
	binary.LittleEndian.PutUint32(m[8:12], uint32(len(metin)))
	binary.LittleEndian.PutUint32(m[12:16], crc)

	var kayit [vektorKayit]byte
	binary.LittleEndian.PutUint64(kayit[:8], id)
	copy(kayit[8:], v)

	if err := ekleVeEsitle(d.metin, m); err != nil {
		d.yazmaHatasi = err
		return err
	}
	if err := ekleVeEsitle(d.vektor, kayit[:]); err != nil {
		d.yazmaHatasi = err
		return err
	}
	d.indeks[id] = metinKonumu{d.son + metinBaslik, uint32(len(metin)), crc}
	d.son += int64(len(m))
	return nil
}

func (d *DiskDepo) Getir(id uint64) (string, bool, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	k, ok := d.indeks[id]
	if !ok {
		return "", false, nil
	}
	// ReadAt, pread ile dosyanın ortak konumunu değiştirmeden okur.
	b := make([]byte, metinBaslik+int(k.uzunluk))
	if _, err := d.metin.ReadAt(b, k.ofset-metinBaslik); err != nil {
		return "", false, err
	}
	if binary.LittleEndian.Uint64(b[:8]) != id || binary.LittleEndian.Uint32(b[8:12]) != k.uzunluk {
		return "", false, fmt.Errorf("metin başlığı hatalı: id %d", id)
	}
	metin := b[metinBaslik:]
	if binary.LittleEndian.Uint32(b[12:16]) != k.crc || crc32.ChecksumIEEE(metin) != k.crc {
		return "", false, fmt.Errorf("metin CRC hatası: id %d", id)
	}
	return string(metin), true, nil
}

func (d *DiskDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	// TODO
	return nil, ErrYapilmadi
}

func (d *DiskDepo) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.indeks)
}

func (d *DiskDepo) Kapat() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.kapali {
		return os.ErrClosed
	}
	d.kapali = true
	err := parcalariBirak(d.parcalar)
	d.parcalar = nil
	return errors.Join(err, d.metin.Close(), d.vektor.Close())
}
