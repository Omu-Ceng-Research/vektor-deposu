package koordinator

import (
	"fmt"           // Fprintln, Errorf
	"os"            // ReadFile, OpenFile, Rename, MkdirAll
	"path/filepath" // Join
	"slices"        // Contains, Index, Clone
	"strconv"       // ParseUint
	"strings"       // Fields, Split, Builder
	"sync"          // Mutex
)

// ShardHaritasi, her shard'ın hangi düğümlerde olduğunu tutar ve shard.harita
// dosyasında saklar (ödev 6.1 ve 6.3). Dosyada her satır bir shard'dır:
//
//	<shard> <dugum> <dugum> ...
//
// Harita yalnızca YENİ kayıtların nereye yazılacağını belirler. Eski bir kaydın
// yeri katalogdadır; bu yüzden harita değişince veri taşımak gerekmez.
//
// Ölen düğüm haritada kalır (geri dönebilir). Yeni katılan düğüm, shard sayıları
// dengelenene kadar en dolu düğümlerden shard devralır.
type ShardHaritasi struct {
	mu       sync.Mutex
	dosya    string
	dugumler [shardSayisi][]uint32
}

// YeniShardHaritasi, dosya varsa haritayı ondan yükler.
func YeniShardHaritasi(klasor string) (*ShardHaritasi, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	h := &ShardHaritasi{dosya: filepath.Join(klasor, "shard.harita")}
	b, err := os.ReadFile(h.dosya)
	if os.IsNotExist(err) {
		return h, nil // ilk açılış: harita ilk ADD'de kurulur
	}
	if err != nil {
		return nil, err
	}
	for _, satir := range strings.Split(string(b), "\n") {
		alanlar := strings.Fields(satir)
		if len(alanlar) == 0 {
			continue
		}
		var sayilar []uint32
		for _, alan := range alanlar {
			n, err := strconv.ParseUint(alan, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("%s bozuk: %q", h.dosya, satir)
			}
			sayilar = append(sayilar, uint32(n))
		}
		if sayilar[0] >= shardSayisi {
			return nil, fmt.Errorf("%s bozuk: %q", h.dosya, satir)
		}
		h.dugumler[sayilar[0]] = sayilar[1:]
	}
	return h, nil
}

// Dugumler, shard'ın R düğümünü döndürür. Harita eksikse veya yeni bir düğüm
// katılmışsa önce haritayı günceller ve diske yazar.
func (h *ShardHaritasi) Dugumler(shard uint64, canlilar []Uye, r int) ([]uint32, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	yeni := h.dugumler // dizi ataması kopyalar; dilimler değiştirilmeden önce ayrıca kopyalanır
	for i := range yeni {
		yeni[i] = slices.Clone(yeni[i])
	}
	if dengele(&yeni, canlilar, r) {
		if err := h.yaz(&yeni); err != nil {
			return nil, err
		}
		h.dugumler = yeni
	}
	return slices.Clone(h.dugumler[shard]), nil
}

// dengele, eksik kopyaları doldurur ve shard sayılarını eşitler. Harita
// değiştiyse true döner. len(canlilar) >= r olmalıdır.
func dengele(harita *[shardSayisi][]uint32, canlilar []Uye, r int) bool {
	degisti := false
	yuk := map[uint32]int{} // düğüm -> üzerindeki shard sayısı
	// KOPYA küçültüldüyse fazla düğümler haritadan çıkarılır.
	for s := range harita {
		if len(harita[s]) > r {
			harita[s] = harita[s][:r]
			degisti = true
		}
	}
	for _, dugumler := range harita {
		for _, d := range dugumler {
			yuk[d]++
		}
	}

	// 1. Eksik kopyası olan shard'a, onda olmayan en az yüklü canlı düğümü ekle.
	for s := range harita {
		for len(harita[s]) < r {
			var secilen uint32
			for _, u := range canlilar {
				if !slices.Contains(harita[s], u.ID) && (secilen == 0 || yuk[u.ID] < yuk[secilen]) {
					secilen = u.ID
				}
			}
			harita[s] = append(harita[s], secilen)
			yuk[secilen]++
			degisti = true
		}
	}

	// 2. En dolu düğüm ile en boş canlı düğüm arasındaki fark 1'den büyükse
	// bir shard taşı (yeni katılan düğüm böyle dolar).
	for {
		var bos, dolu uint32
		for _, u := range canlilar {
			if bos == 0 || yuk[u.ID] < yuk[bos] {
				bos = u.ID
			}
		}
		for d, n := range yuk {
			if dolu == 0 || n > yuk[dolu] || (n == yuk[dolu] && d < dolu) {
				dolu = d
			}
		}
		if yuk[dolu]-yuk[bos] <= 1 {
			return degisti
		}
		for s := range harita {
			i := slices.Index(harita[s], dolu)
			if i >= 0 && !slices.Contains(harita[s], bos) {
				harita[s][i] = bos
				break
			}
		}
		yuk[dolu]--
		yuk[bos]++
		degisti = true
	}
}

// yaz, haritayı geçici dosyaya yazar, fsync eder ve rename ile yerine koyar.
// Çökme olursa diskte ya eski ya da yeni harita bulunur, yarım dosya değil.
func (h *ShardHaritasi) yaz(harita *[shardSayisi][]uint32) error {
	var b strings.Builder
	for s, dugumler := range harita {
		fmt.Fprint(&b, s)
		for _, d := range dugumler {
			fmt.Fprint(&b, " ", d)
		}
		fmt.Fprintln(&b)
	}
	gecici := h.dosya + ".tmp"
	f, err := os.OpenFile(gecici, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(b.String()); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := os.Rename(gecici, h.dosya); err != nil {
		return err
	}
	klasor, err := os.Open(filepath.Dir(h.dosya))
	if err != nil {
		return err
	}
	defer klasor.Close()
	return klasor.Sync() // rename'in kalıcı olması için klasör de fsync edilir
}
