package koordinator

import (
	"context"       // Context
	"fmt"           // Sprintf, Fprintf, Sscanf
	"log"           // Printf, Print
	"os"            // ReadFile, WriteFile, Rename, MkdirAll
	"path/filepath" // Join
	"sort"          // Slice
	"strings"       // Split, Builder
	"sync"          // Mutex
	"time"          // Now, Since, Second, Ticker

	"google.golang.org/grpc" // NewClient, ClientConn

	"vektordeposu/dugum"  // BaglantiAyarlari
	"vektordeposu/kumepb" // KoordinatorServer, DugumClient, Uye
)

// Kalp atışı süreleri (ödev dokümanı, "Küme üyeliği").
const (
	KalpAtisiAraligi = 2 * time.Second
	OluSayilmaSuresi = 6 * time.Second
)

// Uye, koordinatörün bir düğüm hakkında bildiklerinin anlık kopyasıdır.
type Uye struct {
	ID          uint32
	Adres       string
	Canli       bool
	KayitSayisi uint64
}

type uyeKaydi struct {
	Uye
	sonGorulme time.Time
}

// Kume, kumepb.KoordinatorServer arayüzünü gerçekleştirmektedir: düğümler
// Katil ile kümeye girmekte, KalpAtisi ile canlı olduklarını bildirmektedir.
// 6 saniye kalp atışı gelmeyen düğüm OLU sayılmaktadır; kalp atışı yeniden
// gelirse CANLI olmaktadır.
//
// Düğüm kimlikleri (id → adres) uyeler.txt dosyasında saklanmaktadır; böylece
// koordinatör yeniden başladığında aynı kimlikleri tanımaktadır.
type Kume struct {
	kumepb.UnimplementedKoordinatorServer

	mu       sync.Mutex
	uyeler   map[uint32]*uyeKaydi
	sonraki  uint32
	dosya    string
	baglanti map[string]*grpc.ClientConn
}

func YeniKume(klasor string) (*Kume, error) {
	if err := os.MkdirAll(klasor, 0o755); err != nil {
		return nil, err
	}
	k := &Kume{uyeler: map[uint32]*uyeKaydi{}, sonraki: 1, dosya: filepath.Join(klasor, "uyeler.txt"),
		baglanti: map[string]*grpc.ClientConn{}}
	if b, err := os.ReadFile(k.dosya); err == nil {
		for _, satir := range strings.Split(string(b), "\n") {
			var id uint32
			var adres string
			if n, _ := fmt.Sscanf(satir, "%d %s", &id, &adres); n == 2 {
				k.uyeler[id] = &uyeKaydi{Uye: Uye{ID: id, Adres: adres}} // kalp atışı gelene kadar OLU
				if id >= k.sonraki {
					k.sonraki = id + 1
				}
			}
		}
		log.Printf("%d düğüm kimliği %s dosyasından yüklendi (kalp atışı gelene kadar OLU)", len(k.uyeler), k.dosya)
	}
	go k.gozcu()
	return k, nil
}

func (k *Kume) Katil(ctx context.Context, r *kumepb.KatilIstek) (*kumepb.KatilCevap, error) {
	k.mu.Lock()
	id := r.DugumId
	if id == 0 {
		id = k.sonraki
		k.sonraki++
	} else if id >= k.sonraki {
		k.sonraki = id + 1
	}
	u, eski := k.uyeler[id]
	if eski && u.Canli && u.Adres != r.Adres {
		// Bu kimlik başka bir adresteki canlı bir düğümde (ör. laboratuvarda iki
		// makinede de "dugum-1" adlı konteyner var). Yeni bir kimlik verilmektedir.
		log.Printf("dugum-%d kimliği %s adresinde kullanımda; %s için yeni kimlik veriliyor", id, u.Adres, r.Adres)
		id = k.sonraki
		k.sonraki++
		u, eski = nil, false
	}
	if !eski {
		u = &uyeKaydi{Uye: Uye{ID: id}}
		k.uyeler[id] = u
	}
	u.Adres, u.Canli, u.sonGorulme = r.Adres, true, time.Now()
	err := k.kaydet()
	k.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if eski {
		log.Printf("dugum-%d kümeye yeniden katıldı (%s)", id, r.Adres)
	} else {
		log.Printf("dugum-%d kümeye katıldı (%s)", id, r.Adres)
	}
	k.tabloBas()
	return &kumepb.KatilCevap{DugumId: id, Uyeler: k.pbListe()}, nil
}

