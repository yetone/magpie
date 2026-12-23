package usage

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Keep native file identity alongside a change time captured from the same
// handle. os.SameFile requires the original os.FileInfo, not this wrapper.
type logFileInfo struct {
	os.FileInfo
	changeTime time.Time
}

var logChangeTime = nativeLogChangeTime

func logChangeStamp(info os.FileInfo) string {
	c := logChangeTime(info)
	if c.IsZero() {
		return ""
	}
	var buf [48]byte
	b := strconv.AppendInt(buf[:0], c.Unix(), 10)
	b = append(b, ':')
	b = strconv.AppendInt(b, int64(c.Nanosecond()), 10)
	return string(b)
}

func sameLogFile(a, b os.FileInfo) bool {
	if wrapped, ok := a.(logFileInfo); ok {
		a = wrapped.FileInfo
	}
	if wrapped, ok := b.(logFileInfo); ok {
		b = wrapped.FileInfo
	}
	return a != nil && b != nil && os.SameFile(a, b)
}

// The log in parts (abcd___1 on Discord: a long-running serve's usage.jsonl
// had reached 476 MB, appended to for as long as it ran). usage.jsonl is
// the newest part; once it passes logRotateAt it is moved into
// usage-archive/ as the next part and gzipped there (log_rotate.go). The
// parts in order, then usage.jsonl, are the bytes one file held before:
// an offset, a row's Order, a prefix's SHA-256 and log-v1.bin's blocks
// mean what they meant, and nothing read from the log is lost or read
// twice when a part moves.

// logArchiveName is the folder beside usage.jsonl the parts are kept in.
const logArchiveName = "usage-archive"

func logArchiveDir(path string) string {
	return filepath.Join(filepath.Dir(path), logArchiveName)
}

// logPartName is part n's file name, plain or gzipped.
func logPartName(n int, gz bool) string {
	s := fmt.Sprintf("usage-%06d.jsonl", n)
	if gz {
		s += ".gz"
	}
	return s
}

// logPartPath is where p of the log at path is, name being the file it is
// read from.
func logPartPath(path, name string) string { return filepath.Join(logArchiveDir(path), name) }

// logPartHead is what a gzipped part says of itself, in its header's
// comment: where it starts in the log, how long it is unpacked, the
// SHA-256 of its own bytes, and the log's running SHA-256 state at its
// end, so a hash of the log past it starts there instead of at the log's
// first byte.
type logPartHead struct {
	Magpie int    `json:"magpie_usage"`
	Start  int64  `json:"start"`
	Size   int64  `json:"size"`
	Sum    string `json:"sum"`
	State  string `json:"state"`
}

// logPart is one part of the log in usage-archive/.
type logPart struct {
	n     int
	name  string
	gz    bool
	start int64
	size  int64
	// state is the log's SHA-256 state at the part's end, nil when it
	// isn't known (a plain part not hashed yet, or a gzipped one written
	// when the parts before it were others)
	state []byte
	id    string
}

// logStream is the log as it stood when it was looked at: its parts and
// usage.jsonl.
type logStream struct {
	path  string
	parts []logPart
	base  int64       // the parts' bytes: where usage.jsonl starts in the log
	info  os.FileInfo // usage.jsonl's; nil when there is none
	key   string      // the parts, as names, sizes and times
}

// errLogMoving is a log being moved into a part as it was looked at:
// read again, it reads whole.
var errLogMoving = errors.New("usage: the log is being moved into a part")

func (s *logStream) size() int64 {
	if s.info == nil {
		return s.base
	}
	return s.base + s.info.Size()
}

// LogUnreadable is a LogFault as someone given a gateway key is told it: not
// where the file is, nor what its owner's account or folder is called.
const LogUnreadable = "the usage log can't be read"

// LogFault is why the log, which is there, couldn't be read to its end.
type LogFault struct {
	File string // usage.jsonl, or the part of the log in usage-archive/
	Err  error
}

func (f *LogFault) Error() string {
	return "the usage log " + f.Where() + " can't be read (" + f.Why() + ")"
}

func (f *LogFault) Unwrap() error { return f.Err }

// Archived: the file is a part of the log in usage-archive/, without which
// the rest can be read.
func (f *LogFault) Archived() bool {
	return filepath.Base(filepath.Dir(f.File)) == logArchiveName
}

// Where is the file, the home folder written ~.
func (f *LogFault) Where() string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(f.File, home); err == nil && home != "" && ok && rest != "" && os.IsPathSeparator(rest[0]) {
		return "~" + rest
	}
	return f.File
}

