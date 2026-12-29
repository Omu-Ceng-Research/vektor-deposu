// File: cmd/millionloader/main_test.go
// Author: TASK-2
// Purpose: Unit tests for the T5 million-vector loader: deterministic unit
//   vector generation, exact DiskDepo file layout generation, AcDiskDepo
//   verification, and CLI flag error handling.
// Imports:
//   - bytes: Buffer to capture CLI output
//   - errors: Is to check sentinel validation errors
//   - math: Abs and Sqrt for unit-norm checks
//   - os: Stat to check generated vektor.dat byte size
//   - path/filepath: Join for data file paths
//   - strings: Contains for CLI output assertions
//   - testing: T for unit tests
//   - vektordeposu/vektor: Boyut for vector length
// Exports:
//   - none

package main

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vektordeposu/vektor"
)

// TestFillUnitVectorNormalizedAndDeterministic checks that fillUnitVector
// produces a deterministic unit-length vector that varies across IDs.
// Author: TASK-2
func TestFillUnitVectorNormalizedAndDeterministic(t *testing.T) {
	first := make([]float32, vektor.Boyut)
	repeat := make([]float32, vektor.Boyut)
	other := make([]float32, vektor.Boyut)
	fillUnitVector(7, 1, first)
	fillUnitVector(7, 1, repeat)
	fillUnitVector(7, 2, other)
	var sumSquares float64
	differentDims := 0
	for dimIndex := range first {
		if first[dimIndex] != repeat[dimIndex] {
			t.Fatalf("non-deterministic value at dim %d: %v vs %v", dimIndex, first[dimIndex], repeat[dimIndex])
		}
		if first[dimIndex] != other[dimIndex] {
			differentDims++
		}
		sumSquares += float64(first[dimIndex]) * float64(first[dimIndex])
	}
	if norm := math.Sqrt(sumSquares); math.Abs(norm-1.0) > 1e-4 {
		t.Errorf("vector norm = %f, want 1.0", norm)
	}
	if differentDims == 0 {
		t.Error("distinct IDs produced identical vectors")
	}
}

// TestGenerateDatasetLayoutAndValidation checks that generateDataset writes
// the exact expected vektor.dat size and rejects non-positive counts.
// Author: TASK-2
func TestGenerateDatasetLayoutAndValidation(t *testing.T) {
	dirPath := t.TempDir()
	const recordCount = 200
	if err := generateDataset(dirPath, recordCount, 11); err != nil {
		t.Fatalf("generateDataset: %v", err)
	}
	fileInfo, err := os.Stat(filepath.Join(dirPath, vectorFileName))
	if err != nil {
		t.Fatalf("stat vektor.dat: %v", err)
	}
	wantBytes := int64(recordCount * vectorRecordSize)
	if fileInfo.Size() != wantBytes {
		t.Errorf("vektor.dat size = %d, want %d", fileInfo.Size(), wantBytes)
	}
	if err := generateDataset(dirPath, 0, 11); !errors.Is(err, errInvalidCount) {
		t.Errorf("generateDataset(0) error = %v, want errInvalidCount", err)
	}
}

// TestRunGeneratesVerifiesAndRejectsBadFlags checks the full CLI flow on a
// small dataset and verifies missing or invalid flags fail cleanly.
// Author: TASK-2
func TestRunGeneratesVerifiesAndRejectsBadFlags(t *testing.T) {
	dirPath := t.TempDir()
	var output bytes.Buffer
	if err := run([]string{"-dir", dirPath, "-count", "100", "-seed", "3"}, &output); err != nil {
		t.Fatalf("run: %v", err)
	}
	text := output.String()
	for _, wantToken := range []string{"generated 100 records", "opened 100 records via AcDiskDepo", "T5 PASS"} {
		if !strings.Contains(text, wantToken) {
			t.Errorf("output missing %q:\n%s", wantToken, text)
		}
	}
	var errOut bytes.Buffer
	if err := run([]string{"-count", "10"}, &errOut); !errors.Is(err, errMissingDir) {
		t.Errorf("run without -dir = %v, want errMissingDir", err)
	}
	if err := run([]string{"-dir", dirPath, "-count", "0"}, &errOut); !errors.Is(err, errInvalidCount) {
		t.Errorf("run with -count 0 = %v, want errInvalidCount", err)
	}
}
