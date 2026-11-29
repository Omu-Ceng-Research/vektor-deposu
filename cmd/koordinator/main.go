// Koordinatör.
//
// Çalıştırınız:
//
//	koordinator                                  (kume.conf okunmaktadır)
//	koordinator -conf kume.conf -istemci :7000 -kume :7001
//
// İstemciler 7000 portuna satır tabanlı komutlarla (ADD, GET, ASK, ANSWER, STATS,
// QUIT) bağlanmaktadır; depolama düğümleri 7001 portuna gRPC ile katılmaktadır.
package main

import (
	"flag"      // String, Parse
	"log"       // SetFlags, SetPrefix, Fatal, Printf
	"net"       // Listen
	"os"        // Signal, Exit
	"os/signal" // Notify
	"syscall"   // SIGTERM, SIGINT

	"google.golang.org/grpc" // NewServer

	"vektordeposu/koordinator" // AyarlariOku, Kume, Embedder, Uretici, Yerlesim, Sunucu
	"vektordeposu/kumepb"      // RegisterKoordinatorServer
)

func main() {
	conf := flag.String("conf", "kume.conf", "ayar dosyası")
	istemci := flag.String("istemci", ":7000", "istemcilerin bağlanacağı adres")
	kumeAdres := flag.String("kume", ":7001", "düğümlerin bağlanacağı gRPC adresi")
	flag.Parse()

	log.SetFlags(log.Ltime | log.Lmicroseconds)
	log.SetPrefix("[koordinator] ")

	a, err := koordinator.AyarlariOku(*conf)
	if err != nil {
		log.Fatalf("%s okunamadı: %v", *conf, err)
	}
	log.Printf("ayarlar: KOPYA=%d EMBEDDER=%q URETICI=%q YERLESIM=%s VERI=%s",
		a.Kopya, a.Embedder, a.Uretici, a.Yerlesim, a.Veri)

	kume, err := koordinator.YeniKume(a.Veri)
	if err != nil {
		log.Fatal(err)
	}

	var y koordinator.Yerlesim
	switch a.Yerlesim {
	case "basit":
		log.Printf("UYARI: basit yerleşim kullanılmaktadır (tek kopya, katalog bellekte). YERLESIM=shard")
		y = koordinator.YeniBasitYerlesim(kume)
	case "shard":
		s, err := koordinator.YeniShardYerlesim(kume, a.Kopya, a.Veri)
		if err != nil {
			log.Fatalf("shard yerleşimi açılamadı: %v", err)
		}
		y = s
	default:
		log.Fatalf("bilinmeyen YERLESIM: %s", a.Yerlesim)
	}

	emb, err := koordinator.YeniEmbedder(a.Embedder)
	if err != nil {
		log.Fatal(err)
	}

	ln, err := net.Listen("tcp", *kumeAdres)
	if err != nil {
		log.Fatal(err)
	}
	g := grpc.NewServer()
	kumepb.RegisterKoordinatorServer(g, kume)
	go g.Serve(ln)
	log.Printf("düğümler için dinleniyor: %s", ln.Addr())

	s := &koordinator.Sunucu{Kume: kume, Yerlesim: y, Embedder: emb, Uretici: koordinator.YeniUretici(a.Uretici)}
	go func() {
		if err := s.Dinle(*istemci); err != nil {
			log.Fatal(err)
		}
	}()

	sinyal := make(chan os.Signal, 1)
	signal.Notify(sinyal, syscall.SIGTERM, syscall.SIGINT)
	log.Printf("%v alındı, kapanılıyor", <-sinyal)
	emb.Kapat() // embedder'ın stdin'i kapatılmaktadır; embedder EOF görüp çıkmaktadır
	g.Stop()
}
