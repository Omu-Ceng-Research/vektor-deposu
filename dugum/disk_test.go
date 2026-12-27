package dugum

// DiskDepo'nun küme açmadan denenebilen testleri.
//
//	go test ./dugum -run Disk -v

import (
	"encoding/binary" // LittleEndian
	"hash/crc32"      // ChecksumIEEE
	"os"              // ReadFile, Stat
	"path/filepath"   // Join
	"sync"            // WaitGroup
	"testing"

	"vektordeposu/vektor" // Kodla, Boyut
)

// ornekVektor, id'ye göre değişen, deterministik bir vektör üretmektedir.
func ornekVektor(id uint64) []byte {
	f := make([]float32, vektor.Boyut)
	f[id%vektor.Boyut] = 1
	return vektor.Kodla(f)
}

func TestDiskKaydetGetir(t *testing.T) {
	klasor := t.TempDir()
	d, err := AcDiskDepo(klasor)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Kapat()

	kayitlar := map[uint64]string{
		1:  "Draven taş kuleden kırk düğümlü beyaz kuşağı çalıp kaçtı.",
		2:  "O yıllarda ülkeyi Kral Aldren yönetiyordu.",
		99: "ü", // çok baytlı tek karakter
	}
	for id, m := range kayitlar {
		if err := d.Kaydet(id, m, ornekVektor(id)); err != nil {
			t.Fatalf("Kaydet(%d): %v", id, err)
		}
	}
	for id, beklenen := range kayitlar {
		m, ok, err := d.Getir(id)
		if err != nil || !ok || m != beklenen {
			t.Errorf("Getir(%d) = %q, %v, %v; beklenen %q", id, m, ok, err, beklenen)
		}
	}
	if _, ok, err := d.Getir(12345); ok || err != nil {
		t.Errorf("olmayan id bulundu: ok=%v err=%v", ok, err)
	}
	if d.Sayi() != len(kayitlar) {
		t.Errorf("Sayi() = %d, beklenen %d", d.Sayi(), len(kayitlar))
	}
}

func TestDiskIdempotent(t *testing.T) {
	klasor := t.TempDir()
	d, err := AcDiskDepo(klasor)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Kapat()

	if err := d.Kaydet(7, "ilk", ornekVektor(7)); err != nil {
		t.Fatal(err)
	}
	// Aynı id ikinci kez (farklı metinle bile) gelirse yazılmamalı, nil dönmelidir.
	if err := d.Kaydet(7, "ikinci", ornekVektor(7)); err != nil {
		t.Fatal(err)
	}
	if m, _, _ := d.Getir(7); m != "ilk" {
		t.Errorf("Getir(7) = %q, beklenen \"ilk\"", m)
	}
	mb, _ := os.Stat(filepath.Join(klasor, "metin.dat"))
	vb, _ := os.Stat(filepath.Join(klasor, "vektor.dat"))
	if mb.Size() != metinBaslik+3 || vb.Size() != vektorKayit {
		t.Errorf("dosya boyutları %d ve %d; beklenen %d ve %d (ikinci Kaydet diske yazmış)",
			mb.Size(), vb.Size(), metinBaslik+3, vektorKayit)
	}
}

// TestDiskDosyaBicimi, diskteki baytların ödev metnindeki biçimle (5.1) aynı olduğunu
// denetlemektedir. Başka bir program (ör. T5 yükleyicisi) bu dosyaları okuyabilmelidir.
func TestDiskDosyaBicimi(t *testing.T) {
	klasor := t.TempDir()
	d, err := AcDiskDepo(klasor)
	if err != nil {
		t.Fatal(err)
	}
	metin := "Hazine taş kuledeydi."
	v := ornekVektor(42)
	if err := d.Kaydet(42, metin, v); err != nil {
		t.Fatal(err)
	}
	d.Kapat()

	m, _ := os.ReadFile(filepath.Join(klasor, "metin.dat"))
	if len(m) != metinBaslik+len(metin) {
		t.Fatalf("metin.dat %d bayt, beklenen %d", len(m), metinBaslik+len(metin))
	}
	if id := binary.LittleEndian.Uint64(m[0:8]); id != 42 {
		t.Errorf("id = %d", id)
	}
	if n := binary.LittleEndian.Uint32(m[8:12]); int(n) != len(metin) {
		t.Errorf("uzunluk = %d", n)
	}
	if c := binary.LittleEndian.Uint32(m[12:16]); c != crc32.ChecksumIEEE([]byte(metin)) {
		t.Errorf("crc yanlış")
	}
	if string(m[16:]) != metin {
		t.Errorf("metin = %q", m[16:])
	}

	vd, _ := os.ReadFile(filepath.Join(klasor, "vektor.dat"))
	if len(vd) != vektorKayit || binary.LittleEndian.Uint64(vd[0:8]) != 42 || string(vd[8:]) != string(v) {
		t.Errorf("vektor.dat biçimi yanlış (%d bayt)", len(vd))
	}
}

// TestDiskEsZamanli, aynı anda gelen Kaydet ve Getir çağrılarını denemektedir.
// go test -race ile çalıştırıldığında veri yarışı olup olmadığı da görülmektedir.
func TestDiskEsZamanli(t *testing.T) {
	d, err := AcDiskDepo(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Kapat()

	const n = 200
	var wg sync.WaitGroup
	for i := uint64(0); i < n; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := d.Kaydet(i, "kayıt", ornekVektor(i)); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			d.Getir(i) // bulunsa da bulunmasa da yarış olmamalı
		}()
	}
	wg.Wait()
	if d.Sayi() != n {
		t.Errorf("Sayi() = %d, beklenen %d", d.Sayi(), n)
	}
	for i := uint64(0); i < n; i++ {
		if m, ok, _ := d.Getir(i); !ok || m != "kayıt" {
			t.Errorf("Getir(%d) = %q, %v", i, m, ok)
		}
	}
}

