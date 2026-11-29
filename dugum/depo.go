// Package dugum, depolama düğümünün parçalarını içermektedir.
//
//	depo.go     Depo arayüzü (hazır)
//	bellek.go   BellekDepo: verileri yalnızca bellekte tutan geçici depo (hazır)
//	disk.go     DiskDepo: ★ SİZİN YAZACAĞINIZ depo (sistem çağrılarıyla diske yazma)
//	sunucu.go   gRPC sunucusu: Kaydet, Getir, Ara, Selam (hazır)
//	uyelik.go   Kümeye katılma, kalp atışı, diğer düğümlere selam (hazır)
package dugum

import (
	"errors" // New

	"vektordeposu/vektor" // Sonuc
)

// Depo, bir düğümün kayıtları sakladığı yerdir. gRPC sunucusu yalnızca bu arayüzü
// kullanmaktadır; böylece BellekDepo ile DiskDepo birbirinin yerine takılabilmektedir.
type Depo interface {
	// Kaydet, kaydı saklamaktadır. nil döndüyse kayıt KALICIDIR: süreç hemen
	// ardından kill -9 ile öldürülse bile kaybolmamalıdır. Aynı id ikinci kez
	// gelirse hiçbir şey yazılmadan nil dönülmelidir (idempotent).
	// vektor, 1536 baytlık little-endian float32 dizisidir.
	Kaydet(id uint64, metin string, vektor []byte) error

	// Getir, id'ye ait metni döndürmektedir. Kayıt yoksa bulundu=false'tur.
	Getir(id uint64) (metin string, bulundu bool, err error)

	// Ara, sorgu vektörüne en yakın k kaydı skor sırasıyla döndürmektedir.
	// Ara çalışırken eşzamanlı Kaydet çağrıları gelebilmektedir.
	Ara(sorgu []float32, k int) ([]vektor.Sonuc, error)

	// Sayi, depodaki kayıt sayısıdır (kalp atışında koordinatöre bildirilmektedir).
	Sayi() int

	Kapat() error
}

// ErrYapilmadi, henüz yazılmamış fonksiyonların döndürdüğü hatadır.
var ErrYapilmadi = errors.New("henüz yazılmadı")
