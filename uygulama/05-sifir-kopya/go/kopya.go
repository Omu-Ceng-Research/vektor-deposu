//go:build linux

// 05 — sıfır kopya (Go): elle read+write döngüsü ile io.Copy karşılaştırması
//
// DİKKAT: Go, Linux'ta io.Copy(*net.TCPConn, *os.File) çağrısında sendfile'ı KENDİLİĞİNDEN
// kullanmaktadır. Yani "iocopy" modu aslında sıfır kopyadır. Bunu strace ile görünüz:
//
//	go build -o kopya-go ./go
//	strace -f -c -e trace=read,write,sendfile ./kopya-go readwrite /tmp/buyuk.bin
//	strace -f -c -e trace=read,write,sendfile ./kopya-go iocopy    /tmp/buyuk.bin
//
// Test dosyası: C sürümüyle  ./kopya uret /tmp/buyuk.bin 512
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "kullanım: kopya-go readwrite|iocopy <dosya>")
		os.Exit(2)
	}
	mod := os.Args[1]

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	bitti := make(chan int64)
	go func() { // alıcı: gelen her şeyi okuyup atar
		c, _ := ln.Accept()
		n, _ := io.Copy(io.Discard, c)
		bitti <- n
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		panic(err)
	}
	f, err := os.Open(os.Args[2])
	if err != nil {
		panic(err)
	}
	st, _ := f.Stat()

	basla := time.Now()
	switch mod {
	case "readwrite":
		b := make([]byte, 64*1024)
		for {
			n, err := f.Read(b) // → read: çekirdek → kullanıcı belleği
			if n > 0 {
				if _, werr := conn.Write(b[:n]); werr != nil { // → write: kullanıcı → çekirdek
					panic(werr)
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				panic(err)
			}
		}
	case "iocopy":
		if _, err := io.Copy(conn, f); err != nil { // → sendfile (Go bunu kendisi seçer)
			panic(err)
		}
	default:
		fmt.Fprintln(os.Stderr, "mod readwrite ya da iocopy olmalı")
		os.Exit(2)
	}
	conn.Close()
	alinan := <-bitti
	sure := time.Since(basla).Seconds()
	fmt.Printf("%-9s: %.0f MB gönderildi (%d bayt alındı), %.3f sn, %.0f MB/s\n",
		mod, float64(st.Size())/1e6, alinan, sure, float64(st.Size())/1e6/sure)
}
