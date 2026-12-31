// File: cmd/m5bench/main.go
// Author: TASK-4
// Purpose: Benchmark for M5 (bonus), fast disk I/O and zero copy:
//     write  (a) header and text of a metin.dat record with two write calls
//            or one writev; fsync or fdatasync; file grown before or not
//     scan   (b) search through an mmap of vektor.dat without a hint, with
//            MADV_SEQUENTIAL and with MADV_WILLNEED, cold and warm cache
//     send   (c) vektor.dat over a TCP connection with read and write, and
//            with sendfile
//   Every row is the average of several rounds. The variants take turns, so
//   that a slow moment of the computer does not hit only one of them.
// Imports:
//   - encoding/binary: LittleEndian for the record header
//   - errors: New for the usage error
//   - flag: NewFlagSet for the options
//   - fmt: Errorf, Fprintf and Fprintln for the tables
//   - hash/crc32: ChecksumIEEE for the record header
//   - io: Copy, Discard and Writer
//   - net: Dial and Listen for the TCP connection of send
//   - os: Args, Create, Exit, Open, Remove, Stderr and Stdout
//   - path/filepath: Join for the test file
//   - runtime: LockOSThread, so that RUSAGE_THREAD measures one sender
//   - time: Duration, Now and Since
//   - unsafe: Slice, to read the mapped vectors as float32
//   - golang.org/x/sys/unix: the system calls that are compared
//   - vektordeposu/vektor: Bayt, Boyut and IcCarpim for the search
// Exports:
//   - none

package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"vektordeposu/vektor"
)

// Sizes used by the benchmark.
const (
	textHeaderSize   = 16
	vectorRecordSize = 8 + vektor.Bayt
	copyBufferSize   = 64 * 1024
	unsyncedFactor   = 500
)

// errUsage is returned for a missing or unknown command.
var errUsage = errors.New("usage: m5bench <write|scan|send> -file <path> [-rounds 3] [-records 200]")

// writeVariant is one row of the write comparison.
// Author: TASK-4
type writeVariant struct {
	// label is the text of the row.
	label string
	// vectored selects one writev instead of two write calls.
	vectored bool
	// allocated grows the file with fallocate before the first record.
	allocated bool
	// syncFile is called after every record, or nil.
	syncFile func(fd int) (err error)
}

// measurement is the cost of one round.
// Author: TASK-4
type measurement struct {
	// elapsed is the wall-clock time.
	elapsed time.Duration
	// userTime is the CPU time spent in the program.
	userTime time.Duration
	// systemTime is the CPU time spent in the kernel.
	systemTime time.Duration
	// minorFaults counts page faults that needed no disk read.
	minorFaults int64
	// majorFaults counts page faults that waited for the disk.
	majorFaults int64
	// callCount is the number of system calls that moved the data.
	callCount int
}

// main runs one comparison and exits with 1 if it fails.
// Author: TASK-4
// Time: O(rounds * file size).
// Space: O(1), the mapped file is page cache.
// Syscalls: openat, write, writev, fsync, fdatasync, fallocate, mmap, madvise, sendfile, getrusage
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run parses the options and starts the comparison.
// Author: TASK-4
// Time: O(rounds * file size).
// Space: O(1).
// Syscalls: see the three comparisons
func run(arguments []string, output io.Writer) (err error) {
	if len(arguments) == 0 {
		return errUsage
	}
	flagSet := flag.NewFlagSet("m5bench "+arguments[0], flag.ContinueOnError)
	flagSet.SetOutput(output)
	filePath := flagSet.String("file", "", "write: folder for the test file; scan and send: a vektor.dat")
	rounds := flagSet.Int("rounds", 3, "rounds of every variant")
	records := flagSet.Int("records", 200, "write: records per round; without a sync 500 times as many")
	if err = flagSet.Parse(arguments[1:]); err != nil {
		return err
	}
	if *filePath == "" || *rounds < 1 || *records < 1 {
		return errUsage
	}
	switch arguments[0] {
	case "write":
		return compareWrites(output, *filePath, *rounds, *records)
	case "scan":
		return compareHints(output, *filePath, *rounds)
	case "send":
		return compareSends(output, *filePath, *rounds)
	}
	return errUsage
}

