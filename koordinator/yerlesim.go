package koordinator

import (
	"context"         // Context, WithTimeout
	"encoding/binary" // LittleEndian
	"errors"          // New
	"fmt"             // Fprintln
	"hash/crc32"      // ChecksumIEEE
	"hash/fnv"        // New64a
	"os"              // ReadFile, Create, Rename
	"path/filepath"   // Join
	"strconv"         // ParseUint
	"strings"         // Fields
	"sync"            // Mutex, WaitGroup
	"time"            // Second

	"vektordeposu/kumepb" // KaydetIstek, GetirIstek, AraIstek
	"vektordeposu/vektor" // Sonuc, EnIyiK
)

// Yerlesim, kayıtların hangi düğümlerde saklanacağına karar veren ve kayıtları
// o düğümlerden geri toplayan katmandır. İstemci sunucusu (sunucu.go) yalnızca
// bu arayüzü kullanmaktadır; kume.conf'taki YERLESIM değeriyle seçilmektedir:
//
//	YERLESIM=basit   BasitYerlesim (basit_yerlesim.go): hazır, geçici
//	YERLESIM=shard   ShardYerlesim (aşağıda): ★ sizin yazacağınız
type Yerlesim interface {
	// Ekle, kaydı R düğüme yazmaktadır. nil döndüyse kayıt R düğümde fsync ile
	// yazılmış ve katalog da diske fsync ile yazılmıştır ("OK bir sözdür").
	// Hatalar: ErrVar, ErrYetersizKopya.
	Ekle(ctx context.Context, id uint64, metin string, v []byte) error

	// Getir, kaydın metnini kopyaların bulunduğu düğümlerden okumaktadır.
	// Hatalar: ErrBulunamadi (katalogda yok), ErrErisilemez (bütün kopyalar ölü).
	Getir(ctx context.Context, id uint64) (string, error)

	// Sor, soru vektörüne en yakın k kaydı bulmaktadır. cevapVeren/sorgulanan,
	// istemciye "RESULTS n 4/5" biçiminde bildirilmektedir.
	Sor(ctx context.Context, v []byte, k int) (sonuclar []vektor.Sonuc, cevapVeren, sorgulanan int, err error)

	// Toplam, katalogdaki kayıt sayısıdır (STATS çıktısının TOPLAM satırı).
	Toplam() int
}

var (
	ErrVar           = errors.New("VAR")
	ErrYetersizKopya = errors.New("YETERSIZ_KOPYA")
	ErrBulunamadi    = errors.New("NOT_FOUND")
	ErrErisilemez    = errors.New("ERISILEMEZ")
	ErrYapilmadi     = errors.New("henüz yazılmadı")
)

// ShardYerlesim: kayıtlar shardSayisi shard'a bölünür, her shard R düğümde tutulur.

// 120; 2, 3, 4, 5, 6 ve 8 düğüme tam bölünür.
const shardSayisi = 120

type ShardYerlesim struct {
	kume    *Kume
	kopya   int    // R
	veri    string // koordinatörün veri klasörü
	katalog Katalog

	mu        sync.Mutex      // harita ve isleniyor'u korur; gRPC sırasında tutulmaz
	harita    []uint32        // haritayı oluşturan düğümlerin id'leri
	isleniyor map[uint64]bool // şu anda eklenmekte olan id'ler
}

// YeniShardYerlesim, katalogu ve shard haritasını diskten yükler.
func YeniShardYerlesim(kume *Kume, kopya int, veri string) (*ShardYerlesim, error) {
	k, err := AcKatalog(veri)
	if err != nil {
		return nil, err
	}
	y := &ShardYerlesim{kume: kume, kopya: kopya, veri: veri, katalog: k, isleniyor: map[uint64]bool{}}
	b, err := os.ReadFile(filepath.Join(veri, "shard.harita"))
	if errors.Is(err, os.ErrNotExist) {
		return y, nil
	}
	if err != nil {
		return nil, err
	}
	for _, s := range strings.Fields(string(b)) {
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return nil, err
		}
		y.harita = append(y.harita, uint32(n))
	}
	return y, nil
}

func shard(id uint64) int {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], id)
	h := fnv.New64a()
	h.Write(b[:])
	return int(h.Sum64() % shardSayisi)
}