// Why is what is wrong with it, without its path.
func (f *LogFault) Why() string {
	why := f.Err
	var p *fs.PathError
	switch {
	case errors.As(f.Err, &p):
		why = p.Err
	case errors.Is(f.Err, io.ErrUnexpectedEOF):
		return "it breaks off partway"
	case errors.Is(f.Err, errLogMoving):
		return "it is being moved"
	}
	return strings.TrimPrefix(fmt.Sprint(why), "usage: ")
}

const (
	// logFaultRest is how long a log that couldn't be read isn't tried
	// again, at least: every request for a key with a cap asks.
	logFaultRest = 5 * time.Second
	// and at most, for a long log whose reading takes a while before it
	// breaks off, and one that is broken for good
	logFaultRestMost = 5 * time.Minute
)

// rest is how long f stands, after a read of took: what is wrong in the
// file itself lasts until the file changes.
func (f *LogFault) rest(took time.Duration) time.Duration {
	if f.lasting() {
		return logFaultRestMost
	}
	return min(max(logFaultRest, 20*took), logFaultRestMost)
}

// lasting: f is of what is in the file, which only a change of the file
// puts right, and not of the file being held or out of reach. usage.jsonl
// is written to all the time.
func (f *LogFault) lasting() bool {
	var p *fs.PathError
	return f.Archived() && !errors.As(f.Err, &p) && !errors.Is(f.Err, errLogMoving)
}

// logUnread is the fault the log was last read to, for the pages: kept apart
// from the snapshot so that asking neither reads the log nor waits for one
// who does.
var logUnread atomic.Pointer[pathFault]

type pathFault struct {
	path  string
	fault *LogFault
}

// noteLogUnread keeps what a read of the log at path came to.
func noteLogUnread(path string, f *LogFault) {
	was := logUnread.Load()
	if was == nil && f == nil || was != nil && was.path == path && was.fault == f {
		return
	}
	logUnread.Store(&pathFault{path, f})
}

// LogUnread is why the log couldn't be read to its end when it was last
// read, nil when it could: a page then says that calls may be missing.
func LogUnread() *LogFault {
	if u := logUnread.Load(); u != nil && u.path == Path() {
		return u.fault
	}
	return nil
}

// logFaultOf is err as the fault it is of the log at path.
func logFaultOf(path string, err error) *LogFault {
	var f *LogFault
	if errors.As(err, &f) {
		return f
	}
	var p *fs.PathError
	if errors.As(err, &p) && p.Path != "" {
		return &LogFault{File: p.Path, Err: err}
	}
	return &LogFault{File: path, Err: err}
}

// logPartFault is err as the fault of the log's file at path, which gzip
// and JSON don't name.
func logPartFault(path string, err error) error {
	if err == nil || err == io.EOF {
		return err
	}
	return logFaultOf(path, err)
}

// logPartHeads keeps the gzipped parts' heads read, by the file's name,
// size and time: a part is written once, and its head is read for every
// look at the log. logPartStates keeps the states found by hashing a
// plain part, the same way.
var logPartHeads struct {
	sync.Mutex
	heads  map[string]logPartHead
	states map[string][]byte
}

func readLogPartHead(p, id string) (logPartHead, error) {
	logPartHeads.Lock()
	h, ok := logPartHeads.heads[id]
	logPartHeads.Unlock()
	if ok {
		return h, nil
	}
	f, err := os.Open(p)
	if err != nil {
		return h, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(bufio.NewReaderSize(f, 4096))
	if err == io.EOF { // cut short to nothing
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		return h, logPartFault(p, err)
	}
	if err := json.Unmarshal([]byte(zr.Header.Comment), &h); err != nil {
		return h, logPartFault(p, err)
	}
	if h.Magpie != 1 || h.Size < 0 || h.Start < 0 {
		return h, logPartFault(p, errors.New("usage: not a part of the log"))
	}
	logPartHeads.Lock()
	if logPartHeads.heads == nil {
		logPartHeads.heads = map[string]logPartHead{}
	}
	logPartHeads.heads[id] = h
	logPartHeads.Unlock()
	return h, nil
}

// listLogParts is the parts of the log at path in order. A part whose
// file can't be looked at, or a gzipped one whose head can't be read,
// makes the whole list unknown: a log read without it would be a log
// with less in it.
func listLogParts(path string) ([]logPart, error) { return listLogPartsSince(path, time.Time{}) }

// listLogPartsSince is listLogParts of the parts written to after from,
// all of them for the zero time: one it leaves out is not opened.
func listLogPartsSince(path string, from time.Time) ([]logPart, error) {
	dir := logArchiveDir(path)
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type pair struct{ plain, gz fs.DirEntry }
	byN := map[int]*pair{}
	for _, e := range ents {
		name := e.Name()
		rest, ok := strings.CutPrefix(name, "usage-")
		if !ok || e.IsDir() {
			continue
		}
		gz := strings.HasSuffix(rest, ".jsonl.gz")
		num, ok := strings.CutSuffix(strings.TrimSuffix(rest, ".gz"), ".jsonl")
		if !ok || len(num) != 6 {
			continue
		}
		n, err := strconv.Atoi(num)
		if err != nil || n <= 0 {
			continue
		}
		p := byN[n]
		if p == nil {
			p = &pair{}
			byN[n] = p
		}
		if gz {
			p.gz = e
		} else {
			p.plain = e
		}
	}
	ns := make([]int, 0, len(byN))
	for n := range byN {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	parts := make([]logPart, 0, len(ns))
	var start int64
	logPartHeads.Lock()
	states := logPartHeads.states
	logPartHeads.Unlock()
	for _, n := range ns {
		p := byN[n]
		// a plain part and its gzipped copy are the same bytes until
		// the plain one is removed: the plain one is read
		e := p.plain
		if e == nil {
			e = p.gz
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		if !from.IsZero() && !info.ModTime().After(from) {
			continue
		}
		part := logPart{n: n, name: e.Name(), gz: e == p.gz, start: start}
		part.id = fmt.Sprintf("%s:%d:%d", part.name, info.Size(), info.ModTime().UnixNano())
		if part.gz {
			h, err := readLogPartHead(filepath.Join(dir, part.name), part.id)
			if err != nil {
				return nil, err
			}
			part.size = h.Size
			if h.Start == start {
				part.state, _ = hex.DecodeString(h.State)
			}
		} else {
			part.size = info.Size()
			part.state = states[fmt.Sprintf("%s@%d", part.id, start)]
		}
		start += part.size
		parts = append(parts, part)
	}
	return parts, nil
}

func logPartsKey(parts []logPart) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.id)
		b.WriteByte('|')
	}
	return b.String()
}

