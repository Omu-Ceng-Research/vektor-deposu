// Depolama düğümü.
//
// Çalıştırınız:
//
//	dugum -koordinator 127.0.0.1:7001 -dinle 127.0.0.1:7101 -veri ./veri/d1
//	dugum -koordinator 10.0.0.5:7001 -dinle 0.0.0.0:7100 -ilan 10.0.0.12:7100 -depo disk
//
// -ad dugum-3 verilirse düğüm ilk katılımda 3 numaralı kimliği istemektedir.
// -ilan verilmezse, koordinatöre giden ağ arayüzünün IP'si ile dinlenen port
// ilan edilmektedir. -veri içindeki {ad} ifadesi düğümün adıyla değiştirilmektedir
// (Docker Compose'ta "dugum-3" gibi); böylece her düğüm kendi klasörünü kullanmaktadır.
package main

import (
	"errors"    // New
	"flag"      // String, Parse
	"log"       // SetFlags, SetPrefix, Fatal, Printf
	"net"       // Listen, Dial, SplitHostPort, JoinHostPort, LookupAddr
	"os"        // MkdirAll, Hostname, Signal
	"os/signal" // Notify
	"strconv"   // Itoa
	"strings"   // ReplaceAll, Split, LastIndex
	"syscall"   // SIGTERM, SIGINT
	"time"      // Ticker

	"golang.org/x/net/dns/dnsmessage" // Builder, Parser, Question
	"google.golang.org/grpc"          // NewServer

	"vektordeposu/dugum"  // Depo, BellekDepo, DiskDepo, Sunucu, Uyelik
	"vektordeposu/kumepb" // RegisterDugumServer
)

func main() {
	koordinator := flag.String("koordinator", "127.0.0.1:7001", "koordinatörün küme (gRPC) adresi")
	dinle := flag.String("dinle", "0.0.0.0:7100", "dinlenecek adres (port 0: boş bir port seçilir)")
	ilan := flag.String("ilan", "", "diğerlerine ilan edilecek adres (boş: kendiliğinden bulunur)")
	veri := flag.String("veri", "./veri/{ad}", "veri klasörü")
	depoTuru := flag.String("depo", "bellek", "bellek | disk")
	adBayragi := flag.String("ad", "", `düğümün adı, ör. "dugum-3" (boş: kendiliğinden bulunur)`)
	flag.Parse()

	ad := *adBayragi
	if ad == "" {
		ad = dugumAdi()
	}
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	log.SetPrefix("[" + ad + "] ")

	klasor := strings.ReplaceAll(*veri, "{ad}", ad)
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		log.Fatal(err)
	}

	var depo dugum.Depo
	switch *depoTuru {
	case "disk":
		d, err := dugum.AcDiskDepo(klasor)
		if err != nil {
			log.Fatalf("disk deposu açılamadı (%s): %v", klasor, err)
		}
		depo = d
	case "bellek":
		log.Printf("UYARI: bellek deposu kullanılmaktadır; süreç ölünce kayıtlar kaybolur (-depo disk)")
		depo = dugum.YeniBellekDepo()
	default:
		log.Fatalf("bilinmeyen depo türü: %s", *depoTuru)
	}

	ln, err := net.Listen("tcp", *dinle)
	if err != nil {
		log.Fatal(err)
	}
	ilanAdres := *ilan
	if ilanAdres == "" {
		ilanAdres = kendiAdresim(*koordinator, ln.Addr().(*net.TCPAddr).Port)
	}

	// Docker Compose'taki "dugum-3" konteyneri ilk katılımda 3 numaralı kimliği
	// istemektedir; böylece konteyner adı ile düğüm kimliği aynı olmaktadır.
	var istenen uint32
	if n, err := strconv.ParseUint(strings.TrimPrefix(ad, "dugum-"), 10, 32); err == nil {
		istenen = uint32(n)
	}
	uyelik := dugum.YeniUyelik(*koordinator, ilanAdres, klasor, istenen, depo.Sayi)
	sunucu := grpc.NewServer()
	kumepb.RegisterDugumServer(sunucu, &dugum.Sunucu{Depo: depo, Uyelik: uyelik})
	go func() {
		if err := sunucu.Serve(ln); err != nil {
			log.Fatal(err)
		}
	}()
	log.Printf("dinleniyor: %s, depo: %s", ln.Addr(), *depoTuru)

	if err := uyelik.Baslat(); err != nil {
		log.Fatal(err)
	}

	// Her 10 saniyede kayıt sayısı basılmaktadır.
	go func() {
		for range time.Tick(10 * time.Second) {
			log.Printf("kayıt sayısı: %d", depo.Sayi())
		}
	}()

	// SIGTERM (docker stop) ve SIGINT (Ctrl+C) geldiğinde depo düzgünce kapatılmaktadır.
	// kill -9 (SIGKILL) yakalanamamaktadır; o durumda kurtarma açılışta yapılmaktadır.
	sinyal := make(chan os.Signal, 1)
	signal.Notify(sinyal, syscall.SIGTERM, syscall.SIGINT)
	s := <-sinyal
	log.Printf("%v alındı, kapanılıyor", s)
	sunucu.Stop()
	depo.Kapat()
}

