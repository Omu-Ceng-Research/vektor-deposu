// File: cmd/clustertest/main.go
// Author: TASK-4
// Purpose: Test client for a running cluster at any address (T1, T2, T3, T4
//   and T6). It only speaks the client protocol, so it runs from any machine
//   of the network. The text of a record is calculated from its id, so a GET
//   can be checked without a list of texts.
//     add      sends ADDs and saves the ids that got OK
//     get      reads saved ids back and compares every text
//     ask      sends 20 fixed questions and saves the results
//     balance  checks STATS against 0.8 to 1.2 times the average (T1)
//     race     sends one id from many connections at once, one may get OK
// Imports:
//   - bufio: NewReader for reply lines
//   - errors: New for the sentinel errors
//   - flag: NewFlagSet for the options of each command
//   - fmt: Errorf, Fprintf, Sprintf and Sscanf for messages and replies
//   - io: Writer for testable output
//   - net: Conn and DialTimeout for the client connections
//   - os: Args, Exit, ReadFile, Stderr, Stdout and WriteFile
//   - slices: Sort for the latency percentiles
//   - strconv: ParseUint for ids
//   - strings: Builder, Fields, HasPrefix and Split for replies
//   - sync: Mutex and WaitGroup for the connections
//   - time: Duration, Now, Since and Sleep for latency and retries
// Exports:
//   - none

package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits of the test client.
const (
	dialLimit      = 2 * time.Second
	replyLimit     = 30 * time.Second
	reconnectLimit = 60 * time.Second
	reconnectPause = 200 * time.Millisecond
	askCount       = 20
	shownFailures  = 5
	combinations   = 12 * 12 * 12 * 12
	idStride       = 7919
)

// Errors that make the program exit with status 1.
var (
	errUsage  = errors.New("usage: clustertest <add|get|ask|balance|race> [options], -h lists them")
	errFailed = errors.New("KALDI")
)

// Words of the generated texts. 12 of each give 20736 different sentences.
var (
	colorWords  = [12]string{"red", "blue", "green", "white", "black", "golden", "silver", "purple", "orange", "brown", "grey", "yellow"}
	objectWords = [12]string{"lantern", "violin", "compass", "teapot", "bicycle", "umbrella", "telescope", "carpet", "mirror", "suitcase", "statue", "clock"}
	placeWords  = [12]string{"harbor", "library", "castle", "forest", "market", "museum", "station", "desert", "garden", "hospital", "theater", "lighthouse"}
	personWords = [12]string{"sailor", "teacher", "baker", "doctor", "farmer", "painter", "soldier", "singer", "miner", "judge", "pilot", "nurse"}
)

// options holds the parsed command line.
// Author: TASK-4
type options struct {
	// address is the client address of the coordinator, host:port.
	address string
	// firstID is the id of the first generated record.
	firstID uint64
	// recordCount is the number of generated records.
	recordCount int
	// connections is the number of parallel client connections.
	connections int
	// resultLimit is the number of results asked for by one ASK.
	resultLimit int
	// filePath is the file with the ids that got OK, or with the ASK results.
	filePath string
	// comparePath is an earlier ASK result file that must be the same.
	comparePath string
}

// session is one client connection that dials again after an error.
// Author: TASK-4
type session struct {
	// address is the client address of the coordinator.
	address string
	// connection is the open connection, or nil.
	connection net.Conn
	// reader buffers the replies of connection.
	reader *bufio.Reader
}

// main runs one command and exits with 1 if it fails.
// Author: TASK-4
// Time: O(n) requests for n records.
// Space: O(n).
// Syscalls: socket, connect, read, write, close, openat
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run parses the options and starts the command.
// Author: TASK-4
// Time: O(n) requests for n records.
// Space: O(n).
// Syscalls: socket, connect, read, write, close, openat
func run(arguments []string, output io.Writer) (err error) {
	if len(arguments) == 0 {
		return errUsage
	}
	var chosen options
	flagSet := flag.NewFlagSet("clustertest "+arguments[0], flag.ContinueOnError)
	flagSet.SetOutput(output)
	flagSet.StringVar(&chosen.address, "address", "127.0.0.1:7000", "client address of the coordinator")
	flagSet.Uint64Var(&chosen.firstID, "first", 100000, "id of the first record")
	flagSet.IntVar(&chosen.recordCount, "count", 10000, "number of records")
	flagSet.IntVar(&chosen.connections, "connections", 16, "parallel connections")
	flagSet.IntVar(&chosen.resultLimit, "k", 10, "results of one ASK")
	flagSet.StringVar(&chosen.filePath, "file", "", "file with the ids that got OK, or with the ASK results")
	flagSet.StringVar(&chosen.comparePath, "compare", "", "earlier ASK result file that must be the same")
	if err = flagSet.Parse(arguments[1:]); err != nil {
		return err
	}
	if chosen.recordCount < askCount || chosen.connections < 1 {
		return errUsage
	}
	switch arguments[0] {
	case "add":
		return addRecords(chosen, output)
	case "get":
		return getRecords(chosen, output)
	case "ask":
		return askQuestions(chosen, output)
	case "balance":
		return checkBalance(chosen, output)
	case "race":
		return raceForID(chosen, output)
	}
	return errUsage
}

