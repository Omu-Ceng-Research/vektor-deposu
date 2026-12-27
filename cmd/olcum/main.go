// olcum, tek bir DiskDepo üzerinde arama süresini ölçer (T5 ve M1).
//
//	olcum -veri /veri/olcum -yontem mmap
//	olcum -veri /veri/olcum -yontem read
//	olcum -veri /veri/olcum -yontem mmap -soguk
//
// -soguk, ilk aramadan önce dosyaları sayfa önbelleğinden atar.
// Her yöntem ayrı çalıştırılır; böylece page fault sayıları karışmaz.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"vektordeposu/dugum"
	"vektordeposu/vektor"
)

const (
	k           = 10
	sicakTekrar = 10
)

func main() {
	klasor := flag.String("veri", "./veri/olcum", "veri klasörü")
	yontem := flag.String("yontem", "mmap", "mmap | read")
	soguk := flag.Bool("soguk", false, "ilk aramadan önce sayfa önbelleğini boşalt")
	flag.Parse()

	depo, err := dugum.AcDiskDepo(*klasor)
	if err != nil {
		log.Fatal(err)
	}
	defer depo.Kapat()

	ara := depo.Ara
	if *yontem == "read" {
		ara = depo.AraOku
	} else if *yontem != "mmap" {
		log.Fatalf("bilinmeyen yöntem: %s", *yontem)
	}

	// Sorgu: her seferinde aynı olan basit bir birim vektör.
	sorgu := make([]float32, vektor.Boyut)
	sorgu[0] = 1

	if *soguk {
		onbellektenAt(filepath.Join(*klasor, "vektor.dat"))
		onbellektenAt(filepath.Join(*klasor, "metin.dat"))
	}

	fmt.Printf("yöntem=%s kayıt=%d k=%d\n", *yontem, depo.Sayi(), k)
	olc("ilk arama", 1, func() error { _, err := ara(sorgu, k); return err })
	olc("sıcak arama (ortalama)", sicakTekrar, func() error { _, err := ara(sorgu, k); return err })
}

// olc işi tekrar kez çalıştırır; arama başına süreyi ve page fault sayısını yazar.
func olc(ad string, tekrar int, is func() error) {
	once := kullanim()
	basla := time.Now()
	for range tekrar {
		if err := is(); err != nil {
			log.Fatal(err)
		}
	}
	sure := time.Since(basla)
	sonra := kullanim()

	fmt.Printf("%-24s %7.1f ms  minor fault: %d  major fault: %d\n", ad,
		float64(sure.Microseconds())/1000/float64(tekrar),
		(sonra.Minflt-once.Minflt)/int64(tekrar),
		(sonra.Majflt-once.Majflt)/int64(tekrar))
}

// kullanim, getrusage ile bu sürecin o ana kadarki sayaçlarını okur.
// Minor fault: sayfa zaten bellekte, yalnızca sayfa tablosuna bağlanır.
// Major fault: sayfa diskten okunmak zorundadır.
func kullanim() unix.Rusage {
	var r unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &r); err != nil {
		log.Fatal(err)
	}
	return r
}

// onbellektenAt, posix_fadvise ile bu dosyanın sayfalarını önbellekten atar.
func onbellektenAt(yol string) {
	f, err := os.Open(yol)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
		log.Fatal(err)
	}
}
