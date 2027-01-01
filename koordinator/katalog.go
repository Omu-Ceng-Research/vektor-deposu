package koordinator

// Katalog, hangi kaydın hangi düğümlerde olduğunu ve shard haritasını tutmaktadır.
// Bilgi hem bellekte (hızlı okuma) hem de katalog.log dosyasındadır (kalıcılık).
//
// katalog.log'a yalnızca sona ekleme yapılır. Her satır bir bilgidir:
//
//	K <id> <düğümler> <crc>       K 17 2,4 8f3a1c02      17 numaralı kayıt 2. ve 4. düğümde
//	S <shard> <düğümler> <crc>    S 5 1,3 0b77e1d4       5. shard'ın yeni kayıtları 1. ve 3. düğüme
//
// crc, satırın crc'den önceki kısmının CRC32 değeridir. Aynı shard için birden
// fazla S satırı varsa sonuncusu geçerlidir.

import (
	"bytes"         // IndexByte
	"errors"        // New
	"fmt"           // Sprintf, Errorf
	"hash/crc32"    // ChecksumIEEE
	"log"           // Printf
	"os"            // OpenFile, ReadFile
	"path/filepath" // Join
	"strconv"       // ParseUint, FormatUint, Itoa
	"strings"       // Split, Join, Builder
	"sync"          // Mutex, RWMutex
)

var errKatalogBozuk = errors.New("katalog.log daha önce yazma hatası aldı, yeni kayıt kabul edilmiyor")

type Katalog struct {
	yazMu sync.Mutex // dosyaya aynı anda tek kişi yazar; hata ve dosya bununla korunur
	dosya *os.File
	hata  error // ilk yazma hatası; doluysa bütün yeni yazmalar reddedilir

	mu       sync.RWMutex        // aşağıdaki üç haritayı korur, yalnızca çok kısa tutulur
	kayitlar map[uint64][]uint32 // id → kaydın bulunduğu düğümler
	ayrilan  map[uint64]bool     // şu anda eklenmekte olan id'ler (yalnızca bellekte)
	shardlar map[int][]uint32    // shard → yeni kayıtların gideceği düğümler
}

// AcKatalog, klasördeki katalog.log dosyasını açmakta (yoksa oluşturmakta) ve
// içindeki bilgiyi belleğe yüklemektedir.
func AcKatalog(klasor string) (*Katalog, error) {
	yol := filepath.Join(klasor, "katalog.log")
	f, err := os.OpenFile(yol, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644) // → openat
	if err != nil {
		return nil, err
	}
	k := &Katalog{
		dosya:    f,
		kayitlar: map[uint64][]uint32{},
		ayrilan:  map[uint64]bool{},
		shardlar: map[int][]uint32{},
	}
	if err := k.yukle(yol); err != nil {
		f.Close()
		return nil, err
	}
	// Dosya yeni oluşturulduysa adının klasöre yazıldığından emin olunmaktadır.
	if err := klasorSync(klasor); err != nil {
		f.Close()
		return nil, err
	}
	return k, nil
}

// yukle, dosyayı satır satır okumaktadır. Sonunda "\n" olmayan satır, yazılırken
// yarım kalmıştır ve kesilir. "\n" ile biten ama CRC'si tutmayan satır yarım
// kalmış olamaz; OK almış bir kayıt olabileceği için kesilmez, hata verilir.
func (k *Katalog) yukle(yol string) error {
	veri, err := os.ReadFile(yol) // → read × n
	if err != nil {
		return err
	}
	konum := 0
	for satirNo := 1; konum < len(veri); satirNo++ {
		n := bytes.IndexByte(veri[konum:], '\n')
		if n < 0 { // yarım kalmış son satır
			log.Printf("katalog.log: sondaki yarım satır (%d bayt) kesiliyor", len(veri)-konum)
			if err := k.dosya.Truncate(int64(konum)); err != nil { // → ftruncate
				return err
			}
			if err := k.dosya.Sync(); err != nil { // → fsync
				return err
			}
			break
		}
		if err := k.satirIsle(string(veri[konum : konum+n])); err != nil {
			return fmt.Errorf("katalog.log %d. satır: %w", satirNo, err)
		}
		konum += n + 1
	}
	log.Printf("katalog yüklendi: %d kayıt, %d shard", len(k.kayitlar), len(k.shardlar))
	return nil
}

// satirIsle, tek bir satırı doğrulayıp belleğe işlemektedir.
func (k *Katalog) satirIsle(satir string) error {
	alan := strings.Split(satir, " ")
	if len(alan) != 4 {
		return errors.New("4 alan bekleniyordu")
	}
	if satirYap(alan[0], alan[1], alan[2]) != satir+"\n" {
		return errors.New("CRC tutmuyor, satır bozuk")
	}
	no, err := strconv.ParseUint(alan[1], 10, 64)
	if err != nil {
		return err
	}
	dugumler, err := dugumleriCoz(alan[2])
	if err != nil {
		return err
	}
	switch alan[0] {
	case "K":
		k.kayitlar[no] = dugumler
	case "S":
		k.shardlar[int(no)] = dugumler
	default:
		return fmt.Errorf("bilinmeyen satır türü %q", alan[0])
	}
	return nil
}