// recordWords returns the four words that belong to an id.
// Author: TASK-4
// Time: O(1).
// Space: O(1).
// Syscalls: none
func recordWords(id uint64) (color, object, place, person string) {
	mixed := id * idStride % combinations
	return colorWords[mixed%12], objectWords[mixed/12%12], placeWords[mixed/144%12], personWords[mixed/1728]
}

// recordText returns the text of a record.
// Author: TASK-4
// Time: O(1).
// Space: O(1).
// Syscalls: none
func recordText(id uint64) (text string) {
	color, object, place, person := recordWords(id)
	return fmt.Sprintf("The %s %s was found in the %s by a %s (record %d).", color, object, place, person, id)
}

// exchange sends one line and reads the first line of the reply. It dials
// first if there is no connection.
// Author: TASK-4
// Time: O(1) round trips.
// Space: O(m) for a reply of m bytes.
// Syscalls: socket, connect, write, read
func (link *session) exchange(line string) (reply string, err error) {
	if link.connection == nil {
		if link.connection, err = net.DialTimeout("tcp", link.address, dialLimit); err != nil {
			link.connection = nil
			return "", err
		}
		link.reader = bufio.NewReader(link.connection)
	}
	if err = link.connection.SetDeadline(time.Now().Add(replyLimit)); err != nil {
		return "", err
	}
	if _, err = io.WriteString(link.connection, line+"\n"); err != nil {
		return "", err
	}
	return link.nextLine()
}

// nextLine reads one more line of the reply.
// Author: TASK-4
// Time: O(m) for a line of m bytes.
// Space: O(m).
// Syscalls: read
func (link *session) nextLine() (line string, err error) {
	line, err = link.reader.ReadString('\n')
	return strings.TrimRight(line, "\n"), err
}

// disconnect closes the connection, so that the next exchange dials again.
// Author: TASK-4
// Time: O(1).
// Space: O(1).
// Syscalls: close
func (link *session) disconnect() {
	if link.connection != nil {
		_ = link.connection.Close()
		link.connection = nil
	}
}

// request sends a line until it gets a reply, for at most reconnectLimit, so
// that a load survives a restart of the coordinator. resent tells that an
// earlier try may already have been carried out.
// Author: TASK-4
// Time: O(1) round trips without errors.
// Space: O(1).
// Syscalls: socket, connect, write, read, close
func (link *session) request(line string) (reply string, resent bool, err error) {
	deadline := time.Now().Add(reconnectLimit)
	for {
		reply, err = link.exchange(line)
		if err == nil || time.Now().After(deadline) {
			return reply, resent, err
		}
		link.disconnect()
		resent = true
		time.Sleep(reconnectPause)
	}
}

// forEachID calls work for every id from several connections, prints the
// speed and the latencies, and returns how many calls reported success.
// Author: TASK-4
// Time: O(n log n) for n ids, with n requests.
// Space: O(n) for the latencies.
// Syscalls: socket, connect, write, read, close
func forEachID(chosen options, output io.Writer, label string, recordIDs []uint64, work func(link *session, id uint64) (problem string)) (good []uint64) {
	var (
		guard     sync.Mutex
		workers   sync.WaitGroup
		nextIndex int
		problems  []string
	)
	latencies := make([]time.Duration, 0, len(recordIDs))
	startedAt := time.Now()
	for range chosen.connections {
		workers.Go(func() {
			link := &session{address: chosen.address}
			defer link.disconnect()
			for {
				guard.Lock()
				index := nextIndex
				nextIndex++
				guard.Unlock()
				if index >= len(recordIDs) {
					return
				}
				sentAt := time.Now()
				problem := work(link, recordIDs[index])
				elapsed := time.Since(sentAt)
				guard.Lock()
				latencies = append(latencies, elapsed)
				if problem == "" {
					good = append(good, recordIDs[index])
				} else {
					problems = append(problems, fmt.Sprintf("id %d: %s", recordIDs[index], problem))
				}
				guard.Unlock()
			}
		})
	}
	workers.Wait()
	total := time.Since(startedAt)
	slices.Sort(latencies)
	slices.Sort(good)
	printLine(output, "%s: %d of %d right, %.1f s, %.0f per second, latency ms p50 %.1f p95 %.1f p99 %.1f max %.1f",
		label, len(good), len(recordIDs), total.Seconds(), float64(len(recordIDs))/total.Seconds(),
		percentile(latencies, 50), percentile(latencies, 95), percentile(latencies, 99), percentile(latencies, 100))
	for _, problem := range problems[:min(len(problems), shownFailures)] {
		printLine(output, "  %s", problem)
	}
	return good
}

