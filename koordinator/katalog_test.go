package koordinator

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func acKatalog(t *testing.T, klasor string) *Katalog {
	t.Helper()
	k, err := AcKatalog(klasor)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func dosyayaEkle(t *testing.T, yol, metin string) {
	t.Helper()
	f, err := os.OpenFile(yol, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(metin)
	f.Close()
}

// Kapatıp açınca kayıtlar ve shard haritası aynı kalmalıdır.
func TestKatalogYenidenAcilis(t *testing.T) {
	klasor := t.TempDir()
	k := acKatalog(t, klasor)
	if err := k.Yaz(17, []uint32{2, 4}); err != nil {
		t.Fatal(err)
	}
	k.ShardYaz(map[int][]uint32{5: {1, 3}})
	k.ShardYaz(map[int][]uint32{5: {1, 6}}) // sonuncusu geçerli olmalı
	k.Kapat()

	k = acKatalog(t, klasor)
	d, ok := k.Bul(17)
	if !ok || dugumleriYaz(d) != "2,4" {
		t.Fatalf("17 için 2,4 bekleniyordu, gelen: %v %v", d, ok)
	}
	if s := dugumleriYaz(k.Shardlar()[5]); s != "1,6" {
		t.Fatalf("5. shard için 1,6 bekleniyordu, gelen: %s", s)
	}
	if k.Sayi() != 1 {
		t.Fatalf("1 kayıt bekleniyordu, gelen: %d", k.Sayi())
	}
}

// Sondaki yarım satır kesilmeli, sonra yazılan kayıt düzgün okunmalıdır.
func TestKatalogYarimSatir(t *testing.T) {
	klasor := t.TempDir()
	k := acKatalog(t, klasor)
	k.Yaz(1, []uint32{1, 2})
	k.Kapat()
	dosyayaEkle(t, filepath.Join(klasor, "katalog.log"), "K 2 1,")

	k = acKatalog(t, klasor)
	if _, ok := k.Bul(2); ok {
		t.Fatal("yarım kayıt görünmemeliydi")
	}
	k.Yaz(3, []uint32{1, 3})
	k.Kapat()

	k = acKatalog(t, klasor)
	if k.Sayi() != 2 {
		t.Fatalf("1 ve 3 bekleniyordu, kayıt sayısı: %d", k.Sayi())
	}
}

// Ortadaki bozuk satır sessizce atılmamalı, dosyaya da dokunulmamalıdır.
func TestKatalogOrtadaBozukluk(t *testing.T) {
	klasor := t.TempDir()
	yol := filepath.Join(klasor, "katalog.log")
	k := acKatalog(t, klasor)
	k.Yaz(1, []uint32{1, 2})
	k.Yaz(2, []uint32{1, 2})
	k.Kapat()
	b, _ := os.ReadFile(yol)
	bozuk := strings.Replace(string(b), "K 1 1,2", "K 1 1,9", 1)
	os.WriteFile(yol, []byte(bozuk), 0o644)

	if _, err := AcKatalog(klasor); err == nil {
		t.Fatal("bozuk katalog hata vermeliydi")
	}
	if b, _ := os.ReadFile(yol); string(b) != bozuk {
		t.Fatal("hata durumunda dosya değişmemeliydi")
	}
}

// Aynı id'yi aynı anda isteyenlerden yalnızca biri alabilmelidir.
func TestKatalogAyir(t *testing.T) {
	k := acKatalog(t, t.TempDir())
	var alan atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if k.Ayir(7) {
				alan.Add(1)
			}
		}()
	}
	wg.Wait()
	if alan.Load() != 1 {
		t.Fatalf("1 kişi almalıydı, alan: %d", alan.Load())
	}
	k.Birak(7) // ADD başarısız oldu
	if !k.Ayir(7) {
		t.Fatal("bırakılan id yeniden ayrılabilmeliydi")
	}
	k.Yaz(7, []uint32{1, 2}) // ADD başarılı oldu
	k.Birak(7)
	if k.Ayir(7) {
		t.Fatal("katalogdaki id ayrılmamalıydı")
	}
}

// İlk yazma hatasından sonra bütün yazmalar reddedilmelidir.
func TestKatalogYazmaHatasi(t *testing.T) {
	k := acKatalog(t, t.TempDir())
	saglam := k.dosya
	k.dosya, _ = os.Open(os.DevNull) // salt okunur: write hata verir
	if k.Yaz(1, []uint32{1}) == nil {
		t.Fatal("hata bekleniyordu")
	}
	k.dosya = saglam // disk düzelse bile
	if k.Yaz(2, []uint32{1}) == nil {
		t.Fatal("ilk hatadan sonra yazma reddedilmeliydi")
	}
	if k.Sayi() != 0 {
		t.Fatal("yazılamayan kayıt katalogda görünmemeliydi")
	}
}
