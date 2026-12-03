//go:build linux

// 03 — read ile mmap: vektor.dat üzerinde brute-force arama, getrusage ile page fault sayıları (Go)
//
// vektor.dat biçimi ödevdekiyle aynı: [id: uint64][384 × float32] = 1544 bayt.
// Dosyayı C sürümüyle üretebilirsiniz (./ara uret ...); iki sürüm aynı dosyayı okur.
//
// Kullanım:
//
//	go run ./go read <dosya> [soguk]
//	go run ./go mmap <dosya> [soguk] [seq]
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"syscall"
	"time"
)

const (
	boyut = 384
	kayit = 8 + boyut*4 // 1544
	k     = 5
)

func ara(veri []byte, adet int) {
	hedef := 12345
	if adet <= hedef {
		hedef = adet / 2
	}
	sorgu := make([]float32, boyut)
	for j := range sorgu {
		sorgu[j] = math.Float32frombits(binary.LittleEndian.Uint32(veri[hedef*kayit+8+j*4:])) + 0.001
	}
	var eniyi [k]float32
	var eniyiID [k]uint64
	for i := range eniyi {
		eniyi[i] = -2
	}
	for i := 0; i < adet; i++ {
		r := veri[i*kayit : (i+1)*kayit]
		var s float32
		for j := 0; j < boyut; j++ {
			s += math.Float32frombits(binary.LittleEndian.Uint32(r[8+j*4:])) * sorgu[j]
		}
		if s > eniyi[k-1] {
			p := k - 1
			for p > 0 && eniyi[p-1] < s {
				eniyi[p], eniyiID[p] = eniyi[p-1], eniyiID[p-1]
				p--
			}
			eniyi[p], eniyiID[p] = s, binary.LittleEndian.Uint64(r)
		}
	}
	for i := range eniyi {
		fmt.Printf("  %6d  %.4f\n", eniyiID[i], eniyi[i])
	}
}

// posix_fadvise standart syscall paketinde yok; ham çağrı (unix.Fadvise ile de yapılabilir).
func onbellektenAt(fd int) {
	const POSIX_FADV_DONTNEED = 4
	syscall.Syscall6(syscall.SYS_FADVISE64, uintptr(fd), 0, 0, POSIX_FADV_DONTNEED, 0, 0)
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "kullanım: ara read|mmap <dosya> [soguk] [seq]   (dosya: C sürümüyle ./ara uret)")
		os.Exit(2)
	}
	mod := os.Args[1]
	soguk, seq := false, false
	for _, a := range os.Args[3:] {
		soguk = soguk || a == "soguk"
		seq = seq || a == "seq"
	}
	f, err := os.Open(os.Args[2])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	boy := int(st.Size())
	adet := boy / kayit
	fd := int(f.Fd())
	if soguk {
		onbellektenAt(fd)
	}

	var once, sonra syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &once) // → getrusage
	basla := time.Now()

	switch mod {
	case "read":
		b := make([]byte, boy)
		if _, err := io.ReadFull(f, b); err != nil { // → read × n (çekirdekten kullanıcı belleğine kopya)
			panic(err)
		}
		ara(b, adet)
	case "mmap":
		m, err := syscall.Mmap(fd, 0, boy, syscall.PROT_READ, syscall.MAP_SHARED) // → mmap
		if err != nil {
			panic(err)
		}
		if seq {
			syscall.Madvise(m, syscall.MADV_SEQUENTIAL) // → madvise
		}
		ara(m, adet)      // sayfalar ilk dokunuşta page fault ile gelir
		syscall.Munmap(m) // → munmap
	default:
		fmt.Fprintln(os.Stderr, "mod read ya da mmap olmalı")
		os.Exit(2)
	}

	sure := time.Since(basla).Seconds()
	syscall.Getrusage(syscall.RUSAGE_SELF, &sonra)
	fmt.Printf("%s soguk=%v seq=%v: %d vektör, %.3f sn, minor fault %d, major fault %d\n",
		mod, soguk, seq, adet, sure, sonra.Minflt-once.Minflt, sonra.Majflt-once.Majflt)
}
