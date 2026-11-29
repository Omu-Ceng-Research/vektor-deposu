// vektorle: bir metin dosyasının her satırını embedding modeliyle sayılara
// (384 boyutlu vektörlere) çevirmekte ve isteğe bağlı olarak bir soruya en
// yakın satırları bulmaktadır. Kümeye ihtiyaç duymamaktadır; modelin ne
// yaptığını görmek içindir.
//
// Çalıştırınız (koordinatör konteynerinde):
//
//	vektorle /kod/veri/ornek-masal.txt
//	vektorle -sor "Kahramanın atının adı neydi?" /kod/veri/ornek-masal.txt
//	vektorle -embedder sahte-embedder -sor "..." /kod/veri/ornek-masal.txt
package main

import (
	"bufio"   // NewScanner
	"flag"    // String, Int, Parse, Arg
	"fmt"     // Printf, Println
	"log"     // Fatal
	"os"      // Open, Getenv
	"strings" // TrimSpace
	"time"    // Now, Since

	"vektordeposu/koordinator" // YeniEmbedder
	"vektordeposu/vektor"      // Coz, IcCarpim, Sonuc, EnIyiK
)

func main() {
	varsayilan := os.Getenv("EMBEDDER")
	if varsayilan == "" {
		varsayilan = "model-embedder"
	}
	komut := flag.String("embedder", varsayilan, "embedder komutu")
	soru := flag.String("sor", "", "bu soruya en yakın satırlar bulunsun")
	k := flag.Int("k", 5, "kaç sonuç gösterilsin")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("[vektorle] ")
	if flag.NArg() != 1 {
		log.Fatal("kullanım: vektorle [-embedder komut] [-sor soru] [-k 5] dosya.txt")
	}

	f, err := os.Open(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	var satirlar []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		if t := strings.TrimSpace(s.Text()); t != "" {
			satirlar = append(satirlar, t)
		}
	}
	f.Close()

	basla := time.Now()
	e, err := koordinator.YeniEmbedder(*komut)
	if err != nil {
		log.Fatal(err)
	}
	defer e.Kapat()
	fmt.Printf("embedder: %s (açılış %v)\n\n", *komut, time.Since(basla).Round(time.Millisecond))

	vektorler := make([][]float32, len(satirlar))
	basla = time.Now()
	for i, satir := range satirlar {
		b, err := e.Vektor(satir)
		if err != nil {
			log.Fatal(err)
		}
		vektorler[i], _ = vektor.Coz(b)
		if *soru == "" {
			fmt.Printf("%3d  [% .4f % .4f % .4f % .4f ... % .4f]  %s\n", i+1,
				vektorler[i][0], vektorler[i][1], vektorler[i][2], vektorler[i][3], vektorler[i][383], kisalt(satir, 60))
		}
	}
	fmt.Printf("\n%d satır %v içinde vektöre çevrildi (satır başına %v). Her vektör 384 sayıdır.\n",
		len(satirlar), time.Since(basla).Round(time.Millisecond),
		(time.Since(basla) / time.Duration(max(1, len(satirlar)))).Round(10*time.Microsecond))

	if *soru != "" {
		b, err := e.Vektor(*soru)
		if err != nil {
			log.Fatal(err)
		}
		q, _ := vektor.Coz(b)
		var sonuclar []vektor.Sonuc
		for i, v := range vektorler {
			sonuclar = append(sonuclar, vektor.Sonuc{ID: uint64(i + 1), Skor: vektor.IcCarpim(q, v), Metin: satirlar[i]})
		}
		fmt.Printf("\nSoru: %s\n\n  skor  satır  metin\n", *soru)
		for _, x := range vektor.EnIyiK(sonuclar, *k) {
			fmt.Printf("%.4f  %5d  %s\n", x.Skor, x.ID, kisalt(x.Metin, 90))
		}
	}
}

func kisalt(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
