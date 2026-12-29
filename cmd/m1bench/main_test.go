// File: cmd/m1bench/main_test.go
// Author: TASK-2
// Purpose: Unit tests for the M1 benchmark tool: parity between full-file
//   read(2) scanning and DiskDepo.Ara (mmap), error handling for torn files
//   and bad inputs, page-cache eviction and getrusage wrappers, and CLI runs.
// Imports:
//   - bytes: Buffer to capture CLI output
//   - errors: Is and New for sentinel error assertions
//   - fmt: Sprintf to build synthetic test texts
//   - os: Stat and Truncate to inspect and corrupt vektor.dat in tests
//   - path/filepath: Join for data file paths
//   - strings: Contains for CLI output checks
//   - testing: T for unit tests
//   - vektordeposu/dugum: AcDiskDepo to seed and query test stores
//   - vektordeposu/vektor: Kodla and Sonuc for test vectors and comparisons
// Exports:
//   - none

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vektordeposu/dugum"
	"vektordeposu/vektor"
)

// seedTestStore creates a small DiskDepo dataset in a temp directory using
// Kaydet and closes it so tests run against real DiskDepo files.
// Author: TASK-2
// Time: O(count * d) plus 2*count fsyncs.
// Space: O(d).
// Syscalls: openat, write, fsync, close
func seedTestStore(t *testing.T, count int) string {
	t.Helper()
	dirPath := t.TempDir()
	store, err := dugum.AcDiskDepo(dirPath)
	if err != nil {
		t.Fatalf("AcDiskDepo: %v", err)
	}
	for recordIndex := 1; recordIndex <= count; recordIndex++ {
		recordID := uint64(recordIndex)
		vector := vektor.Kodla(buildQueryVector(recordID * 17))
		text := fmt.Sprintf("sample record %d", recordID)
		if err := store.Kaydet(recordID, text, vector); err != nil {
			t.Fatalf("Kaydet(%d): %v", recordID, err)
		}
	}
	if err := store.Kapat(); err != nil {
		t.Fatalf("Kapat: %v", err)
	}
	return dirPath
}

// TestSearchWithReadMatchesMmap verifies that searchWithRead returns the same
// ranked results as DiskDepo.Ara and rejects bad inputs or torn vektor.dat.
// Author: TASK-2
func TestSearchWithReadMatchesMmap(t *testing.T) {
	dirPath := seedTestStore(t, 40)
	store, err := dugum.AcDiskDepo(dirPath)
	if err != nil {
		t.Fatalf("AcDiskDepo: %v", err)
	}
	defer func() {
		if closeErr := store.Kapat(); closeErr != nil {
			t.Errorf("Kapat: %v", closeErr)
		}
	}()
	query := buildQueryVector(999)
	mmapResults, err := store.Ara(query, 10)
	if err != nil {
		t.Fatalf("Ara: %v", err)
	}
	readResults, err := searchWithRead(dirPath, store, query, 10)
	if err != nil {
		t.Fatalf("searchWithRead: %v", err)
	}
	if err := resultsMatch(mmapResults, readResults); err != nil {
		t.Fatalf("resultsMatch: %v", err)
	}
	if _, err := searchWithRead(dirPath, store, query, 0); !errors.Is(err, errInvalidTopK) {
		t.Errorf("searchWithRead(k=0) = %v, want errInvalidTopK", err)
	}
	if _, err := searchWithRead(dirPath, store, []float32{1, 2, 3}, 5); !errors.Is(err, errInvalidQuery) {
		t.Errorf("searchWithRead(short query) = %v, want errInvalidQuery", err)
	}
	broken := []vektor.Sonuc{{ID: 999999, Skor: 0.5, Metin: "wrong"}}
	if err := resultsMatch(mmapResults, broken); !errors.Is(err, errResultMismatch) {
		t.Errorf("resultsMatch mismatch = %v, want errResultMismatch", err)
	}
	vectorPath := filepath.Join(dirPath, vectorFileName)
	fileInfo, err := os.Stat(vectorPath)
	if err != nil {
		t.Fatalf("stat vektor.dat: %v", err)
	}
	if err := os.Truncate(vectorPath, fileInfo.Size()-13); err != nil {
		t.Fatalf("truncate vektor.dat: %v", err)
	}
	if _, err := searchWithRead(dirPath, store, query, 5); !errors.Is(err, errTornVectorFile) {
		t.Errorf("searchWithRead on torn file = %v, want errTornVectorFile", err)
	}
}

// TestMeasureSearchAndEvictCache checks fadvise64 eviction and getrusage
// measurement on both passing and failing cases.
// Author: TASK-2
func TestMeasureSearchAndEvictCache(t *testing.T) {
	dirPath := seedTestStore(t, 5)
	if err := evictFileCache(filepath.Join(dirPath, vectorFileName)); err != nil {
		t.Fatalf("evictFileCache: %v", err)
	}
	if err := evictFileCache(filepath.Join(dirPath, "missing.dat")); err == nil {
		t.Error("evictFileCache succeeded on missing file")
	}
	metrics, err := measureSearch(func() ([]vektor.Sonuc, error) {
		return []vektor.Sonuc{{ID: 1, Skor: 0.9, Metin: "ok"}}, nil
	})
	if err != nil {
		t.Fatalf("measureSearch: %v", err)
	}
	if len(metrics.results) != 1 || metrics.duration < 0 {
		t.Errorf("unexpected metrics: %+v", metrics)
	}
	sentinel := errors.New("boom")
	if _, err := measureSearch(func() ([]vektor.Sonuc, error) {
		return nil, sentinel
	}); !errors.Is(err, sentinel) {
		t.Errorf("measureSearch error = %v, want boom", err)
	}
}

// TestRunWarmColdAndValidation runs the full CLI in warm and cold modes and
// verifies invalid flags are rejected.
// Author: TASK-2
func TestRunWarmColdAndValidation(t *testing.T) {
	dirPath := seedTestStore(t, 25)
	var output bytes.Buffer
	if err := run([]string{"-dir", dirPath, "-k", "5", "-runs", "2", "-cache", "both"}, &output); err != nil {
		t.Fatalf("run: %v", err)
	}
	text := output.String()
	for _, token := range []string{"method=mmap", "method=read", "cache=warm", "cache=cold", "avg"} {
		if !strings.Contains(text, token) {
			t.Errorf("output missing %q:\n%s", token, text)
		}
	}
	var errOut bytes.Buffer
	badCases := [][]string{
		{},
		{"-dir", dirPath, "-k", "0"},
		{"-dir", dirPath, "-runs", "0"},
		{"-dir", dirPath, "-cache", "invalid"},
	}
	for _, badArgs := range badCases {
		if err := run(badArgs, &errOut); err == nil {
			t.Errorf("run(%v) succeeded, want error", badArgs)
		}
	}
}
