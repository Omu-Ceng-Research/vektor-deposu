// File: cmd/m1bench/main.go
// Author: TASK-2
// Purpose: Benchmark tool for M1 comparing ASK top-k search latency and
//   getrusage minor/major page faults between DiskDepo.Ara (mmap) and a
//   full-file sequential read(2) scan over vektor.dat in warm and cold
//   page-cache states.
// Imports:
//   - encoding/binary: LittleEndian decoding for vektor.dat records
//   - errors: Is and New for sentinel validation errors
//   - flag: ContinueOnError and FlagSet for CLI flag parsing
//   - fmt: Errorf and Fprintf for formatted errors and output tables
//   - io: EOF, ErrUnexpectedEOF, ReadFull and Writer for file and CLI I/O
//   - math: Abs, Float32frombits and Sqrt for query vectors and score checks
//   - os: Args, Exit, Open, Stderr and Stdout for CLI and file access
//   - path/filepath: Join for metin.dat and vektor.dat paths
//   - time: Duration, Millisecond, Now and Since for latency timing
//   - golang.org/x/sys/unix: FADV_DONTNEED, Fadvise, Getrusage and Rusage
//   - vektordeposu/dugum: AcDiskDepo and DiskDepo for mmap search and Getir
//   - vektordeposu/vektor: Bayt, Boyut, EnIyiK, IcCarpim and Sonuc
// Exports:
//   - none

package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"vektordeposu/dugum"
	"vektordeposu/vektor"
)

// File names, record sizes, and defaults used by the M1 benchmark.
const (
	textFileName     = "metin.dat"
	vectorFileName   = "vektor.dat"
	recordIDSize     = 8
	float32Size      = 4
	vectorRecordSize = recordIDSize + vektor.Bayt
	readChunkRecords = 1024
	defaultTopK      = 10
	defaultRuns      = 3
	scoreTolerance   = 1e-5
)

// Validation and consistency errors returned by the benchmark.
var (
	errMissingDir     = errors.New("dir flag is required")
	errInvalidTopK    = errors.New("k must be positive")
	errInvalidRuns    = errors.New("runs must be positive")
	errInvalidCache   = errors.New("cache mode must be warm, cold, or both")
	errInvalidQuery   = errors.New("query vector must have 384 float32 values")
	errTornVectorFile = errors.New("vektor.dat size is not a multiple of 1544 bytes")
	errResultMismatch = errors.New("mmap and read search results differ")
)

// trialMetrics stores elapsed latency, page-fault deltas, and matches for a
// single search trial.
// Author: TASK-2
type trialMetrics struct {
	// duration is the wall-clock duration of one search call.
	duration time.Duration
	// minorFaults is the RUSAGE_SELF minor page-fault delta during the call.
	minorFaults int64
	// majorFaults is the RUSAGE_SELF major page-fault delta during the call.
	majorFaults int64
	// results holds the ranked top-k matches returned by the search.
	results []vektor.Sonuc
}

// benchmarkReport groups repeated trials for one search method and cache state.
// Author: TASK-2
type benchmarkReport struct {
	// method is either "mmap" or "read".
	method string
	// cacheMode is either "warm" or "cold".
	cacheMode string
	// trials holds individual run measurements in execution order.
	trials []trialMetrics
}

// main executes the M1 benchmark CLI and exits with code 1 on error.
// Author: TASK-2
// Time: O(runs * N * d) across requested methods and cache modes.
// Space: O(N) for DiskDepo text offset map plus O(readChunkRecords * vectorRecordSize).
// Syscalls: openat, fstat, read, pread64, mmap, munmap, fadvise64, getrusage, close
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if _, printErr := fmt.Fprintf(os.Stderr, "error: %v\n", err); printErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}

