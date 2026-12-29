package koordinator

import (
	"encoding/binary"
	"hash/crc32"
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

func (k *Katalog) BitirEkle(id uint64, dugumler []uint32, basarili bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.yaziliyor, id)
	if !basarili {
		return nil
	}

	veri := KayitKodla(turKayit, id, dugumler)
	if _, err := k.dosya.Write(veri); err != nil {
		return err
	}
	if err := k.dosya.Sync(); err != nil {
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
	veri := KayitKodla(turShard, uint64(shard), dugumler)
	if _, err := k.dosya.Write(veri); err != nil {
		return err
	}
	if err := k.dosya.Sync(); err != nil {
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
	return k.dosya.Close()
}

func AcKatalog(klasor string) (*Katalog, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	yol := filepath.Join(klasor, "katalog.log")
	f, err := os.OpenFile(yol, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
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
		if n, _ := f.ReadAt(baslik, ofset); n != 10 {
			break // başlık bile tam yazılmamış: yarım kayıt
		}
		tur := baslik[0]
		id := binary.LittleEndian.Uint64(baslik[1:])
		sayi := int(baslik[9])
		if (tur != turKayit && tur != turShard) || sayi == 0 || sayi > 32 {
			break // geçersiz başlık verisi
		}

		tamami := make([]byte, 14+sayi*4)
		if n, _ := f.ReadAt(tamami, ofset); n != len(tamami) {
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

	return k, nil
}
