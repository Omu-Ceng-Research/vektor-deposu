package dugum

import (
	"context"       // Background, WithTimeout
	"fmt"           // Sprintf, Fprintf
	"log"           // Printf
	"os"            // ReadFile, WriteFile, Rename
	"path/filepath" // Join
	"sort"          // Slice
	"strconv"       // ParseUint, Itoa
	"strings"       // TrimSpace, Builder
	"sync"          // Mutex
	"time"          // Second, Ticker

	"google.golang.org/grpc"                      // NewClient, ClientConn, WithConnectParams
	"google.golang.org/grpc/backoff"              // Config
	"google.golang.org/grpc/credentials/insecure" // NewCredentials

	"vektordeposu/kumepb" // KoordinatorClient, DugumClient, Uye
)

// Uyelik, düğümün kümeye katılmasını ve kümede kalmasını sağlamaktadır.
// Hazelcast'teki gibi çalışmaktadır: kaç düğüm başlatılırsa başlatılsın, her biri
// koordinatörün adresini bilerek kendiliğinden kümeye katılmaktadır. Kalp
// atışlarının cevabında güncel üye listesi geldiği için her düğüm diğer bütün
// üyeleri tanımaktadır ve onlarla doğrudan gRPC ile konuşabilmektedir.
type Uyelik struct {
	koordinatorAdres string
	ilanAdres        string
	klasor           string
	sayi             func() int

	mu       sync.Mutex
	id       uint32
	kayitli  bool // kimlik veri klasörüne yazılmış mı
	uyeler   []*kumepb.Uye
	selamlar map[uint32]bool // selam gönderilmiş üyeler
	baglanti map[string]*grpc.ClientConn
	koord    kumepb.KoordinatorClient
}

const kimlikDosyasi = "dugum.kimlik"

// YeniUyelik, istenen kimlik 0 değilse ilk katılımda o kimliği istemektedir
// (koordinatör, kimlik başka bir canlı düğümdeyse yeni bir kimlik vermektedir).
func YeniUyelik(koordinator, ilan, klasor string, istenen uint32, sayi func() int) *Uyelik {
	return &Uyelik{koordinatorAdres: koordinator, ilanAdres: ilan, klasor: klasor, sayi: sayi, id: istenen,
		selamlar: map[uint32]bool{}, baglanti: map[string]*grpc.ClientConn{}}
}

func (u *Uyelik) ID() uint32 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.id
}

// Baslat, kümeye katılmakta ve kalp atışı döngüsünü arka planda başlatmaktadır.
// Koordinatör henüz açılmadıysa katılma her saniye tekrar denenmektedir.
func (u *Uyelik) Baslat() error {
	conn, err := grpc.NewClient(u.koordinatorAdres, BaglantiAyarlari...)
	if err != nil {
		return err
	}
	u.koord = kumepb.NewKoordinatorClient(conn)

	// Daha önce katıldıysak kimliğimiz veri klasöründedir.
	if b, err := os.ReadFile(filepath.Join(u.klasor, kimlikDosyasi)); err == nil {
		if n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32); err == nil {
			u.id, u.kayitli = uint32(n), true
		}
	}
	for {
		if err := u.katil(); err == nil {
			break
		} else {
			logf("koordinatöre (%s) katılınamadı, 1 sn sonra tekrar denenecek: %v", u.koordinatorAdres, err)
		}
		time.Sleep(time.Second)
	}
	go u.kalpAtisiDongusu()
	return nil
}

func (u *Uyelik) katil() error {
	ctx, iptal := context.WithTimeout(context.Background(), 2*time.Second)
	defer iptal()
	c, err := u.koord.Katil(ctx, &kumepb.KatilIstek{DugumId: u.ID(), Adres: u.ilanAdres})
	if err != nil {
		return err
	}
	u.mu.Lock()
	yaz := !u.kayitli || u.id != c.DugumId
	u.id, u.kayitli = c.DugumId, true
	u.mu.Unlock()
	if yaz {
		// Kimlik geçici dosyaya yazılıp rename ile yerine konmaktadır; böylece yarım
		// yazılmış bir kimlik dosyası hiçbir zaman görülmemektedir.
		gecici := filepath.Join(u.klasor, kimlikDosyasi+".tmp")
		if err := os.WriteFile(gecici, []byte(strconv.Itoa(int(c.DugumId))+"\n"), 0o644); err != nil {
			return err
		}
		if err := os.Rename(gecici, filepath.Join(u.klasor, kimlikDosyasi)); err != nil {
			return err
		}
	}
	log.SetPrefix(fmt.Sprintf("[dugum-%d] ", c.DugumId))
	logf("kümeye katıldı: dugum-%d, ilan adresi %s, veri klasörü %s", c.DugumId, u.ilanAdres, u.klasor)
	u.uyeListesi(c.Uyeler)
	return nil
}

