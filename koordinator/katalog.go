package koordinator

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

type Kayit struct {
	Dugumler []uint32 // kaydı onaylayan düğümler
	CRC      uint32   // metnin crc32'si
}

type Katalog interface {
	Bul(id uint64) (Kayit, bool)
	Ekle(id uint64, k Kayit) error // nil döndüyse diske fsync edilmiş olmalı
	Sayi() int
}

const (
	katalogDosyaAdi = "katalog.log"
	baslikBoyutu    = 16 // id (8) + metinCRC (4) + dugumSayisi (4)
	azamiDugum      = 1024
)

type diskKatalog struct {
	mu    sync.RWMutex
	f     *os.File
	ofset int64
	m     map[uint64]Kayit
}

// AcKatalog, katalog.log dosyasını açar (yoksa oluşturur), geçerli kayıtları
// belleğe yükler ve çökmeden kalma yarım/bozuk kuyruğu ftruncate ile keser.
func AcKatalog(klasor string) (Katalog, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	yol := filepath.Join(klasor, katalogDosyaAdi)
	_, statErr := os.Stat(yol)
	yeniDosya := errors.Is(statErr, os.ErrNotExist)

	f, err := os.OpenFile(yol, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}

	if yeniDosya {
		if err := klasorSync(klasor); err != nil {
			f.Close()
			return nil, err
		}
	}

	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	boyut := st.Size()

	m := make(map[uint64]Kayit)
	var ofset int64
	var baslik [baslikBoyutu]byte

	for ofset < boyut {
		kalan := boyut - ofset
		if kalan < baslikBoyutu {
			break
		}
		if _, err := io.ReadFull(f, baslik[:]); err != nil {
			break
		}
		id := binary.LittleEndian.Uint64(baslik[0:8])
		metinCRC := binary.LittleEndian.Uint32(baslik[8:12])
		n := binary.LittleEndian.Uint32(baslik[12:16])

		if n == 0 || n > azamiDugum {
			break
		}
		govdeBoyutu := int64(n)*4 + 4 // dugumler + kayitCRC
		kayitBoyutu := int64(baslikBoyutu) + govdeBoyutu
		if kalan < kayitBoyutu {
			break
		}

		govde := make([]byte, govdeBoyutu)
		if _, err := io.ReadFull(f, govde); err != nil {
			break
		}

		h := crc32.NewIEEE()
		h.Write(baslik[:])
		h.Write(govde[:len(govde)-4])
		beklenenCRC := binary.LittleEndian.Uint32(govde[len(govde)-4:])
		if h.Sum32() != beklenenCRC {
			break
		}

		dugumler := make([]uint32, n)
		for i := uint32(0); i < n; i++ {
			dugumler[i] = binary.LittleEndian.Uint32(govde[i*4 : (i+1)*4])
		}
		m[id] = Kayit{Dugumler: dugumler, CRC: metinCRC}
		ofset += kayitBoyutu
	}

	// Sondaki yarım ya da CRC'si bozuk kayıtları kes.
	if ofset < boyut {
		if err := f.Truncate(ofset); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Sync(); err != nil {
			f.Close()
			return nil, err
		}
		log.Printf("katalog kurtarma: %d baytlık yarım/bozuk kuyruk kesildi (geçerli kayıt: %d)", boyut-ofset, len(m))
	}

	if _, err := f.Seek(ofset, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	if len(m) > 0 {
		log.Printf("katalog yüklendi: %d kayıt (%s)", len(m), yol)
	}

	return &diskKatalog{f: f, ofset: ofset, m: m}, nil
}

func (d *diskKatalog) Bul(id uint64) (Kayit, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	k, ok := d.m[id]
	return k, ok
}

func (d *diskKatalog) Ekle(id uint64, k Kayit) error {
	if len(k.Dugumler) == 0 || len(k.Dugumler) > azamiDugum {
		return fmt.Errorf("geçersiz düğüm sayısı: %d", len(k.Dugumler))
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if _, var_ := d.m[id]; var_ {
		return ErrVar
	}

	// Tek parça tampon: [id][metinCRC][n][dugumler...][kayitCRC]
	buf := make([]byte, baslikBoyutu+len(k.Dugumler)*4+4)
	binary.LittleEndian.PutUint64(buf[0:8], id)
	binary.LittleEndian.PutUint32(buf[8:12], k.CRC)
	binary.LittleEndian.PutUint32(buf[12:16], uint32(len(k.Dugumler)))
	for i, dugumID := range k.Dugumler {
		binary.LittleEndian.PutUint32(buf[16+i*4:20+i*4], dugumID)
	}
	crc := crc32.ChecksumIEEE(buf[:len(buf)-4])
	binary.LittleEndian.PutUint32(buf[len(buf)-4:], crc)

	if err := tamYaz(d.f, buf); err != nil {
		_ = d.f.Truncate(d.ofset)
		_, _ = d.f.Seek(d.ofset, io.SeekStart)
		return err
	}
	if err := d.f.Sync(); err != nil {
		return err
	}

	d.ofset += int64(len(buf))
	dugumKopya := make([]uint32, len(k.Dugumler))
	copy(dugumKopya, k.Dugumler)
	d.m[id] = Kayit{Dugumler: dugumKopya, CRC: k.CRC}
	return nil
}

func (d *diskKatalog) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.m)
}

func (d *diskKatalog) Kapat() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.f.Close()
}

func tamYaz(f *os.File, veri []byte) error {
	for len(veri) > 0 {
		n, err := f.Write(veri)
		if err != nil {
			return err
		}
		veri = veri[n:]
	}
	return nil
}

func klasorSync(klasor string) error {
	dir, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}