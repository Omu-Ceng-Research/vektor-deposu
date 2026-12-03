//go:build linux

// 06 — mini Kafka: append-only log, ofset indeksi, toplu fsync (acks), kurtarma
//
// Kafka'nın depolama katmanının küçük bir modelidir. Bir "partition" bir klasördür:
//
//	00000000.log  mesajlar, yalnızca sona ekleme:  [uzunluk: uint32][crc32: uint32][veri]
//	00000000.idx  ofset indeksi: n. mesajın .log içindeki konumu (uint64), mmap ile okunur
//
// Ödevle bağlantısı: .log ≈ metin.dat, .idx ≈ vektor.dat'ın sabit boyutlu kayıtları,
// "toplu" ≈ grup commit bonusu, kurtar ≈ 5.3, tuket'te mmap+pread ≈ Ara/Getir.
//
// Kullanım:
//
//	go run ./go uret  <klasör> <adet> [toplu]   # her 'toplu' mesajda bir fsync (varsayılan 1)
//	go run ./go tuket <klasör> <ofset> <adet>   # ofsetten itibaren mesajları okur
//	go run ./go yarim <klasör>                  # çökmeyi taklit eder: sona yarım mesaj
//	go run ./go kurtar <klasör>                 # CRC ile tarar, bozuk sonu keser, indeksi yeniden kurar
package main

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func yollar(klasor string) (string, string) {
	return filepath.Join(klasor, "00000000.log"), filepath.Join(klasor, "00000000.idx")
}

// kurtar: .log'u baştan tarar, geçerli mesajların konumlarını döndürür, bozuk sonu keser
// ve .idx dosyasını bu konumlardan yeniden yazar (Kafka da temiz kapanmayan bir
// segmentin indeksini yeniden kurmaktadır).
func kurtar(klasor string) []uint64 {
	logYol, idxYol := yollar(klasor)
	f, err := os.OpenFile(logYol, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	boy := st.Size()
	var konumlar []uint64
	var ofset int64
	b := make([]byte, 8)
	for ofset < boy {
		if n, _ := f.ReadAt(b, ofset); n != 8 { // → pread
			break
		}
		uz := binary.LittleEndian.Uint32(b[0:])
		crc := binary.LittleEndian.Uint32(b[4:])
		veri := make([]byte, uz)
		if n, _ := f.ReadAt(veri, ofset+8); n != int(uz) || crc32.ChecksumIEEE(veri) != crc {
			break
		}
		konumlar = append(konumlar, uint64(ofset))
		ofset += 8 + int64(uz)
	}
	if ofset < boy {
		fmt.Printf("kurtarma: %d bayt yarım/bozuk veri kesildi\n", boy-ofset)
		f.Truncate(ofset) // → ftruncate
		f.Sync()
	}
	idx := make([]byte, 8*len(konumlar))
	for i, k := range konumlar {
		binary.LittleEndian.PutUint64(idx[8*i:], k)
	}
	if err := os.WriteFile(idxYol, idx, 0o644); err != nil {
		panic(err)
	}
	return konumlar
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "kullanım: kafka uret|tuket|yarim|kurtar <klasör> ...")
		os.Exit(2)
	}
	klasor := os.Args[2]
	os.MkdirAll(klasor, 0o755)
	logYol, idxYol := yollar(klasor)

	switch os.Args[1] {
	case "kurtar":
		k := kurtar(klasor)
		fmt.Printf("%d geçerli mesaj, indeks yeniden kuruldu\n", len(k))

	case "yarim":
		f, _ := os.OpenFile(logYol, os.O_WRONLY|os.O_APPEND, 0)
		f.Write([]byte{100, 0, 0, 0, 1, 2, 3, 4, 'y', 'a', 'r'}) // 100 bayt diyor, 3 bayt var
		f.Close()
		fmt.Println("sona yarım mesaj eklendi")

	case "uret":
		adet, _ := strconv.Atoi(os.Args[3])
		toplu := 1
		if len(os.Args) > 4 {
			toplu, _ = strconv.Atoi(os.Args[4])
		}
		baslangic := len(kurtar(klasor)) // açılışta her zaman kurtarma
		log, _ := os.OpenFile(logYol, os.O_WRONLY|os.O_APPEND, 0)
		idx, _ := os.OpenFile(idxYol, os.O_WRONLY|os.O_APPEND, 0)
		st, _ := log.Stat()
		konum := uint64(st.Size())

		basla := time.Now()
		fsyncSay := 0
		for i := 0; i < adet; i++ {
			veri := []byte(fmt.Sprintf("olay %d: Draven kuleden kuşağı çaldı", baslangic+i))
			m := make([]byte, 8+len(veri))
			binary.LittleEndian.PutUint32(m[0:], uint32(len(veri)))
			binary.LittleEndian.PutUint32(m[4:], crc32.ChecksumIEEE(veri))
			copy(m[8:], veri)
			log.Write(m) // → write
			var p [8]byte
			binary.LittleEndian.PutUint64(p[:], konum)
			idx.Write(p[:]) // indeks fsync'lenmez: çökmede .log'dan yeniden kurulur
			konum += uint64(len(m))
			if (i+1)%toplu == 0 || i == adet-1 {
				log.Sync() // → fsync: bu noktaya kadarki mesajlar "acks" alabilir
				fsyncSay++
			}
		}
		sure := time.Since(basla).Seconds()
		log.Close()
		idx.Close()
		fmt.Printf("%d mesaj (ofset %d–%d), toplu=%d → %d fsync, %.3f sn, %.0f mesaj/sn\n",
			adet, baslangic, baslangic+adet-1, toplu, fsyncSay, sure, float64(adet)/sure)

	case "tuket":
		bas, _ := strconv.Atoi(os.Args[3])
		adet, _ := strconv.Atoi(os.Args[4])
		idx, err := os.Open(idxYol)
		if err != nil {
			panic(err)
		}
		st, _ := idx.Stat()
		if st.Size() == 0 {
			fmt.Println("partition boş")
			return
		}
		harita, err := syscall.Mmap(int(idx.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_SHARED) // → mmap
		if err != nil {
			panic(err)
		}
		defer syscall.Munmap(harita)
		toplam := len(harita) / 8
		log, _ := os.Open(logYol)
		b := make([]byte, 8)
		for o := bas; o < bas+adet && o < toplam; o++ {
			konum := int64(binary.LittleEndian.Uint64(harita[8*o:])) // indeksten konum: O(1)
			log.ReadAt(b, konum)                                     // → pread
			veri := make([]byte, binary.LittleEndian.Uint32(b))
			log.ReadAt(veri, konum+8)
			fmt.Printf("ofset %d @%d: %s\n", o, konum, veri)
		}
		fmt.Printf("(partition'da toplam %d mesaj)\n", toplam)

	default:
		fmt.Fprintln(os.Stderr, "bilinmeyen komut:", os.Args[1])
		os.Exit(2)
	}
}
