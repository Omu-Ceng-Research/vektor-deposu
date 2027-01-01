package koordinator

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const (
	turKayit uint8 = 1
	turShard uint8 = 2
)

type Katalog struct {
	mu        sync.Mutex
	dosya     *os.File
	uzunluk   int64               // katalog.log dosyasının son geçerli bayt ofseti
	bozuk     bool                // yarım kalan yazma geri alınamadıysa yeni yazmaları engeller
	kapali    bool                // Kapat çağrıldı mı
	kayitlar  map[uint64][]uint32 // id → düğüm id listesi
	shardlar  map[uint32][]uint32 // shard no → düğüm id listesi
	yaziliyor map[uint64]bool     // id → şu an yazılıyor mu
}

func (k *Katalog) BaslatEkle(id uint64) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, var_ := k.kayitlar[id]; var_ {
		return ErrVar
	}
	if _, var_ := k.yaziliyor[id]; var_ {
		return ErrVar
	}
	k.yaziliyor[id] = true
	return nil
}

func (k *Katalog) VarMi(id uint64) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, var_ := k.kayitlar[id]; var_ {
		return true
	}
	return false
}

func (k *Katalog) Kopyalar(id uint64) ([]uint32, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if kopyalar, var_ := k.kayitlar[id]; var_ {
		sonuc := make([]uint32, len(kopyalar))
		copy(sonuc, kopyalar)
		return sonuc, true
	}
	return nil, false
}

func (k *Katalog) ShardDugumleri(shard uint32) ([]uint32, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if dugumler, var_ := k.shardlar[shard]; var_ {
		sonuc := make([]uint32, len(dugumler))
		copy(sonuc, dugumler)
		return sonuc, true
	}
	return nil, false
}

func (k *Katalog) TumShardlar() map[uint32][]uint32 {
	k.mu.Lock()
	defer k.mu.Unlock()
	harita := make(map[uint32][]uint32, len(k.shardlar))
	for s, dugumler := range k.shardlar {
		kopya := make([]uint32, len(dugumler))
		copy(kopya, dugumler)
		harita[s] = kopya
	}
	return harita
}

func (k *Katalog) Toplam() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.kayitlar)
}

func KayitKodla(tur uint8, id uint64, dugumler []uint32) []byte {
	n := len(dugumler)
	b := make([]byte, 14+len(dugumler)*4)
	b[0] = tur
	binary.LittleEndian.PutUint64(b[1:], id)
	b[9] = uint8(n)
	for i, d := range dugumler {
		binary.LittleEndian.PutUint32(b[10+i*4:], d)
	}
	crc := crc32.ChecksumIEEE(b[:10+n*4])
	binary.LittleEndian.PutUint32(b[10+n*4:], crc)
	return b
}

// diskeYaz, k.mu kilidi tutulurken çağrılır. Kaydı bilinen son geçerli ofsete
// (k.uzunluk) ekler ve fsync yapar. Yazma veya fsync yarıda kalırsa dosyayı
// hemen eski geçerli uzunluğuna geri keser (Truncate); böylece dosyanın ortasında
// yarım kayıt kalmaz ve daha sonra eklenecek kayıtlar bozulmaz.
func (k *Katalog) diskeYaz(veri []byte) error {
	if k.kapali {
		return os.ErrClosed
	}
	if k.bozuk {
		return errors.New("katalog: önceki yazma hatası geri alınamadığı için yazma engellendi")
	}

	n, err := k.dosya.WriteAt(veri, k.uzunluk)
	if err == nil && n != len(veri) {
		err = io.ErrShortWrite
	}
	if err != nil {
		if terr := k.dosya.Truncate(k.uzunluk); terr != nil {
			k.bozuk = true
		}
		return err
	}

	if err := k.dosya.Sync(); err != nil {
		if terr := k.dosya.Truncate(k.uzunluk); terr != nil {
			k.bozuk = true
		}
		return err
	}

	k.uzunluk += int64(len(veri))
	return nil
}

func (k *Katalog) BitirEkle(id uint64, dugumler []uint32, basarili bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.yaziliyor, id)
	if !basarili {
		return nil
	}
	if len(dugumler) == 0 || len(dugumler) > 32 {
		return errors.New("katalog: geçersiz kopya sayısı")
	}

	veri := KayitKodla(turKayit, id, dugumler)
	if err := k.diskeYaz(veri); err != nil {
		return err
	}

	sonuc := make([]uint32, len(dugumler))
	copy(sonuc, dugumler)
	k.kayitlar[id] = sonuc
	return nil
}

func (k *Katalog) ShardEkle(shard uint32, dugumler []uint32) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(dugumler) == 0 || len(dugumler) > 32 {
		return errors.New("katalog: geçersiz kopya sayısı")
	}

	veri := KayitKodla(turShard, uint64(shard), dugumler)
	if err := k.diskeYaz(veri); err != nil {
		return err
	}

	sonuc := make([]uint32, len(dugumler))
	copy(sonuc, dugumler)
	k.shardlar[shard] = sonuc
	return nil
}

func (k *Katalog) Kapat() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.kapali {
		return nil
	}
	k.kapali = true
	return k.dosya.Close()
}

func AcKatalog(klasor string) (*Katalog, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	yol := filepath.Join(klasor, "katalog.log")
	f, err := os.OpenFile(yol, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	boy := st.Size()
	k := &Katalog{
		dosya:     f,
		kayitlar:  make(map[uint64][]uint32),
		shardlar:  make(map[uint32][]uint32),
		yaziliyor: make(map[uint64]bool),
	}

	var ofset int64
	baslik := make([]byte, 10)
	for ofset < boy {
		n, rerr := f.ReadAt(baslik, ofset)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			f.Close()
			return nil, rerr
		}
		if n != 10 {
			break // başlık bile tam yazılmamış: yarım kayıt
		}
		tur := baslik[0]
		id := binary.LittleEndian.Uint64(baslik[1:])
		sayi := int(baslik[9])
		if (tur != turKayit && tur != turShard) || sayi == 0 || sayi > 32 {
			break // geçersiz başlık verisi
		}

		tamami := make([]byte, 14+sayi*4)
		n, rerr = f.ReadAt(tamami, ofset)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			f.Close()
			return nil, rerr
		}
		if n != len(tamami) {
			break // dosya erken bitti: yarım kayıt
		}
		hesaplanan := crc32.ChecksumIEEE(tamami[:10+sayi*4])
		dosyadaki := binary.LittleEndian.Uint32(tamami[10+sayi*4:])
		if hesaplanan != dosyadaki {
			break // CRC uyuşmadı: bozuk kayıt
		}

		dugumler := make([]uint32, sayi)
		for i := 0; i < sayi; i++ {
			dugumler[i] = binary.LittleEndian.Uint32(tamami[10+i*4:])
		}
		if tur == turKayit {
			k.kayitlar[id] = dugumler
		} else {
			k.shardlar[uint32(id)] = dugumler
		}
		ofset += int64(len(tamami))
	}

	if ofset < boy {
		if err := f.Truncate(ofset); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Sync(); err != nil {
			f.Close()
			return nil, err
		}
	}

	k.uzunluk = ofset
	return k, nil
}
