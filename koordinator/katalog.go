package koordinator

import (
	"bufio"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Üretimde *os.File kullanılır. Testlerde seçilen dosya işlemi hata döndürebilir.
type katalogDosyasi interface {
	io.ReadWriteCloser
	Stat() (os.FileInfo, error)
	Sync() error
	Truncate(int64) error
}

// Katalog, her shard içinde kayıt ID'sini gerçekten onay veren düğümlere
// eşler. Aynı shard'ın eski kayıtları farklı yedeklerde bulunabilir.
type Katalog struct {
	mu          sync.RWMutex
	dosya       katalogDosyasi
	kayitlar    [shardSayisi]map[uint64][]uint32
	sayi        int
	yazmaHatasi error
}

// YeniKatalog, koordinatör istemci kabul etmeden önce katalog.log'u yükler.
func YeniKatalog(veriKlasoru string) (*Katalog, error) {
	if err := os.MkdirAll(veriKlasoru, 0o755); err != nil {
		return nil, err
	}
	dizin, err := os.Open(veriKlasoru)
	if err != nil {
		return nil, err
	}
	defer dizin.Close()
	f, err := os.OpenFile(filepath.Join(veriKlasoru, "katalog.log"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	k := &Katalog{dosya: f}
	for i := range k.kayitlar {
		k.kayitlar[i] = make(map[uint64][]uint32)
	}
	if err := k.yukle(); err != nil {
		f.Close()
		return nil, err
	}
	// Yeni dosyanın dizin kaydı da kalıcı olmalı.
	if err := dizin.Sync(); err != nil {
		f.Close()
		return nil, err
	}
	return k, nil
}

// Satır: id shard kopyaSayısı düğüm1 ... düğümR crc32\n
// CRC, son boşluktan önceki baytları kapsar.
func katalogSatiri(id uint64, dugumler []uint32) []byte {
	b := fmt.Appendf(nil, "%d %d %d", id, idShard(id), len(dugumler))
	for _, d := range dugumler {
		b = strconv.AppendUint(append(b, ' '), uint64(d), 10)
	}
	return fmt.Appendf(b, " %08x\n", crc32.ChecksumIEEE(b))
}

func kopyalariDogrula(dugumler []uint32) error {
	if len(dugumler) == 0 {
		return ErrYetersizKopya
	}
	for i, d := range dugumler {
		if d == 0 || slices.Contains(dugumler[:i], d) {
			return fmt.Errorf("geçersiz veya tekrarlanan düğüm: %d", d)
		}
	}
	return nil
}

func (k *Katalog) satirYukle(satir string) error {
	son := strings.LastIndexByte(satir, ' ')
	if son < 0 || fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(satir[:son]))) != satir[son+1:] {
		return fmt.Errorf("CRC32 uyuşmuyor")
	}
	alan := strings.Split(satir[:son], " ")
	if len(alan) < 4 {
		return fmt.Errorf("eksik alan")
	}
	id, err := strconv.ParseUint(alan[0], 10, 64)
	if err != nil {
		return err
	}
	shard := idShard(id)
	if alan[1] != strconv.FormatUint(shard, 10) || alan[2] != strconv.Itoa(len(alan)-3) {
		return fmt.Errorf("shard veya kopya sayısı uyuşmuyor")
	}
	if _, varMi := k.kayitlar[shard][id]; varMi {
		return fmt.Errorf("tekrarlanan kayıt: %d", id)
	}
	dugumler := make([]uint32, len(alan)-3)
	for i, s := range alan[3:] {
		d, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return err
		}
		dugumler[i] = uint32(d)
	}
	if err := kopyalariDogrula(dugumler); err != nil {
		return err
	}
	k.kayitlar[shard][id] = dugumler
	k.sayi++
	return nil
}

func (k *Katalog) yukle() error {
	oku := bufio.NewReader(k.dosya)
	var boy int64
	for {
		satir, err := oku.ReadString('\n')
		if err == io.EOF {
			// Yalnızca satır sonu eksik kuyruğu at. Tam satır bozuksa dur.
			if len(satir) > 0 {
				if err := k.dosya.Truncate(boy); err != nil {
					return err
				}
			}
			return k.dosya.Sync()
		}
		if err != nil {
			return err
		}
		if err := k.satirYukle(satir[:len(satir)-1]); err != nil {
			return fmt.Errorf("katalog.log satır %d: %w", k.sayi+1, err)
		}
		boy += int64(len(satir))
	}
}

// VarMi, verilen kayıt kimliğinin katalogda olup olmadığını döndürür.
func (k *Katalog) VarMi(id uint64) bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	_, ok := k.kayitlar[idShard(id)][id]
	return ok
}

// Kopyalar, sıralama gibi işlemlerin kataloğu değiştirmemesi için kopya verir.
func (k *Katalog) Kopyalar(id uint64) ([]uint32, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	dugumler, ok := k.kayitlar[idShard(id)][id]
	return slices.Clone(dugumler), ok
}

// Kaydet, ShardYerlesim.Ekle'nin R farklı onay toplamasından sonra çağrılır.
// Kilit ağ çağrılarını kapsamaz. Okuyucular kaydı ancak fsync sonrası görür.
func (k *Katalog) Kaydet(id uint64, dugumler []uint32) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	shard := idShard(id)
	if _, varMi := k.kayitlar[shard][id]; varMi {
		return ErrVar
	}
	// Yarım kalmış olabilecek bir satırın arkasına yazma.
	if k.yazmaHatasi != nil {
		return k.yazmaHatasi
	}
	if err := kopyalariDogrula(dugumler); err != nil {
		return err
	}
	bilgi, err := k.dosya.Stat()
	if err != nil {
		return err
	}
	satir := katalogSatiri(id, dugumler)
	n, err := k.dosya.Write(satir)
	if err == nil && n != len(satir) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = k.dosya.Sync()
	}
	if err != nil {
		// Kısmi yazıyı veya Sync hatası alan tam satırı geri al.
		// Kesme başarılı olsa da depolama hatasının giderildiğini bilemeyiz.
		// Bu nedenle yeniden açılışa kadar yeni yazmaları durdur.
		if kesmeErr := k.dosya.Truncate(bilgi.Size()); kesmeErr != nil {
			err = errors.Join(err, fmt.Errorf("katalog geri alınamadı: %w", kesmeErr))
		} else if syncErr := k.dosya.Sync(); syncErr != nil {
			err = errors.Join(err, fmt.Errorf("katalog kesildikten sonra eşitlenemedi: %w", syncErr))
		}
		k.yazmaHatasi = err
		return err
	}
	k.kayitlar[shard][id] = slices.Clone(dugumler)
	k.sayi++
	return nil
}

// Sayi, katalogdaki toplam kayıt sayısını döndürür (STATS -> TOPLAM).
func (k *Katalog) Sayi() int {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.sayi
}

func (k *Katalog) Kapat() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.dosya.Close()
}