// measure runs work once on one thread and returns its cost. Only this thread
// is counted, so the receiver of send and the Go runtime do not take part.
// Author: TASK-4
// Time: O(work).
// Space: O(1).
// Syscalls: getrusage
func measure(work func() (callCount int, err error)) (result measurement, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var before, after unix.Rusage
	if err = unix.Getrusage(unix.RUSAGE_THREAD, &before); err != nil {
		return result, err
	}
	startedAt := time.Now()
	result.callCount, err = work()
	result.elapsed = time.Since(startedAt)
	if err != nil {
		return result, err
	}
	err = unix.Getrusage(unix.RUSAGE_THREAD, &after)
	result.userTime = time.Duration(after.Utime.Nano() - before.Utime.Nano())
	result.systemTime = time.Duration(after.Stime.Nano() - before.Stime.Nano())
	result.minorFaults = after.Minflt - before.Minflt
	result.majorFaults = after.Majflt - before.Majflt
	return result, err
}

// average returns the mean of several rounds.
// Author: TASK-4
// Time: O(r) for r rounds.
// Space: O(1).
// Syscalls: none
func average(costs []measurement) (mean measurement) {
	for _, single := range costs {
		mean.elapsed += single.elapsed
		mean.userTime += single.userTime
		mean.systemTime += single.systemTime
		mean.minorFaults += single.minorFaults
		mean.majorFaults += single.majorFaults
		mean.callCount += single.callCount
	}
	count := len(costs)
	mean.elapsed /= time.Duration(count)
	mean.userTime /= time.Duration(count)
	mean.systemTime /= time.Duration(count)
	mean.minorFaults /= int64(count)
	mean.majorFaults /= int64(count)
	mean.callCount /= count
	return mean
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

// milliseconds converts a duration for the tables.
// Author: TASK-4
// Time: O(1).
// Space: O(1).
// Syscalls: none
func milliseconds(value time.Duration) (converted float64) {
	return float64(value.Microseconds()) / 1000
}

// compareWrites measures every way of writing a metin.dat record.
// Author: TASK-4
// Time: O(rounds * records) calls of fsync or fdatasync.
// Space: O(1).
// Syscalls: openat, fallocate, write, writev, fsync, fdatasync, close, unlinkat
func compareWrites(output io.Writer, directory string, rounds, records int) (err error) {
	variants := []writeVariant{
		{label: "2 x `write`, no sync"},
		{label: "`writev`, no sync", vectored: true},
		{label: "2 x `write`, `fsync`", syncFile: unix.Fsync},
		{label: "`writev`, `fsync`", vectored: true, syncFile: unix.Fsync},
		{label: "`writev`, `fdatasync`", vectored: true, syncFile: unix.Fdatasync},
		{label: "`writev`, `fsync`, file grown before", vectored: true, allocated: true, syncFile: unix.Fsync},
		{label: "`writev`, `fdatasync`, file grown before", vectored: true, allocated: true, syncFile: unix.Fdatasync},
	}
	results := make([][]measurement, len(variants))
	for range rounds {
		for index, variant := range variants {
			count := records
			if variant.syncFile == nil {
				count *= unsyncedFactor
			}
			result, roundErr := writeRound(filepath.Join(directory, "m5-metin.dat"), variant, count)
			if roundErr != nil {
				return fmt.Errorf("%s: %w", variant.label, roundErr)
			}
			result.elapsed = result.elapsed * 1000 / time.Duration(count)
			result.systemTime = result.systemTime * 1000 / time.Duration(count)
			results[index] = append(results[index], result)
		}
	}
	printLine(output, "| Variant | Time per record (us) | Records per second | Kernel CPU per record (us) |")
	printLine(output, "|---|---|---|---|")
	for index, variant := range variants {
		mean := average(results[index])
		perRecord := milliseconds(mean.elapsed)
		printLine(output, "| %s | %.2f | %.0f | %.2f |", variant.label, perRecord, 1e6/perRecord, milliseconds(mean.systemTime))
	}
	return nil
}

// writeRound writes count records to a new file and removes it again.
// Author: TASK-4
// Time: O(count).
// Space: O(1).
// Syscalls: openat, fallocate, fsync, write, writev, fdatasync, close, unlinkat
func writeRound(filePath string, variant writeVariant, count int) (result measurement, err error) {
	text := []byte("The red lantern was found in the harbor by a sailor.")
	header := make([]byte, textHeaderSize)
	binary.LittleEndian.PutUint32(header[8:], uint32(len(text)))
	binary.LittleEndian.PutUint32(header[12:], crc32.ChecksumIEEE(text))
	testFile, err := os.Create(filePath)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, testFile.Close(), os.Remove(filePath)) }()
	fileNumber := int(testFile.Fd())
	if variant.allocated {
		if err = unix.Fallocate(fileNumber, 0, 0, int64(count*(len(header)+len(text)))); err != nil {
			return result, err
		}
	}
	if err = testFile.Sync(); err != nil {
		return result, err
	}
	parts := [][]byte{header, text}
	return measure(func() (callCount int, err error) {
		for index := range count {
			binary.LittleEndian.PutUint64(header, uint64(index))
			if variant.vectored {
				_, err = unix.Writev(fileNumber, parts)
			} else if _, err = unix.Write(fileNumber, header); err == nil {
				_, err = unix.Write(fileNumber, text)
			}
			if err == nil && variant.syncFile != nil {
				err = variant.syncFile(fileNumber)
			}
			if err != nil {
				return 0, err
			}
		}
		return count, nil
	})
}

