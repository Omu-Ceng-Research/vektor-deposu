// Package vektor, embedding vektörleriyle ilgili ortak tanımları ve yardımcıları
// içermektedir. Koordinatör ve düğüm aynı tanımları kullanmaktadır.
package vektor

import (
	"encoding/binary" // LittleEndian
	"errors"          // New
	"math"            // Float32bits, Float32frombits
	"sort"            // Slice
)

// Boyut, bir vektördeki sayı (float32) adedidir. Bayt, bir vektörün diskteki ve
// ağdaki bayt uzunluğudur: 384 × 4 = 1536.
const (
	Boyut = 384
	Bayt  = Boyut * 4
)

var ErrBoyut = errors.New("vektör 1536 bayt olmalıdır")

// Coz, 1536 baytlık little-endian float32 dizisini []float32'ye çevirmektedir.
func Coz(b []byte) ([]float32, error) {
	if len(b) != Bayt {
		return nil, ErrBoyut
	}
	v := make([]float32, Boyut)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v, nil
}

// Kodla, Coz'un tersidir.
func Kodla(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
	}
	return b
}

// IcCarpim iki vektörün iç çarpımını hesaplamaktadır. Vektörler birim uzunlukta
// olduğu için iç çarpım kosinüs benzerliğine eşittir (1: aynı yön, 0: ilgisiz).
func IcCarpim(a, b []float32) float32 {
	var t float32
	for i := range a {
		t += a[i] * b[i]
	}
	return t
}

// Sonuc, bir aramanın tek satırıdır.
type Sonuc struct {
	ID    uint64
	Skor  float32
	Metin string
}

// EnIyiK, sonuçları skora göre büyükten küçüğe sıralayıp ilk k tanesini
// döndürmektedir. Eşit skorlarda küçük id önce gelmektedir (sonuçlar her
// çalıştırmada aynı sırada çıksın diye).
func EnIyiK(s []Sonuc, k int) []Sonuc {
	sort.Slice(s, func(i, j int) bool {
		if s[i].Skor != s[j].Skor {
			return s[i].Skor > s[j].Skor
		}
		return s[i].ID < s[j].ID
	})
	if len(s) > k {
		s = s[:k]
	}
	return s
}