func (u *Uyelik) kalpAtisiDongusu() {
	t := time.NewTicker(2 * time.Second)
	for range t.C {
		ctx, iptal := context.WithTimeout(context.Background(), time.Second)
		c, err := u.koord.KalpAtisi(ctx, &kumepb.KalpAtisiIstek{DugumId: u.ID(), KayitSayisi: uint64(u.sayi())})
		iptal()
		if err != nil {
			logf("kalp atışı gönderilemedi: %v", err)
			continue
		}
		if c.YenidenKatil {
			logf("koordinatör bu düğümü tanımıyor, yeniden katılınıyor")
			if err := u.katil(); err != nil {
				logf("yeniden katılınamadı: %v", err)
			}
			continue
		}
		u.uyeListesi(c.Uyeler)
	}
}

// uyeListesi, üye listesi değiştiyse onu Hazelcast'in biçimine benzer şekilde
// ekrana basmakta ve yeni gelen canlı üyelere selam göndermektedir.
func (u *Uyelik) uyeListesi(liste []*kumepb.Uye) {
	sort.Slice(liste, func(i, j int) bool { return liste[i].Id < liste[j].Id })
	u.mu.Lock()
	degisti := ozet(liste) != ozet(u.uyeler)
	u.uyeler = liste
	ben := u.id
	var selamlanacak []*kumepb.Uye
	for _, x := range liste {
		if x.Canli && x.Id != ben && !u.selamlar[x.Id] {
			u.selamlar[x.Id] = true
			selamlanacak = append(selamlanacak, x)
		}
		if !x.Canli {
			delete(u.selamlar, x.Id) // geri döndüğünde tekrar selamlansın
		}
	}
	u.mu.Unlock()

	if degisti {
		var b strings.Builder
		canli := 0
		for _, x := range liste {
			if x.Canli {
				canli++
			}
		}
		fmt.Fprintf(&b, "\n\nÜyeler {canlı: %d, toplam: %d} [\n", canli, len(liste))
		for _, x := range liste {
			durum := "CANLI"
			if !x.Canli {
				durum = "OLU  "
			}
			bu := ""
			if x.Id == ben {
				bu = "  ← bu düğüm"
			}
			fmt.Fprintf(&b, "\tÜye %-21s dugum-%-3d %s%s\n", x.Adres, x.Id, durum, bu)
		}
		b.WriteString("]\n")
		log.Print(b.String())
	}
	for _, x := range selamlanacak {
		go u.selamVer(x)
	}
}

func ozet(l []*kumepb.Uye) string {
	var b strings.Builder
	for _, x := range l {
		fmt.Fprintf(&b, "%d/%s/%v;", x.Id, x.Adres, x.Canli)
	}
	return b.String()
}

// selamVer, başka bir düğüme doğrudan (koordinatörden geçmeden) gRPC ile mesaj
// göndermektedir. Düğümden düğüme veri aktarımı gereken işler (ör. bonus:
// yeniden kopyalama) bu yolu kullanabilmektedir.
func (u *Uyelik) selamVer(x *kumepb.Uye) {
	c, err := u.DugumIstemcisi(x.Adres)
	if err != nil {
		return
	}
	ctx, iptal := context.WithTimeout(context.Background(), 2*time.Second)
	defer iptal()
	ben := u.ID()
	cevap, err := c.Selam(ctx, &kumepb.SelamIstek{Gonderen: ben, Mesaj: fmt.Sprintf("merhaba, ben dugum-%d", ben)})
	if err != nil {
		logf("selam gönderilemedi → dugum-%d: %v", x.Id, err)
		return
	}
	logf("selam gönderildi → dugum-%d, cevap: %q", x.Id, cevap.Mesaj)
}

// Uyeler, bilinen son üye listesinin bir kopyasını döndürmektedir.
func (u *Uyelik) Uyeler() []*kumepb.Uye {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]*kumepb.Uye(nil), u.uyeler...)
}

// DugumIstemcisi, verilen adresteki düğümle konuşmak için bir gRPC istemcisi
// döndürmektedir. Bağlantılar adres başına bir kez kurulup saklanmaktadır.
func (u *Uyelik) DugumIstemcisi(adres string) (kumepb.DugumClient, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	conn, ok := u.baglanti[adres]
	if !ok {
		var err error
		conn, err = grpc.NewClient(adres, BaglantiAyarlari...)
		if err != nil {
			return nil, err
		}
		u.baglanti[adres] = conn
	}
	return kumepb.NewDugumClient(conn), nil
}

// BaglantiAyarlari, gRPC istemci bağlantılarının ayarlarıdır. Bağlantı koptuğunda
// gRPC yeniden bağlanmayı giderek artan aralıklarla (varsayılan en fazla 2 dakika)
// denemektedir; kümede düğümler sık sık öldürülüp başlatıldığı için bu aralık
// en fazla 1 saniye ile sınırlanmıştır.
var BaglantiAyarlari = []grpc.DialOption{
	grpc.WithTransportCredentials(insecure.NewCredentials()),
	grpc.WithDisableServiceConfig(), // DNS'te _grpc_config TXT kaydı aranmasın
	grpc.WithConnectParams(grpc.ConnectParams{
		Backoff:           backoff.Config{BaseDelay: 100 * time.Millisecond, Multiplier: 1.6, Jitter: 0.2, MaxDelay: time.Second},
		MinConnectTimeout: time.Second,
	}),
}

func logf(bicim string, a ...any) { log.Printf(bicim, a...) }
