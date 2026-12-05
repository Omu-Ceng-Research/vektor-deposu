// onbellek: bir dosyanın sayfa önbelleğindeki (page cache) payını göstermekte ve dosyayı
// önbellekten atmaktadır. Soğuk önbellek ölçümleri (M1, M5) için hazır verilmektedir.
//
// Çalıştırınız (düğüm konteynerinde, docker compose exec dugum ...):
//
//	onbellek durum /veri/dugum-1/vektor.dat      dosyanın yüzde kaçı bellekte?
//	onbellek bosalt /veri/dugum-1/vektor.dat     dosyanın sayfaları önbellekten atılır
//
// "bosalt", echo 3 > /proc/sys/vm/drop_caches gibi bütün sistemi değil yalnızca verilen
// dosyayı etkilemekte ve root yetkisi gerektirmemektedir; Docker Desktop'ta da çalışmaktadır.
//
// Kullanılan sistem çağrıları (strace -e trace=mmap,mincore,fadvise64,fdatasync onbellek ...):
//
//	durum:  mmap + mincore     sayfa başına "bellekte mi?" bilgisi
//	bosalt: fdatasync + posix_fadvise(POSIX_FADV_DONTNEED)
//	        Kirli (diske henüz yazılmamış) sayfalar atılamadığı için önce fdatasync yapılmaktadır.
package main

import (
	"fmt"    // Printf, Fprintln
	"os"     // Args, Open, Exit
	"unsafe" // Pointer

	"golang.org/x/sys/unix" // Mmap, Syscall(SYS_MINCORE), Fadvise, Fdatasync, Getpagesize
)

func main() {
	if len(os.Args) < 3 || (os.Args[1] != "durum" && os.Args[1] != "bosalt") {
		fmt.Fprintln(os.Stderr, "kullanım: onbellek durum|bosalt <dosya>...")
		os.Exit(2)
	}
	hata := false
	for _, ad := range os.Args[2:] {
		var err error
		if os.Args[1] == "bosalt" {
			err = bosalt(ad)
		}
		if err == nil {
			err = durum(ad)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", ad, err)
			hata = true
		}
	}
	if hata {
		os.Exit(1)
	}
}

func durum(ad string) error {
	f, err := os.Open(ad)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	boyut := st.Size()
	if boyut == 0 {
		fmt.Printf("%s: boş dosya\n", ad)
		return nil
	}
	// Eşleme sayfalara dokunmamaktadır; yalnızca mincore için adres aralığı sağlamaktadır.
	m, err := unix.Mmap(int(f.Fd()), 0, int(boyut), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	defer unix.Munmap(m)
	sayfa := int64(unix.Getpagesize())
	vec := make([]byte, (boyut+sayfa-1)/sayfa)
	// x/sys/unix'te mincore sarmalayıcısı olmadığı için çağrı doğrudan yapılmaktadır.
	_, _, e := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&m[0])), uintptr(len(m)),
		uintptr(unsafe.Pointer(&vec[0])))
	if e != 0 {
		return e
	}
	var bellekte int64
	for _, v := range vec {
		bellekte += int64(v & 1)
	}
	fmt.Printf("%s: %.1f MB, %d / %d sayfa bellekte (%%%.1f)\n", ad, float64(boyut)/1e6,
		bellekte, len(vec), 100*float64(bellekte)/float64(len(vec)))
	return nil
}

func bosalt(ad string) error {
	f, err := os.OpenFile(ad, os.O_RDWR, 0)
	if err != nil {
		f, err = os.Open(ad) // yazma izni yoksa yalnızca temiz sayfalar atılabilmektedir
		if err != nil {
			return err
		}
	} else if err := unix.Fdatasync(int(f.Fd())); err != nil {
		f.Close()
		return err
	}
	defer f.Close()
	return unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
}
