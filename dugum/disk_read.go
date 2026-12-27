package dugum

import (
	"errors"
	"io"
	"os"

	"vektordeposu/vektor"
)

// AraOku, Ara ile aynı aramayı mmap yerine read ile yapar. Yalnızca M1
// ölçümünde karşılaştırmak içindir; sunucu Ara'yı kullanır.
//
// Fark tek yerde: baytlar Ara'da eşlenmiş bellekten gelir; burada her aramada
// çekirdeğin önbelleğinden kendi tamponumuza kopyalanır.
func (depo *DiskDepo) AraOku(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	if len(sorgu) != vektor.Boyut {
		return nil, vektor.ErrBoyut
	}
	if k <= 0 {
		return nil, errors.New("k pozitif olmalıdır")
	}

	toplam := int64(depo.Sayi()) * vektorKayitBoyu
	// Kendi dosya tanıtıcımızı açıyoruz: read, dosyadaki konumu ilerletir ve bu
	// konum aramalar arasında paylaşılmamalıdır.
	dosya, err := os.Open(depo.vektorDosyasi.Name())
	if err != nil {
		return nil, err
	}
	defer dosya.Close()

	tampon := make([]byte, parcaBoyu)
	var adaylar []vektor.Sonuc
	for baslangic := int64(0); baslangic < toplam; baslangic += parcaBoyu {
		parca := tampon[:min(toplam-baslangic, parcaBoyu)]
		// ReadFull, tampon dolana kadar read çağırır.
		if _, err := io.ReadFull(dosya, parca); err != nil {
			return nil, err
		}
		enIyiler, err := parcayiTara(parca, sorgu, k)
		if err != nil {
			return nil, err
		}
		adaylar = append(adaylar, enIyiler...)
	}
	return depo.metinleriEkle(vektor.EnIyiK(adaylar, k))
}