// run parses CLI flags and runs warm and/or cold comparisons between
// DiskDepo.Ara (mmap) and sequential read(2) scanning.
// Author: TASK-2
// Time: O(runs * N * d) across requested cache modes and methods.
// Space: O(N) for DiskDepo index plus O(readChunkRecords * vectorRecordSize).
// Syscalls: openat, fstat, read, pread64, mmap, munmap, fadvise64, getrusage, close
func run(args []string, output io.Writer) error {
	flagSet := flag.NewFlagSet("m1bench", flag.ContinueOnError)
	flagSet.SetOutput(output)
	dirPath := flagSet.String("dir", "", "directory containing metin.dat and vektor.dat")
	topK := flagSet.Int("k", defaultTopK, "number of top matches to return")
	runs := flagSet.Int("runs", defaultRuns, "number of measured runs per method and cache mode")
	seed := flagSet.Uint64("seed", 42, "deterministic seed for the query vector")
	cacheMode := flagSet.String("cache", "both", "cache mode: warm, cold, or both")
	if err := flagSet.Parse(args); err != nil {
		return err
	}
	if *dirPath == "" {
		return errMissingDir
	}
	if *topK <= 0 {
		return errInvalidTopK
	}
	if *runs <= 0 {
		return errInvalidRuns
	}
	if *cacheMode != "warm" && *cacheMode != "cold" && *cacheMode != "both" {
		return errInvalidCache
	}
	query := buildQueryVector(*seed)
	if *cacheMode == "warm" || *cacheMode == "both" {
		mmapReport, readReport, err := runWarmBenchmarks(*dirPath, query, *topK, *runs)
		if err != nil {
			return err
		}
		if err := printReport(output, mmapReport); err != nil {
			return err
		}
		if err := printReport(output, readReport); err != nil {
			return err
		}
	}
	if *cacheMode == "cold" || *cacheMode == "both" {
		mmapReport, readReport, err := runColdBenchmarks(*dirPath, query, *topK, *runs)
		if err != nil {
			return err
		}
		if err := printReport(output, mmapReport); err != nil {
			return err
		}
		if err := printReport(output, readReport); err != nil {
			return err
		}
	}
	return nil
}

// buildQueryVector constructs a deterministic unit-length 384-dimensional
// float32 query vector from seed using splitmix64.
// Author: TASK-2
// Time: O(d) for d = vektor.Boyut.
// Space: O(d).
// Syscalls: none
func buildQueryVector(seed uint64) []float32 {
	target := make([]float32, vektor.Boyut)
	state := seed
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
	return target
}

// searchWithRead scans the entire vektor.dat file sequentially via read(2) in
// fixed-size chunks, ranks candidates with vektor.IcCarpim and vektor.EnIyiK,
// and fetches only the top-k texts through store.Getir.
// Author: TASK-2
// Time: O(N * d + N * log(k)) plus sequential read(2) over vektor.dat and k pread64 calls.
// Space: O(readChunkRecords * vectorRecordSize + k).
// Syscalls: openat, read, pread64, close
func searchWithRead(dirPath string, store *dugum.DiskDepo, query []float32, topK int) (results []vektor.Sonuc, retErr error) {
	if topK <= 0 {
		return nil, errInvalidTopK
	}
	if len(query) != vektor.Boyut {
		return nil, errInvalidQuery
	}
	vectorPath := filepath.Join(dirPath, vectorFileName)
	vectorFile, err := os.Open(vectorPath)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", vectorPath, err)
	}
	defer func() {
		if closeErr := vectorFile.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close %s: %w", vectorPath, closeErr)
		}
	}()
	chunkBuffer := make([]byte, readChunkRecords*vectorRecordSize)
	candidateVector := make([]float32, vektor.Boyut)
	topResults := make([]vektor.Sonuc, 0, topK+readChunkRecords)
	for {
		bytesRead, readErr := io.ReadFull(vectorFile, chunkBuffer)
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return nil, fmt.Errorf("read %s: %w", vectorPath, readErr)
		}
		if bytesRead%vectorRecordSize != 0 {
			return nil, errTornVectorFile
		}
		recordCount := bytesRead / vectorRecordSize
		for recordIndex := range recordCount {
			recordSlice := chunkBuffer[recordIndex*vectorRecordSize : (recordIndex+1)*vectorRecordSize]
			recordID := binary.LittleEndian.Uint64(recordSlice[:recordIDSize])
			for dimIndex := range candidateVector {
				offset := recordIDSize + dimIndex*float32Size
				candidateVector[dimIndex] = math.Float32frombits(binary.LittleEndian.Uint32(recordSlice[offset:]))
			}
			score := vektor.IcCarpim(query, candidateVector)
			topResults = append(topResults, vektor.Sonuc{ID: recordID, Skor: score})
		}
		topResults = vektor.EnIyiK(topResults, topK)
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			break
		}
	}
	for resultIndex := range topResults {
		text, found, err := store.Getir(topResults[resultIndex].ID)
		if err != nil {
			return nil, fmt.Errorf("get text for id %d: %w", topResults[resultIndex].ID, err)
		}
		if !found {
			return nil, fmt.Errorf("id %d present in vektor.dat but missing in metin.dat", topResults[resultIndex].ID)
		}
		topResults[resultIndex].Metin = text
	}
	return topResults, nil
}

// evictFileCache drops page-cache pages for filePath using
// posix_fadvise(POSIX_FADV_DONTNEED) so subsequent reads run cold.
// Author: TASK-2
// Time: O(p) in the kernel for p cached pages of filePath.
// Space: O(1).
// Syscalls: openat, fadvise64, close
func evictFileCache(filePath string) (retErr error) {
	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open %s: %w", filePath, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close %s: %w", filePath, closeErr)
		}
	}()
	if err := unix.Fadvise(int(file.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
		return fmt.Errorf("fadvise %s: %w", filePath, err)
	}
	return nil
}

