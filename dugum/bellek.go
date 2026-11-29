package dugum

import (
	"sync" // RWMutex

	"vektordeposu/vektor" // Coz, IcCarpim, EnIyiK, Sonuc
)

// BellekDepo, kayıtları yalnızca bellekte tutmaktadır. Şablonun ilk günden
// uçtan uca çalışabilmesi için verilmiştir. Süreç öldüğünde bütün kayıtlar
// kaybolmaktadır; bu yüzden ödevin "OK bir sözdür" kuralını sağlamamaktadır.
// Yerine DiskDepo (disk.go) yazılacaktır.
type BellekDepo struct {
	mu      sync.RWMutex
	metin   map[uint64]string
	ids     []uint64
	vektorl [][]float32
}

func YeniBellekDepo() *BellekDepo {
	return &BellekDepo{metin: map[uint64]string{}}
}

func (d *BellekDepo) Kaydet(id uint64, metin string, v []byte) error {
	f, err := vektor.Coz(v)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, var_ := d.metin[id]; var_ {
		return nil // idempotent
	}
	d.metin[id] = metin
	d.ids = append(d.ids, id)
	d.vektorl = append(d.vektorl, f)
	return nil
}

func (d *BellekDepo) Getir(id uint64) (string, bool, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	m, ok := d.metin[id]
	return m, ok, nil
}

// Ara, bütün vektörleri tek tek dolaşmaktadır (brute-force). DiskDepo'da aynı
// döngü, mmap ile belleğe eşlenmiş vektor.dat üzerinde yapılacaktır.
func (d *BellekDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s := make([]vektor.Sonuc, 0, len(d.ids))
	for i, v := range d.vektorl {
		s = append(s, vektor.Sonuc{ID: d.ids[i], Skor: vektor.IcCarpim(sorgu, v)})
	}
	s = vektor.EnIyiK(s, k)
	for i := range s {
		s[i].Metin = d.metin[s[i].ID]
	}
	return s, nil
}

func (d *BellekDepo) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.ids)
}

func (d *BellekDepo) Kapat() error { return nil }
