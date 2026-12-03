//go:build linux

// 01 — write, writev, fsync, fdatasync (Go)
//
// metin.dat biçiminde kayıtları dosyanın sonuna ekler ve saniyedeki kayıt sayısını ölçer.
// Kayıt: [id: uint64][uzunluk: uint32][crc32: uint32][metin]   (little-endian)
//
// Kullanım: go run ./go <dosya> <adet> <yok|fsync|fdatasync> [writev]
//
//	go run ./go /tmp/m.dat 2000 fsync
//	go build -o yaz-go ./go && strace -f -c -e trace=write,writev,fsync,fdatasync ./yaz-go /tmp/m.dat 1000 fsync
package main

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// writev standart syscall paketinde sarmalanmamıştır; ham sistem çağrısıyla yapılır.
// (golang.org/x/sys/unix paketinde unix.Writev hazır vardır.)
func writev(fd int, parcalar ...[]byte) (int, error) {
	iov := make([]syscall.Iovec, len(parcalar))
	for i, p := range parcalar {
		iov[i].Base = &p[0]
		iov[i].SetLen(len(p))
	}
	n, _, e := syscall.Syscall(syscall.SYS_WRITEV, uintptr(fd), uintptr(unsafe.Pointer(&iov[0])), uintptr(len(iov)))
	if e != 0 {
		return int(n), e
	}
	return int(n), nil
}

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr, "kullanım: yaz <dosya> <adet> <yok|fsync|fdatasync> [writev]")
		os.Exit(2)
	}
	adet, _ := strconv.Atoi(os.Args[2])
	mod := os.Args[3]
	vektorlu := len(os.Args) > 4 && os.Args[4] == "writev"

	f, err := os.OpenFile(os.Args[1], os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644) // → openat
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fd := int(f.Fd())

	basla := time.Now()
	for i := 0; i < adet; i++ {
		metin := []byte(fmt.Sprintf("Kayıt %d: masaldaki bir cümle.", i))
		baslik := make([]byte, 16)
		binary.LittleEndian.PutUint64(baslik[0:], uint64(i))
		binary.LittleEndian.PutUint32(baslik[8:], uint32(len(metin)))
		binary.LittleEndian.PutUint32(baslik[12:], crc32.ChecksumIEEE(metin))

		if vektorlu {
			_, err = writev(fd, baslik, metin) // → writev: tek çağrı, ara kopya yok
		} else {
			_, err = f.Write(append(baslik, metin...)) // → write
		}
		if err != nil {
			panic(err)
		}
		switch mod {
		case "fsync":
			err = f.Sync() // → fsync
		case "fdatasync":
			err = syscall.Fdatasync(fd) // → fdatasync
		}
		if err != nil {
			panic(err)
		}
	}
	sure := time.Since(basla).Seconds()
	ek := ""
	if vektorlu {
		ek = "+writev"
	}
	fmt.Printf("%d kayıt, mod=%s%s: %.3f sn, %.0f kayıt/sn\n", adet, mod, ek, sure, float64(adet)/sure)
}
