package usage

// A gateway row's line carries a few facts beside its Record (#6060,
// LoneFireBlossom's dashboard): whether the vendor's 200 said no usage,
// the effort the request asked before magpie translated it, the vendor's
// own HTTP status, and whether the request asked a stream. They are
// written after the Record's fields on the same line, and only when
// there is one to tell, so a line from before, or one without, reads as
// it did.
//
// They are not Record fields on purpose. Record, Row and the code that
// packs them are the request cache's rowSource (request_disk.go): a
// change there re-keys the cache, and every user rebuilds every call
// shard on upgrade (v0.1.4970, reverted in v0.1.4971). Nothing here is in
// that go:embed, nothing in it calls this, and the ledger's packed rows
// don't carry these facts: the Usage API reads them from this file's own
// index of the log (ExtraLookup), keyed by what a row already keeps.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// Extra is what a line tells beside its Record. Every field is left out
// of the line when it is zero.
type Extra struct {
	// UsageUnknown: the vendor answered (a status under 400) and its reply
	// counted no tokens at all, so the row's 0 in and 0 out mean unknown,
	// not nothing, as CacheUnknown does of the cache
	UsageUnknown bool `json:"usage_unknown,omitempty"`
	// AskedEffort is the reasoning effort the request asked for, as the
	// agent sent it; the Record's Effort is the level that went, once
	// translated for the model (the Routing page's asked_effort's name)
	AskedEffort string `json:"asked_effort,omitempty"`
	// UpstreamStatus is the HTTP status the vendor answered the request's
	// last try with, before magpie read the reply: the Record's Status is
	// what the agent was told, which a failure found in a 200's body, a
	// loop stopped or a review redone can differ from. 0 when no HTTP
	// reply came (a WebSocket turn, a try that never connected).
	UpstreamStatus int `json:"upstream_status,omitempty"`
	// RequestType is whether the request asked a streamed reply,
	// "stream", or a whole one, "sync"
	RequestType string `json:"request_type,omitempty"`
}

// RequestType values.
const (
	RequestStream = "stream"
	RequestSync   = "sync"
)

// IsZero is whether x tells nothing.
func (x Extra) IsZero() bool { return x == Extra{} }

// extraLine is a line with its Extra after its Record's fields.
type extraLine struct {
	Record
	Extra
}

// AppendWith is Append for a row that has an Extra to tell: the same
// steps, in the same order, with the Extra written on the Record's line.
// One with nothing to tell is Append's own.
func AppendWith(r Record, x Extra) {
	if x.IsZero() {
		Append(r)
		return
	}
	if r.Time.IsZero() {
		r.Time = Clock()
	}
	if !r.IsProbe() {
		observeLedger(r)
	}
	defer codexUsedNew(r)
	defer spentNew(r)
	b, err := json.Marshal(extraLine{r, x})
	if err != nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	path := Path()
	f, before := openLog(path)
	if f == nil {
		return
	}
	if !holdLog {
		defer f.Close()
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		if holdLog {
			f.Close()
			heldLog.f = nil
		}
		return
	}
	after, _ := statLogHandle(f)
	noteLogAppend(path, before, after)
}

// The index of the log's Extras: each line's packed Extra by its row's
// key (extraKey), read from the log as it grows, as catchUpReported reads
// it. It is kept in the cache folder (usage-extras.bin) with how far it
// read and a hash of the bytes before that, so a restart reads only the
// lines written since; a log that is another file, shorter, or other
// bytes there is read again from the start.
var extras struct {
	sync.RWMutex
	path    string // the log
	info    os.FileInfo
	off     int64
	m       map[uint64]uint32
	efforts []string // by index-1
	effort  map[string]uint32
	// what was saved, and when
	savedOff int64
	savedAt  time.Time
	loaded   bool
}

// extraMarks are the keys a line with an Extra has one of: a line with
// none is not parsed.
var extraMarks = [][]byte{[]byte(`"request_type":"`), []byte(`"usage_unknown":true`), []byte(`"upstream_status":`), []byte(`"asked_effort":"`)}

