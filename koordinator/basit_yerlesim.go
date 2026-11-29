package koordinator

import (
	"context"      // Context, WithTimeout
	"math/rand/v2" // IntN
	"sync"         // Mutex
	"time"         // Second

	"vektordeposu/kumepb" // KaydetIstek, GetirIstek, AraIstek
	"vektordeposu/vektor" // Sonuc, EnIyiK
)

// BasitYerlesim, şablonun ilk günden uçtan uca çalışabilmesi için verilmiştir.
// Bilerek eksik bırakılmıştır; ShardYerlesim'in yapması gerekenlerin hiçbirini
// yapmamaktadır:
//
//   - Her kayıt rastgele seçilen TEK bir düğüme yazılmaktadır (R dikkate alınmamaktadır).
//     O düğüm ölünce kayıt okunamamaktadır.
//   - Katalog yalnızca bellektedir. Koordinatör yeniden başlayınca bütün kayıtlar
//     unutulmaktadır.
//   - Sor, düğümleri SIRAYLA ve zaman aşımı olmadan sorgulamaktadır. Donmuş bir
//     düğüm bütün sorguyu dondurmaktadır.
//   - Eşzamanlı iki ADD aynı id'yi iki kez ekleyebilmektedir.
type BasitYerlesim struct {
	kume    *Kume
	mu      sync.Mutex
	katalog map[uint64]uint32 // id → düğüm id
}

func YeniBasitYerlesim(kume *Kume) *BasitYerlesim {
	return &BasitYerlesim{kume: kume, katalog: map[uint64]uint32{}}
}

func (y *BasitYerlesim) Ekle(ctx context.Context, id uint64, metin string, v []byte) error {
	y.mu.Lock()
	_, var_ := y.katalog[id]
	y.mu.Unlock()
	if var_ {
		return ErrVar
	}
	canlilar := y.kume.CanliUyeler()
	if len(canlilar) == 0 {
		return ErrYetersizKopya
	}
	u := canlilar[rand.IntN(len(canlilar))]
	c, err := y.kume.Istemci(u.ID)
	if err != nil {
		return ErrYetersizKopya
	}
	ctx, iptal := context.WithTimeout(ctx, 3*time.Second)
	defer iptal()
	if _, err := c.Kaydet(ctx, &kumepb.KaydetIstek{Id: id, Metin: metin, Vektor: v}); err != nil {
		return ErrYetersizKopya
	}
	y.mu.Lock()
	y.katalog[id] = u.ID
	y.mu.Unlock()
	return nil
}

func (y *BasitYerlesim) Getir(ctx context.Context, id uint64) (string, error) {
	y.mu.Lock()
	dugumID, ok := y.katalog[id]
	y.mu.Unlock()
	if !ok {
		return "", ErrBulunamadi
	}
	c, err := y.kume.Istemci(dugumID)
	if err != nil {
		return "", ErrErisilemez
	}
	ctx, iptal := context.WithTimeout(ctx, time.Second)
	defer iptal()
	g, err := c.Getir(ctx, &kumepb.GetirIstek{Id: id})
	if err != nil || !g.Bulundu {
		return "", ErrErisilemez
	}
	return g.Metin, nil
}

func (y *BasitYerlesim) Sor(ctx context.Context, v []byte, k int) ([]vektor.Sonuc, int, int, error) {
	canlilar := y.kume.CanliUyeler()
	var hepsi []vektor.Sonuc
	cevapVeren := 0
	for _, u := range canlilar { // sırayla, zaman aşımı yok
		c, err := y.kume.Istemci(u.ID)
		if err != nil {
			continue
		}
		a, err := c.Ara(ctx, &kumepb.AraIstek{Vektor: v, K: uint32(k)})
		if err != nil {
			continue
		}
		cevapVeren++
		for _, s := range a.Sonuclar {
			y.mu.Lock()
			_, katalogda := y.katalog[s.Id]
			y.mu.Unlock()
			if katalogda {
				hepsi = append(hepsi, vektor.Sonuc{ID: s.Id, Skor: s.Skor, Metin: s.Metin})
			}
		}
	}
	return vektor.EnIyiK(hepsi, k), cevapVeren, len(canlilar), nil
}

func (y *BasitYerlesim) Toplam() int {
	y.mu.Lock()
	defer y.mu.Unlock()
	return len(y.katalog)
}
