package koordinator

// GEÇİCİ katalog: yalnızca bellekte tutar. Üye 4 bunu katalog.log'a
// yazan (write + fsync) sürümle değiştirecek. Bu haliyle T4 GEÇMEZ.

import "sync" // RWMutex

type Kayit struct {
	Dugumler []uint32 // kaydı onaylayan düğümler
	CRC      uint32   // metnin crc32'si
}

type Katalog interface {
	Bul(id uint64) (Kayit, bool)
	Ekle(id uint64, k Kayit) error // nil döndüyse diske fsync edilmiş olmalı
	Sayi() int
}

type bellekKatalog struct {
	mu sync.RWMutex
	m  map[uint64]Kayit
}

func AcKatalog(klasor string) (Katalog, error) {
	return &bellekKatalog{m: map[uint64]Kayit{}}, nil
}

func (b *bellekKatalog) Bul(id uint64) (Kayit, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	k, ok := b.m[id]
	return k, ok
}

func (b *bellekKatalog) Ekle(id uint64, k Kayit) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.m[id] = k
	return nil
}

func (b *bellekKatalog) Sayi() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.m)
}
