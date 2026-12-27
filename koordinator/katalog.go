package koordinator

import "sync" // RWMutex

// Katalog, hangi kayıt kimliğinin (id) hangi depolama düğümlerinde (kopyalar)
// saklandığını tutar. Koordinatör metin veya vektör saklamaz; yalnızca bu
// eşlemeyi tutar.
//
// Bu katman bilerek ayrı dosyada tutulmuştur: kalıcı disk kaydı (katalog.log,
// fsync ve açılışta yükleme) doğrudan bu yapının içine eklendiğinde
// ShardYerlesim koduna dokunulması gerekmez.
type Katalog struct {
	mu       sync.RWMutex
	veri     string              // katalog.log dosyasının bulunacağı klasör
	kayitlar map[uint64][]uint32 // kayıt id -> kopyaların bulunduğu düğüm ID'leri
}

// YeniKatalog, katalogu hazırlar. Kalıcı katalog eklendiğinde açılışta
// katalog.log dosyası bu fonksiyondan okunacaktır.
func YeniKatalog(veriKlasoru string) (*Katalog, error) {
	return &Katalog{
		veri:     veriKlasoru,
		kayitlar: make(map[uint64][]uint32),
	}, nil
}

// VarMi, verilen kayıt kimliğinin katalogda olup olmadığını döndürür.
func (k *Katalog) VarMi(id uint64) bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	_, ok := k.kayitlar[id]
	return ok
}

// Kopyalar, kaydın saklandığı düğüm ID'lerinin bir kopyasını döndürür.
// Dışarıdan dilimin değiştirilmemesi için yeni bir dilime kopyalanır.
func (k *Katalog) Kopyalar(id uint64) ([]uint32, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	dugumler, ok := k.kayitlar[id]
	if !ok {
		return nil, false
	}
	kopya := make([]uint32, len(dugumler))
	copy(kopya, dugumler)
	return kopya, true
}

// Kaydet, R düğümden onay alındıktan sonra kaydı kataloga ekler.
func (k *Katalog) Kaydet(id uint64, dugumler []uint32) error {
	kopya := make([]uint32, len(dugumler))
	copy(kopya, dugumler)

	k.mu.Lock()
	k.kayitlar[id] = kopya
	k.mu.Unlock()
	return nil
}

// Sayi, katalogdaki toplam kayıt sayısını döndürür (STATS -> TOPLAM).
func (k *Katalog) Sayi() int {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return len(k.kayitlar)
}