// dugumAdi, Docker Compose'ta konteynerin adından ("vektor-deposu-dugum-3")
// "dugum-3" kısmını, değilse makinenin adını döndürmektedir.
//
// Konteyner kendi adını bilmemektedir (hostname rastgele bir kimliktir). Ad,
// Docker'ın konteyner içindeki DNS sunucusuna (127.0.0.11) konteynerin IP'si
// sorularak (ters DNS, PTR kaydı) öğrenilmektedir. Go'nun net.LookupAddr'ı önce
// /etc/hosts'a baktığı ve orada hostname yazdığı için DNS sorgusu elle yapılmaktadır.
func dugumAdi() string {
	h, err := os.Hostname()
	if err != nil {
		h = "dugum"
	}
	ipler, err := net.LookupHost(h)
	if err != nil || len(ipler) == 0 {
		return h
	}
	ad, err := tersDNS(ipler[0], "127.0.0.11:53")
	if err != nil {
		return h
	}
	ad = strings.Split(ad, ".")[0]
	if i := strings.LastIndex(ad, "dugum-"); i >= 0 {
		return ad[i:]
	}
	return h
}

// tersDNS, verilen IPv4 adresi için tek bir PTR sorgusu göndermektedir.
func tersDNS(ip, sunucu string) (string, error) {
	p := strings.Split(ip, ".")
	if len(p) != 4 {
		return "", errors.New("IPv4 değil")
	}
	soru, err := dnsmessage.NewName(p[3] + "." + p[2] + "." + p[1] + "." + p[0] + ".in-addr.arpa.")
	if err != nil {
		return "", err
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 1, RecursionDesired: true})
	b.StartQuestions()
	b.Question(dnsmessage.Question{Name: soru, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET})
	istek, err := b.Finish()
	if err != nil {
		return "", err
	}
	c, err := net.Dial("udp", sunucu)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, err := c.Write(istek); err != nil {
		return "", err
	}
	cevap := make([]byte, 1500)
	n, err := c.Read(cevap)
	if err != nil {
		return "", err
	}
	var ayr dnsmessage.Parser
	if _, err := ayr.Start(cevap[:n]); err != nil {
		return "", err
	}
	ayr.SkipAllQuestions()
	for {
		h, err := ayr.AnswerHeader()
		if err != nil {
			return "", err
		}
		if h.Type == dnsmessage.TypePTR {
			r, err := ayr.PTRResource()
			if err != nil {
				return "", err
			}
			return r.PTR.String(), nil
		}
		ayr.SkipAnswer()
	}
}

// kendiAdresim, koordinatöre giden yolun yerel IP'sini bulmaktadır. UDP'de
// connect(2) paket göndermemektedir; çekirdek yalnızca rotayı seçmektedir.
func kendiAdresim(koordinator string, port int) string {
	ip := "127.0.0.1"
	if c, err := net.Dial("udp", koordinator); err == nil {
		ip = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	return net.JoinHostPort(ip, strconv.Itoa(port))
}
