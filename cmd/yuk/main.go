// yuk: kümeye çok sayıda istek gönderip hız ve gecikme ölçen istemci (ölçüm aracı).
//
// Ödevdeki ölçümler (M2, M3, M4, M5) ve soru testi için hazır verilmektedir. Yalnızca
// istemci protokolünü (bölüm 4) kullanmaktadır; kümenin içini bilmemektedir.
//
// Çalıştırınız (koordinatör konteynerinde, docker compose exec koordinator ...):
//
//	yuk ekle -n 10000 -es 8                 10.000 ADD, 8 eşzamanlı bağlantı
//	yuk sor  -n 100 -k 10                    100 ASK, gecikme dağılımı
//	yuk soru-testi /kod/veri/ornek-sorular.txt          ASK ile beklenen cevap aranır
//	yuk soru-testi -answer /kod/veri/ornek-sorular.txt  ANSWER da denenir (dil modeli gerekir)
//
// Bilgisayarınızdan da çalıştırılabilmektedir: go run ./cmd/yuk -adres 127.0.0.1:7000 ekle -n 1000
package main

import (
	"bufio"        // NewReader, NewScanner
	"flag"         // NewFlagSet
	"fmt"          // Printf, Fprintf
	"math/rand/v2" // New, NewPCG
	"net"          // Dial
	"os"           // Args, Exit, Open
	"sort"         // Slice
	"strconv"      // Atoi
	"strings"      // Fields, ToLower, Contains
	"sync"         // WaitGroup, Mutex
	"sync/atomic"  // Uint64
	"time"         // Now, Since, Duration
	"unicode/utf8" // ValidString
)

var adres = "127.0.0.1:7000"

func main() {
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "-adres" {
		adres, args = args[1], args[2:]
	}
	if len(args) == 0 {
		kullanim()
	}
	switch args[0] {
	case "ekle":
		ekle(args[1:])
	case "sor":
		sor(args[1:])
	case "soru-testi":
		soruTesti(args[1:])
	default:
		kullanim()
	}
}

func kullanim() {
	fmt.Fprint(os.Stderr, `kullanım: yuk [-adres 127.0.0.1:7000] <komut> [seçenekler]

  ekle        -n 10000 -es 8 -ilk 1000000 -tohum 1
              Rastgele cümlelerle ADD gönderir; saniyedeki ADD ve gecikme dağılımı basılır.
  sor         -n 100 -k 10 -es 1 -tohum 2
              Rastgele sorularla ASK gönderir; gecikme dağılımı ve cevap veren düğüm sayısı basılır.
  soru-testi  [-k 5] [-answer] dosya.txt
              "soru<TAB>beklenen[<TAB>kanıt]" satırlarını sorar. ASK sonuçlarında kanıt (yoksa
              beklenen) ifade, -answer ile ANSWER cevabında beklenen ifade aranır. "a|b": a ya da b.
`)
	os.Exit(2)
}

// baglanti, tek bir TCP bağlantısı üzerinden satır satır komut gönderip cevap okumaktadır.
type baglanti struct {
	c net.Conn
	r *bufio.Reader
}

func baglan() *baglanti {
	c, err := net.Dial("tcp", adres)
	if err != nil {
		fmt.Fprintf(os.Stderr, "HATA: %s adresine bağlanılamadı: %v\n", adres, err)
		os.Exit(1)
	}
	return &baglanti{c: c, r: bufio.NewReaderSize(c, 64<<10)}
}

func (b *baglanti) satir() (string, error) {
	s, err := b.r.ReadString('\n')
	return strings.TrimRight(s, "\r\n"), err
}

// komut, bir komut gönderip ilk cevap satırını döndürmektedir.
func (b *baglanti) komut(k string) (string, error) {
	if _, err := b.c.Write([]byte(k + "\n")); err != nil {
		return "", err
	}
	return b.satir()
}

// ask, ASK ya da ANSWER sonrası gelen bütün satırları okumaktadır.
func (b *baglanti) ask(k int, soru string) (ilk string, sonuclar []string, err error) {
	ilk, err = b.komut(fmt.Sprintf("ASK %d %s", k, soru))
	if err != nil || !strings.HasPrefix(ilk, "RESULTS ") {
		return ilk, nil, err
	}
	n, _ := strconv.Atoi(strings.Fields(ilk)[1])
	for i := 0; i < n; i++ {
		s, err := b.satir()
		if err != nil {
			return ilk, sonuclar, err
		}
		sonuclar = append(sonuclar, s)
	}
	return ilk, sonuclar, nil
}

func (b *baglanti) kapat() {
	b.komut("QUIT")
	b.c.Close()
}

// ------------------------------------------------------------------ rastgele cümle

