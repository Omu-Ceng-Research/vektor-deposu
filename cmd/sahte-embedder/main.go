// Sahte embedder: anlam bilmeyen, deterministik, modelsiz embedder.
//
// Gerçek modelle (model-embedder) aynı pipe protokolünü konuşmaktadır:
//
//  1. Açılışta stdout'a tek satır yazılmaktadır:  HAZIR 384\n
//  2. stdin'den bir satır metin okunmaktadır:     <metin>\n
//  3. stdout'a TAM 1536 bayt yazılmaktadır:      384 × float32, little-endian, birim uzunlukta
//  4. stdin kapanınca (EOF) çıkılmaktadır.
//
// Metnin karakter üçlüleri (ör. "ist", "sta", "tan") hash'lenerek 384 boyutlu bir
// vektöre dağıtılmaktadır. Benzer harflerden oluşan metinler benzer vektörler
// vermektedir; anlam yoktur. Aynı metin her zaman aynı vektörü vermektedir; bu
// yüzden bütün notlandırma testleri bu embedder ile yapılmaktadır.
package main

import (
	"bufio"           // NewReader, NewWriter
	"encoding/binary" // LittleEndian
	"hash/fnv"        // New32a
	"io"              // EOF
	"math"            // Sqrt, Float32bits
	"os"              // Stdin, Stdout, Exit
	"strings"         // ToLowerSpecial, TrimRight
	"unicode"         // TurkishCase
)

const boyut = 384

func vektorle(metin string) []float32 {
	v := make([]float32, boyut)
	r := []rune(" " + strings.ToLowerSpecial(unicode.TurkishCase, metin) + " ")
	for i := 0; i+3 <= len(r); i++ {
		h := fnv.New32a()
		h.Write([]byte(string(r[i : i+3])))
		x := h.Sum32()
		isaret := float32(1)
		if x&(1<<31) != 0 {
			isaret = -1
		}
		v[x%boyut] += isaret
	}
	var t float64
	for _, x := range v {
		t += float64(x) * float64(x)
	}
	if t == 0 {
		v[0], t = 1, 1
	}
	n := float32(math.Sqrt(t))
	for i := range v {
		v[i] /= n
	}
	return v
}

func main() {
	giris := bufio.NewReader(os.Stdin)
	cikis := bufio.NewWriter(os.Stdout)
	cikis.WriteString("HAZIR 384\n")
	cikis.Flush()
	tampon := make([]byte, boyut*4)
	for {
		satir, err := giris.ReadString('\n')
		if err == io.EOF && satir == "" {
			return
		}
		if err != nil && err != io.EOF {
			os.Exit(1)
		}
		for i, x := range vektorle(strings.TrimRight(satir, "\r\n")) {
			binary.LittleEndian.PutUint32(tampon[i*4:], math.Float32bits(x))
		}
		cikis.Write(tampon)
		cikis.Flush() // → write(1, ..., 1536)
	}
}
