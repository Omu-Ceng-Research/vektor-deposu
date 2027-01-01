package dugum

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func testMetin(id uint64) []byte {
	m := []byte(fmt.Sprintf("Cümle %d", id))
	b := make([]byte, kurtarBaslik, kurtarBaslik+len(m))
	binary.LittleEndian.PutUint64(b[0:], id)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(m)))
	binary.LittleEndian.PutUint32(b[12:], crc32.ChecksumIEEE(m))
	return append(b, m...)
}

func testVektor(id uint64) []byte {
	b := make([]byte, kurtarVektor)
	binary.LittleEndian.PutUint64(b, id)
	return b
}

// dosyalar, iki dosyanın sağlam hâlini (id 1..n) bayt olarak hazırlamaktadır.
func dosyalar(n int) (metin, vekt []byte) {
	for id := uint64(1); id <= uint64(n); id++ {
		metin = append(metin, testMetin(id)...)
		vekt = append(vekt, testVektor(id)...)
	}
	return metin, vekt
}

// dene, verilen baytlarla kurtar'ı çalıştırıp dosyaların son hâlini döndürmektedir.
func dene(t *testing.T, metin, vekt []byte) (ofsetler map[uint64]int64, adet int, m, v []byte, err error) {
	t.Helper()
	klasor := t.TempDir()
	var f [2]*os.File
	for i, icerik := range [][]byte{metin, vekt} {
		yol := filepath.Join(klasor, fmt.Sprint(i))
		if err := os.WriteFile(yol, icerik, 0o644); err != nil {
			t.Fatal(err)
		}
		f[i], err = os.OpenFile(yol, os.O_RDWR|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f[i].Close()
	}
	ofsetler, adet, err = kurtar(f[0], f[1])
	m, _ = os.ReadFile(f[0].Name())
	v, _ = os.ReadFile(f[1].Name())
	return
}

// Son kayıt HANGİ bayta kadar yazılmış olursa olsun ilk 4 kayıt kurtulmalıdır.
func TestKurtarHerKesmeNoktasi(t *testing.T) {
	m4, v4 := dosyalar(4)
	m5, v5 := dosyalar(5)
	dogrula := func(ad string, metin, vekt []byte, beklenen int, bm, bv []byte) {
		t.Helper()
		ofsetler, adet, m, v, err := dene(t, metin, vekt)
		if err != nil || adet != beklenen || len(ofsetler) != beklenen || !bytes.Equal(m, bm) || !bytes.Equal(v, bv) {
			t.Fatalf("%s: adet %d, beklenen %d, hata %v", ad, adet, beklenen, err)
		}
	}
	for n := len(m4); n < len(m5); n++ { // kill -9 metin yazılırken geldi
		dogrula(fmt.Sprintf("metin %d bayt", n), m5[:n], v4, 4, m4, v4)
	}
	for n := len(v4); n < len(v5); n++ { // kill -9 vektör yazılırken geldi
		dogrula(fmt.Sprintf("vektör %d bayt", n), m5, v5[:n], 4, m4, v4)
	}
	dogrula("sağlam", m5, v5, 5, m5, v5)
	dogrula("boş", nil, nil, 0, nil, nil)
}

// Ödev metni 5.3: sondaki bozuk kayıt da kesilmelidir.
func TestKurtarSonKayitBozuk(t *testing.T) {
	m4, v4 := dosyalar(4)
	m5, v5 := dosyalar(5)
	m5[len(m5)-1] ^= 0xff
	_, adet, m, v, err := dene(t, m5, v5)
	if err != nil || adet != 4 || !bytes.Equal(m, m4) || !bytes.Equal(v, v4) {
		t.Fatalf("adet %d, hata %v", adet, err)
	}
}

// Ortadaki bozuklukta hata verilmeli ve dosyalara dokunulmamalıdır.
func TestKurtarOrtaBozuk(t *testing.T) {
	durumlar := map[string]func(m, v []byte) ([]byte, []byte){
		"metin baytı":           func(m, v []byte) ([]byte, []byte) { m[kurtarBaslik] ^= 0xff; return m, v },
		"uzunluk çok büyük":     func(m, v []byte) ([]byte, []byte) { m[11] = 0xff; return m, v },
		"uzunluk sıfır":         func(m, v []byte) ([]byte, []byte) { m[8] = 0; return m, v },
		"uzunluk sona taşıyor":  func(m, v []byte) ([]byte, []byte) { m[9] = 0x0f; return m, v },
		"vektörde başka id":     func(m, v []byte) ([]byte, []byte) { v[0] = 99; return m, v },
		"2 vektör eksik":        func(m, v []byte) ([]byte, []byte) { return m, v[:3*kurtarVektor] },
		"2 metin eksik":         func(m, v []byte) ([]byte, []byte) { m3, _ := dosyalar(3); return m3, v },
		"sondan ikinci kayıtta": func(m, v []byte) ([]byte, []byte) { m3, _ := dosyalar(3); m[len(m3)+kurtarBaslik] ^= 1; return m, v },
	}
	for ad, boz := range durumlar {
		t.Run(ad, func(t *testing.T) {
			metin, vekt := boz(dosyalar(5))
			_, _, m, v, err := dene(t, metin, vekt)
			if err == nil {
				t.Fatal("hata bekleniyordu")
			}
			if !bytes.Equal(m, metin) || !bytes.Equal(v, vekt) {
				t.Fatal("hata durumunda dosyalar değişmemeliydi")
			}
		})
	}
}

func TestKurtarOfsetler(t *testing.T) {
	m, v := dosyalar(3)
	ofsetler, _, _, _, err := dene(t, m, v)
	if err != nil {
		t.Fatal(err)
	}
	for id, ofset := range ofsetler {
		if got := binary.LittleEndian.Uint64(m[ofset:]); got != id {
			t.Fatalf("id %d için ofset %d yanlış, orada %d var", id, ofset, got)
		}
	}
}
