// File: cmd/millionloader/main.go
// Author: TASK-2
// Purpose: Loader and T5 smoke check for 1,000,000 records. Writes metin.dat
//   and vektor.dat in exact DiskDepo binary format using buffered I/O plus a
//   final fsync on both files, opens the directory via AcDiskDepo to verify
//   all records load, and checks that warm Ara(k=10) finishes under 2 seconds.
// Imports:
//   - bufio: NewWriterSize for fast sequential file writes
//   - encoding/binary: LittleEndian for DiskDepo binary record encoding
//   - errors: New for flag validation errors
//   - flag: FlagSet and ContinueOnError for CLI flag parsing
//   - fmt: Appendf, Errorf and Fprintf for record text and CLI output
//   - hash/crc32: ChecksumIEEE for metin.dat record checksums
//   - io: Writer for testable CLI output
//   - math: Float32bits and Sqrt for unit-length vectors
//   - os: Args, Exit, MkdirAll, OpenFile, Stderr and Stdout
//   - path/filepath: Join for metin.dat and vektor.dat paths
//   - time: Millisecond, Now, Second and Since for latency checks
//   - vektordeposu/dugum: AcDiskDepo to verify and query the generated store
//   - vektordeposu/vektor: Bayt and Boyut for vector layout sizes
// Exports:
//   - none

package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"vektordeposu/dugum"
	"vektordeposu/vektor"
)

// File names, record layout sizes, and defaults for the T5 loader.
const (
	textFileName     = "metin.dat"
	vectorFileName   = "vektor.dat"
	recordIDSize     = 8
	float32Size      = 4
	vectorRecordSize = recordIDSize + vektor.Bayt
	writeBufferSize  = 4 * 1024 * 1024
	defaultCount     = 1000000
	t5TopK           = 10
	t5MaxWarmLatency = 2 * time.Second
)

// Validation errors returned when CLI flags are missing or out of range.
var (
	errMissingDir   = errors.New("dir flag is required")
	errInvalidCount = errors.New("count must be positive")
)

// main executes the T5 loader CLI and exits with code 1 on error.
// Author: TASK-2
// Time: O(count * d) for d = vektor.Boyut.
// Space: O(writeBufferSize + count) during write and AcDiskDepo verification.
// Syscalls: mkdirat, openat, write, fsync, fstat, pread64, mmap, munmap, close
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if _, printErr := fmt.Fprintf(os.Stderr, "error: %v\n", err); printErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

// run parses CLI flags, generates count records in dirPath, and verifies the
// dataset and warm Ara latency through AcDiskDepo.
// Author: TASK-2
// Time: O(count * d) for generation, open scan, and two Ara calls.
// Space: O(writeBufferSize + count).
// Syscalls: mkdirat, openat, write, fsync, fstat, pread64, mmap, munmap, close
func run(args []string, output io.Writer) error {
	flagSet := flag.NewFlagSet("millionloader", flag.ContinueOnError)
	flagSet.SetOutput(output)
	dirPath := flagSet.String("dir", "", "target directory for metin.dat and vektor.dat")
	count := flagSet.Int("count", defaultCount, "number of records to generate")
	seed := flagSet.Uint64("seed", 1, "deterministic seed for generated vectors")
	if err := flagSet.Parse(args); err != nil {
		return err
	}
	if *dirPath == "" {
		return errMissingDir
	}
	startedAt := time.Now()
	if err := generateDataset(*dirPath, *count, *seed); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(output, "generated %d records in %s\n", *count, time.Since(startedAt).Round(time.Millisecond)); err != nil {
		return err
	}
	return verifyAndTimeSearch(*dirPath, *count, *seed, output)
}

