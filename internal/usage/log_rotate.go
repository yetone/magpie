package usage

// usage.jsonl moved into parts (log_file.go): a gateway that runs for
// months appended to one file for as long as it ran (abcd___1 on Discord:
// 476 MB, ~525 bytes a call). Past logRotateAt it is moved into
// usage-archive/ as the log's next part, and the part is gzipped there
// (~10x smaller). Every reader reads the parts and then usage.jsonl as
// the one file they were, so nothing of the history goes.
//
// Each step is one rename, so a stop at any point leaves a log that reads
// whole: usage.jsonl moved to a plain part (a new usage.jsonl is made at
// once, and again on the next start if a stop came between), a gzipped
// copy written beside it (the plain part is read while both are there),
// and the plain part removed once the copy reads back the same bytes.

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// logRotateAt is how long usage.jsonl grows before it is moved into a
// part: ~60k calls. A start hashes what usage.jsonl holds past the last
// part, so this is also what a start reads of the log at most.
var logRotateAt int64 = 32 << 20

// logPackAfter is how long a plain part goes unwritten before it is
// gzipped: another magpie writing to usage.jsonl (a CLI's probe) with the
// file open from before the move writes its last call into the part.
var logPackAfter = time.Minute

const (
	logRotateFirst = 2 * time.Minute // after start: the start's own reads go first
	logRotateEvery = 10 * time.Minute
)

// KeepLogRotated moves usage.jsonl into a part when it has grown past
// logRotateAt, and gzips the parts, every logRotateEvery.
func KeepLogRotated(ctx context.Context) {
	t := time.NewTimer(logRotateFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		RotateLog()
		t.Reset(logRotateEvery)
	}
}

// RotateLog moves usage.jsonl into a part when it is past logRotateAt
// and gzips the parts left plain. What fails is tried again next time:
// until then the log stays as it was, read whole.
func RotateLog() error {
	if LogCalls != nil {
		return nil
	}
	path := Path()
	if _, err := rotateLog(path); err != nil {
		return err
	}
	return packLogParts(path)
}

// rotateLog moves usage.jsonl into the next part when it is past
// logRotateAt, under the lock every write to it holds, and makes a new
// one in its place.
func rotateLog(path string) (bool, error) {
	mu.Lock()
	defer mu.Unlock()
	info, err := statLogFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// parts and no usage.jsonl (a stop between the move and the new
		// file): the log reads whole once it is there
		if parts, err := listLogParts(path); err == nil && len(parts) > 0 {
			return false, makeLogFile(path)
		}
		return false, nil
	}
	if err != nil || info.Size() < logRotateAt {
		return false, err
	}
	parts, err := listLogParts(path)
	if err != nil {
		return false, err
	}
	if err := endLogLine(path, info); err != nil {
		return false, err
	}
	n := 1
	if len(parts) > 0 {
		n = parts[len(parts)-1].n + 1
	}
	dir := logArchiveDir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	dst := filepath.Join(dir, logPartName(n, false))
	for _, gz := range []bool{false, true} {
		if _, err := os.Lstat(filepath.Join(dir, logPartName(n, gz))); !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("usage: %s is there already", logPartName(n, gz))
		}
	}
	// Append's open file is let go: it opens the new one
	if heldLog.f != nil {
		heldLog.f.Close()
		heldLog.f = nil
	}
	if err := os.Rename(path, dst); err != nil {
		return false, err
	}
	syncLogDir(dir)
	return true, makeLogFile(path)
}

