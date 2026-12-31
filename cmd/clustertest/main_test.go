// File: cmd/clustertest/main_test.go
// Author: TASK-4
// Purpose: Runs the commands of the test client against a small fake
//   coordinator: they must pass when it is right and fail when it loses a
//   record, gives OK twice or has an unbalanced node.
// Imports:
//   - bufio: NewScanner for the commands
//   - errors: Is for errFailed
//   - fmt: Fprintf for the replies
//   - io: Discard for the output of the commands
//   - net: Listen for the fake coordinator
//   - path/filepath: Join for files in the test folder
//   - strings: Cut and Fields for the commands
//   - sync: Mutex for the stored texts
//   - testing: T
// Exports:
//   - none

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeCoordinator keeps texts in memory and can be told to misbehave.
// Author: TASK-4
type fakeCoordinator struct {
	// guard protects the other fields.
	guard sync.Mutex
	// texts holds the stored text of every id.
	texts map[string]string
	// lostID is an id that GET does not find although ADD said OK.
	lostID string
	// acceptAgain lets a second ADD of one id succeed.
	acceptAgain bool
	// secondCount is the record count that STATS reports for node 2.
	secondCount int
}

// serve answers the commands of one connection.
// Author: TASK-4
// Time: O(n) commands.
// Space: O(n) stored texts.
// Syscalls: read, write, close
func (fake *fakeCoordinator) serve(connection net.Conn) {
	defer func() { _ = connection.Close() }()
	for lines := bufio.NewScanner(connection); lines.Scan(); {
		name, rest, _ := strings.Cut(lines.Text(), " ")
		id, text, _ := strings.Cut(rest, " ")
		fake.guard.Lock()
		stored, found := fake.texts[id]
		reply := "OK"
		switch {
		case name == "ADD" && found && !fake.acceptAgain:
			reply = "ERROR VAR"
		case name == "ADD":
			fake.texts[id] = text
		case name == "GET" && found && id != fake.lostID:
			reply = "TEXT " + stored
		case name == "GET":
			reply = "NOT_FOUND"
		case name == "ASK":
			reply = "RESULTS 1 2/2\n100000 0.9000 text"
		case name == "STATS":
			reply = fmt.Sprintf("DUGUM 1 host:1 CANLI 100\nDUGUM 2 host:2 CANLI %d\nTOPLAM 100", fake.secondCount)
		}
		fake.guard.Unlock()
		_, _ = fmt.Fprintf(connection, "%s\n", reply)
	}
}

// startFake listens on a free port and returns the address.
// Author: TASK-4
// Time: O(1).
// Space: O(1).
// Syscalls: socket, bind, listen, accept4
func startFake(test *testing.T, fake *fakeCoordinator) (address string) {
	test.Helper()
	fake.texts = map[string]string{}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go fake.serve(connection)
		}
	}()
	return listener.Addr().String()
}

// TestCommandsPass checks that every command accepts a correct cluster.
// Author: TASK-4
// Time: O(n) requests.
// Space: O(n).
// Syscalls: socket, connect, read, write, close, openat
func TestCommandsPass(test *testing.T) {
	address := startFake(test, &fakeCoordinator{secondCount: 100})
	idFile := filepath.Join(test.TempDir(), "ids.txt")
	askFile := filepath.Join(test.TempDir(), "ask.txt")
	for _, arguments := range [][]string{
		{"add", "-address", address, "-count", "200", "-file", idFile},
		{"get", "-address", address, "-file", idFile},
		{"ask", "-address", address, "-file", askFile},
		{"ask", "-address", address, "-compare", askFile},
		{"balance", "-address", address},
		{"race", "-address", address, "-first", "7"},
	} {
		if err := run(arguments, io.Discard); err != nil {
			test.Errorf("%s: %v", arguments[0], err)
		}
	}
}

// TestCommandsFail checks that a lost record, a double OK and an unbalanced
// node are noticed.
// Author: TASK-4
// Time: O(n) requests.
// Space: O(n).
// Syscalls: socket, connect, read, write, close, openat
func TestCommandsFail(test *testing.T) {
	address := startFake(test, &fakeCoordinator{lostID: "100007", acceptAgain: true, secondCount: 160})
	idFile := filepath.Join(test.TempDir(), "ids.txt")
	if err := run([]string{"add", "-address", address, "-count", "50", "-file", idFile}, io.Discard); err != nil {
		test.Fatal(err)
	}
	for _, arguments := range [][]string{
		{"get", "-address", address, "-file", idFile},
		{"balance", "-address", address},
		{"race", "-address", address, "-first", "7"},
	} {
		if err := run(arguments, io.Discard); !errors.Is(err, errFailed) {
			test.Errorf("%s: got %v, want errFailed", arguments[0], err)
		}
	}
}

// TestRecordTextIsUnique checks that no two sentences of 20000 records are
// the same before the record number is added.
// Author: TASK-4
// Time: O(n).
// Space: O(n).
// Syscalls: none
func TestRecordTextIsUnique(test *testing.T) {
	seen := map[[4]string]bool{}
	for id := range uint64(20000) {
		color, object, place, person := recordWords(100000 + id)
		words := [4]string{color, object, place, person}
		if seen[words] {
			test.Fatalf("id %d repeats %v", 100000+id, words)
		}
		seen[words] = true
	}
}
