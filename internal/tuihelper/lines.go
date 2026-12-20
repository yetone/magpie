package tuihelper

import (
	"bufio"
	"bytes"
	"io"
)

// maxLine is the longest line the caller may send: a tool's result, or
// text typed to the program, as bufio.Scanner's limit had it.
const maxLine = 64 << 20

// lines reads the caller's lines as bufio.Scanner did (each without its
// \n and a \r before it, the last one without a \n too, none longer than
// maxLine), but holds no more than its 64 KB buffer once the next line is
// read. A Scanner's buffer grows to the longest line it has read and
// keeps that size: on a test Mac a helper given two 2 MB tool results
// went from 11 to 21 MB, and stayed there for as long as its agent lived,
// held stopped for an hour or more while it waited on a call (agy-tui's
// parked turns). A line longer than the buffer is gathered into a slice of
// its own, which the next line lets go.
type lines struct {
	r    *bufio.Reader
	line []byte
	err  error
}

func newLines(r io.Reader) *lines {
	return &lines{r: bufio.NewReaderSize(r, 64<<10)}
}

// Scan reads the next line; false at the end, or at an error Err tells.
func (l *lines) Scan() bool {
	l.line = nil
	if l.err != nil {
		return false
	}
	b, err := l.r.ReadSlice('\n')
	if err == bufio.ErrBufferFull {
		long := append(make([]byte, 0, 2*len(b)), b...)
		for err == bufio.ErrBufferFull {
			if len(long) > maxLine {
				l.err = bufio.ErrTooLong
				return false
			}
			b, err = l.r.ReadSlice('\n')
			long = append(long, b...)
		}
		b = long
	}
	if err != nil {
		l.err = err
		if len(b) == 0 {
			return false
		}
	}
	b = bytes.TrimSuffix(b, []byte{'\n'})
	if len(b) > maxLine {
		l.err = bufio.ErrTooLong
		return false
	}
	l.line = bytes.TrimSuffix(b, []byte{'\r'})
	return true
}

// Bytes is the line Scan read, good until the next Scan.
func (l *lines) Bytes() []byte { return l.line }

// Err is what ended the lines, nil at their end.
func (l *lines) Err() error {
	if l.err == io.EOF {
		return nil
	}
	return l.err
}
