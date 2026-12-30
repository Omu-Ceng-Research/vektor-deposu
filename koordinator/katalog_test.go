package koordinator

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func katalogAc(t *testing.T, dizin string) *Katalog {
	t.Helper()
	k, err := YeniKatalog(dizin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { k.Kapat() })
	return k
}

func TestKatalogShardVeKopyalar(t *testing.T) {
	dizin := t.TempDir()
	k := katalogAc(t, dizin)
	// Aynı shard'da biri yedek düğüm kullanan iki kayıt.
	var ikinci uint64 = 1
	for idShard(ikinci) != idShard(0) {
		ikinci++
	}
	beklenen := map[uint64][]uint32{0: {1, 2}, ikinci: {1, 5}, ^uint64(0): {3, 4}}
	for id, dugumler := range beklenen {
		girdi := slices.Clone(dugumler)
		if err := k.Kaydet(id, girdi); err != nil {
			t.Fatal(err)
		}
		girdi[0] = 99
		cikti, ok := k.Kopyalar(id)
		if !ok || !slices.Equal(cikti, dugumler) {
			t.Fatalf("ilk okuma %d: %v", id, cikti)
		}
		cikti[0] = 98
		if tekrar, _ := k.Kopyalar(id); !slices.Equal(tekrar, dugumler) {
			t.Fatalf("dışarıdaki değişiklik kataloğa yansıdı: %v", tekrar)
		}
	}
	if err := k.Kapat(); err != nil {
		t.Fatal(err)
	}
	k = katalogAc(t, dizin)
	if k.Sayi() != len(beklenen) {
		t.Fatalf("toplam %d", k.Sayi())
	}
	for id, dugumler := range beklenen {
		if got, ok := k.Kopyalar(id); !ok || !slices.Equal(got, dugumler) {
			t.Fatalf("yeniden açılış %d: %v", id, got)
		}
	}
	if err := k.Kaydet(0, []uint32{3, 4}); !errors.Is(err, ErrVar) {
		t.Fatalf("tekrar: %v", err)
	}
}