var (
	ozneler = []string{"Yaşlı değirmenci", "Genç çoban", "Kuzeyli tüccar", "Demirci", "Kraliçenin elçisi",
		"Köyün ebesi", "Gezgin şarkıcı", "Kayıkçı", "Kalenin muhafızı", "Küçük kız"}
	yuklemler = []string{"nehrin kıyısında", "pazar yerinde", "dağ yolunda", "eski kulede", "ormanın içinde",
		"limanda", "kervansarayda", "bağ evinde", "köprünün altında", "han avlusunda"}
	nesneler = []string{"gümüş bir yüzük", "kırmızı bir at", "eski bir harita", "bir torba buğday",
		"mühürlü bir mektup", "bakır bir kazan", "üç altın", "yeşil bir şal", "kırık bir kılıç", "bir kafes güvercin"}
	fiiller = []string{"buldu", "sattı", "sakladı", "kaybetti", "hediye etti", "onardı", "çaldı", "taşıdı"}
)

func cumle(r *rand.Rand) string {
	return fmt.Sprintf("%s %d. gün %s %s %s.", ozneler[r.IntN(len(ozneler))], r.IntN(365)+1,
		yuklemler[r.IntN(len(yuklemler))], nesneler[r.IntN(len(nesneler))], fiiller[r.IntN(len(fiiller))])
}

func soru(r *rand.Rand) string {
	return fmt.Sprintf("%s %s ne %s?", ozneler[r.IntN(len(ozneler))], yuklemler[r.IntN(len(yuklemler))],
		fiiller[r.IntN(len(fiiller))])
}

// ------------------------------------------------------------------ istatistik

type olcum struct {
	mu       sync.Mutex
	sureler  []time.Duration
	cevaplar map[string]int
}

func (o *olcum) ekle(d time.Duration, cevap string) {
	o.mu.Lock()
	o.sureler = append(o.sureler, d)
	o.cevaplar[cevap]++
	o.mu.Unlock()
}

func (o *olcum) yaz(toplam time.Duration, birim string) {
	n := len(o.sureler)
	if n == 0 {
		fmt.Println("hiç istek tamamlanmadı")
		return
	}
	sort.Slice(o.sureler, func(i, j int) bool { return o.sureler[i] < o.sureler[j] })
	yuzde := func(p float64) time.Duration { return o.sureler[min(n-1, int(float64(n)*p))] }
	var top time.Duration
	for _, d := range o.sureler {
		top += d
	}
	fmt.Printf("İstek:         %d\n", n)
	fmt.Printf("Toplam süre:   %.2f sn\n", toplam.Seconds())
	fmt.Printf("Hız:           %.1f %s/sn\n", float64(n)/toplam.Seconds(), birim)
	fmt.Printf("Gecikme (ms):  ort %.2f   p50 %.2f   p95 %.2f   p99 %.2f   en çok %.2f\n",
		ms(top/time.Duration(n)), ms(yuzde(0.50)), ms(yuzde(0.95)), ms(yuzde(0.99)), ms(o.sureler[n-1]))
	fmt.Println("Cevaplar:")
	anahtarlar := make([]string, 0, len(o.cevaplar))
	for k := range o.cevaplar {
		anahtarlar = append(anahtarlar, k)
	}
	sort.Strings(anahtarlar)
	for _, k := range anahtarlar {
		fmt.Printf("  %-28s %d\n", k, o.cevaplar[k])
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// ------------------------------------------------------------------ ekle

func ekle(args []string) {
	fs := flag.NewFlagSet("ekle", flag.ExitOnError)
	n := fs.Int("n", 10000, "gönderilecek ADD sayısı")
	es := fs.Int("es", 8, "eşzamanlı bağlantı sayısı")
	ilk := fs.Uint64("ilk", 1_000_000, "ilk id (id'ler ilk, ilk+1, ... olarak verilir)")
	tohum := fs.Uint64("tohum", 1, "rastgele cümle üreticisinin tohumu (aynı tohum, aynı cümleler)")
	fs.Parse(args)

	var sira atomic.Uint64
	o := &olcum{cevaplar: map[string]int{}}
	var wg sync.WaitGroup
	basla := time.Now()
	for w := 0; w < *es; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := baglan()
			defer b.kapat()
			for {
				i := sira.Add(1) - 1
				if i >= uint64(*n) {
					return
				}
				r := rand.New(rand.NewPCG(*tohum, i)) // her id'nin cümlesi sabittir
				t := time.Now()
				c, err := b.komut(fmt.Sprintf("ADD %d %s", *ilk+i, cumle(r)))
				if err != nil {
					c = "BAĞLANTI HATASI"
				}
				o.ekle(time.Since(t), c)
			}
		}()
	}
	wg.Wait()
	fmt.Printf("ADD: id %d–%d, %d eşzamanlı bağlantı\n", *ilk, *ilk+uint64(*n)-1, *es)
	o.yaz(time.Since(basla), "ADD")
}

// ------------------------------------------------------------------ sor

