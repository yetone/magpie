package sessions

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"maps"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unique"
)

// cacheMagic starts a kept file written in binary. The JSON one it
// replaced took json.Unmarshal 320 to 440ms of every start for a long
// history's 40MB, and json's reflection allocated ~20MB to encode it on
// each save; this form is a few times smaller and read and written without
// reflection. A file without it is the old JSON, read once and written
// back in this form; an older magpie finds this one invalid and reads its
// files again, as it would any file of another version.
const cacheMagic = "MGPSC\x01"

// what a kept state has, past its fixed fields (encodeState)
const (
	stHead = 1 << iota
	stContentHash
	stCdRead
	stTotal // an older magpie's Codex running total: read past, never written
	stClaude
	stCodexIdentity
	stMore
	// each day kept has its shares in peak hours (day.Peaks) after its skills
	stPeaks
)

// encodeCache writes c in the binary form, a file's parse at a time:
// a header (the magic, version, zone and parsers), the number of files,
// and each file's name and its state, the state's length first so the
// states can be read on several goroutines.
func encodeCache(w io.Writer, c cacheFile) error {
	b := make([]byte, 0, 256<<10)
	b = append(b, cacheMagic...)
	b = binary.AppendUvarint(b, uint64(c.Version))
	b = appendStr(b, c.Zone)
	b = binary.AppendUvarint(b, uint64(len(c.Parsers)))
	for _, k := range slices.Sorted(maps.Keys(c.Parsers)) {
		b = appendStr(b, k)
		b = binary.AppendVarint(b, int64(c.Parsers[k]))
	}
	if c.Files == nil {
		b = append(b, 0) // no files at all, as JSON's null
		_, err := w.Write(b)
		return err
	}
	b = append(b, 1)
	b = binary.AppendUvarint(b, uint64(len(c.Files)))
	var rec []byte
	for _, k := range slices.Sorted(maps.Keys(c.Files)) {
		b = appendStr(b, k)
		st := c.Files[k]
		if st == nil {
			b = append(b, 0)
		} else {
			var err error
			if rec, err = st.appendBinary(rec[:0]); err != nil {
				return err
			}
			b = binary.AppendUvarint(b, uint64(len(rec))+1)
			b = append(b, rec...)
		}
		if len(b) >= 256<<10 {
			if _, err := w.Write(b); err != nil {
				return err
			}
			b = b[:0]
		}
	}
	_, err := w.Write(b)
	return err
}

