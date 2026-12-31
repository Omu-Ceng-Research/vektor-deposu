// File: cmd/m5bench/main_test.go
// Author: TASK-4
// Purpose: Runs the three comparisons of m5bench on small files. sendRound
//   checks itself that every byte arrived.
// Imports:
//   - bytes: Buffer for the tables
//   - os: WriteFile for a small vektor.dat
//   - path/filepath: Join for the test folder
//   - strings: Count for the table rows
//   - testing: T
// Exports:
//   - none

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestComparisons checks that every comparison runs and prints all rows.
// Author: TASK-4
// Time: O(1), small files.
// Space: O(1).
// Syscalls: openat, write, writev, fsync, fdatasync, mmap, madvise, sendfile
func TestComparisons(test *testing.T) {
	directory := test.TempDir()
	vectorPath := filepath.Join(directory, "vektor.dat")
	if err := os.WriteFile(vectorPath, make([]byte, 300*vectorRecordSize), 0o600); err != nil {
		test.Fatal(err)
	}
	for _, example := range []struct {
		command, path string
		lines         int
	}{{"write", directory, 9}, {"scan", vectorPath, 8}, {"send", vectorPath, 4}} {
		var output bytes.Buffer
		if err := run([]string{example.command, "-file", example.path, "-rounds", "1", "-records", "2"}, &output); err != nil {
			test.Fatalf("%s: %v", example.command, err)
		}
		if found := strings.Count(output.String(), "\n|") + strings.Count(output.String()[:1], "|"); found != example.lines {
			test.Errorf("%s: %d table lines, want %d:\n%s", example.command, found, example.lines, output.String())
		}
	}
}