// compareHints searches vektor.dat through mmap with every hint. The cold
// rounds drop the file from the page cache first; every warm round follows a
// cold one, so the file is in memory then.
// Author: TASK-4
// Time: O(rounds * n * d) for n vectors of length d.
// Space: O(1), the mapped file is page cache.
// Syscalls: openat, fstat, fadvise64, mmap, madvise, munmap, getrusage, close
func compareHints(output io.Writer, filePath string, rounds int) (err error) {
	hints := []struct {
		label string
		value int
	}{
		{"none", unix.MADV_NORMAL},
		{"`MADV_SEQUENTIAL`", unix.MADV_SEQUENTIAL},
		{"`MADV_WILLNEED`", unix.MADV_WILLNEED},
	}
	vectorFile, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, vectorFile.Close()) }()
	fileInfo, err := vectorFile.Stat()
	if err != nil {
		return err
	}
	usedBytes := int(fileInfo.Size()) / vectorRecordSize * vectorRecordSize
	if usedBytes == 0 {
		return fmt.Errorf("%s holds no vector", filePath)
	}
	results := map[string][]measurement{}
	for range rounds {
		for _, hint := range hints {
			if err = unix.Fadvise(int(vectorFile.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
				return err
			}
			for _, cache := range []string{"cold", "warm"} {
				result, roundErr := measure(func() (callCount int, err error) {
					return 1, scanMapping(int(vectorFile.Fd()), usedBytes, hint.value)
				})
				if roundErr != nil {
					return roundErr
				}
				results[cache+hint.label] = append(results[cache+hint.label], result)
			}
		}
	}
	printLine(output, "| Cache | Hint | Time (ms) | Kernel CPU (ms) | Minor faults | Major faults |")
	printLine(output, "|---|---|---|---|---|---|")
	for _, cache := range []string{"cold", "warm"} {
		for _, hint := range hints {
			mean := average(results[cache+hint.label])
			printLine(output, "| %s | %s | %.0f | %.0f | %d | %d |", cache, hint.label,
				milliseconds(mean.elapsed), milliseconds(mean.systemTime), mean.minorFaults, mean.majorFaults)
		}
	}
	return nil
}

// scanMapping maps the vectors, gives the hint and computes the score of
// every vector, as DiskDepo.Ara does.
// Author: TASK-4
// Time: O(n * d).
// Space: O(1).
// Syscalls: mmap, madvise, munmap
func scanMapping(fileNumber, usedBytes, hint int) (err error) {
	mapping, err := unix.Mmap(fileNumber, 0, usedBytes, unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unix.Munmap(mapping)) }()
	if err = unix.Madvise(mapping, hint); err != nil {
		return err
	}
	query := make([]float32, vektor.Boyut)
	query[0] = 1
	bestScore := float32(-2)
	for offset := 0; offset < usedBytes; offset += vectorRecordSize {
		values := unsafe.Slice((*float32)(unsafe.Pointer(&mapping[offset+8])), vektor.Boyut)
		bestScore = max(bestScore, vektor.IcCarpim(query, values))
	}
	if bestScore < -1.01 {
		return fmt.Errorf("no vector has a valid score, best is %f", bestScore)
	}
	return nil
}

