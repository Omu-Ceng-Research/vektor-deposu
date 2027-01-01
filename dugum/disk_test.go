package dugum

import (
	"encoding/binary" // LittleEndian
	"fmt"             // Sprintf
	"hash/crc32"      // ChecksumIEEE
	"math"            // Sqrt
	"math/rand/v2"    // New, NewPCG
	"os"              // ReadFile
	"path/filepath"   // Join
	"reflect"         // DeepEqual
	"sync"            // WaitGroup
	"testing"         // T

	"vektordeposu/vektor" // Kodla, Boyut, IcCarpim
)

// ornekVektor, tohuma göre hep aynı olan birim uzunlukta bir vektör üretmektedir.
func ornekVektor(tohum uint64) []float32 {
	r := rand.New(rand.NewPCG(tohum, 7))
	v := make([]float32, vektor.Boyut)
	var kare float64
	for i := range v {
		v[i] = float32(r.NormFloat64())
		kare += float64(v[i]) * float64(v[i])
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(kare))
	}
	return v
}

func ornekMetin(id uint64) string { return fmt.Sprintf("%d numaralı şarkı", id) }

func kaydet(t *testing.T, d Depo, id uint64) {
	t.Helper()
	if err := d.Kaydet(id, ornekMetin(id), vektor.Kodla(ornekVektor(id))); err != nil {
		t.Fatalf("Kaydet(%d): %v", id, err)
	}
}

func bosDepo(t *testing.T) (*DiskDepo, string) {
	t.Helper()
	klasor := t.TempDir()
	d, err := AcDiskDepo(klasor)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Kapat() })
	return d, klasor
}

// Dosyalar ödevdeki bayt düzeninde mi, kayıt geri okunuyor mu?
func TestKaydetGetirVeBicim(t *testing.T) {
	d, klasor := bosDepo(t)
	kaydet(t, d, 42)
	if m, ok, err := d.Getir(42); m != ornekMetin(42) || !ok || err != nil {
		t.Fatalf("Getir(42) = %q %v %v", m, ok, err)
	}
	if _, ok, err := d.Getir(43); ok || err != nil {
		t.Fatalf("Getir(43) = %v %v; kayıt olmamalıydı", ok, err)
	}
	metin := ornekMetin(42)
	beklenen := binary.LittleEndian.AppendUint64(nil, 42)
	beklenen = binary.LittleEndian.AppendUint32(beklenen, uint32(len(metin)))
	beklenen = binary.LittleEndian.AppendUint32(beklenen, crc32.ChecksumIEEE([]byte(metin)))
	beklenen = append(beklenen, metin...)
	if b, _ := os.ReadFile(filepath.Join(klasor, "metin.dat")); !reflect.DeepEqual(b, beklenen) {
		t.Errorf("metin.dat = %x\nbeklenen    %x", b, beklenen)
	}
	beklenen = binary.LittleEndian.AppendUint64(nil, 42)
	beklenen = append(beklenen, vektor.Kodla(ornekVektor(42))...)
	if b, _ := os.ReadFile(filepath.Join(klasor, "vektor.dat")); !reflect.DeepEqual(b, beklenen) {
		t.Error("vektor.dat beklenen biçimde değil")
	}
}

// Aynı id ikinci kez gelirse nil dönmeli, dosyalara yazılmamalı, ilk metin kalmalı.
func TestAyniID(t *testing.T) {
	d, klasor := bosDepo(t)
	kaydet(t, d, 1)
	kaydet(t, d, 1)
	if err := d.Kaydet(1, "başka metin", vektor.Kodla(ornekVektor(2))); err != nil {
		t.Errorf("ikinci Kaydet hatası: %v", err)
	}
	if m, _, _ := d.Getir(1); m != ornekMetin(1) || d.Sayi() != 1 {
		t.Errorf("eski kayıt değişmiş: %q, sayı %d", m, d.Sayi())
	}
	if b, _ := os.ReadFile(filepath.Join(klasor, "vektor.dat")); len(b) != vektorKayit {
		t.Errorf("vektor.dat %d bayt, tek kayıt olmalıydı", len(b))
	}
}