// Ayir, id'yi eklemek üzere ayırmaktadır. Id katalogdaysa ya da başka biri aynı
// anda ekliyorsa false döner. true döndüyse iş bitince Birak çağrılmalıdır.
func (k *Katalog) Ayir(id uint64) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, kayitli := k.kayitlar[id]; kayitli || k.ayrilan[id] {
		return false
	}
	k.ayrilan[id] = true
	return true
}

// Birak, Ayir ile ayrılan id'yi geri bırakmaktadır. ADD başarısız olduysa aynı id
// yeniden denenebilir; başarılı olduysa id artık kayitlar haritasındadır.
func (k *Katalog) Birak(id uint64) {
	k.mu.Lock()
	delete(k.ayrilan, id)
	k.mu.Unlock()
}

// Yaz, kaydın yerini önce diske, sonra belleğe yazmaktadır. nil döndüyse bilgi kalıcıdır.
func (k *Katalog) Yaz(id uint64, dugumler []uint32) error {
	satir := satirYap("K", strconv.FormatUint(id, 10), dugumleriYaz(dugumler))
	if err := k.ekle(satir); err != nil {
		return err
	}
	k.mu.Lock()
	k.kayitlar[id] = dugumler
	k.mu.Unlock()
	return nil
}

// ShardYaz, değişen shard'ları tek bir write ve tek bir fsync ile yazmaktadır.
func (k *Katalog) ShardYaz(degisen map[int][]uint32) error {
	var b strings.Builder
	for shard, dugumler := range degisen {
		b.WriteString(satirYap("S", strconv.Itoa(shard), dugumleriYaz(dugumler)))
	}
	if err := k.ekle(b.String()); err != nil {
		return err
	}
	k.mu.Lock()
	for shard, dugumler := range degisen {
		k.shardlar[shard] = dugumler
	}
	k.mu.Unlock()
	return nil
}

// ekle, metni dosyanın sonuna yazıp fsync etmektedir. Bir kez hata alınırsa dosyanın
// sonunda ne olduğu bilinemez; bu yüzden sonraki bütün yazmalar reddedilir.
// Koordinatör yeniden başlatılınca yukle dosyayı baştan kontrol eder.
func (k *Katalog) ekle(metin string) error {
	k.yazMu.Lock()
	defer k.yazMu.Unlock()
	if k.hata != nil {
		return errKatalogBozuk
	}
	if _, err := k.dosya.WriteString(metin); err != nil { // → write
		k.hata = err
		return fmt.Errorf("katalog yazılamadı: %w", err)
	}
	if err := k.dosya.Sync(); err != nil { // → fsync
		k.hata = err
		return fmt.Errorf("katalog fsync: %w", err)
	}
	return nil
}

// Bul, kaydın bulunduğu düğümleri döndürmektedir. Dönen dilim değiştirilmemelidir.
func (k *Katalog) Bul(id uint64) ([]uint32, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	dugumler, ok := k.kayitlar[id]
	return dugumler, ok
}

// Sayi, katalogdaki kayıt sayısıdır.
func (k *Katalog) Sayi() int {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return len(k.kayitlar)
}

// Shardlar, shard haritasının bir kopyasını döndürmektedir.
func (k *Katalog) Shardlar() map[int][]uint32 {
	k.mu.RLock()
	defer k.mu.RUnlock()
	kopya := make(map[int][]uint32, len(k.shardlar))
	for shard, dugumler := range k.shardlar {
		kopya[shard] = dugumler
	}
	return kopya
}

func (k *Katalog) Kapat() error { return k.dosya.Close() }

// satirYap, "K 17 2,4 <crc>\n" biçiminde bir satır oluşturmaktadır.
func satirYap(tur, no, dugumler string) string {
	govde := tur + " " + no + " " + dugumler
	return fmt.Sprintf("%s %08x\n", govde, crc32.ChecksumIEEE([]byte(govde)))
}

// dugumleriYaz: [2 4] → "2,4"
func dugumleriYaz(dugumler []uint32) string {
	parcalar := make([]string, len(dugumler))
	for i, d := range dugumler {
		parcalar[i] = strconv.FormatUint(uint64(d), 10)
	}
	return strings.Join(parcalar, ",")
}

// dugumleriCoz: "2,4" → [2 4]
func dugumleriCoz(s string) ([]uint32, error) {
	var dugumler []uint32
	for _, p := range strings.Split(s, ",") {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil, err
		}
		dugumler = append(dugumler, uint32(n))
	}
	return dugumler, nil
}

func klasorSync(klasor string) error {
	d, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