// statLogStream looks at the log at path: its parts and usage.jsonl, as
// they stood together. A part moved in while it looked is looked at
// again, so the parts it lists and the usage.jsonl it stats are never
// one part short or one part twice.
func statLogStream(path string) (*logStream, error) { return statLogStreamSince(path, time.Time{}) }

// statLogStreamSince is statLogStream of the parts listLogPartsSince lists:
// a log of its own, that begins with the first of them.
func statLogStreamSince(path string, from time.Time) (*logStream, error) {
	var err error
	for try := 0; try < 50; try++ {
		if try > 0 {
			time.Sleep(time.Millisecond)
		}
		var parts []logPart
		if parts, err = listLogPartsSince(path, from); err != nil {
			return nil, err
		}
		info, serr := statLogFile(path)
		if serr != nil && !errors.Is(serr, fs.ErrNotExist) {
			return nil, serr
		}
		again, lerr := listLogPartsSince(path, from)
		if lerr != nil {
			return nil, lerr
		}
		key := logPartsKey(parts)
		if key != logPartsKey(again) {
			err = errLogMoving
			continue
		}
		if serr != nil && len(parts) > 0 {
			// usage.jsonl moved into a part, the new one not made yet. Still
			// so after a while, the move stopped there (magpie quit between
			// the rename and the new file): the empty usage.jsonl the move
			// would have made is made here
			err = errLogMoving
			if try >= 10 && makeLogFile(path) != nil {
				return nil, err
			}
			continue
		}
		s := &logStream{path: path, parts: parts, info: info, key: key}
		if len(parts) > 0 {
			last := parts[len(parts)-1]
			s.base = last.start + last.size
		}
		return s, nil
	}
	return nil, err
}

// open reads the log from off to where it ended when it was looked at.
func (s *logStream) open(off int64) (io.ReadCloser, error) {
	if off < 0 || off > s.size() {
		return nil, fmt.Errorf("usage: offset %d past the log's %d bytes", off, s.size())
	}
	return &logStreamReader{s: s, off: off}, nil
}

type logStreamReader struct {
	s    *logStream
	off  int64
	end  int64 // where the open piece ends in the log
	r    io.Reader
	gz   *gzip.Reader
	file *os.File
	name string // the open piece's path, or the last one tried
}

func (r *logStreamReader) Read(b []byte) (int, error) {
	for {
		if r.off >= r.s.size() {
			return 0, io.EOF
		}
		if r.r == nil {
			if err := r.next(); err != nil {
				return 0, logPartFault(r.name, err)
			}
		}
		n, err := r.r.Read(b)
		r.off += int64(n)
		if r.off == r.end {
			err = logPartFault(r.name, r.closePiece(true))
			if n > 0 || err != nil {
				return n, err
			}
			continue
		}
		if err == io.EOF {
			// a part or usage.jsonl shorter than it was when looked at
			err = io.ErrUnexpectedEOF
		}
		return n, logPartFault(r.name, err)
	}
}

