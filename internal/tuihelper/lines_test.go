package tuihelper

import (
	"bufio"
	"errors"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
)

// scanned is what bufio.Scanner, as the helper read its caller before,
// makes of s.
func scanned(s string) ([]string, error) {
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 64<<10), maxLine)
	var got []string
	for sc.Scan() {
		got = append(got, sc.Text())
	}
	return got, sc.Err()
}

// The caller's lines are the ones bufio.Scanner read: empty ones, CRLF,
// the last without its newline, and lines around and past the buffer's
// 64 KB, whole or read a byte at a time.
func TestLinesAsScannerReadThem(t *testing.T) {
	long := strings.Repeat("y", 64<<10)
	cases := []string{
		"", "\n", "a", "a\n", "a\nb", "a\r\nb\r\n", "\r\n\r\n", "a\r", "a\rb\n",
		"{\"pause\":true}\n{\"write\":\"x\"}\n",
		long[:64<<10-1] + "\n" + "z\n",
		long + "\n" + "z\n",
		long + "\r\n" + long + long + "\nend",
		strings.Repeat("q", 300<<10) + "\n\n" + strings.Repeat("r", 129<<10),
	}
	for i, s := range cases {
		want, werr := scanned(s)
		for _, oneByte := range []bool{false, true} {
			r := strings.NewReader(s)
			var l *lines
			if oneByte {
				l = newLines(iotest.OneByteReader(r))
			} else {
				l = newLines(r)
			}
			var got []string
			for l.Scan() {
				got = append(got, string(l.Bytes()))
			}
			if strings.Join(got, "\x00") != strings.Join(want, "\x00") || len(got) != len(want) || (l.Err() == nil) != (werr == nil) {
				t.Fatalf("case %d (one byte at a time %v): %d lines, err %v; the Scanner read %d, err %v", i, oneByte, len(got), l.Err(), len(want), werr)
			}
		}
	}
}

// A line past maxLine ends the lines with bufio.ErrTooLong, as the
// Scanner's limit did.
func TestLinesTooLong(t *testing.T) {
	l := newLines(strings.NewReader(strings.Repeat("x", maxLine+1) + "\n"))
	if l.Scan() {
		t.Fatalf("a line of %d bytes was read", len(l.Bytes()))
	}
	if !errors.Is(l.Err(), bufio.ErrTooLong) {
		t.Fatalf("err %v, want bufio.ErrTooLong", l.Err())
	}
}

// Once the next line is read, a long one is no longer held: the
// Scanner's buffer kept the size of the longest line it had read, about
// twice it, for the rest of the helper's life.
func TestLinesHoldNoLongLine(t *testing.T) {
	if raceOn {
		t.Skip("-race: allocations are not what a build allocates")
	}
	big := strings.Repeat("x", 4<<20)
	src := strings.NewReader(big + "\n" + `{"pause":true}` + "\n")
	l := newLines(src)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if !l.Scan() || len(l.Bytes()) != len(big) {
		t.Fatalf("the long line: %d bytes, want %d", len(l.Bytes()), len(big))
	}
	if !l.Scan() || string(l.Bytes()) != `{"pause":true}` {
		t.Fatalf("the line after it: %q", l.Bytes())
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(l)
	runtime.KeepAlive(src)
	if held := int64(after.HeapAlloc) - int64(before.HeapAlloc); held > 1<<20 {
		t.Fatalf("%d bytes still held after a %d-byte line, the next line read", held, len(big))
	}
}