func (k *Kume) KalpAtisi(ctx context.Context, r *kumepb.KalpAtisiIstek) (*kumepb.KalpAtisiCevap, error) {
	k.mu.Lock()
	u, ok := k.uyeler[r.DugumId]
	if !ok {
		k.mu.Unlock()
		return &kumepb.KalpAtisiCevap{YenidenKatil: true}, nil
	}
	geriDondu := !u.Canli
	u.Canli, u.sonGorulme, u.KayitSayisi = true, time.Now(), r.KayitSayisi
	k.mu.Unlock()
	if geriDondu {
		log.Printf("dugum-%d CANLI (kalp atışı yeniden geldi)", r.DugumId)
		k.tabloBas()
	}
	return &kumepb.KalpAtisiCevap{Uyeler: k.pbListe()}, nil
}

// gozcu, son kalp atışının üzerinden 6 saniye geçen düğümleri OLU saymaktadır.
func (k *Kume) gozcu() {
	for range time.Tick(500 * time.Millisecond) {
		var olenler []uint32
		k.mu.Lock()
		for _, u := range k.uyeler {
			if u.Canli && time.Since(u.sonGorulme) > OluSayilmaSuresi {
				u.Canli = false
				olenler = append(olenler, u.ID)
			}
		}
		k.mu.Unlock()
		for _, id := range olenler {
			log.Printf("dugum-%d OLU (%v boyunca kalp atışı gelmedi)", id, OluSayilmaSuresi)
		}
		if len(olenler) > 0 {
			k.tabloBas()
		}
	}
}

// kaydet, kimlik tablosunu geçici dosyaya yazıp rename ile yerine koymaktadır.
// k.mu tutulurken çağrılmalıdır.
func (k *Kume) kaydet() error {
	var b strings.Builder
	for _, u := range k.liste() {
		fmt.Fprintf(&b, "%d %s\n", u.ID, u.Adres)
	}
	gecici := k.dosya + ".tmp"
	if err := os.WriteFile(gecici, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(gecici, k.dosya)
}

// liste, üyeleri id sırasıyla döndürmektedir. k.mu tutulurken çağrılmalıdır.
func (k *Kume) liste() []Uye {
	l := make([]Uye, 0, len(k.uyeler))
	for _, u := range k.uyeler {
		l = append(l, u.Uye)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	return l
}

// Uyeler, bütün üyeleri (CANLI ve OLU) id sırasıyla döndürmektedir.
func (k *Kume) Uyeler() []Uye {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.liste()
}

// CanliUyeler, yalnızca CANLI üyeleri id sırasıyla döndürmektedir.
func (k *Kume) CanliUyeler() []Uye {
	var c []Uye
	for _, u := range k.Uyeler() {
		if u.Canli {
			c = append(c, u)
		}
	}
	return c
}

// Uye, verilen id'deki üyeyi döndürmektedir.
func (k *Kume) Uye(id uint32) (Uye, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	u, ok := k.uyeler[id]
	if !ok {
		return Uye{}, false
	}
	return u.Uye, true
}

// Istemci, düğümle konuşmak için bir gRPC istemcisi döndürmektedir. Bağlantılar
// adres başına bir kez kurulup saklanmaktadır. Bağlantı tembeldir: düğüm ölü
// olsa bile hata ilk RPC'de (zaman aşımıyla) alınmaktadır.
//
//	c, err := kume.Istemci(u.ID)
//	ctx, iptal := context.WithTimeout(ctx, 3*time.Second)
//	defer iptal()
//	_, err = c.Kaydet(ctx, &kumepb.KaydetIstek{Id: id, Metin: metin, Vektor: v})
func (k *Kume) Istemci(id uint32) (kumepb.DugumClient, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	u, ok := k.uyeler[id]
	if !ok {
		return nil, fmt.Errorf("dugum-%d bilinmiyor", id)
	}
	conn, ok := k.baglanti[u.Adres]
	if !ok {
		var err error
		conn, err = grpc.NewClient(u.Adres, dugum.BaglantiAyarlari...)
		if err != nil {
			return nil, err
		}
		k.baglanti[u.Adres] = conn
	}
	return kumepb.NewDugumClient(conn), nil
}

func (k *Kume) pbListe() []*kumepb.Uye {
	var l []*kumepb.Uye
	for _, u := range k.Uyeler() {
		l = append(l, &kumepb.Uye{Id: u.ID, Adres: u.Adres, Canli: u.Canli, KayitSayisi: u.KayitSayisi})
	}
	return l
}

func (k *Kume) tabloBas() {
	l := k.Uyeler()
	canli := 0
	for _, u := range l {
		if u.Canli {
			canli++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\nÜyeler {canlı: %d, toplam: %d} [\n", canli, len(l))
	for _, u := range l {
		durum := "CANLI"
		if !u.Canli {
			durum = "OLU"
		}
		fmt.Fprintf(&b, "\tÜye %-21s dugum-%-3d %s\n", u.Adres, u.ID, durum)
	}
	b.WriteString("]\n")
	log.Print(b.String())
}