// measureSearch runs searchFn once and records wall-clock latency together
// with RUSAGE_SELF minor and major page-fault deltas from getrusage.
// Author: TASK-2
// Time: O(searchFn) plus two getrusage calls.
// Space: O(1) beyond searchFn.
// Syscalls: getrusage
func measureSearch(searchFn func() ([]vektor.Sonuc, error)) (trialMetrics, error) {
	var usageBefore unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &usageBefore); err != nil {
		return trialMetrics{}, fmt.Errorf("getrusage before: %w", err)
	}
	startedAt := time.Now()
	results, err := searchFn()
	elapsed := time.Since(startedAt)
	if err != nil {
		return trialMetrics{}, err
	}
	var usageAfter unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &usageAfter); err != nil {
		return trialMetrics{}, fmt.Errorf("getrusage after: %w", err)
	}
	return trialMetrics{
		duration:    elapsed,
		minorFaults: usageAfter.Minflt - usageBefore.Minflt,
		majorFaults: usageAfter.Majflt - usageBefore.Majflt,
		results:     results,
	}, nil
}

// runWarmBenchmarks opens DiskDepo once, warms both the page cache and mmap
// page tables with one pass of each method, and executes runs timed trials
// while verifying result parity between mmap and read.
// Author: TASK-2
// Time: O((runs + 1) * N * d) for both methods.
// Space: O(N) for DiskDepo index plus O(readChunkRecords * vectorRecordSize).
// Syscalls: openat, fstat, read, pread64, mmap, munmap, getrusage, close
func runWarmBenchmarks(dirPath string, query []float32, topK, runs int) (mmapReport, readReport benchmarkReport, retErr error) {
	store, err := dugum.AcDiskDepo(dirPath)
	if err != nil {
		return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("open store: %w", err)
	}
	defer func() {
		if closeErr := store.Kapat(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close store: %w", closeErr)
		}
	}()
	warmupMmap, err := store.Ara(query, topK)
	if err != nil {
		return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("warm-up mmap search: %w", err)
	}
	warmupRead, err := searchWithRead(dirPath, store, query, topK)
	if err != nil {
		return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("warm-up read search: %w", err)
	}
	if err := resultsMatch(warmupMmap, warmupRead); err != nil {
		return benchmarkReport{}, benchmarkReport{}, err
	}
	mmapReport = benchmarkReport{method: "mmap", cacheMode: "warm", trials: make([]trialMetrics, 0, runs)}
	readReport = benchmarkReport{method: "read", cacheMode: "warm", trials: make([]trialMetrics, 0, runs)}
	for range runs {
		mmapTrial, err := measureSearch(func() ([]vektor.Sonuc, error) {
			return store.Ara(query, topK)
		})
		if err != nil {
			return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("warm mmap search: %w", err)
		}
		if err := resultsMatch(warmupMmap, mmapTrial.results); err != nil {
			return benchmarkReport{}, benchmarkReport{}, err
		}
		mmapReport.trials = append(mmapReport.trials, mmapTrial)
		readTrial, err := measureSearch(func() ([]vektor.Sonuc, error) {
			return searchWithRead(dirPath, store, query, topK)
		})
		if err != nil {
			return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("warm read search: %w", err)
		}
		if err := resultsMatch(warmupMmap, readTrial.results); err != nil {
			return benchmarkReport{}, benchmarkReport{}, err
		}
		readReport.trials = append(readReport.trials, readTrial)
	}
	return mmapReport, readReport, nil
}

