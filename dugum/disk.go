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
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"sync"

	"vektordeposu/vektor"
)

const (
	metinBaslik = 8 + 4 + 4
	vektorKayit = 8 + vektor.Bayt
)

type metinKonum struct {
	ofset   int64
	uzunluk uint32
}

type DiskDepo struct {
	klasor  string
	metinF  *os.File
	vektorF *os.File

	yazMu sync.Mutex

	mu        sync.RWMutex
	konum     map[uint64]metinKonum
	metinSon  int64
	vektorSon int64

	bozuk error
}

// AcDiskDepo, klasördeki dosyaları açmakta (yoksa oluşturmakta), kurtarma
// adımlarını uygulamakta ve depoyu kullanıma hazırlamaktadır.
func AcDiskDepo(klasor string) (*DiskDepo, error) {
	d := &DiskDepo{klasor: klasor, konum: map[uint64]metinKonum{}}
	var err error
	if d.metinF, err = dosyaAc(klasor, "metin.dat"); err != nil {
		return nil, err
	}
	if d.vektorF, err = dosyaAc(klasor, "vektor.dat"); err != nil {
		d.metinF.Close()
		return nil, err
	}
	if err := klasoruSync(klasor); err != nil {
		d.Kapat()
		return nil, err
	}
	if err := d.kurtar(); err != nil {
		d.Kapat()
		return nil, err
	}
	return d, nil
}

func dosyaAc(klasor, ad string) (*os.File, error) {
	return os.OpenFile(filepath.Join(klasor, ad), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
}

func klasoruSync(klasor string) error {
	k, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.Sync()
}

func (d *DiskDepo) kurtar() error {
	mb, err := boyut(d.metinF)
	if err != nil {
		return err
	}
	vb, err := boyut(d.vektorF)
	if err != nil {
		return err
	}
	if err := d.metinTara(mb); err != nil {
		return err
	}
	varOlan, err := d.vektorTara(vb)
	if err != nil {
		return err
	}

	for id := range d.konum {
		if !varOlan[id] {
			delete(d.konum, id)
		}
	}

	if d.metinSon < mb {
		if err := d.metinF.Truncate(d.metinSon); err != nil {
			return err
		}
		if err := d.metinF.Sync(); err != nil {
			return err
		}
	}

	if d.vektorSon < vb {
		if err := d.vektorF.Truncate(d.vektorSon); err != nil {
			return err
		}
		if err := d.vektorF.Sync(); err != nil {
			return err
		}
	}
	return nil
}

func (d *DiskDepo) metinTara(mb int64) error {
	var ofset int64 = 0
	bas := make([]byte, metinBaslik)

	for ofset+metinBaslik <= mb {
		if _, err := d.metinF.ReadAt(bas, ofset); err != nil {
			return err
		}
		uzunluk := binary.LittleEndian.Uint32(bas[8:12])

		son := ofset + metinBaslik + int64(uzunluk)

		if son > mb {
			break
		}

		metin := make([]byte, uzunluk)
		if _, err := d.metinF.ReadAt(metin, ofset+metinBaslik); err != nil {
			return err
		}

		yaziliCrc := binary.LittleEndian.Uint32(bas[12:16])

		if crc32.ChecksumIEEE(metin) != yaziliCrc {
			break
		}

		id := binary.LittleEndian.Uint64(bas[0:8])
		d.konum[id] = metinKonum{ofset: ofset, uzunluk: uzunluk}

		ofset = son
	}

	d.metinSon = ofset

	return nil
}

func (d *DiskDepo) vektorTara(vb int64) (map[uint64]bool, error) {
	varOlan := map[uint64]bool{}
	bas := make([]byte, 8)

	adet := vb / vektorKayit

	for i := int64(0); i < adet; i++ {
		if _, err := d.vektorF.ReadAt(bas, i*vektorKayit); err != nil {
			return nil, err
		}
		varOlan[binary.LittleEndian.Uint64(bas)] = true
	}

	d.vektorSon = adet * vektorKayit
	return varOlan, nil
}

func boyut(f *os.File) (int64, error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

func (d *DiskDepo) Kaydet(id uint64, metin string, v []byte) error {
	if len(v) != vektor.Bayt {
		return vektor.ErrBoyut
	}
	d.yazMu.Lock()
	defer d.yazMu.Unlock()
	if d.bozuk != nil {
		return d.bozuk
	}
	if _, var_ := d.konum[id]; var_ {
		return nil
	}

	mk := make([]byte, metinBaslik+len(metin))
	binary.LittleEndian.PutUint64(mk[0:8], id)
	binary.LittleEndian.PutUint32(mk[8:12], uint32(len(metin)))
	binary.LittleEndian.PutUint32(mk[12:16], crc32.ChecksumIEEE([]byte(metin)))
	copy(mk[metinBaslik:], metin)

	vk := make([]byte, vektorKayit)
	binary.LittleEndian.PutUint64(vk[0:8], id)
	copy(vk[8:], v)

	if err := ekleVeSync(d.metinF, mk); err != nil {
		return d.bozukIsaretle(err)
	}
	if err := ekleVeSync(d.vektorF, vk); err != nil {
		return d.bozukIsaretle(err)
	}

	d.mu.Lock()
	d.konum[id] = metinKonum{ofset: d.metinSon, uzunluk: uint32(len(metin))}
	d.metinSon += int64(len(mk))
	d.vektorSon += vektorKayit
	d.mu.Unlock()
	return nil
}

func ekleVeSync(f *os.File, b []byte) error {
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}

func (d *DiskDepo) bozukIsaretle(err error) error {
	d.bozuk = fmt.Errorf("disk hatası, depo yazmaya kapatıldı (düğüm yeniden başlatılmalı): %w", err)
	return d.bozuk
}

func (d *DiskDepo) Getir(id uint64) (string, bool, error) {
	d.mu.RLock()
	k, ok := d.konum[id]
	d.mu.RUnlock()
	if !ok {
		return "", false, nil
	}
	b := make([]byte, k.uzunluk)
	if _, err := d.metinF.ReadAt(b, k.ofset+metinBaslik); err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

func (d *DiskDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	// TODO (sonraki parça): mmap edilmiş vektor.dat üzerinde arama.
	return nil, ErrYapilmadi
}

func (d *DiskDepo) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.konum)
}

func (d *DiskDepo) Kapat() error {
	// TODO (Ara yazılınca): munmap
	var ilk error
	for _, f := range []*os.File{d.metinF, d.vektorF} {
		if f != nil {
			if err := f.Close(); err != nil && ilk == nil {
				ilk = err
			}
		}
	}
	return ilk
}
