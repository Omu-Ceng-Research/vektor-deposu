package koordinator

import (
	"encoding/binary" // LittleEndian
	"errors"          // Is
	"fmt"             // Errorf
	"hash/crc32"      // ChecksumIEEE
	"log"             // Printf
	"os"              // OpenFile, ReadFile, Truncate
	"path/filepath"   // Join
	"runtime"         // GOOS
	"sync"            // Mutex
)

// katalog.log: koordinatörün kalıcı belleği.
//
// Dosya yalnızca sona ekleme (O_APPEND) ile yazılmaktadır. İki tür kayıt vardır;
// bütün sayılar little-endian'dır:
//
//	'K' katalog kaydı: [tip 'K' 1][id 8][n 1][düğüm id n×4][crc32 4]
//	'H' harita kaydı:  [tip 'H' 1][shard 4][n 1][düğüm id n×4][crc32 4]
//
// crc32, kaydın kendisinden önceki bütün baytlarının (tip dahil) IEEE CRC32
// değeridir. Bir 'K' kaydı "bu id R düğümde fsync ile yazıldı, şu düğümlerde"
// demektir; istemciye OK ancak bu kayıt fsync edildikten sonra dönülmektedir.
// Bir 'H' kaydı, shard'ın yeni kayıtlar için hangi düğümlere yazılacağını
// söylemektedir; aynı shard için sonraki 'H' kaydı öncekini geçersiz kılar.
//
// Açılışta dosya baştan okunmaktadır. Sondaki yarım ya da CRC'si tutmayan kayıt
// (ör. koordinatör yazarken kill -9 ile öldürüldüyse) ftruncate ile kesilmektedir.
// Böyle bir kayıt için istemciye hiç OK dönülmemiştir, kesmek güvenlidir.

const (
	kayitKatalog byte = 'K'
	kayitHarita  byte = 'H'
)

type katalogDosyasi struct {
	mu    sync.Mutex
	f     *os.File
	boyut int64 // son sağlam kaydın bittiği yer
}

// katalogAc, katalog.log'u okuyup içeriğini döndürmekte ve dosyayı ekleme için
// açık bırakmaktadır.
func katalogAc(klasor string) (*katalogDosyasi, map[uint64][]uint32, map[uint32][]uint32, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, nil, nil, err
	}
	yol := filepath.Join(klasor, "katalog.log")
	b, err := os.ReadFile(yol)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, err
	}
	kayitlar, harita, saglam := katalogCoz(b)
	if saglam < len(b) {
		log.Printf("katalog.log: sondaki %d baytlık yarım/bozuk kayıt kesiliyor", len(b)-saglam)
		if err := os.Truncate(yol, int64(saglam)); err != nil {
			return nil, nil, nil, err
		}
	}
	f, err := os.OpenFile(yol, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, nil, err
	}
	// Kesme işlemi ve (yeni oluşturulduysa) dosyanın adı da diske insin.
	if err := f.Sync(); err != nil {
		f.Close()
		return nil, nil, nil, err
	}
	if err := klasoruSenkronla(klasor); err != nil {
		f.Close()
		return nil, nil, nil, err
	}
	return &katalogDosyasi{f: f, boyut: int64(saglam)}, kayitlar, harita, nil
}

// katalogCoz, dosya içeriğini kayıt kayıt okumaktadır. saglam, son sağlam
// kaydın bittiği bayttır; ondan sonrası yarım ya da bozuktur.
func katalogCoz(b []byte) (kayitlar map[uint64][]uint32, harita map[uint32][]uint32, saglam int) {
	kayitlar = map[uint64][]uint32{}
	harita = map[uint32][]uint32{}
	for i := 0; i < len(b); {
		tip := b[i]
		var anahtarBoy int
		switch tip {
		case kayitKatalog:
			anahtarBoy = 8
		case kayitHarita:
			anahtarBoy = 4
		default:
			return
		}
		nYeri := i + 1 + anahtarBoy
		if nYeri >= len(b) {
			return
		}
		n := int(b[nYeri])
		son := nYeri + 1 + 4*n // crc'nin başladığı yer
		if son+4 > len(b) {
			return
		}
		if crc32.ChecksumIEEE(b[i:son]) != binary.LittleEndian.Uint32(b[son:]) {
			return
		}
		dugumler := make([]uint32, n)
		for j := range n {
			dugumler[j] = binary.LittleEndian.Uint32(b[nYeri+1+4*j:])
		}
		if tip == kayitKatalog {
			kayitlar[binary.LittleEndian.Uint64(b[i+1:])] = dugumler
		} else {
			harita[binary.LittleEndian.Uint32(b[i+1:])] = dugumler
		}
		i = son + 4
		saglam = i
	}
	return
}

func kayitKodla(tip byte, anahtar []byte, dugumler []uint32) []byte {
	b := make([]byte, 0, 1+len(anahtar)+1+4*len(dugumler)+4)
	b = append(b, tip)
	b = append(b, anahtar...)
	b = append(b, byte(len(dugumler)))
	for _, d := range dugumler {
		b = binary.LittleEndian.AppendUint32(b, d)
	}
	return binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(b))
}

func katalogKaydi(id uint64, dugumler []uint32) []byte {
	return kayitKodla(kayitKatalog, binary.LittleEndian.AppendUint64(nil, id), dugumler)
}

func haritaKaydi(shard uint32, dugumler []uint32) []byte {
	return kayitKodla(kayitHarita, binary.LittleEndian.AppendUint32(nil, shard), dugumler)
}

// yaz, kayıtları dosyanın sonuna ekleyip fsync etmektedir. nil döndüyse kayıtlar
// diskte kalıcıdır. Yazma yarıda kalırsa dosya son sağlam kayda geri kesilir;
// yoksa sonraki kayıtlar yarım parçanın arkasına yazılır ve açılışta onlar da
// (yarım kayıttan sonra geldikleri için) okunamazdı.
func (k *katalogDosyasi) yaz(b []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.f.Write(b); err != nil {
		k.geriAl()
		return fmt.Errorf("katalog.log yazılamadı: %w", err)
	}
	if err := k.f.Sync(); err != nil {
		k.geriAl()
		return fmt.Errorf("katalog.log fsync edilemedi: %w", err)
	}
	k.boyut += int64(len(b))
	return nil
}

func (k *katalogDosyasi) geriAl() {
	if err := k.f.Truncate(k.boyut); err != nil {
		log.Printf("katalog.log geri alınamadı: %v", err)
	}
}

func (k *katalogDosyasi) Kapat() error {
	return k.f.Close()
}

// klasoruSenkronla, klasörü fsync etmektedir: yeni oluşturulan dosyanın adı
// klasörün içinde durur, klasör senkronlanmazsa elektrik kesintisinde dosya
// kaybolabilir. Windows klasör fsync'ini desteklemediği için orada atlanır.
func klasoruSenkronla(klasor string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
