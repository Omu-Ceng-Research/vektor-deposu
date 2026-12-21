package koordinator

import (
	"context"       // Background
	"fmt"           // Sprintf
	"os"            // ReadFile, WriteFile
	"path/filepath" // Join
	"testing"

	"vektordeposu/kumepb" // UyeOlIstek
)

// testKumesi, n düğümü kümeye kaydeder (gerçek düğüm çalışmaz; yalnızca üyelik).
func testKumesi(t *testing.T, n int) *Kume {
	t.Helper()
	k, err := YeniKume(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		uyeEkle(t, k, i)
	}
	return k
}

func uyeEkle(t *testing.T, k *Kume, i int) {
	t.Helper()
	adres := fmt.Sprintf("127.0.0.1:%d", 17100+i)
	if _, err := k.UyeOl(context.Background(), &kumepb.UyeOlIstek{Adres: adres}); err != nil {
		t.Fatal(err)
	}
}

// dagilim, 10.000 id'nin ilk R adayını (bütün düğümler canlıyken kaydın
// yazılacağı düğümler) sayar ve 6.1'deki ±%20 ölçütünü denetler.
func dagilim(t *testing.T, y *ShardYerlesim, n int, ilkId uint64) map[uint32]int {
	t.Helper()
	sayi := map[uint32]int{}
	for id := ilkId; id < ilkId+10000; id++ {
		y.mu.Lock()
		if err := y.haritaGuncelle(); err != nil {
			t.Fatal(err)
		}
		a := y.adaylar(id)
		y.mu.Unlock()
		for _, d := range a[:y.kopya] {
			sayi[d]++
		}
	}
	ort := float64(10000*y.kopya) / float64(n)
	for d, s := range sayi {
		t.Logf("dugum-%d: %d kayıt (ortalama %.0f, oran %.3f)", d, s, ort, float64(s)/ort)
		if float64(s) < 0.8*ort || float64(s) > 1.2*ort {
			t.Errorf("dugum-%d: %d kayıt, ölçüt [%.0f, %.0f]", d, s, 0.8*ort, 1.2*ort)
		}
	}
	if len(sayi) != n {
		t.Errorf("%d düğümden yalnızca %d tanesi kayıt aldı", n, len(sayi))
	}
	return sayi
}

func TestYukDengesi(t *testing.T) {
	for _, n := range []int{3, 4, 5, 8} {
		t.Run(fmt.Sprintf("%d_dugum", n), func(t *testing.T) {
			k := testKumesi(t, n)
			y, err := YeniShardYerlesim(k, 2, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dagilim(t, y, n, 1)
		})
	}
}

// Sonradan katılan düğüm, yeni kayıtlarda payını almalıdır.
func TestSonradanKatilanDugum(t *testing.T) {
	k := testKumesi(t, 4)
	y, err := YeniShardYerlesim(k, 2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dagilim(t, y, 4, 1)
	uyeEkle(t, k, 4)
	dagilim(t, y, 5, 100000)
}

// Shard haritası ve katalog, yeniden açılışta aynı yüklenmelidir; sondaki yarım
// kayıt kesilmelidir.
func TestKatalogKurtarma(t *testing.T) {
	klasor := t.TempDir()
	k := testKumesi(t, 5)
	y, err := YeniShardYerlesim(k, 2, klasor)
	if err != nil {
		t.Fatal(err)
	}
	y.mu.Lock()
	if err := y.haritaGuncelle(); err != nil {
		t.Fatal(err)
	}
	harita := y.harita
	y.mu.Unlock()
	for id := uint64(1); id <= 100; id++ {
		if err := y.dosya.yaz(katalogKaydi(id, []uint32{1, 2})); err != nil {
			t.Fatal(err)
		}
	}
	y.dosya.Kapat()

	// kill -9 benzetimi: son kaydın yarısı yazılmış.
	yol := filepath.Join(klasor, "katalog.log")
	b, _ := os.ReadFile(yol)
	yarim := katalogKaydi(101, []uint32{3, 4})
	os.WriteFile(yol, append(b, yarim[:7]...), 0o644)

	y2, err := YeniShardYerlesim(k, 2, klasor)
	if err != nil {
		t.Fatal(err)
	}
	if y2.Toplam() != 100 {
		t.Errorf("Toplam = %d, 100 bekleniyordu", y2.Toplam())
	}
	if _, ok := y2.katalog[101]; ok {
		t.Error("yarım kayıt katalogda görünüyor")
	}
	for s := range ShardSayisi {
		if fmt.Sprint(y2.harita[s]) != fmt.Sprint(harita[s]) {
			t.Fatalf("shard %d: %v, %v bekleniyordu", s, y2.harita[s], harita[s])
		}
	}
	if b2, _ := os.ReadFile(yol); len(b2) != len(b) {
		t.Errorf("dosya %d bayt, %d bekleniyordu (yarım kayıt kesilmedi)", len(b2), len(b))
	}
	// Kesilen yerden sonra yeni kayıt eklenebilmeli.
	if err := y2.dosya.yaz(katalogKaydi(102, []uint32{3, 4})); err != nil {
		t.Fatal(err)
	}
	y2.dosya.Kapat()
	y3, err := YeniShardYerlesim(k, 2, klasor)
	if err != nil {
		t.Fatal(err)
	}
	if y3.Toplam() != 101 {
		t.Errorf("Toplam = %d, 101 bekleniyordu", y3.Toplam())
	}
	y3.dosya.Kapat()
}
