package koordinator

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestKatalogKalicilikVeKurtarma(t *testing.T) {
	dir := t.TempDir()

	k, err := AcKatalog(dir)
	if err != nil {
		t.Fatalf("AcKatalog: %v", err)
	}
	for i := uint64(1); i <= 100; i++ {
		if err := k.Ekle(i, Kayit{Dugumler: []uint32{1, 2}, CRC: uint32(i * 17)}); err != nil {
			t.Fatalf("Ekle(%d): %v", i, err)
		}
	}
	if k.Sayi() != 100 {
		t.Fatalf("beklenen 100, gelen %d", k.Sayi())
	}
	_ = k.(*diskKatalog).Kapat()

	// Dosya sonuna yarım kalmış / bozuk bayt ekle (kill -9 benzetimi).
	yol := filepath.Join(dir, katalogDosyaAdi)
	stOnce, _ := os.Stat(yol)
	f, err := os.OpenFile(yol, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03})
	_ = f.Close()

	// Yeniden açılışta yarım kuyruk kesilmeli, 100 kayıt eksiksiz gelmeli.
	k2, err := AcKatalog(dir)
	if err != nil {
		t.Fatalf("AcKatalog kurtarma: %v", err)
	}
	defer k2.(*diskKatalog).Kapat()

	if k2.Sayi() != 100 {
		t.Fatalf("kurtarma sonrası beklenen 100, gelen %d", k2.Sayi())
	}
	stSonra, _ := os.Stat(yol)
	if stSonra.Size() != stOnce.Size() {
		t.Fatalf("ftruncate çalışmadı: önceki=%d, sonraki=%d", stOnce.Size(), stSonra.Size())
	}

	kayit, ok := k2.Bul(42)
	if !ok || kayit.CRC != 42*17 || len(kayit.Dugumler) != 2 || kayit.Dugumler[0] != 1 {
		t.Fatalf("kayıt 42 bozuk: ok=%v, kayit=%+v", ok, kayit)
	}

	// Kurtarma sonrası yeni kayıt eklenebilmeli.
	if err := k2.Ekle(101, Kayit{Dugumler: []uint32{3, 4}, CRC: 999}); err != nil {
		t.Fatalf("kurtarma sonrası Ekle: %v", err)
	}
	if k2.Sayi() != 101 {
		t.Fatalf("beklenen 101, gelen %d", k2.Sayi())
	}
}

func TestKatalogEszamanliAyniID(t *testing.T) {
	dir := t.TempDir()
	k, err := AcKatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer k.(*diskKatalog).Kapat()

	var basarili atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(w uint32) {
			defer wg.Done()
			if err := k.Ekle(777, Kayit{Dugumler: []uint32{w + 1}, CRC: 123}); err == nil {
				basarili.Add(1)
			}
		}(uint32(i))
	}
	wg.Wait()

	if basarili.Load() != 1 {
		t.Fatalf("aynı id için yalnızca 1 Ekle başarılı olmalı, olan: %d", basarili.Load())
	}
}