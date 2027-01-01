package dugum

// Çökme sonrası kurtarma. AcDiskDepo (disk.go), düğüm her açıldığında kurtar'ı
// çağırmaktadır. İki dosyanın biçimi:
//
//	metin.dat   [id: 8 bayt][uzunluk: 4 bayt][crc32: 4 bayt][metin]
//	vektor.dat  [id: 8 bayt][384 × float32]      (her kayıt 1544 bayt)
//
// Kaydet önce metni, sonra vektörü yazar ve her birinden sonra fsync eder. kill -9
// hangi anda gelirse gelsin yalnızca SON kayıt yarım kalabilir. Bu yüzden:
//
//	yalnızca son kayıt yarım ya da eksik  → iki dosya da son ortak kayda kadar kesilir
//	bunun dışındaki her bozukluk          → hiçbir şey kesilmez, hata dönülür
//
// Önce iki dosya yalnızca okunur, kesmeye ancak bütün kontroller bitince geçilir.

import (
	"bufio"           // NewReaderSize
	"encoding/binary" // LittleEndian
	"fmt"             // Errorf
	"hash/crc32"      // ChecksumIEEE
	"io"              // ReadFull, NewSectionReader
	"log"             // Printf
	"os"              // File

	"vektordeposu/vektor" // Bayt
)

const (
	kurtarBaslik   = 8 + 4 + 4       // metin.dat kaydının başlığı
	kurtarVektor   = 8 + vektor.Bayt // vektor.dat kaydının tamamı: 1544
	kurtarMaksUzun = 4096            // bir metnin en fazla bayt uzunluğu (protokol)
	kurtarTampon   = 1 << 20         // 1 MB: her kayıt için ayrı read yapılmasın
)

// metinKaydi, metin.dat'ta bulunan sağlam bir kayıttır.
type metinKaydi struct {
	id    uint64
	ofset int64 // başlığın dosyadaki yeri
}

// kurtar, iki dosyayı doğrulayıp uzlaştırmaktadır. ofsetler, her id'nin metin.dat
// içindeki kaydının başladığı yerdir; adet, iki dosyada da bulunan kayıt sayısıdır.
// nil hata ile dönünce iki dosya da tam kayıtta biter ve i. kayıt ikisinde de aynıdır.
func kurtar(metin, vektorD *os.File) (ofsetler map[uint64]int64, adet int, err error) {
	kayitlar, metinSon, err := metinTara(metin)
	if err != nil {
		return nil, 0, err
	}
	vektorBoy, err := boyut(vektorD)
	if err != nil {
		return nil, 0, err
	}
	vektorAdet := int(vektorBoy / kurtarVektor) // tam kayıtlar; kalan baytlar yarım kayıttır

	// Kaydet tek kilitle sırayla çalıştığı için iki dosya en fazla 1 kayıt farklı olabilir.
	fark := len(kayitlar) - vektorAdet
	if fark < -1 || fark > 1 {
		return nil, 0, fmt.Errorf("metin.dat'ta %d, vektor.dat'ta %d sağlam kayıt var; fark 1'den fazla, hiçbir şey kesilmedi",
			len(kayitlar), vektorAdet)
	}
	adet = min(len(kayitlar), vektorAdet)
	if err := idleriKarsilastir(vektorD, kayitlar[:adet]); err != nil {
		return nil, 0, err
	}
	ofsetler = make(map[uint64]int64, adet)
	for _, k := range kayitlar[:adet] {
		if _, var_ := ofsetler[k.id]; var_ {
			return nil, 0, fmt.Errorf("metin.dat'ta id %d iki kez var, hiçbir şey kesilmedi", k.id)
		}
		ofsetler[k.id] = k.ofset
	}

	// Bütün kontroller geçti. Fazla kalan son kayıt varsa şimdi kesilir.
	if adet < len(kayitlar) {
		metinSon = kayitlar[adet].ofset // metni yazılmış, vektörü yazılamamış kayıt
	}
	if err := kes(metin, metinSon); err != nil {
		return nil, 0, err
	}
	if err := kes(vektorD, int64(adet)*kurtarVektor); err != nil {
		return nil, 0, err
	}
	return ofsetler, adet, nil
}