// extraKey is a row's key in the index: what the line says and the
// ledger's row keeps as it was, its time to the nanosecond, its route,
// kind and operation (an advisor's rows share their call's time and
// route, and are of another kind).
func extraKey(t time.Time, route int64, kind, operation string) uint64 {
	h := fnv.New64a()
	var b [16]byte
	binary.LittleEndian.PutUint64(b[:8], uint64(t.UnixNano()))
	binary.LittleEndian.PutUint64(b[8:], uint64(route))
	h.Write(b[:])
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write([]byte(operation))
	return h.Sum64()
}

// The packed Extra: bit 0 UsageUnknown, bits 1-2 RequestType (1 stream,
// 2 sync), bits 3-12 UpstreamStatus (0 past 1023), bits 13-31 AskedEffort
// (an index into extras.efforts, 0 for none).
const maxExtraEfforts = 1<<19 - 1

func packExtra(x Extra) uint32 {
	var v uint32
	if x.UsageUnknown {
		v |= 1
	}
	switch x.RequestType {
	case RequestStream:
		v |= 1 << 1
	case RequestSync:
		v |= 2 << 1
	}
	if x.UpstreamStatus > 0 && x.UpstreamStatus < 1024 {
		v |= uint32(x.UpstreamStatus) << 3
	}
	if x.AskedEffort != "" {
		i, ok := extras.effort[x.AskedEffort]
		if !ok && len(extras.efforts) < maxExtraEfforts {
			extras.efforts = append(extras.efforts, x.AskedEffort)
			i = uint32(len(extras.efforts))
			extras.effort[x.AskedEffort] = i
		}
		v |= i << 13
	}
	return v
}

func unpackExtra(v uint32) Extra {
	x := Extra{UsageUnknown: v&1 != 0, UpstreamStatus: int(v>>3) & 1023}
	switch (v >> 1) & 3 {
	case 1:
		x.RequestType = RequestStream
	case 2:
		x.RequestType = RequestSync
	}
	if i := v >> 13; i > 0 && int(i) <= len(extras.efforts) {
		x.AskedEffort = extras.efforts[i-1]
	}
	return x
}

// ExtraLookup reads the lines written since the last look and gives the
// Extra of a row the gateway wrote on this computer, the zero Extra for
// any other (a session file's, a reported one, another computer's, one
// written before). Call it once for a page, and the func for each row.
func ExtraLookup() func(Row) Extra {
	extras.Lock()
	catchUpExtras(Path())
	extras.Unlock()
	return func(r Row) Extra {
		if r.Source != "" || r.Computer != "" {
			return Extra{}
		}
		extras.RLock()
		defer extras.RUnlock()
		v, ok := extras.m[extraKey(r.Time, r.RouteID, r.Kind, r.Operation)]
		if !ok {
			return Extra{}
		}
		return unpackExtra(v)
	}
}

func resetExtras(path string) {
	extras.path, extras.info, extras.off = path, nil, 0
	extras.m, extras.efforts, extras.effort = map[uint64]uint32{}, nil, map[string]uint32{}
	extras.savedOff = 0
}

// catchUpExtras brings the index up to the log at path. Called with
// extras held.
func catchUpExtras(path string) {
	if extras.m == nil || extras.path != path {
		resetExtras(path)
		extras.loaded = false
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			resetExtras(path)
		}
		return // unreadable: what was read stands
	}
	defer f.Close()
	info, err := statLogHandle(f)
	if err != nil {
		return
	}
	if !extras.loaded {
		extras.loaded = true
		loadExtras(path, f, info)
	}
	if extras.info != nil && !sameLogFile(extras.info, info) || info.Size() < extras.off {
		resetExtras(path)
	}
	extras.info = info
	if info.Size() == extras.off {
		return
	}
	if _, err := f.Seek(extras.off, io.SeekStart); err != nil {
		return
	}
	rd := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := rd.ReadBytes('\n')
		if err != nil {
			break // an unfinished last line is read again once it ends
		}
		extras.off += int64(len(line))
		if !hasExtraMark(line) {
			continue
		}
		var l struct {
			Time      time.Time `json:"t"`
			RouteID   int64     `json:"route_id"`
			Kind      string    `json:"kind"`
			Operation string    `json:"operation"`
			Extra
		}
		if json.Unmarshal(line, &l) != nil || l.Extra.IsZero() {
			continue
		}
		extras.m[extraKey(l.Time, l.RouteID, l.Kind, l.Operation)] = packExtra(l.Extra)
	}
	saveExtras(path, f)
}

