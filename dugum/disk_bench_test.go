
package dugum

import (
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func benchmarkDisk(b *testing.B, fsync bool) {
	klasor := b.TempDir()

	m, err := os.Create(filepath.Join(klasor, "metin.dat"))
	if err != nil {
		b.Fatal(err)
	}
	defer m.Close()

	v, err := os.Create(filepath.Join(klasor, "vektor.dat"))
	if err != nil {
		b.Fatal(err)
	}
	defer v.Close()

	var mu sync.Mutex
	ofsetler := make(map[uint64]int64)
	metin := []byte("Performans test metni")
	vektor := make([]byte, 1536)

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		id := uint64(i + 1)

		mu.Lock()

		if _, varMi := ofsetler[id]; varMi {
			mu.Unlock()
			continue
		}

		mb, err := m.Stat()
		if err != nil {
			b.Fatal(err)
		}

		vb, err := v.Stat()
		if err != nil {
			b.Fatal(err)
		}

		mKayit := make([]byte, 16+len(metin))
		binary.LittleEndian.PutUint64(mKayit[0:8], id)
		binary.LittleEndian.PutUint32(mKayit[8:12], uint32(len(metin)))
		binary.LittleEndian.PutUint32(mKayit[12:16], crc32.ChecksumIEEE(metin))
		copy(mKayit[16:], metin)

		vKayit := make([]byte, 1544)
		binary.LittleEndian.PutUint64(vKayit[0:8], id)
		copy(vKayit[8:], vektor)

		if _, err := m.WriteAt(mKayit, mb.Size()); err != nil {
			b.Fatal(err)
		}

		if fsync {
			if err := m.Sync(); err != nil {
				b.Fatal(err)
			}
		}

		if _, err := v.WriteAt(vKayit, vb.Size()); err != nil {
			b.Fatal(err)
		}

		if fsync {
			if err := v.Sync(); err != nil {
				b.Fatal(err)
			}
		}

		ofsetler[id] = mb.Size()

		mu.Unlock()
	}

	b.StopTimer()

	b.ReportMetric(
		float64(b.N)/b.Elapsed().Seconds(),
		"kayit/s",
	)
}

func BenchmarkDiskFsyncVar(b *testing.B) {
	benchmarkDisk(b, true)
}

func BenchmarkDiskFsyncYok(b *testing.B) {
	benchmarkDisk(b, false)
}
