// Package koordinator, koordinatörün parçalarını içermektedir.
//
//	protokol.go        İstemci komutlarının ayrıştırılması (hazır)
//	sunucu.go          İstemci TCP sunucusu, port 7000 (hazır)
//	kume.go            Küme üyeliği: katılım, kalp atışı, CANLI/OLU (hazır)
//	embedder.go        Embedding modelinin çocuk process olarak yönetimi (hazır)
//	uretici.go         Dil modeliyle (LLM) cevap üretme, ANSWER komutu (hazır)
//	yerlesim.go        Yerlesim arayüzü ve ★ SİZİN YAZACAĞINIZ ShardYerlesim
//	basit_yerlesim.go  BasitYerlesim: tek kopyalı, bellekte, geçici yerleşim (hazır)
//	ayarlar.go         kume.conf okuma (hazır)
package koordinator

import (
	"errors"  // New
	"strconv" // ParseUint, Atoi
	"strings" // Cut, TrimRight, ToUpper
)

// Komut, istemcinin gönderdiği bir satırın ayrıştırılmış hâlidir.
type Komut struct {
	Tur   string // ADD, GET, ASK, ANSWER, STATS, QUIT
	ID    uint64 // ADD, GET
	K     int    // ASK, ANSWER
	Metin string // ADD: kaydedilecek metin; ASK, ANSWER: soru
}

const MaksMetin = 4096 // bayt

var ErrGecersiz = errors.New("GECERSIZ")

// Ayristir, tek bir komut satırını ayrıştırmaktadır. Satır sonundaki "\r\n"
// atılmaktadır. Hatalı her satır için ErrGecersiz dönmektedir.
//
//	ADD <id> <metin>     id: uint64, metin: boş olmayan, en fazla 4096 bayt
//	GET <id>
//	ASK <k> <soru>       k: 1-100
//	ANSWER <k> <soru>
//	STATS
//	QUIT
func Ayristir(satir string) (Komut, error) {
	satir = strings.TrimRight(satir, "\r\n")
	tur, kalan, _ := strings.Cut(satir, " ")
	k := Komut{Tur: strings.ToUpper(tur)}
	switch k.Tur {
	case "STATS", "QUIT":
		if kalan != "" {
			return k, ErrGecersiz
		}
		return k, nil
	case "GET":
		id, err := strconv.ParseUint(kalan, 10, 64)
		if err != nil {
			return k, ErrGecersiz
		}
		k.ID = id
		return k, nil
	case "ADD":
		idStr, metin, ok := strings.Cut(kalan, " ")
		id, err := strconv.ParseUint(idStr, 10, 64)
		if !ok || err != nil || metin == "" || len(metin) > MaksMetin {
			return k, ErrGecersiz
		}
		k.ID, k.Metin = id, metin
		return k, nil
	case "ASK", "ANSWER":
		kStr, soru, ok := strings.Cut(kalan, " ")
		n, err := strconv.Atoi(kStr)
		if !ok || err != nil || n < 1 || n > 100 || soru == "" || len(soru) > MaksMetin {
			return k, ErrGecersiz
		}
		k.K, k.Metin = n, soru
		return k, nil
	}
	return k, ErrGecersiz
}