// ac, depoyu açmakta ve test bitince kapatmaktadır.
func ac(t *testing.T, klasor string) *DiskDepo {
	t.Helper()
	d, err := AcDiskDepo(klasor)
	if err != nil {
		t.Fatalf("AcDiskDepo: %v", err)
	}
	t.Cleanup(func() { d.Kapat() })
	return d
}

func kaydet(t *testing.T, d *DiskDepo, id uint64, metin string) {
	t.Helper()
	if err := d.Kaydet(id, metin, ornekVektor(id)); err != nil {
		t.Fatalf("Kaydet(%d): %v", id, err)
	}
}

func bekle(t *testing.T, d *DiskDepo, id uint64, beklenen string) {
	t.Helper()
	if m, ok, err := d.Getir(id); err != nil || !ok || m != beklenen {
		t.Errorf("Getir(%d) = %q, %v, %v; beklenen %q", id, m, ok, err, beklenen)
	}
}

func dosyaBoyutu(t *testing.T, klasor, ad string) int64 {
	t.Helper()
	fi, err := os.Stat(filepath.Join(klasor, ad))
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

// Kapatıp açınca kayıtlar geri gelmeli, yeni kayıtlar da doğru yere yazılmalıdır.
func TestDiskKurtarYenidenAcma(t *testing.T) {
	klasor := t.TempDir()
	d := ac(t, klasor)
	kaydet(t, d, 16, "on altı")
	kaydet(t, d, 42, "kırk iki")
	d.Kapat()

	d = ac(t, klasor)
	kaydet(t, d, 7, "yedi")
	d.Kapat()

	d = ac(t, klasor)
	if d.Sayi() != 3 {
		t.Errorf("Sayi = %d, beklenen 3", d.Sayi())
	}
	bekle(t, d, 16, "on altı")
	bekle(t, d, 42, "kırk iki")
	bekle(t, d, 7, "yedi")
}

// Elektrik ikinci kaydın yazımı sırasında gitmiş gibi, dosyalar ikinci kaydın her
// olası baytında kesilmektedir. İlk kayıt kalmalı, ikincisi yok sayılmalı, yarım
// kuyruk dosyadan atılmalı ve ikinci kayıt yeniden eklenebilmelidir.
func TestDiskKurtarYarimKuyruk(t *testing.T) {
	kaynak := t.TempDir()
	d := ac(t, kaynak)
	kaydet(t, d, 16, "on altı")
	m1, v1 := d.metinSon, d.vektorSon
	kaydet(t, d, 42, "kırk iki")
	m2, v2 := d.metinSon, d.vektorSon
	d.Kapat()
	metinB, err := os.ReadFile(filepath.Join(kaynak, "metin.dat"))
	if err != nil {
		t.Fatal(err)
	}
	vektorB, err := os.ReadFile(filepath.Join(kaynak, "vektor.dat"))
	if err != nil {
		t.Fatal(err)
	}

	dene := func(mk, vk, beklenenMetin int64) {
		klasor := t.TempDir()
		if err := os.WriteFile(filepath.Join(klasor, "metin.dat"), metinB[:mk], 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(klasor, "vektor.dat"), vektorB[:vk], 0o644); err != nil {
			t.Fatal(err)
		}
		d := ac(t, klasor)
		if d.Sayi() != 1 {
			t.Errorf("metin %d, vektor %d bayt: Sayi = %d, beklenen 1", mk, vk, d.Sayi())
		}
		if b := dosyaBoyutu(t, klasor, "metin.dat"); b != beklenenMetin {
			t.Errorf("metin %d bayt: kurtarmadan sonra %d, beklenen %d", mk, b, beklenenMetin)
		}
		if b := dosyaBoyutu(t, klasor, "vektor.dat"); b != v1 {
			t.Errorf("vektor %d bayt: kurtarmadan sonra %d, beklenen %d", vk, b, v1)
		}
		kaydet(t, d, 42, "yeniden")
		d.Kapat()
		d = ac(t, klasor)
		bekle(t, d, 16, "on altı")
		bekle(t, d, 42, "yeniden")
		d.Kapat()
	}
	for mk := m1; mk < m2; mk++ { // metin yarım, vektör hiç yazılmamış
		dene(mk, v1, m1)
	}
	for _, vk := range []int64{v1, v1 + 1, v1 + 8, v2 - 1} { // metin tam, vektör yok ya da yarım
		dene(m2, vk, m2)
	}
}

// Boyutu tam, içeriği bozuk son kayıt CRC ile yakalanmalıdır.
func TestDiskKurtarBozukCrc(t *testing.T) {
	klasor := t.TempDir()
	d := ac(t, klasor)
	kaydet(t, d, 16, "on altı")
	m1 := d.metinSon
	kaydet(t, d, 42, "kırk iki")
	d.Kapat()

	yol := filepath.Join(klasor, "metin.dat")
	b, err := os.ReadFile(yol)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)-1] ^= 0xff
	if err := os.WriteFile(yol, b, 0o644); err != nil {
		t.Fatal(err)
	}

	d = ac(t, klasor)
	bekle(t, d, 16, "on altı")
	if _, ok, err := d.Getir(42); ok || err != nil {
		t.Errorf("Getir(42) = %v, %v; bozuk kayıt yok sayılmalıydı", ok, err)
	}
	if boy := dosyaBoyutu(t, klasor, "metin.dat"); boy != m1 {
		t.Errorf("metin.dat %d bayt, beklenen %d", boy, m1)
	}
}