// haritayiKaydet: geçici dosya → fsync → rename → klasör fsync.
func (y *ShardYerlesim) haritayiKaydet(h []uint32) error {
	yol := filepath.Join(y.veri, "shard.harita")
	f, err := os.Create(yol + ".tmp")
	if err != nil {
		return err
	}
	defer f.Close()
	for _, id := range h {
		if _, err := fmt.Fprintln(f, id); err != nil {
			return err
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := os.Rename(yol+".tmp", yol); err != nil {
		return err
	}
	d, err := os.Open(y.veri)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// adaylar: önce shard'ın canlı düğümleri, sonra diğer canlı düğümler (yedek).
func (y *ShardYerlesim) adaylar(id uint64) ([]uint32, error) {
	canlilar := y.kume.CanliUyeler()

	y.mu.Lock()
	defer y.mu.Unlock()
	if y.harita == nil {
		if len(canlilar) < y.kopya {
			return nil, ErrYetersizKopya
		}
		var h []uint32
		for _, u := range canlilar {
			h = append(h, u.ID)
		}
		if err := y.haritayiKaydet(h); err != nil {
			return nil, err
		}
		y.harita = h
	}

	canli := map[uint32]bool{}
	for _, u := range canlilar {
		canli[u.ID] = true
	}
	var a []uint32
	eklendi := map[uint32]bool{}
	ekle := func(d uint32) {
		if canli[d] && !eklendi[d] {
			a = append(a, d)
			eklendi[d] = true
		}
	}
	s, n := shard(id), len(y.harita)
	for i := 0; i < n; i++ { // ilk R tanesi shard'ın asıl düğümleri
		ekle(y.harita[(s+i)%n])
	}
	for i := range canlilar { // haritadan sonra katılanlar yedek olur
		ekle(canlilar[(s+i)%len(canlilar)].ID)
	}
	return a, nil
}

func (y *ShardYerlesim) kaydetBir(ctx context.Context, dugum uint32, istek *kumepb.KaydetIstek) error {
	c, err := y.kume.Istemci(dugum)
	if err != nil {
		return err
	}
	ctx, iptal := context.WithTimeout(ctx, 3*time.Second)
	defer iptal()
	_, err = c.Kaydet(ctx, istek)
	return err
}

func (y *ShardYerlesim) Ekle(ctx context.Context, id uint64, metin string, v []byte) error {
	// 1. id'yi ayır: aynı id için eşzamanlı iki ADD'den biri VAR alır.
	y.mu.Lock()
	_, var_ := y.katalog.Bul(id)
	if var_ || y.isleniyor[id] {
		y.mu.Unlock()
		return ErrVar
	}
	y.isleniyor[id] = true
	y.mu.Unlock()
	defer func() {
		y.mu.Lock()
		delete(y.isleniyor, id)
		y.mu.Unlock()
	}()

	// 2. aday düğümler
	adaylar, err := y.adaylar(id)
	if err != nil {
		return err
	}

	// 3. R düğüme paralel yaz; başarısız olanın yerine sıradakini dene.
	type cevap struct {
		dugum uint32
		err   error
	}
	cevaplar := make(chan cevap, len(adaylar))
	istek := &kumepb.KaydetIstek{Id: id, Metin: metin, Vektor: v}
	sira, bekleyen := 0, 0
	baslat := func() {
		if sira >= len(adaylar) {
			return
		}
		d := adaylar[sira]
		sira++
		bekleyen++
		go func() { cevaplar <- cevap{d, y.kaydetBir(ctx, d, istek)} }()
	}
	for i := 0; i < y.kopya; i++ {
		baslat()
	}
	var onay []uint32
	for bekleyen > 0 {
		c := <-cevaplar
		bekleyen--
		if c.err == nil {
			onay = append(onay, c.dugum)
		} else {
			baslat()
		}
	}
	if len(onay) < y.kopya {
		return ErrYetersizKopya
	}

	// 4. katalog fsync edilmeden OK denmez.
	return y.katalog.Ekle(id, Kayit{Dugumler: onay, CRC: crc32.ChecksumIEEE([]byte(metin))})
}

func (y *ShardYerlesim) Getir(ctx context.Context, id uint64) (string, error) {
	k, ok := y.katalog.Bul(id)
	if !ok {
		return "", ErrBulunamadi
	}
	// canlı kopyalar öne
	var canli, olu []uint32
	for _, d := range k.Dugumler {
		if u, ok := y.kume.Uye(d); ok && u.Canli {
			canli = append(canli, d)
		} else {
			olu = append(olu, d)
		}
	}
	for _, d := range append(canli, olu...) {
		c, err := y.kume.Istemci(d)
		if err != nil {
			continue
		}
		cctx, iptal := context.WithTimeout(ctx, time.Second)
		g, err := c.Getir(cctx, &kumepb.GetirIstek{Id: id})
		iptal()
		if err == nil && g.Bulundu && crc32.ChecksumIEEE([]byte(g.Metin)) == k.CRC {
			return g.Metin, nil
		}
	}
	return "", ErrErisilemez
}

func (y *ShardYerlesim) Sor(ctx context.Context, v []byte, k int) ([]vektor.Sonuc, int, int, error) {
	canlilar := y.kume.CanliUyeler()
	// Katalogda olmayanlar atılacağı için biraz fazla istenir (düğüm en çok 100 kabul eder).
	istek := &kumepb.AraIstek{Vektor: v, K: uint32(min(100, k+10))}

	var mu sync.Mutex
	var wg sync.WaitGroup
	cevapVeren := 0
	gorulen := map[uint64]bool{}
	var hepsi []vektor.Sonuc

	for _, u := range canlilar {
		wg.Add(1)
		go func(dugum uint32) {
			defer wg.Done()
			c, err := y.kume.Istemci(dugum)
			if err != nil {
				return
			}
			cctx, iptal := context.WithTimeout(ctx, 2*time.Second)
			defer iptal()
			a, err := c.Ara(cctx, istek)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			cevapVeren++
			for _, s := range a.Sonuclar {
				kayit, ok := y.katalog.Bul(s.Id)
				if !ok || gorulen[s.Id] || crc32.ChecksumIEEE([]byte(s.Metin)) != kayit.CRC {
					continue
				}
				gorulen[s.Id] = true
				hepsi = append(hepsi, vektor.Sonuc{ID: s.Id, Skor: s.Skor, Metin: s.Metin})
			}
		}(u.ID)
	}
	wg.Wait()
	return vektor.EnIyiK(hepsi, k), cevapVeren, len(canlilar), nil
}

func (y *ShardYerlesim) Toplam() int { return y.katalog.Sayi() }