func sor(args []string) {
	fs := flag.NewFlagSet("sor", flag.ExitOnError)
	n := fs.Int("n", 100, "gönderilecek ASK sayısı")
	k := fs.Int("k", 10, "ASK'teki k")
	es := fs.Int("es", 1, "eşzamanlı bağlantı sayısı")
	tohum := fs.Uint64("tohum", 2, "rastgele soru üreticisinin tohumu")
	fs.Parse(args)

	var sira atomic.Uint64
	o := &olcum{cevaplar: map[string]int{}}
	var wg sync.WaitGroup
	basla := time.Now()
	for w := 0; w < *es; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := baglan()
			defer b.kapat()
			for {
				i := sira.Add(1) - 1
				if i >= uint64(*n) {
					return
				}
				r := rand.New(rand.NewPCG(*tohum, i))
				t := time.Now()
				ilk, _, err := b.ask(*k, soru(r))
				d := time.Since(t)
				switch {
				case err != nil:
					ilk = "BAĞLANTI HATASI"
				case strings.HasPrefix(ilk, "RESULTS "):
					// "RESULTS 10 5/5" → "RESULTS cevap veren 5/5"
					ilk = "RESULTS cevap veren " + strings.Fields(ilk)[2]
				}
				o.ekle(d, ilk)
			}
		}()
	}
	wg.Wait()
	fmt.Printf("ASK %d: %d eşzamanlı bağlantı\n", *k, *es)
	o.yaz(time.Since(basla), "ASK")
}

// ------------------------------------------------------------------ soru-testi

// kucult, Türkçe büyük/küçük harf ve noktalama farkını yok saymak içindir.
func kucult(s string) string {
	s = strings.NewReplacer("I", "ı", "İ", "i", "’", "'", "“", "", "”", "", "\"", "").Replace(s)
	return strings.ToLower(s)
}

// iceriyor, beklenen ifadelerden ("a|b|c") biri metinde geçiyor mu bakmaktadır.
func iceriyor(metin, beklenen string) bool {
	m := kucult(metin)
	for _, b := range strings.Split(beklenen, "|") {
		if b = strings.TrimSpace(kucult(b)); b != "" && strings.Contains(m, b) {
			return true
		}
	}
	return false
}

func soruTesti(args []string) {
	fs := flag.NewFlagSet("soru-testi", flag.ExitOnError)
	k := fs.Int("k", 5, "ASK'teki k")
	answer := fs.Bool("answer", false, "ANSWER da sorulsun (dil modeli gerekir; soru başına 5–60 sn)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		kullanim()
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "HATA:", err)
		os.Exit(1)
	}
	defer f.Close()

	b := baglan()
	defer b.kapat()
	var toplam, askBuldu, ansBuldu int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		satir := strings.TrimRight(sc.Text(), "\r")
		if satir == "" || strings.HasPrefix(satir, "#") {
			continue
		}
		// soru<TAB>beklenen cevap[<TAB>ASK sonuçlarında aranacak ifade]
		alan := strings.Split(satir, "\t")
		if len(alan) < 2 || !utf8.ValidString(satir) {
			fmt.Fprintf(os.Stderr, "atlandı (soru<TAB>beklenen biçiminde değil): %s\n", satir)
			continue
		}
		soru, beklenen, kanit := alan[0], alan[1], alan[1]
		if len(alan) >= 3 && alan[2] != "" {
			kanit = alan[2] // çıkarım sorularında cevap metinde geçmemektedir
		}
		toplam++
		ilk, sonuclar, err := b.ask(*k, soru)
		if err != nil {
			fmt.Fprintln(os.Stderr, "HATA:", err)
			os.Exit(1)
		}
		sira := 0
		for i, s := range sonuclar {
			if iceriyor(s, kanit) {
				sira = i + 1
				break
			}
		}
		durum := fmt.Sprintf("ASK: %d. sırada", sira)
		if sira > 0 {
			askBuldu++
		} else if !strings.HasPrefix(ilk, "RESULTS ") {
			durum = "ASK: " + ilk
		} else {
			durum = fmt.Sprintf("ASK: ilk %d içinde YOK", *k)
		}
		fmt.Printf("%-50s %-22s", kisalt(soru, 50), durum)
		if *answer {
			c, err := b.komut(fmt.Sprintf("ANSWER %d %s", *k, soru))
			if err != nil {
				fmt.Fprintln(os.Stderr, "HATA:", err)
				os.Exit(1)
			}
			if iceriyor(c, beklenen) {
				ansBuldu++
				fmt.Printf(" ANSWER: doğru")
			} else {
				fmt.Printf(" ANSWER: YANLIŞ → %s", kisalt(strings.TrimPrefix(c, "ANSWER "), 70))
			}
		}
		fmt.Println()
	}
	fmt.Printf("\nASK (ilk %d sonuçta kanıt cümlesi):   %d / %d\n", *k, askBuldu, toplam)
	if *answer {
		fmt.Printf("ANSWER (cevapta beklenen ifade):      %d / %d\n", ansBuldu, toplam)
	}
}

func kisalt(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