// metinTara, metin.dat'ı baştan okumakta ve her kaydın CRC'sini doğrulamaktadır.
// son, sağlam kısmın bittiği yerdir. Dosyanın sonundaki tek kayıt bozuk olabilir;
// bozuk kaydın arkasında başka baytlar varsa bozukluk ortadadır ve hata dönülür.
func metinTara(f *os.File) (kayitlar []metinKaydi, son int64, err error) {
	boy, err := boyut(f)
	if err != nil {
		return nil, 0, err
	}
	// SectionReader pread ile okur; dosyanın yazma konumuna dokunmaz.
	oku := bufio.NewReaderSize(io.NewSectionReader(f, 0, boy), kurtarTampon)
	baslik := make([]byte, kurtarBaslik)
	tampon := make([]byte, kurtarMaksUzun)
	for son < boy {
		kalan := boy - son
		if kalan < kurtarBaslik {
			return kayitlar, son, nil // başlık yarım kalmış
		}
		if _, err := io.ReadFull(oku, baslik); err != nil {
			return nil, 0, err
		}
		id := binary.LittleEndian.Uint64(baslik[0:])
		uzunluk := int64(binary.LittleEndian.Uint32(baslik[8:]))
		crc := binary.LittleEndian.Uint32(baslik[12:])

		if uzunluk == 0 || uzunluk > kurtarMaksUzun {
			// Uzunluk anlamsız olduğu için kaydın nerede bittiği bilinemez. Kalan
			// baytlar tek bir kayda sığıyorsa bu son kayıttır.
			if kalan > kurtarBaslik+kurtarMaksUzun {
				return nil, 0, fmt.Errorf("metin.dat ortasında bozuk başlık (ofset %d), hiçbir şey kesilmedi", son)
			}
			return kayitlar, son, nil
		}
		if kalan < kurtarBaslik+uzunluk {
			return kayitlar, son, nil // metin yarım kalmış
		}
		if _, err := io.ReadFull(oku, tampon[:uzunluk]); err != nil {
			return nil, 0, err
		}
		if crc32.ChecksumIEEE(tampon[:uzunluk]) != crc {
			if kalan > kurtarBaslik+uzunluk {
				return nil, 0, fmt.Errorf("metin.dat ortasında CRC tutmuyor (ofset %d), hiçbir şey kesilmedi", son)
			}
			return kayitlar, son, nil // son kayıt bozuk
		}
		kayitlar = append(kayitlar, metinKaydi{id: id, ofset: son})
		son += kurtarBaslik + uzunluk
	}
	return kayitlar, son, nil
}

// idleriKarsilastir, i. vektörün i. metinle aynı id'ye ait olduğunu doğrulamaktadır.
func idleriKarsilastir(f *os.File, kayitlar []metinKaydi) error {
	oku := bufio.NewReaderSize(io.NewSectionReader(f, 0, int64(len(kayitlar))*kurtarVektor), kurtarTampon)
	kayit := make([]byte, kurtarVektor)
	for i, k := range kayitlar {
		if _, err := io.ReadFull(oku, kayit); err != nil {
			return err
		}
		if id := binary.LittleEndian.Uint64(kayit); id != k.id {
			return fmt.Errorf("%d. kaydın id'si metin.dat'ta %d, vektor.dat'ta %d; hiçbir şey kesilmedi", i, k.id, id)
		}
	}
	return nil
}

// kes, dosyayı verilen boya indirmekte ve bunu kalıcı yapmaktadır. Dosya zaten o
// boydaysa hiçbir şey yapmaz.
func kes(f *os.File, yeniBoy int64) error {
	boy, err := boyut(f)
	if err != nil || boy == yeniBoy {
		return err
	}
	log.Printf("kurtarma: %s sonundan %d bayt kesiliyor", f.Name(), boy-yeniBoy)
	if err := f.Truncate(yeniBoy); err != nil { // → ftruncate
		return err
	}
	return f.Sync() // → fsync
}

func boyut(f *os.File) (int64, error) {
	st, err := f.Stat() // → fstat
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}