// endLogLine ends usage.jsonl's last line when a stop cut it short, so
// the next part's first line isn't run into it.
func endLogLine(path string, info os.FileInfo) error {
	if info.Size() == 0 || endsInNewline(path, info.Size()) {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	before, _ := statLogHandle(f)
	_, err = f.Write([]byte{'\n'})
	after, _ := statLogHandle(f)
	noteLogAppend(path, before, after)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// packLogParts gzips each plain part that has gone unwritten for
// logPackAfter.
func packLogParts(path string) error {
	for done := map[int]bool{}; ; {
		s, err := statLogStream(path)
		if err != nil {
			return err
		}
		i := -1
		for j, p := range s.parts {
			if p.gz || done[p.n] {
				continue
			}
			info, err := os.Stat(filepath.Join(logArchiveDir(path), p.name))
			if err == nil && time.Since(info.ModTime()) >= logPackAfter {
				i = j
				break
			}
		}
		if i < 0 {
			return nil
		}
		done[s.parts[i].n] = true
		if err := packLogPart(s, i); err != nil {
			return err
		}
	}
}

// packLogPart writes part i gzipped, with its head, reads the copy back,
// and removes the plain part once the copy holds the same bytes and the
// plain part wasn't written to meanwhile.
func packLogPart(s *logStream, i int) error {
	p := s.parts[i]
	dir := logArchiveDir(s.path)
	plain := filepath.Join(dir, p.name)
	h, err := s.hashTo(p.start)
	if err != nil {
		return err
	}
	f, err := os.Open(plain)
	if err != nil {
		return err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return err
	}
	if before.Size() != p.size {
		return errLogMoving
	}
	own := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(h, own), f, p.size); err != nil {
		return err
	}
	state := marshalLogHash(h)
	if state == nil {
		return errors.New("usage: the log's hash state can't be kept")
	}
	sum := own.Sum(nil)
	head, err := json.Marshal(logPartHead{Magpie: 1, Start: p.start, Size: p.size, Sum: hex.EncodeToString(sum), State: hex.EncodeToString(state)})
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".usage-pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	bw := bufio.NewWriterSize(tmp, 1<<20)
	zw, _ := gzip.NewWriterLevel(bw, gzip.DefaultCompression)
	zw.Comment = string(head)
	_, err = io.CopyN(zw, f, p.size)
	if err == nil {
		err = zw.Close()
	}
	if err == nil {
		err = bw.Flush()
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// the copy is read back before anything is let go
	if err := checkLogPack(tmp.Name(), p.size, sum); err != nil {
		return err
	}
	after, err := os.Stat(plain)
	if err != nil {
		return err
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return errLogMoving // written to after all: gzipped next time
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, logPartName(p.n, true))); err != nil {
		return err
	}
	syncLogDir(dir)
	f.Close()
	return os.Remove(plain)
}

// checkLogPack reads a gzipped part back: size bytes whose SHA-256 is sum.
func checkLogPack(path string, size int64, sum []byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(bufio.NewReaderSize(f, 64<<10))
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(h, zr)
	if err != nil {
		return err
	}
	if n != size || !bytesEqual(h.Sum(nil), sum) {
		return fmt.Errorf("usage: %s doesn't read back as the part it was written from", filepath.Base(path))
	}
	return nil
}

func bytesEqual(a, b []byte) bool { return string(a) == string(b) }

// syncLogDir makes a rename in dir last through a power cut, where the
// system can.
func syncLogDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// logMark is how far a reader that follows the log (extras, reported)
// has read it, and how it tells the log it looks at next is the one it
// read, grown: usage.jsonl the same file, or, once it moved into a part,
// the same line still ending where it stopped.
type logMark struct {
	parts string
	base  int64 // where usage.jsonl started in the log
	info  os.FileInfo
	off   int64
	last  [32]byte // the SHA-256 of the line ending at off
	n     int      // its length
	line  []byte   // that line, until at hashes it
}

// holds says whether s is the log m was read from, grown.
func (m *logMark) holds(s *logStream) bool {
	if m.off == 0 {
		return true
	}
	if m.off > s.size() {
		return false
	}
	if m.parts == s.key && m.info != nil && s.info != nil && sameLogFile(m.info, s.info) {
		return true
	}
	if m.n <= 0 || int64(m.n) > m.off {
		return false
	}
	b := make([]byte, m.n)
	if s.readAt(b, m.off-int64(m.n)) != nil {
		return false
	}
	return sha256.Sum256(b) == m.last
}

// read notes a line read, up to its end.
func (m *logMark) read(line []byte) {
	m.off += int64(len(line))
	m.line = line
}

// at notes that the log stood as s when m was read as far as it got.
func (m *logMark) at(s *logStream) {
	m.parts, m.base, m.info = s.key, s.base, s.info
	if m.line != nil {
		m.n, m.last, m.line = len(m.line), sha256.Sum256(m.line), nil
	}
}

// tailLine is the log's last bytes before off, up to 4 KiB: what a mark
// set at off checks the log by once usage.jsonl moved into a part. Nil
// when they can't be read, and the mark then holds only while usage.jsonl
// is the same file.
func tailLine(s *logStream, off int64) []byte {
	from := max(0, off-4096)
	b := make([]byte, off-from)
	if len(b) == 0 || s.readAt(b, from) != nil {
		return nil
	}
	return b
}
