//go:build linux

// 02 — çökme sonrası kurtarma: pread (ReadAt), CRC doğrulama, ftruncate (Truncate) (Go)
//
// Kullanım:
//
//	go run ./go yaz   <dosya> <adet>   # adet kayıt yazar (her biri fsync'li)
//	go run ./go yarim <dosya>          # kill -9 anını taklit eder: sona YARIM bir kayıt ekler
//	go run ./go ac    <dosya> [id]     # tarar, CRC doğrular, bozuk sonu keser; id varsa pread ile okur
//
// C sürümüyle aynı biçimi kullanır: biri yazdığını öteki açabilir.
package main

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"strconv"
)

func kayit(id uint64, metin []byte) []byte {
	b := make([]byte, 16+len(metin))
	binary.LittleEndian.PutUint64(b[0:], id)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(metin)))
	binary.LittleEndian.PutUint32(b[12:], crc32.ChecksumIEEE(metin))
	copy(b[16:], metin)
	return b
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "kullanım: kurtar yaz|yarim|ac <dosya> [adet|id]")
		os.Exit(2)
	}
	yol := os.Args[2]
	switch os.Args[1] {
	case "yaz":
		adet := 10
		if len(os.Args) > 3 {
			adet, _ = strconv.Atoi(os.Args[3])
		}
		f, err := os.OpenFile(yol, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		if err != nil {
			panic(err)
		}
		for i := 0; i < adet; i++ {
			if _, err := f.Write(kayit(uint64(i), []byte(fmt.Sprintf("Cümle %d: ejderha kuleye uçtu.", i)))); err != nil {
				panic(err)
			}
			if err := f.Sync(); err != nil { // → fsync
				panic(err)
			}
		}
		f.Close()
		fmt.Printf("%d kayıt yazıldı.\n", adet)

	case "yarim":
		f, err := os.OpenFile(yol, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			panic(err)
		}
		b := kayit(999999, make([]byte, 64))
		f.Write(b[:16+20]) // başlık tam, metnin yalnızca 20 baytı
		f.Close()
		fmt.Println("Dosyanın sonuna yarım kayıt eklendi (36 bayt).")

	case "ac":
		f, err := os.OpenFile(yol, os.O_RDWR, 0)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		st, _ := f.Stat() // → fstat
		boy := st.Size()
		var ofset int64
		harita := map[uint64]int64{} // id → ofset (ödevdeki DiskDepo'nun yapacağı gibi)
		baslik := make([]byte, 16)
		for ofset < boy {
			if n, _ := f.ReadAt(baslik, ofset); n != 16 { // → pread
				break
			}
			id := binary.LittleEndian.Uint64(baslik[0:])
			uz := binary.LittleEndian.Uint32(baslik[8:])
			crc := binary.LittleEndian.Uint32(baslik[12:])
			if uz == 0 || uz > 4096 {
				break
			}
			metin := make([]byte, uz)
			if n, _ := f.ReadAt(metin, ofset+16); n != int(uz) {
				break // dosya erken bitti: yarım kayıt
			}
			if crc32.ChecksumIEEE(metin) != crc {
				break // içerik bozuk
			}
			harita[id] = ofset
			ofset += 16 + int64(uz)
		}
		if ofset < boy {
			fmt.Printf("Bozuk/yarım son: %d bayt kesiliyor (ofset %d).\n", boy-ofset, ofset)
			if err := f.Truncate(ofset); err != nil { // → ftruncate
				panic(err)
			}
			f.Sync()
		}
		fmt.Printf("%d geçerli kayıt, dosya boyu %d bayt.\n", len(harita), ofset)

		if len(os.Args) > 3 {
			id, _ := strconv.ParseUint(os.Args[3], 10, 64)
			o, var_ := harita[id]
			if !var_ {
				fmt.Println("NOT_FOUND")
				return
			}
			f.ReadAt(baslik, o) // → pread: doğrudan ofsete git
			metin := make([]byte, binary.LittleEndian.Uint32(baslik[8:]))
			f.ReadAt(metin, o+16)
			fmt.Printf("TEXT %s\n", metin)
		}
	default:
		fmt.Fprintln(os.Stderr, "bilinmeyen komut:", os.Args[1])
		os.Exit(2)
	}
}
