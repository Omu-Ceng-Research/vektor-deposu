package koordinator

import (
	"bufio"   // Scanner
	"os"      // Open, Getenv
	"strconv" // Atoi
	"strings" // Cut, TrimSpace, HasPrefix
)

// Ayarlar, kume.conf dosyasından okunmaktadır. Aynı adlı bir ortam değişkeni
// varsa (ör. docker-compose.yml'deki EMBEDDER=...) dosyadaki değerin yerine o
// kullanılmaktadır.
type Ayarlar struct {
	Kopya    int    // KOPYA: her kaydın kaç düğümde saklanacağı (R)
	Embedder string // EMBEDDER: embedder komutu, ör. "sahte-embedder" ya da "model-embedder"
	Uretici  string // URETICI: dil modeli sunucusunun adresi, ör. "http://uretici:8081" (boş: ANSWER kapalı)
	Yerlesim string // YERLESIM: "basit" ya da "shard"
	Veri     string // VERI: koordinatörün veri klasörü (katalog vb.)
}

func AyarlariOku(dosya string) (Ayarlar, error) {
	a := Ayarlar{Kopya: 2, Embedder: "sahte-embedder", Yerlesim: "basit", Veri: "./veri/koordinator"}
	deger := map[string]string{}
	if f, err := os.Open(dosya); err == nil {
		s := bufio.NewScanner(f)
		for s.Scan() {
			satir := strings.TrimSpace(s.Text())
			if satir == "" || strings.HasPrefix(satir, "#") {
				continue
			}
			if k, v, ok := strings.Cut(satir, "="); ok {
				deger[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		f.Close()
	} else if !os.IsNotExist(err) {
		return a, err
	}
	for _, k := range []string{"KOPYA", "EMBEDDER", "URETICI", "YERLESIM", "VERI"} {
		if v, ok := os.LookupEnv(k); ok {
			deger[k] = v
		}
	}
	if v, ok := deger["KOPYA"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return a, strconv.ErrSyntax
		}
		a.Kopya = n
	}
	if v, ok := deger["EMBEDDER"]; ok {
		a.Embedder = v
	}
	a.Uretici = deger["URETICI"]
	if v, ok := deger["YERLESIM"]; ok {
		a.Yerlesim = v
	}
	if v, ok := deger["VERI"]; ok {
		a.Veri = v
	}
	return a, nil
}