func TestKatalogYarimSonSatir(t *testing.T) {
	dizin := t.TempDir()
	yol := filepath.Join(dizin, "katalog.log")
	ilk := katalogSatiri(1, []uint32{1, 2})
	son := katalogSatiri(2, []uint32{3, 4})
	// CRC dahil bütün alanlar yazılmış olsa da satır sonu henüz yok.
	if err := os.WriteFile(yol, append(slices.Clone(ilk), son[:len(son)-1]...), 0o600); err != nil {
		t.Fatal(err)
	}
	k := katalogAc(t, dizin)
	if k.Sayi() != 1 || !k.VarMi(1) || k.VarMi(2) {
		t.Fatal("yarım satır kurtarma hatası")
	}
	if err := k.Kaydet(2, []uint32{3, 4}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(yol); err != nil || !bytes.Equal(b, append(ilk, son...)) {
		t.Fatalf("kuyruk temizlenmedi: %q %v", b, err)
	}
}

func TestKatalogBozukTamSatirSilinmez(t *testing.T) {
	ilk := katalogSatiri(1, []uint32{2, 3})
	bozuk := katalogSatiri(2, []uint32{3, 4})
	bozuk[0] = '9'
	for ad, satir := range map[string][]byte{
		"son":       bozuk,
		"orta":      append(slices.Clone(bozuk), katalogSatiri(3, []uint32{1, 2})...),
		"tekrar":    ilk,
		"ayniDugum": katalogSatiri(2, []uint32{4, 4}),
	} {
		t.Run(ad, func(t *testing.T) {
			dizin := t.TempDir()
			yol := filepath.Join(dizin, "katalog.log")
			once := append(slices.Clone(ilk), satir...)
			if err := os.WriteFile(yol, once, 0o600); err != nil {
				t.Fatal(err)
			}
			if k, err := YeniKatalog(dizin); err == nil {
				k.Kapat()
				t.Fatal("bozuk dosya kabul edildi")
			}
			if sonra, err := os.ReadFile(yol); err != nil || !bytes.Equal(sonra, once) {
				t.Fatalf("dosya korunmadı: %v", err)
			}
		})
	}
}

func TestKatalogGecersizKopyalar(t *testing.T) {
	dizin := t.TempDir()
	k := katalogAc(t, dizin)
	for _, dugumler := range [][]uint32{nil, {0, 2}, {1, 2, 1}} {
		if err := k.Kaydet(1, dugumler); err == nil {
			t.Fatalf("geçersiz kopyalar kabul edildi: %v", dugumler)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dizin, "katalog.log")); err != nil || len(b) != 0 || k.Sayi() != 0 {
		t.Fatalf("geçersiz kayıt yazıldı: %q %v", b, err)
	}
}

func TestKatalogEszamanliKaydet(t *testing.T) {
	dizin := t.TempDir()
	k := katalogAc(t, dizin)
	const n = 24
	sonuc := make(chan error, n*2)
	for i := range n {
		for range 2 {
			go func() {
				id := uint64(i)
				err := k.Kaydet(id, []uint32{2, 4})
				k.VarMi(id)
				k.Kopyalar(id)
				k.Sayi()
				sonuc <- err
			}()
		}
	}
	basari := 0
	for range n * 2 {
		if err := <-sonuc; err == nil {
			basari++
		} else if !errors.Is(err, ErrVar) {
			t.Fatal(err)
		}
	}
	if err := k.Kapat(); err != nil {
		t.Fatal(err)
	}
	if basari != n || katalogAc(t, dizin).Sayi() != n {
		t.Fatalf("her ID bir kez yazılmalı, başarı sayısı %d", basari)
	}
}

func TestKatalogSyncHatasi(t *testing.T) {
	// Linux'ta pipe'a write başarılı olur, fsync hata verir.
	oku, yaz, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer oku.Close()
	k := katalogAc(t, t.TempDir())
	if err := k.dosya.Close(); err != nil {
		t.Fatal(err)
	}
	k.dosya = yaz
	for _, id := range []uint64{1, 2} {
		if err := k.Kaydet(id, []uint32{1, 2}); err == nil || k.VarMi(id) || k.Sayi() != 0 {
			t.Fatalf("eşitleme hatasında başarı veya görünür kayıt: %d", id)
		}
	}
	if err := yaz.Close(); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if _, err := b.ReadFrom(oku); err != nil || !bytes.Equal(b.Bytes(), katalogSatiri(1, []uint32{1, 2})) {
		t.Fatalf("yalnızca ilk write yapılmalı: %q %v", b.Bytes(), err)
	}
}

// Bir düğümde kalan ama R onayı alamayan kayıt yeniden açılışta görünmemeli.
func TestKatalogEksikOnayYenidenAcilis(t *testing.T) {
	dizin := t.TempDir()
	kume, err := YeniKume(dizin)
	if err != nil {
		t.Fatal(err)
	}
	saglam := yeniSahteDugum(t, kume)
	arizali := yeniSahteDugum(t, kume)
	arizali.kaydetHata = true
	ac := func() *ShardYerlesim {
		t.Helper()
		y, err := YeniShardYerlesim(kume, 2, dizin)
		if err != nil {
			t.Fatal(err)
		}
		return y
	}
	y := ac()
	ctx := t.Context()
	v := birimVektor(1)
	if err := y.Ekle(ctx, 42, "deneme", v); !errors.Is(err, ErrYetersizKopya) {
		t.Fatalf("eksik onay: %v", err)
	}
	if _, bulundu, err := saglam.depo.Getir(42); err != nil || !bulundu {
		t.Fatalf("tek düğümde kayıt bekleniyordu: %v", err)
	}
	if err := y.katalog.Kapat(); err != nil {
		t.Fatal(err)
	}
	y = ac()
	defer y.katalog.Kapat()
	if _, err := y.Getir(ctx, 42); !errors.Is(err, ErrBulunamadi) || y.Toplam() != 0 {
		t.Fatalf("kayıt GET veya STATS içinde göründü: %v", err)
	}
	if sonuc, cevap, _, err := y.Sor(ctx, v, 1); err != nil || cevap != 2 || len(sonuc) != 0 {
		t.Fatalf("ASK sonucu %v, cevap sayısı %d, hata %v", sonuc, cevap, err)
	}
	yedek := yeniSahteDugum(t, kume)
	if err := y.Ekle(ctx, 42, "deneme", v); err != nil {
		t.Fatal(err)
	}
	kopyalar, ok := y.katalog.Kopyalar(42)
	if !ok || len(kopyalar) != 2 || !slices.Contains(kopyalar, saglam.dugumID) || !slices.Contains(kopyalar, yedek.dugumID) {
		t.Fatalf("gerçek kopyalar kaydedilmedi: %v", kopyalar)
	}
}

// Gerçek katalog.log üzerinde seçilen işlemi bir kez başarısız kılar.
// Yeniden açılış normal dosya işlemleriyle yapılır.
type hataliKatalogDosyasi struct {
	katalogDosyasi
	yazma, esitleme, kesme error
}

func (f *hataliKatalogDosyasi) Write(b []byte) (int, error) {
	if err := f.yazma; err != nil {
		f.yazma = nil
		n, yazErr := f.katalogDosyasi.Write(b[:len(b)/2])
		if yazErr != nil {
			return n, yazErr
		}
		return n, err
	}
	return f.katalogDosyasi.Write(b)
}

func (f *hataliKatalogDosyasi) Sync() error {
	if err := f.esitleme; err != nil {
		f.esitleme = nil
		return err
	}
	return f.katalogDosyasi.Sync()
}

func (f *hataliKatalogDosyasi) Truncate(boy int64) error {
	if err := f.kesme; err != nil {
		f.kesme = nil
		return err
	}
	return f.katalogDosyasi.Truncate(boy)
}

func TestKatalogSyncSonrasiYenidenAcilis(t *testing.T) {
	dizin := t.TempDir()
	k := katalogAc(t, dizin)
	once, err := k.dosya.Stat()
	if err != nil {
		t.Fatal(err)
	}
	syncHatasi := errors.New("deneysel Sync hatası")
	k.dosya = &hataliKatalogDosyasi{katalogDosyasi: k.dosya, esitleme: syncHatasi}
	if err := k.Kaydet(42, []uint32{1, 2}); !errors.Is(err, syncHatasi) {
		t.Fatalf("Sync hatası bekleniyordu: %v", err)
	}
	if k.VarMi(42) || k.Sayi() != 0 {
		t.Fatal("hatalı kayıt çalışan süreçte göründü")
	}
	sonra, err := k.dosya.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if sonra.Size() != once.Size() {
		t.Errorf("Sync hatası sonrası boyut %d, beklenen %d", sonra.Size(), once.Size())
	}
	if err := k.Kaydet(43, []uint32{1, 2}); !errors.Is(err, syncHatasi) {
		t.Fatalf("hata sonrası yeni yazma engellenmedi: %v", err)
	}
	if err := k.Kapat(); err != nil {
		t.Fatal(err)
	}
	acilan := katalogAc(t, dizin)
	if acilan.VarMi(42) || acilan.Sayi() != 0 {
		t.Errorf("yeniden açılışta VarMi(42)=%v, Sayi()=%d", acilan.VarMi(42), acilan.Sayi())
	}
}

func TestKatalogKismiYazmaGeriAlinir(t *testing.T) {
	dizin := t.TempDir()
	k := katalogAc(t, dizin)
	if err := k.Kaydet(1, []uint32{2, 3}); err != nil {
		t.Fatal(err)
	}
	yol := filepath.Join(dizin, "katalog.log")
	once, err := os.ReadFile(yol)
	if err != nil {
		t.Fatal(err)
	}
	yazmaHatasi := errors.New("deneysel kısmi yazma hatası")
	k.dosya = &hataliKatalogDosyasi{katalogDosyasi: k.dosya, yazma: yazmaHatasi}
	if err := k.Kaydet(2, []uint32{1, 2}); !errors.Is(err, yazmaHatasi) {
		t.Fatalf("yazma hatası bekleniyordu: %v", err)
	}
	if sonra, err := os.ReadFile(yol); err != nil || !bytes.Equal(once, sonra) {
		t.Errorf("ilk kayıt dışında veri kaldı veya dosya değişti: %q %v", sonra, err)
	}
	if err := k.Kapat(); err != nil {
		t.Fatal(err)
	}
	acilan := katalogAc(t, dizin)
	if !acilan.VarMi(1) || acilan.VarMi(2) || acilan.Sayi() != 1 {
		t.Fatal("yalnızca onaylı ilk kayıt korunmalı")
	}
}

func TestKatalogGeriAlmaHatasi(t *testing.T) {
	k := katalogAc(t, t.TempDir())
	syncHatasi := errors.New("deneysel Sync hatası")
	kesmeHatasi := errors.New("deneysel Truncate hatası")
	k.dosya = &hataliKatalogDosyasi{katalogDosyasi: k.dosya, esitleme: syncHatasi, kesme: kesmeHatasi}
	for _, id := range []uint64{1, 2} {
		err := k.Kaydet(id, []uint32{1, 2})
		if !errors.Is(err, syncHatasi) || !errors.Is(err, kesmeHatasi) {
			t.Fatalf("iki hata da korunmalı: %v", err)
		}
		if k.VarMi(id) || k.Sayi() != 0 {
			t.Fatal("başarısız işlem görünür oldu")
		}
	}
}
