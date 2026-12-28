
package dugum

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiskKurtarma(t *testing.T) {
	klasor := t.TempDir()

	d, err := AcDiskDepo(klasor)
	if err != nil {
		t.Fatal(err)
	}

	v := make([]byte, 1536)

	if err := d.Kaydet(1, "Merhaba Yusuf", v); err != nil {
		t.Fatal(err)
	}

	// Ayni ID tekrar yazilmamali.
	if err := d.Kaydet(1, "Farkli metin", v); err != nil {
		t.Fatal(err)
	}

	if d.Sayi() != 1 {
		t.Fatal("Kayit sayisi hatali")
	}

	if err := d.Kapat(); err != nil {
		t.Fatal(err)
	}

	// Iki dosyanin sonuna yarim kayit ekle.
	for _, ad := range []string{"metin.dat", "vektor.dat"} {
		f, err := os.OpenFile(
			filepath.Join(klasor, ad),
			os.O_WRONLY|os.O_APPEND,
			0644,
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.Write([]byte{1, 2, 3, 4, 5})
		f.Close()

		if err != nil {
			t.Fatal(err)
		}
	}

	// Depoyu yeniden ac.
	d, err = AcDiskDepo(klasor)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Kapat()

	metin, bulundu, err := d.Getir(1)

	if err != nil || !bulundu || metin != "Merhaba Yusuf" {
		t.Fatal("Kurtarma basarisiz", metin, bulundu, err)
	}

	if d.Sayi() != 1 {
		t.Fatal("Kurtarma sonrasi kayit sayisi hatali")
	}

	boyutlar := map[string]int64{
		"metin.dat":  29,
		"vektor.dat": 1544,
	}

	for ad, beklenen := range boyutlar {
		bilgi, err := os.Stat(filepath.Join(klasor, ad))
		if err != nil {
			t.Fatal(err)
		}

		if bilgi.Size() != beklenen {
			t.Fatalf("%s: beklenen %d, bulunan %d",
				ad, beklenen, bilgi.Size())
		}
	}

	t.Log("Disk kurtarma testi BASARILI")
}

func TestDiskBozukKayit(t *testing.T) {
	for _, senaryo := range []string{"crc", "eksik-vektor"} {
		t.Run(senaryo, func(t *testing.T) {
			klasor := t.TempDir()

			d, err := AcDiskDepo(klasor)
			if err != nil {
				t.Fatal(err)
			}

			v := make([]byte, 1536)

			if err := d.Kaydet(1, "Saglam kayit", v); err != nil {
				t.Fatal(err)
			}

			if err := d.Kaydet(2, "Ikinci kayit", v); err != nil {
				t.Fatal(err)
			}

			if err := d.Kapat(); err != nil {
				t.Fatal(err)
			}

			if senaryo == "crc" {
				f, err := os.OpenFile(
					filepath.Join(klasor, "metin.dat"),
					os.O_RDWR,
					0644,
				)
				if err != nil {
					t.Fatal(err)
				}

				// Ikinci kaydin metnini boz.
				ofset := int64(16 + len("Saglam kayit") + 16)
				_, err = f.WriteAt([]byte{'X'}, ofset)
				f.Close()

				if err != nil {
					t.Fatal(err)
				}
			} else {
				// Ikinci kaydin vektorunu kaldir.
				err := os.Truncate(
					filepath.Join(klasor, "vektor.dat"),
					1544,
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			d, err = AcDiskDepo(klasor)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Kapat()

			if d.Sayi() != 1 {
				t.Fatal("Kayit sayisi hatali")
			}

			metin, bulundu, err := d.Getir(1)
			if err != nil || !bulundu || metin != "Saglam kayit" {
				t.Fatal("Saglam kayit korunamadi")
			}

			_, bulundu, err = d.Getir(2)
			if err != nil || bulundu {
				t.Fatal("Bozuk kayit temizlenemedi")
			}

			// Kurtarma sonrasi tekrar kayit yapilabilmeli.
			if err := d.Kaydet(2, "Yeni kayit", v); err != nil {
				t.Fatal(err)
			}

			if d.Sayi() != 2 {
				t.Fatal("Yeni kayit eklenemedi")
			}

			t.Log("Test BASARILI:", senaryo)
		})
	}
}
