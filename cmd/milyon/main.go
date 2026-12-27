// milyon, T5 ve M1 için bir düğümün veri dosyalarını hızlıca doldurur.
//
//	milyon -veri /veri/olcum -n 1000000
//
// Kaydet her kayıtta iki kez fsync yaptığı için 1 milyon kayıt çok uzun sürerdi.
// Bu program aynı dosya biçimini (dugum/disk.go) doğrudan yazar ve yalnızca en
// sonda bir kez fsync yapar. Sadece ölçüm verisi içindir.
package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"hash/crc32"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"

	"vektordeposu/vektor"
)

func main() {
	klasor := flag.String("veri", "./veri/olcum", "veri klasörü")
	n := flag.Int("n", 1_000_000, "kayıt sayısı")
	flag.Parse()

	if err := os.MkdirAll(*klasor, 0o755); err != nil {
		log.Fatal(err)
	}
	// O_EXCL: dosya zaten varsa hata verir, gerçek veriyi ezmeyiz.
	metinDosyasi := yeniDosya(filepath.Join(*klasor, "metin.dat"))
	vektorDosyasi := yeniDosya(filepath.Join(*klasor, "vektor.dat"))

	// bufio veriyi biriktirip büyük parçalar halinde yazar (daha az write çağrısı).
	metinler := bufio.NewWriter(metinDosyasi)
	vektorler := bufio.NewWriter(vektorDosyasi)

	rastgele := rand.New(rand.NewPCG(1, 2)) // sabit tohum: her seferinde aynı veri
	for id := uint64(1); id <= uint64(*n); id++ {
		metin := fmt.Sprintf("olcum kaydi %d", id)

		// metin.dat: ID | uzunluk | CRC32 | metin
		var baslik [16]byte
		binary.LittleEndian.PutUint64(baslik[0:8], id)
		binary.LittleEndian.PutUint32(baslik[8:12], uint32(len(metin)))
		binary.LittleEndian.PutUint32(baslik[12:16], crc32.ChecksumIEEE([]byte(metin)))
		metinler.Write(baslik[:])
		metinler.WriteString(metin)

		// vektor.dat: ID | 384 float32
		vektorler.Write(baslik[0:8])
		vektorler.Write(vektor.Kodla(rastgeleVektor(rastgele)))
	}

	kapat(metinler, metinDosyasi)
	kapat(vektorler, vektorDosyasi)
	log.Printf("%d kayıt yazıldı: %s", *n, *klasor)
}

func yeniDosya(yol string) *os.File {
	f, err := os.OpenFile(yol, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	return f
}

// kapat birikenleri yazar (Flush), diske ulaşmasını bekler (Sync) ve kapatır.
// bufio bir yazma hatasını saklar ve Flush'ta geri verir.
func kapat(tampon *bufio.Writer, f *os.File) {
	if err := tampon.Flush(); err != nil {
		log.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}

// rastgeleVektor uzunluğu 1 olan rastgele bir vektör üretir.
func rastgeleVektor(r *rand.Rand) []float32 {
	v := make([]float32, vektor.Boyut)
	var kareToplami float64
	for i := range v {
		v[i] = r.Float32()*2 - 1
		kareToplami += float64(v[i] * v[i])
	}
	uzunluk := float32(math.Sqrt(kareToplami))
	for i := range v {
		v[i] /= uzunluk
	}
	return v
}
