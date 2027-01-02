package dugum

// ★★★ BU DOSYA SİZİN YAZACAĞINIZ KISIMDIR (Görev A: sistem çağrılarıyla diske yazma) ★★★
//
// DiskDepo, Depo arayüzünü (depo.go) diske yazarak gerçekleştirmektedir. Düğüm
// "-depo disk" parametresiyle (docker-compose.yml'de DEPO=disk) bu depoyu kullanmaktadır.
// Bütün ayrıntılar ödev dokümanının "Görev A" bölümündedir. Özet:
//
// DOSYALAR (veri klasöründe, ikisi de yalnızca sona ekleme ile yazılmaktadır):
//
//	metin.dat   [id: uint64][uzunluk: uint32][crc32: uint32][metin: uzunluk bayt]
//	vektor.dat  [id: uint64][384 × float32]            (sabit 1544 bayt)
//
//	Bütün sayılar little-endian'dır. crc32, metin baytlarının IEEE CRC32 değeridir.
//
// KAYDET (yazma sırası değiştirilmemelidir):
//
//  1. metin.dat sonuna ekleyiniz → fsync
//  2. vektor.dat sonuna ekleyiniz → fsync
//  3. Ancak bundan sonra nil döndürünüz.
//
//	Aynı id ikinci kez gelirse diske yazmadan nil döndürünüz.
//
// AÇILIŞ (kill -9 sonrası kurtarma):
//
//  1. metin.dat'ı baştan okuyunuz, her kaydın CRC'sini doğrulayınız ve bellekte
//     id → dosya ofseti haritasını kurunuz. Sondaki yarım ya da bozuk kaydı
//     ftruncate ile kesiniz.
//  2. vektor.dat boyutu 1544'ün katı değilse sondaki yarım kaydı kesiniz.
//     (metin.dat'ta olmayan id'lerin vektörleri ne olacak? Kurgulayınız.)
//  3. vektor.dat'ı mmap ile belleğe eşleyiniz.
//
// ARA:
//
//	mmap edilmiş vektor.dat üzerinde brute-force iç çarpım yapınız (vektor.IcCarpim,
//	vektor.EnIyiK hazırdır). Dosya büyüdükçe eşlemenin nasıl genişletileceğini
//	kurgulayınız ve README'de açıklayınız. Ara sürerken Kaydet gelebilmektedir.
//
// Kullanılabilecek paketler: os, syscall, golang.org/x/sys/unix, encoding/binary,
// hash/crc32, sync. Hazır veritabanı kütüphanesi kullanılamaz.

import (
	"os" //dosya aççmak ve yazmak için
	"sync" //kilit
	"encoding/binary" //sayıları bayta çevirmek için 
	"hash/crc32" //kontrol sayısı için
	"errors" // iki hatayı birleştirmek için
	"path/filepath" // klasör ve dosya adını birleştirmek için
	"log" // mesaj basmak için
	"fmt" //hata mesajı oluşturur
	"io" //EOF, dosyanın sonu

	"vektordeposu/vektor" // Sonuc
)

type DiskDepo struct {
	klasor string // dosyaların durduğu klasör
	mu sync.RWMutex // kilit
	metinF *os.File // açık metin.dat //dosyanın kendisi değil ona giden adres
	vektorF *os.File // açık vektör.dat
	ofset map[uint64]int64 // id-> metin.dattaki yeri
	metinSonu int64 // metin.datın boyu(bayt)
	// TODO: açık dosyalar, id → ofset haritası, mmap edilmiş bölge, kilitler...
}

const baslikBoyu = 16 
const enUzunMetin = 4096 //cümle en fazla 4096 bayt
const vektorKaydiBoyu = 8 + vektor.Bayt //id(8)+ sayılar(1536)= 1544

//metinKaydı cümleyi metin.dat a yazılacak baytlara çevirir.
func metinKaydi(id uint64, metin string) []byte {
	b := make([]byte, baslikBoyu+len(metin))
	binary.LittleEndian.PutUint64(b[0:], id)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(metin)))
	binary.LittleEndian.PutUint32(b[12:], crc32.ChecksumIEEE([]byte(metin)))
	copy(b[baslikBoyu:], metin)
	return b
}
// AcDiskDepo, klasördeki dosyaları açmakta (yoksa oluşturmakta), kurtarma
// adımlarını uygulamakta ve depoyu kullanıma hazırlamaktadır.
func AcDiskDepo(klasor string) (*DiskDepo, error) {
	d := &DiskDepo{klasor: klasor, ofset: map[uint64]int64{}}
	bayrak := os.O_RDWR | os.O_CREATE | os.O_APPEND

	var err error
	d.metinF, err = os.OpenFile(filepath.Join(klasor, "metin.dat"), bayrak, 0o644)
	if err != nil {
		return nil, err
	}
	d.vektorF, err = os.OpenFile(filepath.Join(klasor, "vektor.dat"), bayrak, 0o644)
	if err != nil {
		d.metinF.Close()
		return nil, err
	}

	if err := klasoruKaydet(klasor); err != nil {
		d.Kapat()
		return nil, err
	}

	if err := d.kurtar(); err != nil {
		d.Kapat()
		return nil, err
	}
	return d, nil
}