// compareSends sends the file over a local TCP connection, with read and
// write and with sendfile. The file is read once before, so it is in memory.
// Author: TASK-4
// Time: O(rounds * file size).
// Space: O(copyBufferSize).
// Syscalls: openat, read, socket, connect, write, sendfile, getrusage, close
func compareSends(output io.Writer, filePath string, rounds int) (err error) {
	sourceFile, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sourceFile.Close()) }()
	fileSize, err := io.Copy(io.Discard, sourceFile)
	if err != nil {
		return err
	}
	labels := []string{"`read` + `write`, 64 KiB", "`sendfile`"}
	senders := []func(socketNumber, fileNumber int) (callCount int, err error){sendWithCopies, sendWithSendfile}
	results := make([][]measurement, len(senders))
	for range rounds {
		for index, sender := range senders {
			if _, err = sourceFile.Seek(0, io.SeekStart); err != nil {
				return err
			}
			result, roundErr := sendRound(sourceFile, fileSize, sender)
			if roundErr != nil {
				return fmt.Errorf("%s: %w", labels[index], roundErr)
			}
			results[index] = append(results[index], result)
		}
	}
	printLine(output, "%.0f MB per round\n", float64(fileSize)/1e6)
	printLine(output, "| Variant | Time (ms) | MB per second | Kernel CPU (ms) | User CPU (ms) | System calls |")
	printLine(output, "|---|---|---|---|---|---|")
	for index, label := range labels {
		mean := average(results[index])
		printLine(output, "| %s | %.0f | %.0f | %.0f | %.0f | %d |", label, milliseconds(mean.elapsed),
			float64(fileSize)/1e6/mean.elapsed.Seconds(), milliseconds(mean.systemTime), milliseconds(mean.userTime), mean.callCount)
	}
	return nil
}

// sendRound opens a connection to a receiver that throws the data away, sends
// the file and checks that every byte arrived.
// Author: TASK-4
// Time: O(file size).
// Space: O(copyBufferSize).
// Syscalls: socket, bind, listen, connect, accept4, read, write, sendfile, close
func sendRound(sourceFile *os.File, fileSize int64, sender func(socketNumber, fileNumber int) (callCount int, err error)) (result measurement, err error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, listener.Close()) }()
	received := make(chan int64, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			received <- -1
			return
		}
		arrived, _ := io.CopyBuffer(struct{ io.Writer }{io.Discard}, struct{ io.Reader }{connection}, make([]byte, copyBufferSize))
		_ = connection.Close()
		received <- arrived
	}()
	connection, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		return result, err
	}
	tcpConnection, isTCP := connection.(*net.TCPConn)
	if !isTCP {
		return result, fmt.Errorf("unexpected connection type %T", connection)
	}
	socketFile, err := tcpConnection.File()
	if err != nil {
		return result, errors.Join(err, connection.Close())
	}
	socketNumber := int(socketFile.Fd())
	if err = unix.SetNonblock(socketNumber, false); err == nil {
		result, err = measure(func() (callCount int, err error) {
			return sender(socketNumber, int(sourceFile.Fd()))
		})
	}
	if err = errors.Join(err, socketFile.Close(), connection.Close()); err != nil {
		return result, err
	}
	if arrived := <-received; arrived != fileSize {
		return result, fmt.Errorf("%d of %d bytes arrived", arrived, fileSize)
	}
	return result, nil
}

// sendWithCopies moves the file through a buffer of the program.
// Author: TASK-4
// Time: O(file size), 2 copies.
// Space: O(copyBufferSize).
// Syscalls: read, write
func sendWithCopies(socketNumber, fileNumber int) (callCount int, err error) {
	buffer := make([]byte, copyBufferSize)
	for {
		readBytes, readErr := unix.Read(fileNumber, buffer)
		callCount++
		if readErr != nil || readBytes == 0 {
			return callCount, readErr
		}
		for rest := buffer[:readBytes]; len(rest) > 0; {
			written, writeErr := unix.Write(socketNumber, rest)
			callCount++
			if writeErr != nil {
				return callCount, writeErr
			}
			rest = rest[written:]
		}
	}
}

// sendWithSendfile lets the kernel move the pages to the socket.
// Author: TASK-4
// Time: O(file size), no copy to the program.
// Space: O(1).
// Syscalls: sendfile
func sendWithSendfile(socketNumber, fileNumber int) (callCount int, err error) {
	for {
		sentBytes, sendErr := unix.Sendfile(socketNumber, fileNumber, nil, 1<<30)
		callCount++
		if sendErr != nil || sentBytes == 0 {
			return callCount, sendErr
		}
	}
}