// generateDataset writes count deterministic records in DiskDepo's binary
// layout to metin.dat and vektor.dat inside dirPath and fsyncs both files.
// Author: TASK-2
// Time: O(count * d) CPU plus buffered sequential writes and two fsyncs.
// Space: O(writeBufferSize).
// Syscalls: mkdirat, openat, write, fsync, close
func generateDataset(dirPath string, count int, seed uint64) (retErr error) {
	if count <= 0 {
		return errInvalidCount
	}
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		return fmt.Errorf("create dir %s: %w", dirPath, err)
	}
	textFile, err := os.OpenFile(filepath.Join(dirPath, textFileName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("open %s: %w", textFileName, err)
	}
	defer func() {
		if closeErr := textFile.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close %s: %w", textFileName, closeErr)
		}
	}()
	vectorFile, err := os.OpenFile(filepath.Join(dirPath, vectorFileName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("open %s: %w", vectorFileName, err)
	}
	defer func() {
		if closeErr := vectorFile.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close %s: %w", vectorFileName, closeErr)
		}
	}()
	textWriter := bufio.NewWriterSize(textFile, writeBufferSize)
	vectorWriter := bufio.NewWriterSize(vectorFile, writeBufferSize)
	vectorValues := make([]float32, vektor.Boyut)
	textScratch := make([]byte, 0, 64)
	textRecord := make([]byte, 0, 96)
	var vectorRecord [vectorRecordSize]byte
	for recordIndex := 1; recordIndex <= count; recordIndex++ {
		recordID := uint64(recordIndex)
		textScratch = fmt.Appendf(textScratch[:0], "record %d generated for T5", recordID)
		textRecord = binary.LittleEndian.AppendUint64(textRecord[:0], recordID)
		textRecord = binary.LittleEndian.AppendUint32(textRecord, uint32(len(textScratch)))
		textRecord = binary.LittleEndian.AppendUint32(textRecord, crc32.ChecksumIEEE(textScratch))
		textRecord = append(textRecord, textScratch...)
		if _, err := textWriter.Write(textRecord); err != nil {
			return fmt.Errorf("write %s at id %d: %w", textFileName, recordID, err)
		}
		fillUnitVector(seed, recordID, vectorValues)
		binary.LittleEndian.PutUint64(vectorRecord[:recordIDSize], recordID)
		for dimIndex, value := range vectorValues {
			offset := recordIDSize + dimIndex*float32Size
			binary.LittleEndian.PutUint32(vectorRecord[offset:], math.Float32bits(value))
		}
		if _, err := vectorWriter.Write(vectorRecord[:]); err != nil {
			return fmt.Errorf("write %s at id %d: %w", vectorFileName, recordID, err)
		}
	}
	if err := textWriter.Flush(); err != nil {
		return fmt.Errorf("flush %s: %w", textFileName, err)
	}
	if err := textFile.Sync(); err != nil {
		return fmt.Errorf("fsync %s: %w", textFileName, err)
	}
	if err := vectorWriter.Flush(); err != nil {
		return fmt.Errorf("flush %s: %w", vectorFileName, err)
	}
	if err := vectorFile.Sync(); err != nil {
		return fmt.Errorf("fsync %s: %w", vectorFileName, err)
	}
	return nil
}

// verifyAndTimeSearch opens dirPath via AcDiskDepo, checks that expectedCount
// records were indexed, warms the mmap with one Ara call, and measures a
// second warm Ara(k=10) call against T5's 2-second limit.
// Author: TASK-2
// Time: O(expectedCount * d) for open scan plus two Ara scans.
// Space: O(expectedCount) for the DiskDepo text offset map.
// Syscalls: openat, fstat, pread64, mmap, munmap, close
func verifyAndTimeSearch(dirPath string, expectedCount int, seed uint64, output io.Writer) (retErr error) {
	openStart := time.Now()
	store, err := dugum.AcDiskDepo(dirPath)
	if err != nil {
		return fmt.Errorf("AcDiskDepo(%s): %w", dirPath, err)
	}
	defer func() {
		if closeErr := store.Kapat(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close store: %w", closeErr)
		}
	}()
	if gotCount := store.Sayi(); gotCount != expectedCount {
		return fmt.Errorf("AcDiskDepo loaded %d records, want %d", gotCount, expectedCount)
	}
	if _, err := fmt.Fprintf(output, "opened %d records via AcDiskDepo in %s\n", expectedCount, time.Since(openStart).Round(time.Millisecond)); err != nil {
		return err
	}
	query := make([]float32, vektor.Boyut)
	fillUnitVector(seed+1, 0, query)
	if _, err := store.Ara(query, t5TopK); err != nil {
		return fmt.Errorf("warm-up Ara: %w", err)
	}
	warmStart := time.Now()
	results, err := store.Ara(query, t5TopK)
	warmElapsed := time.Since(warmStart)
	if err != nil {
		return fmt.Errorf("warm Ara: %w", err)
	}
	verdict := "PASS"
	if warmElapsed >= t5MaxWarmLatency {
		verdict = "FAIL"
	}
	_, err = fmt.Fprintf(
		output,
		"T5 %s: warm Ara(k=%d) returned %d results in %.2f ms (limit 2000 ms)\n",
		verdict,
		t5TopK,
		len(results),
		float64(warmElapsed)/float64(time.Millisecond),
	)
	return err
}

// fillUnitVector fills target with a deterministic unit-length vector derived
// from seed and recordID using splitmix64 so inner products equal cosine
// similarity.
// Author: TASK-2
// Time: O(len(target)).
// Space: O(1).
// Syscalls: none
func fillUnitVector(seed, recordID uint64, target []float32) {
	state := seed ^ (recordID * 0x9e3779b97f4a7c15)
	var sumSquares float64
	for dimIndex := range target {
		state += 0x9e3779b97f4a7c15
		mixed := state
		mixed = (mixed ^ (mixed >> 30)) * 0xbf58476d1ce4e5b9
		mixed = (mixed ^ (mixed >> 27)) * 0x94d049bb133111eb
		mixed ^= mixed >> 31
		scaled := float64(mixed>>40)/float64(1<<24)*2.0 - 1.0
		target[dimIndex] = float32(scaled)
		sumSquares += scaled * scaled
	}
	invNorm := float32(1.0 / math.Sqrt(sumSquares))
	for dimIndex := range target {
		target[dimIndex] *= invNorm
	}
}
