// disk-olcum: DiskDepo için yükleme ve ölçüm aracı (T5, M1, M2).
//
//	disk-olcum yukle -n 1000000 -veri klasör [-katalog dosya -dugum 1]
//	disk-olcum t5    -veri klasör
//	disk-olcum m1    -veri klasör -mod read|mmap [-soguk]
//	disk-olcum m2    -veri klasör -n 2000 [-fsyncsiz]
//
// Düğüm aynı klasörü kullanırken çalıştırılmamalıdır. Vektörler sahte-embedder ile
// üretilmektedir; bu program PATH'te olmalıdır.
package main

import (
	"bufio"         // NewWriter
	"flag"          // NewFlagSet
	"fmt"           // Printf, Fprintf, Sprintf
	"hash/crc32"    // ChecksumIEEE
	"io"            // ReadFull, SeekStart
	"log"           // Fatal
	"os"            // Args, MkdirAll, Open, OpenFile
	"path/filepath" // Dir
	"time"          // Now, Since

	"golang.org/x/sys/unix" // Getrusage, Mmap, Munmap, Fadvise

	"vektordeposu/dugum"       // AcDiskDepo, AcOlcumDeposu, Tara
	"vektordeposu/koordinator" // YeniEmbedder
	"vektordeposu/vektor"      // Coz, EnIyiK, Sonuc, Bayt
)

const (
	vektorKayit = 8 + vektor.Bayt // 1544
	k           = 10
	soru        = "Genç çoban dağ yolunda ne buldu?"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal("kullanım: disk-olcum yukle|t5|m1|m2 [seçenekler]")
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	veri := fs.String("veri", "", "veri klasörü")
	n := fs.Int("n", 1_000_000, "kayıt sayısı (yukle, m2)")
	tekrar := fs.Int("tekrar", 5, "ölçüm tekrarı (t5, m1)")
	mod := fs.String("mod", "mmap", "m1: read | mmap")
	soguk := fs.Bool("soguk", false, "m1: her tekrardan önce dosya önbellekten atılsın")
	fsyncsiz := fs.Bool("fsyncsiz", false, "m2: kayıt başına fsync yapılmasın")
	katalog := fs.String("katalog", "", "yukle: koordinatör için yazılacak katalog.log")
	dugumID := fs.Int("dugum", 1, "yukle: katalogda yazacak düğüm kimliği")
	fs.Parse(os.Args[2:])
	if *veri == "" {
		log.Fatal("-veri verilmelidir")
	}

	e, err := koordinator.YeniEmbedder("sahte-embedder")
	dur(err)
	switch os.Args[1] {
	case "yukle":
		yukle(e, *veri, *n, *katalog, *dugumID)
	case "t5":
		t5(e, *veri, *tekrar)
	case "m1":
		m1(e, *veri, *mod, *soguk, *tekrar)
	case "m2":
		m2(e, *veri, *n, *fsyncsiz)
	default:
		log.Fatal("bilinmeyen komut: ", os.Args[1])
	}
	e.Kapat()
}

// dur, hata varsa programı bitirmektedir.
func dur(err error) {
	if err != nil {
		log.Fatal("HATA: ", err)
	}
}

var (
	kisiler = []string{"Yaşlı değirmenci", "Genç çoban", "Demirci", "Kayıkçı", "Gezgin şarkıcı", "Küçük kız", "Kuzeyli tüccar"}
	yerler  = []string{"limanda", "dağ yolunda", "eski kulede", "pazar yerinde", "ormanda"}
	isler   = []string{"bir harita buldu", "üç altın sakladı", "gümüş yüzüğü sattı"}
)

func cumle(i int) string {
	return fmt.Sprintf("%s %d. gün %s %s.", kisiler[i%len(kisiler)], i, yerler[i%len(yerler)], isler[i%len(isler)])
}

func sorguVektoru(e *koordinator.Embedder) []float32 {
	b, err := e.Vektor(soru)
	dur(err)
	v, err := vektor.Coz(b)
	dur(err)
	return v
}

// yukle, 1..n numaralı kayıtları kayıt başına fsync yapmadan yazmaktadır. Veri en
// sonda, Kapat içindeki fsync ile diske inmektedir. Yarıda kesilirse klasör silinmelidir.
func yukle(e *koordinator.Embedder, veri string, n int, katalog string, dugumID int) {
	dur(os.MkdirAll(veri, 0o755))
	d, err := dugum.AcOlcumDeposu(veri)
	dur(err)
	if d.Sayi() != 0 {
		log.Fatal("klasör boş değil; yükleme boş klasöre yapılmalıdır")
	}
	basla := time.Now()
	for i := 1; i <= n; i++ {
		v, err := e.Vektor(cumle(i))
		dur(err)
		dur(d.Kaydet(uint64(i), cumle(i), v))
		if i%100_000 == 0 {
			fmt.Printf("%d kayıt, %.0f sn\n", i, time.Since(basla).Seconds())
		}
	}
	dur(d.Kapat())
	if katalog != "" {
		katalogYaz(katalog, n, dugumID)
	}
	fmt.Printf("bitti: %d kayıt, %.1f sn\n", n, time.Since(basla).Seconds())
}