func TestGecersizKayit(t *testing.T) {
	d, _ := bosDepo(t)
	v := vektor.Kodla(ornekVektor(1))
	if d.Kaydet(1, "", v) == nil || d.Kaydet(1, string(make([]byte, 4097)), v) == nil || d.Kaydet(1, "a", v[:10]) == nil {
		t.Error("geçersiz kayıt kabul edildi")
	}
	if d.Sayi() != 0 {
		t.Errorf("sayı = %d", d.Sayi())
	}
}

// Ara, hazır BellekDepo ile aynı sonucu vermeli. İlk alan 4 kayıtlık olduğu için
// 3000 kayıt boyunca mmap alanı birçok kez büyümektedir.
func TestAraVeBuyume(t *testing.T) {
	eski := ilkEsleme
	ilkEsleme = 4 * vektorKayit
	defer func() { ilkEsleme = eski }()
	d, _ := bosDepo(t)
	d.fsyncYok = true // test kısa sürsün
	b := YeniBellekDepo()
	if s, err := d.Ara(ornekVektor(1), 10); len(s) != 0 || err != nil {
		t.Fatalf("boş depoda Ara = %v %v", s, err)
	}
	for id := uint64(0); id < 3000; id++ {
		kaydet(t, d, id)
		kaydet(t, b, id)
	}
	if len(d.eskiler) == 0 {
		t.Error("mmap alanı hiç büyümedi")
	}
	for _, k := range []int{1, 10, 100} {
		for q := uint64(5000); q < 5010; q++ {
			s1, err := d.Ara(ornekVektor(q), k)
			if err != nil {
				t.Fatal(err)
			}
			s2, _ := b.Ara(ornekVektor(q), k)
			if !reflect.DeepEqual(s1, s2) {
				t.Fatalf("k=%d sorgu=%d: sonuçlar farklı", k, q)
			}
		}
	}
}

// Kaydet sürerken Ara ve Getir çağrılmaktadır. -race ile de çalıştırınız.
func TestEszamanli(t *testing.T) {
	eski := ilkEsleme
	ilkEsleme = 4 * vektorKayit
	defer func() { ilkEsleme = eski }()
	d, _ := bosDepo(t)
	d.fsyncYok = true
	var wg sync.WaitGroup
	for w := uint64(0); w < 4; w++ {
		wg.Add(2)
		go func() { // yazan: kendi yazdığını hemen bulabilmeli
			defer wg.Done()
			for i := uint64(0); i < 200; i++ {
				id := w*1000 + i
				if err := d.Kaydet(id, ornekMetin(id), vektor.Kodla(ornekVektor(id))); err != nil {
					t.Error(err)
					return
				}
				s, err := d.Ara(ornekVektor(id), 1)
				if err != nil || len(s) != 1 || s[0].ID != id || s[0].Metin != ornekMetin(id) {
					t.Errorf("Ara(%d) = %v %v", id, s, err)
					return
				}
			}
		}()
		go func() { // aynı id'yi herkes yazıyor: bir kez kaydedilmeli
			defer wg.Done()
			for i := uint64(9000); i < 9100; i++ {
				if err := d.Kaydet(i, ornekMetin(i), vektor.Kodla(ornekVektor(i))); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if d.Sayi() != 4*200+100 {
		t.Errorf("sayı = %d, beklenen 900", d.Sayi())
	}
}

// vektor.dat'a yazılamazsa kayıt görünmemeli ve sonraki yazmalar reddedilmeli.
func TestYazmaHatasi(t *testing.T) {
	d, _ := bosDepo(t)
	kaydet(t, d, 1)
	d.vektor.Close() // yazma hatası taklidi
	if d.Kaydet(2, ornekMetin(2), vektor.Kodla(ornekVektor(2))) == nil {
		t.Fatal("yazma hatası bildirilmedi")
	}
	boy := d.metinSon
	if d.Kaydet(3, ornekMetin(3), vektor.Kodla(ornekVektor(3))) == nil {
		t.Error("hatadan sonraki yazma kabul edildi")
	}
	if _, ok, _ := d.Getir(2); ok || d.Sayi() != 1 || d.metinSon != boy {
		t.Error("yarım kayıt görünüyor")
	}
	if m, ok, err := d.Getir(1); m != ornekMetin(1) || !ok || err != nil {
		t.Error("eski kayıt okunamıyor")
	}
}