// runColdBenchmarks measures mmap and read against a cold page cache by
// evicting metin.dat and vektor.dat with fadvise64 before every trial and
// opening a fresh DiskDepo per cold mmap run so page tables start empty.
// Author: TASK-2
// Time: O(runs * N * d) plus disk reads for evicted pages.
// Space: O(N) for DiskDepo index plus O(readChunkRecords * vectorRecordSize).
// Syscalls: openat, fstat, read, pread64, mmap, munmap, fadvise64, getrusage, close
func runColdBenchmarks(dirPath string, query []float32, topK, runs int) (mmapReport, readReport benchmarkReport, retErr error) {
	textPath := filepath.Join(dirPath, textFileName)
	vectorPath := filepath.Join(dirPath, vectorFileName)
	mmapReport = benchmarkReport{method: "mmap", cacheMode: "cold", trials: make([]trialMetrics, 0, runs)}
	readReport = benchmarkReport{method: "read", cacheMode: "cold", trials: make([]trialMetrics, 0, runs)}
	for range runs {
		mmapTrial, err := runSingleColdMmapTrial(dirPath, textPath, vectorPath, query, topK)
		if err != nil {
			return benchmarkReport{}, benchmarkReport{}, err
		}
		mmapReport.trials = append(mmapReport.trials, mmapTrial)
	}
	store, err := dugum.AcDiskDepo(dirPath)
	if err != nil {
		return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("open store for cold read: %w", err)
	}
	defer func() {
		if closeErr := store.Kapat(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close store after cold read: %w", closeErr)
		}
	}()
	for runIndex := range runs {
		if err := evictFileCache(vectorPath); err != nil {
			return benchmarkReport{}, benchmarkReport{}, err
		}
		if err := evictFileCache(textPath); err != nil {
			return benchmarkReport{}, benchmarkReport{}, err
		}
		readTrial, err := measureSearch(func() ([]vektor.Sonuc, error) {
			return searchWithRead(dirPath, store, query, topK)
		})
		if err != nil {
			return benchmarkReport{}, benchmarkReport{}, fmt.Errorf("cold read search: %w", err)
		}
		if err := resultsMatch(mmapReport.trials[runIndex].results, readTrial.results); err != nil {
			return benchmarkReport{}, benchmarkReport{}, err
		}
		readReport.trials = append(readReport.trials, readTrial)
	}
	return mmapReport, readReport, nil
}

// runSingleColdMmapTrial opens DiskDepo, evicts metin.dat and vektor.dat from
// the OS page cache right before Ara runs, measures one mmap search, and
// closes the store to unmap vektor.dat.
// Author: TASK-2
// Time: O(N * d) plus AcDiskDepo scan and cold page faults.
// Space: O(N) for the DiskDepo index.
// Syscalls: openat, fstat, pread64, fadvise64, mmap, munmap, getrusage, close
func runSingleColdMmapTrial(dirPath, textPath, vectorPath string, query []float32, topK int) (metrics trialMetrics, retErr error) {
	store, err := dugum.AcDiskDepo(dirPath)
	if err != nil {
		return trialMetrics{}, fmt.Errorf("open store for cold mmap: %w", err)
	}
	defer func() {
		if closeErr := store.Kapat(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close store after cold mmap: %w", closeErr)
		}
	}()
	if err := evictFileCache(vectorPath); err != nil {
		return trialMetrics{}, err
	}
	if err := evictFileCache(textPath); err != nil {
		return trialMetrics{}, err
	}
	return measureSearch(func() ([]vektor.Sonuc, error) {
		return store.Ara(query, topK)
	})
}

// resultsMatch verifies that two top-k result slices contain identical IDs,
// texts, and scores within scoreTolerance.
// Author: TASK-2
// Time: O(k).
// Space: O(1).
// Syscalls: none
func resultsMatch(first, second []vektor.Sonuc) error {
	if len(first) != len(second) {
		return fmt.Errorf("%w: got %d vs %d results", errResultMismatch, len(first), len(second))
	}
	for index := range first {
		scoreDiff := math.Abs(float64(first[index].Skor - second[index].Skor))
		if first[index].ID != second[index].ID || first[index].Metin != second[index].Metin || scoreDiff > scoreTolerance {
			return fmt.Errorf(
				"%w at rank %d: (%d, %.6f, %q) vs (%d, %.6f, %q)",
				errResultMismatch,
				index,
				first[index].ID,
				first[index].Skor,
				first[index].Metin,
				second[index].ID,
				second[index].Skor,
				second[index].Metin,
			)
		}
	}
	return nil
}

// printReport prints per-run latency, minor/major page faults, and the
// arithmetic mean for one benchmarkReport.
// Author: TASK-2
// Time: O(runs).
// Space: O(1).
// Syscalls: write
func printReport(output io.Writer, report benchmarkReport) error {
	var totalDuration time.Duration
	var totalMinor int64
	var totalMajor int64
	for runIndex, trial := range report.trials {
		totalDuration += trial.duration
		totalMinor += trial.minorFaults
		totalMajor += trial.majorFaults
		if _, err := fmt.Fprintf(
			output,
			"method=%-4s cache=%-4s run=%d/%d latency_ms=%8.2f minor_faults=%7d major_faults=%7d\n",
			report.method,
			report.cacheMode,
			runIndex+1,
			len(report.trials),
			float64(trial.duration)/float64(time.Millisecond),
			trial.minorFaults,
			trial.majorFaults,
		); err != nil {
			return err
		}
	}
	runCount := int64(len(report.trials))
	avgDuration := totalDuration / time.Duration(runCount)
	_, err := fmt.Fprintf(
		output,
		"method=%-4s cache=%-4s avg     latency_ms=%8.2f minor_faults=%7d major_faults=%7d\n",
		report.method,
		report.cacheMode,
		float64(avgDuration)/float64(time.Millisecond),
		totalMinor/runCount,
		totalMajor/runCount,
	)
	return err
}