func appendStr(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func appendTokens(b []byte, t Tokens) []byte {
	b = binary.AppendVarint(b, int64(t.Input))
	b = binary.AppendVarint(b, int64(t.Output))
	b = binary.AppendVarint(b, int64(t.CacheRead))
	b = binary.AppendVarint(b, int64(t.CacheWrite))
	return binary.AppendVarint(b, int64(t.CacheWrite1h))
}

// appendTime is t, as time's own binary form (its instant and offset),
// or a 0 for the zero time.
func appendTime(b []byte, t time.Time) ([]byte, error) {
	if t == (time.Time{}) {
		return append(b, 0), nil
	}
	n := len(b)
	b = append(b, 0)
	b, err := t.AppendBinary(b)
	if err != nil {
		return nil, err
	}
	b[n] = byte(len(b) - n - 1)
	return b, nil
}

func appendNamedTokens(b []byte, n named[Tokens]) []byte {
	b = binary.AppendUvarint(b, uint64(len(n)))
	for _, e := range n {
		b = appendStr(b, e.name)
		b = appendTokens(b, e.v)
	}
	return b
}

func appendNamedInt(b []byte, n named[int]) []byte {
	b = binary.AppendUvarint(b, uint64(len(n)))
	for _, e := range n {
		b = appendStr(b, e.name)
		b = binary.AppendVarint(b, int64(e.v))
	}
	return b
}

// appendJSON is v as JSON, its length first: what few states have
// (Claude Code's revision window, a Codex identity, StateMore) is kept as
// json.Marshal has it (cache_json.go).
func appendJSON[T interface {
	appendJSON([]byte) ([]byte, error)
}](b []byte, v T) ([]byte, error) {
	n := len(b)
	b, err := v.appendJSON(b)
	if err != nil {
		return nil, err
	}
	// its length goes before it: moved up by as much as that takes
	var size [binary.MaxVarintLen64]byte
	return slices.Insert(b, n, size[:binary.PutUvarint(size[:], uint64(len(b)-n))]...), nil
}

// moreBlob is a state's stMore record: its StateMore, and its
// AgentOnly's subagent fields under the keys they had in StateMore, so a
// cache reads the same before and after they moved.
type moreBlob struct {
	*StateMore
	Task     string     `json:"task,omitempty"`
	TaskRead bool       `json:"task_read,omitempty"`
	SubMeta  *ccSubMeta `json:"sub_meta,omitempty"`
}

// appendBinary is st in the binary form. Every field the JSON form kept is
// here (TestCacheBinaryKnowsEveryField).
func (st *state) appendBinary(b []byte) ([]byte, error) {
	var flags uint64
	if st.Head != (digest{}) {
		flags |= stHead
	}
	if st.ContentHash != (digest{}) {
		flags |= stContentHash
	}
	if st.CdRead {
		flags |= stCdRead
	}
	if st.Claude != nil {
		flags |= stClaude
	}
	if st.CodexIdentity != nil {
		flags |= stCodexIdentity
	}
	o := st.only()
	if st.StateMore != nil || o.Task != "" || o.TaskRead || o.SubMeta != nil {
		flags |= stMore
	}
	if slices.ContainsFunc(st.Days, func(e entry[*day]) bool { return e.v != nil && e.v.Peaks != nil }) {
		flags |= stPeaks
	}
	b = binary.AppendUvarint(b, flags)
	b = appendStr(b, st.Agent)
	if flags&stHead != 0 {
		b = append(b, st.Head[:]...)
	}
	b = binary.AppendVarint(b, int64(st.HeadSize))
	if flags&stContentHash != 0 {
		b = append(b, st.ContentHash[:]...)
	}
	b = binary.AppendVarint(b, st.Size)
	b = binary.AppendVarint(b, st.Mod)
	b = binary.AppendVarint(b, st.Off)
	b = appendStr(b, st.ID)
	b = appendStr(b, st.Cwd)
	b = appendStr(b, st.Title)
	var err error
	if b, err = appendTime(b, st.Start); err != nil {
		return nil, err
	}
	if b, err = appendTime(b, st.Last); err != nil {
		return nil, err
	}
	b = appendNamedTokens(b, st.Models)
	b = binary.AppendUvarint(b, uint64(len(st.Days)))
	for _, e := range st.Days {
		b = appendStr(b, e.name)
		d := e.v
		if d == nil {
			b = append(b, 0)
			continue
		}
		b = append(b, 1)
		b = appendNamedTokens(b, d.Models)
		b = binary.AppendVarint(b, d.Active)
		b = binary.AppendUvarint(b, uint64(len(d.Hours)))
		for _, h := range d.Hours {
			b = binary.AppendUvarint(b, h)
		}
		b = binary.AppendVarint(b, int64(d.Prompts))
		b = binary.AppendVarint(b, int64(d.Replies))
		b = appendNamedInt(b, d.Tools)
		b = appendNamedInt(b, d.Skills)
		if flags&stPeaks != 0 {
			b = appendNamedTokens(b, d.Peaks)
		}
	}
	b = appendStr(b, st.Entry)
	m := st.lastMsg()
	b = appendStr(b, m.Msg)
	b = appendStr(b, m.MsgModel)
	b = appendTokens(b, m.MsgUse)
	b = appendStr(b, m.MsgDay)
	b = appendStr(b, st.Model)
	b = appendStr(b, st.Provider)
	if st.Claude != nil {
		if b, err = appendJSON(b, st.Claude); err != nil {
			return nil, err
		}
	}
	if st.CodexIdentity != nil {
		if b, err = appendJSON(b, st.CodexIdentity); err != nil {
			return nil, err
		}
	}
	if flags&stMore != 0 {
		if b, err = appendJSON(b, moreBlob{st.StateMore, o.Task, o.TaskRead, o.SubMeta}); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// reader reads the binary form; a read past its end, or of a number that
// isn't one, leaves it bad and every later read empty.
type reader struct {
	b     []byte
	bad   bool
	names map[string]string // what shared gave out, for the states read with it
	id    string            // the state's own id
}

func (r *reader) fail() { r.bad, r.b = true, nil }

func (r *reader) uvarint() uint64 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.fail()
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) varint() int64 {
	v, n := binary.Varint(r.b)
	if n <= 0 {
		r.fail()
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) int() int { return int(r.varint()) }

func (r *reader) take(n uint64) []byte {
	if n > uint64(len(r.b)) {
		r.fail()
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) byte() byte {
	if b := r.take(1); len(b) == 1 {
		return b[0]
	}
	return 0
}

// str is a copy of a string read: the bytes read are the mapped file's.
func (r *reader) str() string { return string(r.take(r.uvarint())) }

// name is a string many states repeat, held once (unique).
func (r *reader) name() string {
	return r.shared(r.take(r.uvarint()))
}

// shared is b as the one string held for it (unique). Those a reader gave
// out it finds without making them again: a file's models, days, tools and
// folder are mostly the last file's.
func (r *reader) shared(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if s, ok := r.names[string(b)]; ok {
		return s
	}
	s := unique.Make(string(b)).Value()
	if r.names == nil {
		r.names = map[string]string{}
	}
	r.names[s] = s
	return s
}

// count is a number of things to read, each at least a byte long: more
// than are left is a bad file, not a large allocation.
func (r *reader) count() int {
	n := r.uvarint()
	if n > uint64(len(r.b)) {
		r.fail()
		return 0
	}
	return int(n)
}

func (r *reader) tokens() Tokens {
	return Tokens{Input: r.int(), Output: r.int(), CacheRead: r.int(), CacheWrite: r.int(), CacheWrite1h: r.int()}
}

func (r *reader) time() time.Time {
	n := r.byte()
	if n == 0 {
		return time.Time{}
	}
	var t time.Time
	if t.UnmarshalBinary(r.take(uint64(n))) != nil {
		r.fail()
	}
	return t
}

// sorted is whether name comes after the last entry's: a named is kept in
// its names' order, which find's binary search needs.
func sorted[V any](n named[V], name string) bool {
	return len(n) == 0 || n[len(n)-1].name < name
}

func (r *reader) namedTokens() named[Tokens] {
	k := r.count()
	if k == 0 {
		return nil
	}
	n := make(named[Tokens], 0, k)
	for range k {
		name := r.name()
		if !sorted(n, name) {
			r.fail()
		}
		n = append(n, entry[Tokens]{name, r.tokens()})
		if r.bad {
			return nil
		}
	}
	return n
}

func (r *reader) namedInt() named[int] {
	k := r.count()
	if k == 0 {
		return nil
	}
	n := make(named[int], 0, k)
	for range k {
		name := r.name()
		if !sorted(n, name) {
			r.fail()
		}
		n = append(n, entry[int]{name, r.int()})
		if r.bad {
			return nil
		}
	}
	return n
}

// readJSON is a value appendJSON wrote, by read when it is as this magpie
// writes it, by json.Unmarshal when not.
func readJSON[T any](r *reader, read func(*jsonIn) T) (v T) {
	b := r.take(r.uvarint())
	if r.bad {
		return v
	}
	j := jsonIn{r: r, b: b}
	if v = read(&j); j.done() {
		return v
	}
	var u T
	if json.Unmarshal(b, &u) != nil {
		r.fail()
	}
	return u
}

// state reads what appendBinary wrote for the file kept under key, and
// fails on anything left over.
func (r *reader) state(key string) *state {
	st := &state{}
	flags := r.uvarint()
	st.Agent = r.name()
	if flags&stHead != 0 {
		copy(st.Head[:], r.take(uint64(len(st.Head))))
	}
	st.HeadSize = int32(r.varint())
	st.CdRead = flags&stCdRead != 0
	if flags&stContentHash != 0 {
		copy(st.ContentHash[:], r.take(uint64(len(st.ContentHash))))
	}
	st.Size, st.Mod, st.Off = r.varint(), r.varint(), r.varint()
	// a file's name has its session's id, which is a part of the key then:
	// so it was for all 24,704 files of a long history
	st.ID = sameString(key, r.take(r.uvarint()))
	r.id = st.ID
	st.Cwd = r.name()
	st.Title = r.name()
	st.Start, st.Last = r.time(), r.time()
	models := r.b
	st.Models = r.namedTokens()
	models = models[:len(models)-len(r.b)]
	if k := r.count(); k > 0 {
		st.Days = make(named[*day], 0, k)
		for range k {
			name := r.name()
			if !sorted(st.Days, name) {
				r.fail()
			}
			var d *day
			if r.byte() == 1 {
				d = &day{}
				if k == 1 && !r.bad && bytes.HasPrefix(r.b, models) {
					// its only day's models are its own (trim), not made
					// again to find that out
					d.Models, r.b = st.Models, r.b[len(models):]
				} else {
					d.Models = r.namedTokens()
				}
				d.Active = r.varint()
				if h := r.count(); h > 0 {
					d.Hours = make(hours, h)
					for i := range d.Hours {
						d.Hours[i] = r.uvarint()
					}
				}
				d.Prompts, d.Replies = r.int(), r.int()
				d.Tools, d.Skills = r.namedInt(), r.namedInt()
				if flags&stPeaks != 0 {
					d.Peaks = r.namedTokens()
				}
			}
			if r.bad {
				return nil
			}
			st.Days = append(st.Days, entry[*day]{name, d})
		}
	}
	st.Entry = r.name()
	if m := msgOf(BuddyMsg{r.str(), r.name(), r.tokens(), r.name()}); m != nil {
		st.ownOnly().BuddyMsg = m
	}
	st.Model = r.name()
	if flags&stTotal != 0 {
		r.tokens() // a running total no parse has kept since codexUsageState
	}
	st.Provider = r.name()
	if flags&stClaude != 0 {
		st.Claude = readJSON(r, (*jsonIn).window)
	}
	if flags&stCodexIdentity != 0 {
		st.CodexIdentity = readJSON(r, (*jsonIn).identity)
	}
	if flags&stMore != 0 {
		m := readJSON(r, (*jsonIn).more)
		if !m.StateMore.zero() {
			st.StateMore = m.StateMore
		}
		if m.Task != "" || m.TaskRead || m.SubMeta != nil {
			o := st.ownOnly()
			o.Task, o.TaskRead, o.SubMeta = m.Task, m.TaskRead, m.SubMeta
		}
	}
	if flags >= stPeaks<<1 || len(r.b) > 0 {
		r.fail()
	}
	if r.bad {
		return nil
	}
	st.trim()
	return st
}

// decodeCacheBinary is decodeCache of a file in the binary form.
func decodeCacheBinary(b []byte, zone string) (map[string]*state, bool) {
	c, ok := readCacheBinary(b)
	if !ok || !readsVersion(c.Version) || c.Zone != zone || c.Files == nil {
		return nil, false
	}
	return keepCurrent(c.Files, c.Parsers, c.Version), true
}

// readCacheBinary is the kept file b in the binary form as it was written,
// its states read on a few goroutines; false when it doesn't read whole.
func readCacheBinary(b []byte) (cacheFile, bool) {
	var c cacheFile
	r := reader{b: b[len(cacheMagic):]}
	c.Version = int(r.uvarint())
	c.Zone = r.str()
	c.Parsers = map[string]int{}
	for range r.count() {
		k := r.str()
		c.Parsers[k] = int(r.varint())
	}
	switch r.byte() {
	case 0:
		return c, !r.bad && len(r.b) == 0
	case 1:
	default:
		return c, false
	}
	n := r.count()
	keys := make([]string, 0, n)
	recs := make([][]byte, 0, n)
	for range n {
		keys = append(keys, r.str())
		size := r.uvarint()
		if size == 0 {
			recs = append(recs, nil)
		} else {
			recs = append(recs, r.take(size-1))
		}
		if r.bad {
			return c, false
		}
	}
	if r.bad || len(r.b) > 0 {
		return c, false
	}
	parsed := make([]*state, len(recs))
	var bad atomic.Bool
	one := func(i int, names map[string]string) {
		if recs[i] == nil {
			return
		}
		rr := reader{b: recs[i], names: names}
		if parsed[i] = rr.state(keys[i]); parsed[i] == nil {
			bad.Store(true)
		}
	}
	if workers := min(runtime.GOMAXPROCS(0), 8, len(recs)/1024); workers < 2 {
		names := map[string]string{}
		for i := range recs {
			one(i, names)
		}
	} else {
		var next atomic.Int64
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				names := map[string]string{}
				for {
					i := int(next.Add(256)) - 256
					if i >= len(recs) || bad.Load() {
						return
					}
					for j := i; j < min(i+256, len(recs)); j++ {
						one(j, names)
					}
				}
			})
		}
		wg.Wait()
	}
	if bad.Load() {
		return c, false
	}
	c.Files = make(map[string]*state, len(keys))
	for i, k := range keys {
		c.Files[k] = parsed[i]
	}
	return c, true
}

// isBinaryCache: b is a kept file in the binary form.
func isBinaryCache(b []byte) bool { return bytes.HasPrefix(b, []byte(cacheMagic)) }