// next opens the part (or usage.jsonl) r.off is in, at r.off.
func (r *logStreamReader) next() error {
	s := r.s
	i := sort.Search(len(s.parts), func(i int) bool { return s.parts[i].start+s.parts[i].size > r.off })
	if i == len(s.parts) {
		r.name = s.path
		f, err := os.Open(s.path)
		if err != nil {
			return err
		}
		info, err := statLogHandle(f)
		if err != nil || s.info == nil || !sameLogFile(info, s.info) || info.Size() < s.info.Size() {
			f.Close()
			if err == nil {
				err = errLogMoving
			}
			return err
		}
		if _, err := f.Seek(r.off-s.base, io.SeekStart); err != nil {
			f.Close()
			return err
		}
		r.file, r.end = f, s.size()
		r.r = io.LimitReader(f, r.end-r.off)
		return nil
	}
	p := s.parts[i]
	gz := p.gz
	r.name = logPartPath(s.path, p.name)
	f, err := os.Open(r.name)
	if errors.Is(err, fs.ErrNotExist) && !gz {
		// gzipped since it was looked at: the same bytes
		gz, r.name = true, logPartPath(s.path, logPartName(p.n, true))
		f, err = os.Open(r.name)
	}
	if err != nil {
		return err
	}
	r.file, r.end = f, p.start+p.size
	skip := r.off - p.start
	if !gz {
		if _, err := f.Seek(skip, io.SeekStart); err != nil {
			r.closePiece(false)
			return err
		}
		r.r = io.LimitReader(f, r.end-r.off)
		return nil
	}
	zr, err := gzip.NewReader(bufio.NewReaderSize(f, 64<<10))
	if err != nil {
		r.closePiece(false)
		if err == io.EOF { // cut short to nothing
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	r.gz = zr
	if _, err := io.CopyN(io.Discard, zr, skip); err != nil {
		r.closePiece(false)
		return io.ErrUnexpectedEOF
	}
	r.r = io.LimitReader(zr, r.end-r.off)
	return nil
}

// closePiece closes the open part; read to its end, a gzipped one is
// read past it, which checks its CRC and that it holds nothing more.
func (r *logStreamReader) closePiece(atEnd bool) error {
	var err error
	if r.gz != nil && atEnd {
		var b [1]byte
		if n, e := r.gz.Read(b[:]); n != 0 || e != io.EOF {
			err = fmt.Errorf("usage: a part of the log isn't the length its head says")
			if e != nil && e != io.EOF {
				err = e
			}
		}
	}
	if r.file != nil {
		r.file.Close()
	}
	r.r, r.gz, r.file = nil, nil, nil
	return err
}

func (r *logStreamReader) Close() error {
	r.closePiece(false)
	return nil
}

// readAt reads len(b) bytes of the log from off.
func (s *logStream) readAt(b []byte, off int64) error {
	if off+int64(len(b)) > s.size() {
		return io.ErrUnexpectedEOF
	}
	r, err := s.open(off)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.ReadFull(r, b)
	return err
}

// hashTo is the SHA-256 of the log's first n bytes, as a running hash:
// it starts at the last part's end before n whose state is known.
func (s *logStream) hashTo(n int64) (hash.Hash, error) {
	if n < 0 || n > s.size() {
		return nil, io.ErrUnexpectedEOF
	}
	h := sha256.New()
	var from int64
	for i := len(s.parts) - 1; i >= 0; i-- {
		p := s.parts[i]
		if end := p.start + p.size; end <= n && p.state != nil && resumeLogHash(h, p.state) {
			from = end
			break
		}
	}
	if from == n {
		return h, nil
	}
	r, err := s.open(from)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// a plain part hashed whole keeps its state for the next hash
	for i := range s.parts {
		p := &s.parts[i]
		end := p.start + p.size
		if p.state != nil || p.start < from || end > n {
			continue
		}
		if _, err := io.CopyN(h, r, end-from); err != nil {
			return nil, err
		}
		from = end
		if p.state = marshalLogHash(h); p.state != nil && !p.gz {
			logPartHeads.Lock()
			if logPartHeads.states == nil {
				logPartHeads.states = map[string][]byte{}
			}
			if len(logPartHeads.states) > 256 {
				clear(logPartHeads.states)
			}
			logPartHeads.states[fmt.Sprintf("%s@%d", p.id, p.start)] = p.state
			logPartHeads.Unlock()
		}
	}
	if _, err := io.CopyN(h, r, n-from); err != nil {
		return nil, err
	}
	return h, nil
}

// logStreamHash is the SHA-256 of the first n bytes of the log at path,
// its parts first: "" when they can't be read.
func logStreamHash(path string, n int64) string {
	s, err := statLogStream(path)
	if err != nil {
		return ""
	}
	h, err := s.hashTo(n)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// makeLogFile makes an empty usage.jsonl where there is none.
func makeLogFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}