// printLine writes one line of the report. A failed write to the terminal must
// not end a running test, so its error is ignored.
// Author: TASK-4
// Time: O(m) for a line of m bytes.
// Space: O(m).
// Syscalls: write
func printLine(output io.Writer, format string, values ...any) {
	_, _ = fmt.Fprintf(output, format+"\n", values...)
}

// percentile returns a percentile of sorted latencies in milliseconds.
// Author: TASK-4
// Time: O(1).
// Space: O(1).
// Syscalls: none
func percentile(sorted []time.Duration, percent int) (milliseconds float64) {
	if len(sorted) == 0 {
		return 0
	}
	return float64(sorted[(len(sorted)-1)*percent/100].Microseconds()) / 1000
}

// addRecords sends one ADD per id and saves the ids that got OK. An ADD that
// had to be sent again may answer ERROR VAR: the first try was carried out.
// Author: TASK-4
// Time: O(n) requests.
// Space: O(n).
// Syscalls: socket, connect, write, read, close, openat
func addRecords(chosen options, output io.Writer) (err error) {
	recordIDs := make([]uint64, chosen.recordCount)
	for index := range recordIDs {
		recordIDs[index] = chosen.firstID + uint64(index)
	}
	good := forEachID(chosen, output, "ADD", recordIDs, func(link *session, id uint64) (problem string) {
		reply, resent, sendErr := link.request(fmt.Sprintf("ADD %d %s", id, recordText(id)))
		if sendErr != nil {
			return sendErr.Error()
		}
		if reply == "OK" || resent && reply == "ERROR VAR" {
			return ""
		}
		return reply
	})
	if chosen.filePath != "" {
		var lines strings.Builder
		for _, id := range good {
			fmt.Fprintln(&lines, id)
		}
		if err = os.WriteFile(chosen.filePath, []byte(lines.String()), 0o644); err != nil {
			return err
		}
	}
	if len(good) != len(recordIDs) {
		return errFailed
	}
	return nil
}

// getRecords reads every saved id back and compares the text.
// Author: TASK-4
// Time: O(n) requests.
// Space: O(n).
// Syscalls: openat, read, socket, connect, write, close
func getRecords(chosen options, output io.Writer) (err error) {
	content, err := os.ReadFile(chosen.filePath)
	if err != nil {
		return err
	}
	var recordIDs []uint64
	for field := range strings.FieldsSeq(string(content)) {
		id, parseErr := strconv.ParseUint(field, 10, 64)
		if parseErr != nil {
			return parseErr
		}
		recordIDs = append(recordIDs, id)
	}
	good := forEachID(chosen, output, "GET", recordIDs, func(link *session, id uint64) (problem string) {
		reply, _, sendErr := link.request(fmt.Sprintf("GET %d", id))
		if sendErr != nil {
			return sendErr.Error()
		}
		if reply != "TEXT "+recordText(id) {
			return reply
		}
		return ""
	})
	if len(recordIDs) == 0 || len(good) != len(recordIDs) {
		return errFailed
	}
	return nil
}

