package koordinator

import (
	"bufio"   // NewScanner, NewWriter
	"context" // Background, WithTimeout
	"errors"  // Is
	"fmt"     // Fprintf
	"log"     // Printf
	"net"     // Listen, Conn
	"strings" // Builder
	"time"    // Minute, Tick

	"vektordeposu/vektor" // Sonuc
)

// Sunucu, istemcilerin bağlandığı satır tabanlı TCP sunucusudur (varsayılan port 7000).
// Her bağlantı ayrı bir goroutine'de işlenmektedir; aynı bağlantı üzerinden
// birden fazla komut gönderilebilmektedir.
type Sunucu struct {
	Kume     *Kume
	Yerlesim Yerlesim
	Embedder *Embedder
	Uretici  *Uretici
}

func (s *Sunucu) Dinle(adres string) error {
	ln, err := net.Listen("tcp", adres)
	if err != nil {
		return err
	}
	log.Printf("istemciler için dinleniyor: %s", ln.Addr())
	go func() {
		for range time.Tick(10 * time.Second) {
			log.Printf("STATS\n%s", s.istatistik())
		}
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Printf("accept: %v", err)
			continue
		}
		go s.baglanti(c)
	}
}

func (s *Sunucu) baglanti(c net.Conn) {
	defer c.Close()
	oku := bufio.NewReaderSize(c, 64*1024)
	yaz := bufio.NewWriter(c)
	for {
		satir, err := oku.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) { // 64 KB'tan uzun satır
			yaz.WriteString("ERROR GECERSIZ\n")
			yaz.Flush()
			return
		}
		if err != nil { // io.EOF: istemci bağlantıyı kapattı
			if len(satir) == 0 {
				yaz.Flush()
				return
			}
		}
		k, kerr := Ayristir(string(satir))
		if kerr != nil {
			yaz.WriteString("ERROR GECERSIZ\n")
		} else {
			if k.Tur == "QUIT" {
				yaz.WriteString("BYE\n")
				yaz.Flush()
				return
			}
			yaz.WriteString(s.calistir(k))
		}
		// Arkada bekleyen komut yoksa cevap hemen gönderilmektedir. Bir dosya
		// nc ile toplu gönderildiyse cevaplar birkaç komutta bir toplanmaktadır.
		if oku.Buffered() == 0 || err != nil {
			yaz.Flush()
		}
		if err != nil {
			return
		}
	}
}

// calistir, komutu çalıştırıp cevabını ("\n" ile biten bir ya da daha çok satır) döndürmektedir.
func (s *Sunucu) calistir(k Komut) string {
	ctx, iptal := context.WithTimeout(context.Background(), 3*time.Minute)
	defer iptal()
	switch k.Tur {
	case "ADD":
		v, err := s.Embedder.Vektor(k.Metin)
		if err != nil {
			return hata(err)
		}
		if err := s.Yerlesim.Ekle(ctx, k.ID, k.Metin, v); err != nil {
			return hata(err)
		}
		return "OK\n"
	case "GET":
		m, err := s.Yerlesim.Getir(ctx, k.ID)
		if errors.Is(err, ErrBulunamadi) {
			return "NOT_FOUND\n"
		}
		if err != nil {
			return hata(err)
		}
		return "TEXT " + m + "\n"
	case "ASK":
		sonuclar, cevapVeren, sorgulanan, err := s.sor(ctx, k)
		if err != nil {
			return hata(err)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "RESULTS %d %d/%d\n", len(sonuclar), cevapVeren, sorgulanan)
		for _, x := range sonuclar {
			fmt.Fprintf(&b, "%d %.4f %s\n", x.ID, x.Skor, x.Metin)
		}
		return b.String()
	case "ANSWER":
		sonuclar, _, _, err := s.sor(ctx, k)
		if err != nil {
			return hata(err)
		}
		cevap, err := s.Uretici.Cevapla(ctx, k.Metin, sonuclar)
		if err != nil {
			if !errors.Is(err, ErrUreticiYok) {
				log.Printf("uretici: %v", err)
				return "ERROR URETICI\n"
			}
			return hata(err)
		}
		return "ANSWER " + cevap + "\n"
	case "STATS":
		return s.istatistik()
	}
	return "ERROR GECERSIZ\n"
}

func (s *Sunucu) sor(ctx context.Context, k Komut) ([]vektor.Sonuc, int, int, error) {
	v, err := s.Embedder.Vektor(k.Metin)
	if err != nil {
		return nil, 0, 0, err
	}
	return s.Yerlesim.Sor(ctx, v, k.K)
}

func (s *Sunucu) istatistik() string {
	var b strings.Builder
	for _, u := range s.Kume.Uyeler() {
		durum := "CANLI"
		if !u.Canli {
			durum = "OLU"
		}
		fmt.Fprintf(&b, "DUGUM %d %s %s %d\n", u.ID, u.Adres, durum, u.KayitSayisi)
	}
	fmt.Fprintf(&b, "TOPLAM %d\n", s.Yerlesim.Toplam())
	return b.String()
}

// hata, bilinen hataları protokoldeki adlarına çevirmektedir.
func hata(err error) string {
	for _, h := range []error{ErrVar, ErrYetersizKopya, ErrErisilemez, ErrGecersiz, ErrModel, ErrUreticiYok} {
		if errors.Is(err, h) {
			return "ERROR " + h.Error() + "\n"
		}
	}
	if errors.Is(err, ErrYapilmadi) {
		return "ERROR YAPILMADI\n"
	}
	log.Printf("beklenmeyen hata: %v", err)
	return "ERROR ICSEL\n"
}