// katalogYaz, yüklenen kayıtları koordinatörün kataloğuna eklemektedir; yoksa ASK onları
// "katalogda yok" diye atar. Satır biçimi katalog.go ile aynı olmalıdır: K id düğüm crc
func katalogYaz(yol string, n, dugumID int) {
	dur(os.MkdirAll(filepath.Dir(yol), 0o755))
	f, err := os.OpenFile(yol, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // var olan katalog ezilmez
	dur(err)
	w := bufio.NewWriter(f)
	for i := 1; i <= n; i++ {
		s := fmt.Sprintf("K %d %d", i, dugumID)
		fmt.Fprintf(w, "%s %08x\n", s, crc32.ChecksumIEEE([]byte(s)))
	}
	dur(w.Flush())
	dur(f.Sync())
	dur(f.Close())
}

// t5, düğümün kullandığı DiskDepo.Ara'yı ölçmektedir. İlk tur sayfaları ısıtmaktadır.
func t5(e *koordinator.Embedder, veri string, tekrar int) {
	basla := time.Now()
	d, err := dugum.AcDiskDepo(veri)
	dur(err)
	fmt.Printf("açılış (kurtarma dahil): %d kayıt, %.2f sn\n", d.Sayi(), time.Since(basla).Seconds())
	sorgu := sorguVektoru(e)
	for i := 0; i <= tekrar; i++ {
		basla = time.Now()
		s, err := d.Ara(sorgu, k)
		sure := time.Since(basla)
		dur(err)
		if i == 0 {
			fmt.Printf("ısınma: %.3f sn, en iyi: %.4f %s\n", sure.Seconds(), s[0].Skor, s[0].Metin)
			continue
		}
		fmt.Printf("Ara(k=%d) %d: %.3f sn\n", k, i, sure.Seconds())
	}
	dur(d.Kapat())
}

// m1, aynı taramayı (dugum.Tara) iki okuma yöntemiyle yapmaktadır:
//
//	read: dosya 1 MB'lık parçalarla süreç belleğine kopyalanmakta, orada taranmaktadır.
//	mmap: dosya eşlenmekte, kopyalanmadan taranmaktadır.
func m1(e *koordinator.Embedder, veri, mod string, soguk bool, tekrar int) {
	sorgu := sorguVektoru(e)
	f, err := os.Open(veri + "/vektor.dat")
	dur(err)
	st, err := f.Stat()
	dur(err)
	boy := int(st.Size()) / vektorKayit * vektorKayit
	if boy == 0 {
		log.Fatal("vektor.dat boş")
	}

	var tara func() []vektor.Sonuc
	switch mod {
	case "read":
		tampon := make([]byte, 680*vektorKayit) // ~1 MB, tam kayıt sayısı
		tara = func() []vektor.Sonuc {
			_, err := f.Seek(0, io.SeekStart)
			dur(err)
			var adaylar []vektor.Sonuc
			for kalan := boy; kalan > 0; {
				p := tampon[:min(len(tampon), kalan)]
				_, err := io.ReadFull(f, p) // → read: çekirdekten tampona kopya
				dur(err)
				adaylar = vektor.EnIyiK(dugum.Tara(adaylar, p, sorgu, k), k)
				kalan -= len(p)
			}
			return adaylar
		}
	case "mmap":
		tara = func() []vektor.Sonuc {
			m, err := unix.Mmap(int(f.Fd()), 0, boy, unix.PROT_READ, unix.MAP_SHARED) // → mmap
			dur(err)
			s := vektor.EnIyiK(dugum.Tara(nil, m, sorgu, k), k) // sayfalar page fault ile gelir
			dur(unix.Munmap(m))
			return s
		}
	default:
		log.Fatal("-mod read ya da mmap olmalıdır")
	}

	tara() // dosyayı önbelleğe al, sayılmaz
	fmt.Printf("M1 mod=%s soguk=%v, %d vektör\n", mod, soguk, boy/vektorKayit)
	var toplam time.Duration
	var son []vektor.Sonuc
	for i := 1; i <= tekrar; i++ {
		if soguk {
			dur(unix.Fdatasync(int(f.Fd())))
			dur(unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED))
		}
		var once, sonra unix.Rusage
		dur(unix.Getrusage(unix.RUSAGE_SELF, &once))
		basla := time.Now()
		son = tara()
		sure := time.Since(basla)
		dur(unix.Getrusage(unix.RUSAGE_SELF, &sonra))
		toplam += sure
		fmt.Printf("  %d: %.3f sn, minor fault %d, major fault %d\n", i, sure.Seconds(),
			sonra.Minflt-once.Minflt, sonra.Majflt-once.Majflt)
	}
	fmt.Printf("ortalama: %.3f sn, en iyi id %d (%.4f)\n", toplam.Seconds()/float64(tekrar), son[0].ID, son[0].Skor)
	f.Close()
}

// m2, saniyedeki Kaydet sayısını ölçmektedir. Vektörler süre başlamadan üretilmektedir.
func m2(e *koordinator.Embedder, veri string, n int, fsyncsiz bool) {
	dur(os.MkdirAll(veri, 0o755))
	ac := dugum.AcDiskDepo
	if fsyncsiz {
		ac = dugum.AcOlcumDeposu
	}
	d, err := ac(veri)
	dur(err)
	if d.Sayi() != 0 {
		log.Fatal("klasör boş değil; her ölçüm boş klasörde yapılmalıdır")
	}
	vektorler := make([][]byte, n)
	for i := range vektorler {
		vektorler[i], err = e.Vektor(cumle(i))
		dur(err)
	}
	basla := time.Now()
	for i, v := range vektorler {
		dur(d.Kaydet(uint64(i), cumle(i), v))
	}
	sure := time.Since(basla).Seconds()
	fmt.Printf("M2 fsync=%v: %d kayıt, %.3f sn, %.0f Kaydet/sn\n", !fsyncsiz, n, sure, float64(n)/sure)
	dur(d.Kapat())
}