// askQuestions sends the fixed questions one after another, saves the result
// lines and compares them with an earlier run. Each question describes one
// record; the output says how often that record was among the results.
// Author: TASK-4
// Time: O(askCount * k) reply lines.
// Space: O(askCount * k).
// Syscalls: socket, connect, write, read, close, openat
func askQuestions(chosen options, output io.Writer) (err error) {
	link := &session{address: chosen.address}
	defer link.disconnect()
	var saved strings.Builder
	latencies := make([]time.Duration, 0, askCount)
	foundCount, answered := 0, ""
	for question := range askCount {
		wantedID := chosen.firstID + uint64(question*chosen.recordCount/askCount)
		color, object, place, person := recordWords(wantedID)
		sentAt := time.Now()
		reply, _, sendErr := link.request(fmt.Sprintf("ASK %d Which %s %s did the %s find in the %s?", chosen.resultLimit, color, object, person, place))
		if sendErr != nil {
			return sendErr
		}
		resultCount := 0
		if _, err = fmt.Sscanf(reply, "RESULTS %d %s", &resultCount, &answered); err != nil {
			return fmt.Errorf("question %d: %s", question+1, reply)
		}
		fmt.Fprintf(&saved, "question %d: %d results\n", question+1, resultCount)
		for range resultCount {
			line, readErr := link.nextLine()
			if readErr != nil {
				return readErr
			}
			if strings.HasPrefix(line, fmt.Sprintf("%d ", wantedID)) {
				foundCount++
			}
			fmt.Fprintln(&saved, line)
		}
		latencies = append(latencies, time.Since(sentAt))
	}
	slices.Sort(latencies)
	printLine(output, "ASK %d: %d questions, wanted record found %d times, last answer from %s nodes, latency ms p50 %.1f max %.1f",
		chosen.resultLimit, askCount, foundCount, answered, percentile(latencies, 50), percentile(latencies, 100))
	if chosen.filePath != "" {
		if err = os.WriteFile(chosen.filePath, []byte(saved.String()), 0o644); err != nil {
			return err
		}
	}
	if chosen.comparePath == "" {
		return nil
	}
	earlier, err := os.ReadFile(chosen.comparePath)
	if err != nil {
		return err
	}
	if string(earlier) != saved.String() {
		printLine(output, "the results are NOT the same as in %s", chosen.comparePath)
		return errFailed
	}
	printLine(output, "the results are the same as in %s", chosen.comparePath)
	return nil
}

// checkBalance compares the record count of every node with the average. The
// limits are compared as whole numbers, so rounding cannot change the result.
// Author: TASK-4
// Time: O(p) for p nodes.
// Space: O(p).
// Syscalls: socket, connect, write, read, close
func checkBalance(chosen options, output io.Writer) (err error) {
	link := &session{address: chosen.address}
	defer link.disconnect()
	line, _, err := link.request("STATS")
	var names []string
	var counts []int
	total := 0
	for ; err == nil && strings.HasPrefix(line, "DUGUM "); line, err = link.nextLine() {
		fields := strings.Fields(line)
		if len(fields) != 5 {
			return fmt.Errorf("unexpected STATS line: %s", line)
		}
		count, parseErr := strconv.Atoi(fields[4])
		if parseErr != nil {
			return parseErr
		}
		names = append(names, fields[1]+" "+fields[2]+" "+fields[3])
		counts = append(counts, count)
		total += count
	}
	if err != nil {
		return err
	}
	printLine(output, "%s, copies %d, average %.1f per node", line, total, float64(total)/float64(max(len(counts), 1)))
	for index, count := range counts {
		scaled := count * len(counts) * 10
		verdict := "inside"
		if total == 0 || scaled < total*8 || scaled > total*12 {
			verdict, err = "OUTSIDE", errFailed
		}
		printLine(output, "node %s: %d records, %.3f x average, %s", names[index], count, float64(count*len(counts))/float64(max(total, 1)), verdict)
	}
	return err
}

// raceForID sends the same new id from every connection at the same moment,
// each with its own text. Exactly one may get OK, and GET must return the
// text of that one.
// Author: TASK-4
// Time: O(c) requests for c connections.
// Space: O(c).
// Syscalls: socket, connect, write, read, close
func raceForID(chosen options, output io.Writer) (err error) {
	var workers sync.WaitGroup
	replies := make([]string, chosen.connections)
	startSignal := make(chan struct{})
	for index := range replies {
		link := &session{address: chosen.address}
		defer link.disconnect()
		if _, err = link.exchange("GET 0"); err != nil {
			return err
		}
		workers.Go(func() {
			<-startSignal
			reply, sendErr := link.exchange(fmt.Sprintf("ADD %d racer number %d", chosen.firstID, index))
			if sendErr != nil {
				reply = sendErr.Error()
			}
			replies[index] = reply
		})
	}
	close(startSignal)
	workers.Wait()
	winner, okCount, takenCount := 0, 0, 0
	for index, reply := range replies {
		switch reply {
		case "OK":
			winner = index
			okCount++
		case "ERROR VAR":
			takenCount++
		}
	}
	link := &session{address: chosen.address}
	defer link.disconnect()
	stored, _, err := link.request(fmt.Sprintf("GET %d", chosen.firstID))
	if err != nil {
		return err
	}
	printLine(output, "race for id %d: %d connections, %d OK, %d ERROR VAR, GET answers %q", chosen.firstID, len(replies), okCount, takenCount, stored)
	if okCount != 1 || takenCount != len(replies)-1 || stored != fmt.Sprintf("TEXT racer number %d", winner) {
		return errFailed
	}
	return nil
}
