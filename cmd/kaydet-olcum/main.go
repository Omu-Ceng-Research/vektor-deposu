// kaydet-olcum, tek düğümde yeni kayıtların Kaydet hızını ölçer.
// Her çalıştırmada ayrı bir geçici depo açar. Veri hazırlama ve doğrulama
// ölçülen sürenin dışındadır. Kullanım: kaydet-olcum -veri /veri -n 10000
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"vektordeposu/dugum"
	"vektordeposu/vektor"
)

func main() {
	dizin := flag.String("veri", ".", "geçici depo için mevcut üst dizin")
	n := flag.Int("n", 10000, "yeni kayıt sayısı")
	flag.Parse()
	if *n < 1 {
		log.Fatal("kayıt sayısı pozitif olmalı")
	}
	if err := olc(*dizin, *n); err != nil {
		log.Fatal(err)
	}
}

func olc(ust string, n int) error {
	yol, err := os.MkdirTemp(ust, "m2-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(yol)
	metinler := make([]string, n)
	for i := range metinler {
		metinler[i] = fmt.Sprintf("Düğüm kayıt ölçümü için örnek metin %d.", i+1)
	}
	// Düğüm hazır vektör alır. Her ID için aynı birim vektör kullanılabilir.
	v := make([]float32, vektor.Boyut)
	v[0] = 1
	veri := vektor.Kodla(v)
	d, err := dugum.AcDiskDepo(yol)
	if err != nil {
		return err
	}

	basla := time.Now()
	for i, metin := range metinler {
		if err := d.Kaydet(uint64(i+1), metin, veri); err != nil {
			d.Kapat()
			return fmt.Errorf("kayıt %d başarısız: %w", i+1, err)
		}
	}
	sure := time.Since(basla)
	if err := d.Kapat(); err != nil {
		return err
	}

	// Hız raporlanmadan önce dosyayı ve yeniden açılan depoyu doğrula.
	bilgi, err := os.Stat(filepath.Join(yol, "vektor.dat"))
	if err != nil {
		return err
	}
	if bilgi.Size() != int64(n)*(8+vektor.Bayt) {
		return fmt.Errorf("beklenmeyen vektör dosyası boyu: %d", bilgi.Size())
	}
	tekrar, err := dugum.AcDiskDepo(yol)
	if err != nil {
		return err
	}
	defer tekrar.Kapat()
	if tekrar.Sayi() != n {
		return fmt.Errorf("beklenen %d kayıt, bulunan %d", n, tekrar.Sayi())
	}
	for i, metin := range metinler {
		s, varMi, err := tekrar.Getir(uint64(i + 1))
		if err != nil {
			return err
		}
		if !varMi || s != metin {
			return fmt.Errorf("kayıt %d doğrulanamadı", i+1)
		}
	}
	fmt.Printf("kayit=%d sure_ns=%d kaydet_sn=%.3f dogrulanan=%d\n", n, sure.Nanoseconds(), float64(n)/sure.Seconds(), tekrar.Sayi())
	return nil
}