func klasoruKaydet(klasor string) error { //yeni dosyaların adlarını da diske kalıcı yazar.
	k, err := os.Open(klasor)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.Sync()
}
// kayitOku, metin.dat'ta verilen yerdeki kaydı okuyup sağlam mı diye bakar.
func (d *DiskDepo) kayitOku(yer int64) (id uint64, boy int64, saglam bool, err error) {
	baslik := make([]byte, baslikBoyu)
	if _, err := d.metinF.ReadAt(baslik, yer); err == io.EOF {
		return 0, 0, false, nil // dosya bitti ya da etiket yarım
	} else if err != nil {
		return 0, 0, false, err
	}
	id = binary.LittleEndian.Uint64(baslik[0:])
	uzunluk := binary.LittleEndian.Uint32(baslik[8:])
	crc := binary.LittleEndian.Uint32(baslik[12:])
	if uzunluk == 0 || uzunluk > enUzunMetin {
		return 0, 0, false, nil // etiket bozuk
	}

	metin := make([]byte, uzunluk)
	if _, err := d.metinF.ReadAt(metin, yer+baslikBoyu); err == io.EOF {
		return 0, 0, false, nil // cümle yarım
	} else if err != nil {
		return 0, 0, false, err
	}
	if crc32.ChecksumIEEE(metin) != crc {
		return 0, 0, false, nil // cümle bozuk
	}
	return id, baslikBoyu + int64(uzunluk), true, nil
}

func kes(f *os.File, boy int64) error {//dosyayı verilen boya indirir, zaten o boydaysa dokunmaz.
	bilgi, err := f.Stat()
	if err != nil {
		return err
	}
	if bilgi.Size() == boy {
		return nil
	}
	log.Printf("%s: yarım kalan %d bayt kesiliyor", filepath.Base(f.Name()), bilgi.Size()-boy)
	if err := f.Truncate(boy); err != nil {
		return err
	}
	return f.Sync()
}

func (d *DiskDepo) kurtar() error {//kurtar, düğüm açılırken dosyaları okur, listeyi yeniden kurar ve yarım kalan son kaydı keser
	
	var yer, sonYer, metinSayisi int64 //metin.dat'ı baştan oku, listeyi kur
	var sonID uint64
	for {
		id, boy, saglam, err := d.kayitOku(yer)
		if err != nil {
			return err
		}
		if !saglam {
			break
		}
		d.ofset[id] = yer
		sonID, sonYer = id, yer
		yer += boy
		metinSayisi++
	}

	bilgi, err := d.vektorF.Stat()//vektor.dat'ta kaç tam kayıt var?
	if err != nil {
		return err
	}
	vektorSayisi := bilgi.Size() / vektorKaydiBoyu

	if fark := metinSayisi - vektorSayisi; fark < -1 || fark > 1 {//Çökme en fazla bi kayıt fark bırakır, fazlası bozulmadır: silmeden durur
		return fmt.Errorf("dosyalar uyuşmuyor: metin.dat %d, vektor.dat %d kayıt", metinSayisi, vektorSayisi)
	}

	if metinSayisi > vektorSayisi {//cümlesi var ama sayıları yoksa o son kaydı at, OK denmemişti
		delete(d.ofset, sonID)
		yer = sonYer
		metinSayisi--
	}

	if err := kes(d.metinF, yer); err != nil {//iki dosyanın yarım kalan sonunu kes
		return err
	}
	if err := kes(d.vektorF, metinSayisi*vektorKaydiBoyu); err != nil {
		return err
	}
	d.metinSonu = yer
	log.Printf("diskten %d kayıt yüklendi", metinSayisi)
	return nil
}
func sonaEkle(f *os.File, b []byte) error { //baytları dosyanın sonuna yazar ve diske inmesini bekler.
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}

func (d *DiskDepo) Kaydet(id uint64, metin string, v []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if _, kayitli := d.ofset[id]; kayitli {//numara zaten varsa ikinci kez yazma
		return nil
	}

	kayit := metinKaydi(id, metin) //önce cümle
	if err := sonaEkle(d.metinF, kayit); err != nil {
		log.Fatalf("metin.dat yazılamadı, düğüm duruyor: %v", err)
	}

	vektorKaydi := make([]byte, 8+len(v)) //sonra sayılar
	binary.LittleEndian.PutUint64(vektorKaydi, id)
	copy(vektorKaydi[8:], v)
	if err := sonaEkle(d.vektorF, vektorKaydi); err != nil {
		log.Fatalf("vektor.dat yazılamadı, düğüm duruyor: %v", err)
	}

	d.ofset[id] = d.metinSonu //ikisi de diskte; listeye ekle, tamam de
	d.metinSonu += int64(len(kayit))
	return nil
}

func (d *DiskDepo) Getir(id uint64) (string, bool, error) {
	
	d.mu.RLock() //listeden yerini bul
	yer, kayitli := d.ofset[id]
	d.mu.RUnlock()
	if !kayitli {
		return "", false, nil
	}

	baslik := make([]byte, baslikBoyu) //16 baytlık etiketi oku, uzunluğu öğren
	if _, err := d.metinF.ReadAt(baslik, yer); err != nil {
		return "", false, err
	}
	uzunluk := binary.LittleEndian.Uint32(baslik[8:])

	metin := make([]byte, uzunluk) //etiketin hemen arkasından cümleyi okur
	if _, err := d.metinF.ReadAt(metin, yer+baslikBoyu); err != nil {
		return "", false, err
	}
	return string(metin), true, nil
}

func (d *DiskDepo) Ara(sorgu []float32, k int) ([]vektor.Sonuc, error) {
	// TODO
	return nil, ErrYapilmadi
}

func (d *DiskDepo) Sayi() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.ofset)
}

func (d *DiskDepo) Kapat() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return errors.Join(d.metinF.Close(), d.vektorF.Close())
}
