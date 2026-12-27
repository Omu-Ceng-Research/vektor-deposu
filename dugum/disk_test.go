package dugum_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"vektordeposu/dugum"
	"vektordeposu/vektor"
)

func depoAc(t *testing.T, dizin string) (*dugum.DiskDepo, func()) {
	t.Helper()
	d, err := dugum.AcDiskDepo(dizin)
	if err != nil {
		t.Fatal(err)
	}
	kapat := sync.OnceFunc(func() {
		if err := d.Kapat(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(kapat)
	return d, kapat
}

func kaydet(t *testing.T, d *dugum.DiskDepo, id uint64, metin string) {
	t.Helper()
	if err := d.Kaydet(id, metin, make([]byte, vektor.Bayt)); err != nil {
		t.Fatalf("Kaydet(%d): %v", id, err)
	}
}

func metniDogrula(t *testing.T, d *dugum.DiskDepo, id uint64, beklenen string) {
	t.Helper()
	m, bulundu, err := d.Getir(id)
	if err != nil || !bulundu || m != beklenen {
		t.Errorf("Getir(%d) = (%q, %t, %v), beklenen metin %q", id, m, bulundu, err, beklenen)
	}
}

func oku(t *testing.T, yol string) []byte {
	t.Helper()
	b, err := os.ReadFile(yol)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestKaydetGetir(t *testing.T) {
	d, _ := depoAc(t, t.TempDir())
	kaydet(t, d, 42, "İğde ağacı")
	metniDogrula(t, d, 42, "İğde ağacı")
}

func TestAyniIDTekrarYazilmaz(t *testing.T) {
	dizin := t.TempDir()
	d, _ := depoAc(t, dizin)
	kaydet(t, d, 7, "ilk")
	m := filepath.Join(dizin, "metin.dat")
	v := filepath.Join(dizin, "vektor.dat")
	ilkMetin, ilkVektor := oku(t, m), oku(t, v)
	if err := d.Kaydet(7, "ikinci", bytes.Repeat([]byte{1}, vektor.Bayt)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ilkMetin, oku(t, m)) || !bytes.Equal(ilkVektor, oku(t, v)) {
		t.Error("Aynı ID için dosya içeriği değişti")
	}
	if d.Sayi() != 1 {
		t.Errorf("Kayıt sayısı %d, beklenen 1", d.Sayi())
	}
	metniDogrula(t, d, 7, "ilk")
}

func TestYenidenAcma(t *testing.T) {
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	kaydet(t, d, 91, "birinci kayıt")
	kaydet(t, d, 3, "ikinci")
	kapat()

	d, _ = depoAc(t, dizin)
	if d.Sayi() != 2 {
		t.Errorf("Kayıt sayısı %d, beklenen 2", d.Sayi())
	}
	metniDogrula(t, d, 91, "birinci kayıt")
	metniDogrula(t, d, 3, "ikinci")
}

func TestYarimMetinKesilir(t *testing.T) {
	yarimKayitDene(t, "metin.dat", 10)
}

func TestYarimVektorKesilir(t *testing.T) {
	yarimKayitDene(t, "vektor.dat", 8+vektor.Bayt/2)
}

func yarimKayitDene(t *testing.T, ad string, uzunluk int) {
	t.Helper()
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	kaydet(t, d, 1, "sağlam")
	kapat()

	yol := filepath.Join(dizin, ad)
	once := oku(t, yol)
	f, err := os.OpenFile(yol, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	yarim := make([]byte, uzunluk)
	yarim[0] = 2 // Little-endian ID, sonraki kayıt.
	_, err = f.Write(yarim)
	if hata := f.Close(); hata != nil {
		t.Fatal(hata)
	}
	if err != nil {
		t.Fatal(err)
	}

	d, _ = depoAc(t, dizin)
	if !bytes.Equal(once, oku(t, yol)) {
		t.Errorf("%s sağlam kaydın bittiği yerde kesilmedi", ad)
	}
	metniDogrula(t, d, 1, "sağlam")
	if d.Sayi() != 1 {
		t.Errorf("Kayıt sayısı %d, beklenen 1", d.Sayi())
	}
}

func TestMetinCRCHatasi(t *testing.T) {
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	kaydet(t, d, 1, "ilk")
	kaydet(t, d, 2, "son")
	yol := filepath.Join(dizin, "metin.dat")
	b := oku(t, yol)
	b[16] ^= 1 // İlk kaydın başlığından sonraki ilk bayt.
	if err := os.WriteFile(yol, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, bulundu, err := d.Getir(1); bulundu || err == nil || !strings.Contains(err.Error(), "CRC") {
		t.Fatalf("Getir bozulmayı bildirmedi: bulundu=%t, hata=%v", bulundu, err)
	}
	kapat()

	// Ortadaki bozulma, sondaki sağlam kaydın silinmesine yol açmamalı.
	yeniden, err := dugum.AcDiskDepo(dizin)
	if err == nil {
		yeniden.Kapat()
		t.Fatal("Bozuk kayıtla depo açıldı")
	}
	if !strings.Contains(err.Error(), "CRC") || !bytes.Equal(b, oku(t, yol)) {
		t.Errorf("Açılışta CRC hatası ve dosyanın korunması bekleniyordu: %v", err)
	}
}

func TestOlmayanID(t *testing.T) {
	d, _ := depoAc(t, t.TempDir())
	kaydet(t, d, 1, "var")
	if _, bulundu, err := d.Getir(2); err != nil || bulundu {
		t.Errorf("Getir(2): bulundu=%t, hata=%v", bulundu, err)
	}
}

func TestEszamanliKaydetGetir(t *testing.T) {
	d, _ := depoAc(t, t.TempDir())
	kaydet(t, d, 0, "sabit")
	const n = 16
	basla := make(chan struct{})
	var wg sync.WaitGroup
	for id := uint64(1); id <= n; id++ {
		wg.Go(func() {
			<-basla
			m := fmt.Sprintf("kayıt %d", id)
			if err := d.Kaydet(id, m, make([]byte, vektor.Bayt)); err != nil {
				t.Errorf("Kaydet(%d): %v", id, err)
				return
			}
			metniDogrula(t, d, id, m)
		})
		wg.Go(func() {
			<-basla
			metniDogrula(t, d, 0, "sabit")
			// Yazma henüz bitmemiş olabilir. Görünen kayıt tam olmalı.
			m, bulundu, err := d.Getir(id)
			if err != nil || (bulundu && m != fmt.Sprintf("kayıt %d", id)) {
				t.Errorf("Getir(%d) = (%q, %t, %v)", id, m, bulundu, err)
			}
		})
	}
	close(basla)
	wg.Wait()
	if d.Sayi() != n+1 {
		t.Errorf("Kayıt sayısı %d, beklenen %d", d.Sayi(), n+1)
	}
}

func TestParcaSinirlari(t *testing.T) {
	dizin := t.TempDir()
	// Boş metnin uzunluğu ve IEEE CRC32 değeri sıfırdır.
	// İlk kayıtları topluca hazırla, sınır geçişlerini Kaydet ile yap.
	const baslangic = 32_766
	const vektorBoyu = 8 + vektor.Bayt
	metinler := make([]byte, baslangic*16)
	vektorler := make([]byte, baslangic*vektorBoyu)
	for i := range baslangic {
		id := uint64(i + 1)
		binary.LittleEndian.PutUint64(metinler[i*16:], id)
		binary.LittleEndian.PutUint64(vektorler[i*vektorBoyu:], id)
	}
	if err := os.WriteFile(filepath.Join(dizin, "metin.dat"), metinler, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dizin, "vektor.dat"), vektorler, 0o600); err != nil {
		t.Fatal(err)
	}

	d, kapat := depoAc(t, dizin)
	for _, n := range []int{32_767, 32_768, 32_769} {
		id := uint64(n)
		metin := fmt.Sprintf("son kayıt %d", n)
		kaydet(t, d, id, metin)
		metniDogrula(t, d, id, metin)
		if sayi := d.Sayi(); sayi != n {
			t.Fatalf("Kapatmadan önce kayıt sayısı %d, beklenen %d", sayi, n)
		}
		kapat()
		d, kapat = depoAc(t, dizin)
		if sayi := d.Sayi(); sayi != n {
			t.Fatalf("Yeniden açınca kayıt sayısı %d, beklenen %d", sayi, n)
		}
		metniDogrula(t, d, id, metin)
		t.Logf("%d kayıt: son metin ve sayı yeniden açılışta korundu", n)
	}
}

func TestIdUyusmazligi(t *testing.T) {
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	kaydet(t, d, 1, "ilk")
	kaydet(t, d, 2, "orta")
	kaydet(t, d, 3, "son")
	kapat()

	// Yalnızca ikinci vektörün ID'sini değiştir. İki dosya da tam boyda kalsın.
	m := filepath.Join(dizin, "metin.dat")
	v := filepath.Join(dizin, "vektor.dat")
	metinler, vektorler := oku(t, m), oku(t, v)
	binary.LittleEndian.PutUint64(vektorler[8+vektor.Bayt:], 99)
	if err := os.WriteFile(v, vektorler, 0o600); err != nil {
		t.Fatal(err)
	}

	yeniden, err := dugum.AcDiskDepo(dizin)
	if yeniden != nil {
		yeniden.Kapat()
		t.Fatal("ID uyuşmazlığına rağmen depo döndürüldü")
	}
	if err == nil || !strings.Contains(err.Error(), "ID uyuşmazlığı") {
		t.Fatalf("ID uyuşmazlığı hatası bekleniyordu, alınan: %v", err)
	}
	if !bytes.Equal(metinler, oku(t, m)) || !bytes.Equal(vektorler, oku(t, v)) {
		t.Fatal("Ortadaki uyuşmazlıkta dosyalar değiştirildi")
	}
}

func TestSonCiftIdUyusmazligi(t *testing.T) {
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	kaydet(t, d, 1, "ilk")
	kaydet(t, d, 2, "son")
	kapat()

	// İki dosyada da tam olan son kaydın vektör ID'sini değiştir.
	m := filepath.Join(dizin, "metin.dat")
	v := filepath.Join(dizin, "vektor.dat")
	metinler, vektorler := oku(t, m), oku(t, v)
	binary.LittleEndian.PutUint64(vektorler[8+vektor.Bayt:], 99)
	if err := os.WriteFile(v, vektorler, 0o600); err != nil {
		t.Fatal(err)
	}

	yeniden, err := dugum.AcDiskDepo(dizin)
	if err == nil {
		yeniden.Kapat()
		t.Fatal("ID uyuşmazlığına rağmen depo açıldı")
	}
	if !strings.Contains(err.Error(), "ID uyuşmazlığı") {
		t.Fatalf("ID uyuşmazlığı hatası bekleniyordu, alınan: %v", err)
	}
	if !bytes.Equal(metinler, oku(t, m)) || !bytes.Equal(vektorler, oku(t, v)) {
		t.Fatal("Son çiftteki uyuşmazlıkta dosyalar değiştirildi")
	}
}

func TestFazlaMetinKesilir(t *testing.T) {
	// Son metin tamamlanmış, vektör henüz yazılmamış.
	fazlaKayitDene(t, "vektor.dat")
}

func TestFazlaVektorKesilir(t *testing.T) {
	fazlaKayitDene(t, "metin.dat")
}

func fazlaKayitDene(t *testing.T, eksikDosya string) {
	t.Helper()
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	for id := uint64(1); id <= 119; id++ {
		kaydet(t, d, id, fmt.Sprintf("kayıt %d", id))
	}
	// İki dosyanın 119 tam kayıttan oluşan hâlini sakla.
	once := make(map[string][]byte)
	for _, ad := range []string{"metin.dat", "vektor.dat"} {
		once[ad] = oku(t, filepath.Join(dizin, ad))
	}
	kaydet(t, d, 120, "eşleşmeyen kayıt")
	kapat()
	if err := os.Truncate(filepath.Join(dizin, eksikDosya), int64(len(once[eksikDosya]))); err != nil {
		t.Fatal(err)
	}

	d, _ = depoAc(t, dizin)
	for ad, beklenen := range once {
		if !bytes.Equal(oku(t, filepath.Join(dizin, ad)), beklenen) {
			t.Errorf("%s ilk 119 kayda geri dönmedi", ad)
		}
	}
	if n := d.Sayi(); n != 119 {
		t.Fatalf("Kurtarma sonrası kayıt sayısı %d, beklenen 119", n)
	}
	metniDogrula(t, d, 119, "kayıt 119")
	if _, varMi, err := d.Getir(120); err != nil || varMi {
		t.Fatalf("Eşleşmeyen ID 120: bulundu=%t, hata=%v", varMi, err)
	}
	kaydet(t, d, 120, "tekrar")
	metniDogrula(t, d, 120, "tekrar")
}

func TestSonKayitCRCHatasi(t *testing.T) {
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	kaydet(t, d, 1, "sağlam")
	m := filepath.Join(dizin, "metin.dat")
	v := filepath.Join(dizin, "vektor.dat")
	ilkMetin, ilkVektor := oku(t, m), oku(t, v)
	kaydet(t, d, 2, "son")
	kapat()

	b := oku(t, m)
	b[len(b)-1] ^= 1 // Son metin baytını değiştir, kayıtlı CRC aynı kalsın.
	if err := os.WriteFile(m, b, 0o600); err != nil {
		t.Fatal(err)
	}
	d, _ = depoAc(t, dizin)
	if !bytes.Equal(oku(t, m), ilkMetin) || !bytes.Equal(oku(t, v), ilkVektor) {
		t.Error("Bozuk son kayıt ve eşleşen vektör doğru kesilmedi")
	}
	if n := d.Sayi(); n != 1 {
		t.Errorf("Kayıt sayısı %d, beklenen 1", n)
	}
	metniDogrula(t, d, 1, "sağlam")
}

func TestGecersizVektorBoyutu(t *testing.T) {
	dizin := t.TempDir()
	d, _ := depoAc(t, dizin)
	for _, boy := range []int{0, vektor.Bayt - 1, vektor.Bayt + 1} {
		if err := d.Kaydet(1, "geçersiz", make([]byte, boy)); err != vektor.ErrBoyut {
			t.Errorf("%d bayt için ErrBoyut bekleniyordu, alınan: %v", boy, err)
		}
	}
	if d.Sayi() != 0 || len(oku(t, filepath.Join(dizin, "metin.dat"))) != 0 ||
		len(oku(t, filepath.Join(dizin, "vektor.dat"))) != 0 {
		t.Fatal("Geçersiz vektör indeksi veya dosyaları değiştirdi")
	}
	kaydet(t, d, 1, "geçerli")
	metniDogrula(t, d, 1, "geçerli")
}

func TestEszamanliAyniID(t *testing.T) {
	dizin := t.TempDir()
	d, kapat := depoAc(t, dizin)
	const metin = "tek kayıt"
	basla := make(chan struct{})
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			<-basla
			if err := d.Kaydet(7, metin, make([]byte, vektor.Bayt)); err != nil {
				t.Errorf("Kaydet(7): %v", err)
			}
		})
	}
	close(basla)
	wg.Wait()
	if n := d.Sayi(); n != 1 {
		t.Errorf("Kayıt sayısı %d, beklenen 1", n)
	}
	kapat()
	if len(oku(t, filepath.Join(dizin, "metin.dat"))) != 16+len(metin) ||
		len(oku(t, filepath.Join(dizin, "vektor.dat"))) != 8+vektor.Bayt {
		t.Fatal("Diskte tam olarak bir metin ve bir vektör olmalı")
	}
	d, _ = depoAc(t, dizin)
	metniDogrula(t, d, 7, metin)
}

func TestVektorYenidenAcilincaBaytlarKorunur(t *testing.T) {
	dizin := t.TempDir()
	const id uint64 = 0x0102030405060708
	const metin = "Vektörün tamamı korundu mu?"
	sayilar := make([]float32, vektor.Boyut)
	for i := range sayilar {
		sayilar[i] = float32(2*i-(vektor.Boyut-1)) / 512
	}
	beklenen := vektor.Kodla(sayilar)
	d, kapat := depoAc(t, dizin)
	if err := d.Kaydet(id, metin, bytes.Clone(beklenen)); err != nil {
		t.Fatal(err)
	}
	kapat()

	d, _ = depoAc(t, dizin)
	metniDogrula(t, d, id, metin)
	kayit := oku(t, filepath.Join(dizin, "vektor.dat"))
	if len(kayit) != 8+vektor.Bayt {
		t.Fatalf("Vektör kaydı %d bayt, beklenen %d", len(kayit), 8+vektor.Bayt)
	}
	if gelen := binary.LittleEndian.Uint64(kayit[:8]); gelen != id {
		t.Fatalf("Vektör ID %d, beklenen %d", gelen, id)
	}
	if !bytes.Equal(kayit[8:], beklenen) {
		t.Fatal("Yeniden açılışta vektör baytları ilk yazılan değerle uyuşmuyor")
	}
}