func hasExtraMark(line []byte) bool {
	for _, m := range extraMarks {
		if bytes.Contains(line, m) {
			return true
		}
	}
	return false
}

func extrasPath() string {
	return filepath.Join(filepath.Dir(sessions.CachePath()), "usage-extras.bin")
}

// extrasMagic heads the index's file; a file of another version is read
// as none.
var extrasMagic = []byte("magpie-usage-extras 1\n")

// extrasSum is the hash of the log's bytes before off (the last 4 KiB),
// which tells the log the index was read from is still this one.
func extrasSum(f *os.File, off int64) ([32]byte, bool) {
	from := max(0, off-4096)
	b := make([]byte, off-from)
	if _, err := f.ReadAt(b, from); err != nil && !(errors.Is(err, io.EOF) && len(b) == 0) {
		return [32]byte{}, false
	}
	return sha256.Sum256(b), true
}

// loadExtras takes the saved index when it was read from the log f now
// is: the same path, no longer than it is, the same bytes before where it
// stopped.
func loadExtras(path string, f *os.File, info os.FileInfo) {
	b, err := os.ReadFile(extrasPath())
	if err != nil || !bytes.HasPrefix(b, extrasMagic) {
		return
	}
	b = b[len(extrasMagic):]
	var saved struct {
		Path    string   `json:"path"`
		Off     int64    `json:"off"`
		Sum     [32]byte `json:"sum"`
		Efforts []string `json:"efforts"`
	}
	n := bytes.IndexByte(b, '\n')
	if n < 0 || json.Unmarshal(b[:n], &saved) != nil || saved.Path != path || saved.Off <= 0 || saved.Off > info.Size() {
		return
	}
	b = b[n+1:]
	if len(b)%12 != 0 || len(saved.Efforts) > maxExtraEfforts {
		return
	}
	if sum, ok := extrasSum(f, saved.Off); !ok || sum != saved.Sum {
		return
	}
	m := make(map[uint64]uint32, len(b)/12)
	for ; len(b) >= 12; b = b[12:] {
		m[binary.LittleEndian.Uint64(b)] = binary.LittleEndian.Uint32(b[8:])
	}
	extras.m, extras.off, extras.info = m, saved.Off, info
	extras.efforts, extras.effort = saved.Efforts, make(map[string]uint32, len(saved.Efforts))
	for i, e := range saved.Efforts {
		extras.effort[e] = uint32(i + 1)
	}
	extras.savedOff, extras.savedAt = saved.Off, time.Now()
}

// saveExtras writes the index when it has read 1 MiB of log past what
// was saved, at most each minute, through a temp file renamed over the
// old one. Nothing is lost when it isn't: the log is read again.
func saveExtras(path string, f *os.File) {
	if extras.off-extras.savedOff < 1<<20 || time.Since(extras.savedAt) < time.Minute {
		return
	}
	sum, ok := extrasSum(f, extras.off)
	if !ok {
		return
	}
	head, err := json.Marshal(struct {
		Path    string   `json:"path"`
		Off     int64    `json:"off"`
		Sum     [32]byte `json:"sum"`
		Efforts []string `json:"efforts"`
	}{path, extras.off, sum, extras.efforts})
	if err != nil {
		return
	}
	b := make([]byte, 0, len(extrasMagic)+len(head)+1+12*len(extras.m))
	b = append(append(append(b, extrasMagic...), head...), '\n')
	for k, v := range extras.m {
		b = binary.LittleEndian.AppendUint64(b, k)
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	p := extrasPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	tmp, err := os.CreateTemp(filepath.Dir(p), ".usage-extras-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), p) != nil {
		os.Remove(tmp.Name())
		return
	}
	extras.savedOff, extras.savedAt = extras.off, time.Now()
}
