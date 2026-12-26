package sessions

import (
	"bytes"
	"encoding/json"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Codex's thread identities (an id, a role and a parent for each rollout) are
// asked by every usage summary: each few seconds while the Usage page is
// open, and by the tray. They were read out of the parses, so the whole
// index of sessions, ~27 MB for 24,700 files, stayed in memory for them, and
// every rollout an agent was writing had its new lines parsed at each ask.
//
// A rollout says its identity once, in its first session_meta line, and what
// it grows by never changes it. So the identities are kept in a table of
// their own, one small row a rollout, first filled from sessions.json without
// making its parses, and an ask reads the start of the rollouts that are new.

// codexRow is what one rollout's identity was read from.
type codexRow struct {
	path string
	// the file as it was then; a size of -1 for one not read yet
	size, mod int64
	// off is where the search for a session_meta line goes on, -1 once
	// one was found
	off      int64
	head     digest
	headSize int32
}

type codexTable struct {
	sync.Mutex // held after storeMu and before mu, never the other way round
	filled     bool
	// rows are the rollouts of the last ask, in its order; ids.from has the
	// identity of each, one for one
	rows []codexRow
	ids  keptIdentities
}

var codexRows codexTable

// codexRowsReadMost is how many rollouts an ask reads the start of. With more
// (a history no parse was kept of) they are parsed, which keeps what it reads.
const codexRowsReadMost = 512

// codexIdentitiesOf is the identities of codex's rollouts and of those in
// WSL.
func codexIdentitiesOf(codex []file) map[string]CodexIdentity {
	storeMu.RLock()
	defer storeMu.RUnlock()
	want := append(slices.Clip(codex), wslFiles("codex")...)
	t := &codexRows
	t.Lock()
	defer t.Unlock()
	codexRowsUsed()
	if !t.follow(want) {
		t.parse(want)
	}
	return t.ids.identities
}

// parse has every one of want's rollouts parsed, and fills the table from
// that.
func (t *codexTable) parse(want []file) {
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	refresh(want, nil)
	rows, from := make([]codexRow, len(want)), make([]codexIdentityFrom, len(want))
	for i, f := range want {
		rows[i], from[i] = codexRow{path: f.path, size: -1}, codexIdentityFromOf(f)
		if s := cache[f.path]; s != nil {
			rows[i] = codexRow{path: f.path, size: s.Size, mod: s.Mod, off: s.Off, head: s.Head, headSize: s.HeadSize}
			if from[i].known {
				rows[i].off = -1
			}
		}
	}
	noteLateOf(cache)
	t.rows, t.filled = rows, true
	t.ids = codexIdentitiesOfRows(from, t.ids)
}

// follow brings the table up to want, and is false when the rollouts have to
// be parsed instead.
func (t *codexTable) follow(want []file) bool {
	if !t.filled && !t.fill(want) {
		return false
	}
	from, changed := t.align(want)
	var read []int
	for i := range want {
		if f, r := &want[i], &t.rows[i]; !f.cold && (r.size != f.size || r.mod != f.mod.UnixNano()) {
			read = append(read, i)
		}
	}
	if len(read) > codexRowsReadMost {
		t.ids = codexIdentitiesOfRows(from, t.ids)
		return false
	}
	found := make([]codexIdentityFrom, len(read))
	one := func(k int) {
		i := read[k]
		found[k] = from[i]
		readCodexRow(&want[i], &t.rows[i], &found[k])
	}
	if len(read) <= 16 {
		for k := range read {
			one(k)
		}
	} else {
		var next atomic.Int64
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for k := int(next.Add(1)) - 1; k < len(read); k = int(next.Add(1)) - 1 {
					one(k)
				}
			})
		}
		wg.Wait()
	}
	for k, i := range read {
		if found[k] == from[i] {
			continue
		}
		if !changed {
			from, changed = slices.Clone(from), true // others read the last ones
		}
		from[i] = found[k]
	}
	if changed {
		t.ids = codexIdentitiesOfRows(from, t.ids)
	}
	return true
}

// align puts the rows in want's order, with an unread one for a rollout the
// last ask didn't have. It returns their identities, and whether that list
// is a new one.
func (t *codexTable) align(want []file) (from []codexIdentityFrom, moved bool) {
	old := t.rows
	if slices.EqualFunc(want, old, func(f file, r codexRow) bool { return f.path == r.path }) {
		return t.ids.from, false
	}
	rows := make([]codexRow, len(want))
	from = make([]codexIdentityFrom, len(want))
	var at map[string]int
	is := func(k int, path string) bool { return k < len(old) && old[k].path == path }
	j := 0
	for i := range want {
		path := want[i].path
		k := -1
		switch {
		case is(j, path):
			k = j
		case is(j+1, path): // the one before it is gone
			k = j + 1
		case i+1 < len(want) && is(j, want[i+1].path): // a new one between two
		default:
			if at == nil {
				at = make(map[string]int, len(old))
				for n := range old {
					at[old[n].path] = n
				}
			}
			if n, ok := at[path]; ok {
				k = n
			}
		}
		if k < 0 {
			rows[i], from[i] = codexRow{path: path, size: -1}, codexIdentityFrom{key: want[i].key}
			continue
		}
		rows[i], from[i] = old[k], t.ids.from[k]
		j = k + 1
	}
	t.rows = rows
	return from, true
}

// readCodexRow reads f's identity from its first session_meta line. A file
// that grew is taken for the same one as a parse takes it, by its first
// bytes: its identity stays, or the search goes on where it ended. A file
// that can't be read keeps its row, to be tried again at the next ask.
func readCodexRow(f *file, r *codexRow, from *codexIdentityFrom) {
	head := headOf(f.path)
	off := int64(0)
	if r.size >= 0 && f.size >= r.size && !packed(f.path) && r.off <= f.size && sameHead(head, r.head, int(r.headSize)) {
		off = r.off
	}
	if off >= 0 {
		got := codexIdentityFrom{key: f.key}
		end, err := scanThin(f.path, off, codexMetaHead, thinCodex, func(b []byte, _, _ int64) bool {
			var l cxLine
			if !bytes.Contains(b, cxMeta) || json.Unmarshal(b, &l) != nil || l.Type != "session_meta" {
				return true
			}
			identity, conflict := codexIdentityFromMeta(l.Payload.ID, l.Payload.Source, l.Payload.ParentThreadID)
			if identity.ID == "" {
				return true
			}
			// the name of a rollout ends in its id
			identity.ID = sameString(f.key, []byte(identity.ID))
			got.identity, got.known, got.conflict = identity, true, conflict
			return false
		})
		if err != nil {
			return
		}
		if off = end; got.known {
			off = -1
		}
		*from = got
	}
	*r = codexRow{path: f.path, size: f.size, mod: f.mod.UnixNano(), off: off, head: headDigest(head), headSize: int32(len(head))}
	noteLateRead(f)
}

// codexMetaHead says whether a line may be a session_meta one, from its start.
func codexMetaHead(b []byte) bool {
	top := typeAfterBytes(b[:min(len(b), 1024)], cxType)
	return len(top) == 0 || string(top) == "session_meta"
}

// fill makes the table from the parses kept in sessions.json, reading only
// what it is made of, and is false when there are none to go by.
func (t *codexTable) fill(want []file) bool {
	b, done, err := readCacheFile(CachePath())
	if err != nil {
		return false
	}
	defer done()
	if !isBinaryCache(b) {
		return false
	}
	// nothing kept below may point into b
	r := reader{b: b[len(cacheMagic):]}
	version := int(r.uvarint())
	r.take(r.uvarint()) // the zone, which only the days' numbers go by
	was := map[string]int{}
	for range r.count() {
		agent := r.str()
		was[agent] = int(r.varint())
	}
	if !readsVersion(version) || was["codex"] != parseVersions["codex"] || r.byte() != 1 {
		return false
	}
	at := make(map[string]int, len(want))
	for i := range want {
		at[want[i].path] = i
	}
	rows, from := make([]codexRow, len(want)), make([]codexIdentityFrom, len(want))
	for i, f := range want {
		rows[i], from[i] = codexRow{path: f.path, size: -1}, codexIdentityFrom{key: f.key}
	}
	late := map[string]lateLine{}
	names := map[string]string{}
	for range r.count() {
		path := r.take(r.uvarint())
		size := r.uvarint()
		if size == 0 {
			continue
		}
		rec := reader{b: r.take(size - 1), names: names}
		if r.bad {
			return false
		}
		k := rec.codexRow()
		if i, ok := at[string(path)]; ok && string(k.agent) == "codex" {
			k.row.path, rec.id = want[i].path, want[i].key
			rec.codexIdentity(&k, &from[i])
			rows[i] = k.row
		}
		if rec.bad {
			return false
		}
		if isLate(k.last, k.row.mod) && was[string(k.agent)] == parseVersions[string(k.agent)] {
			late[string(path)] = lateLine{k.row.size, k.row.mod, k.last}
		}
	}
	if r.bad || len(r.b) > 0 {
		return false
	}
	lateLines.Lock()
	lateLines.at = late
	lateLines.Unlock()
	t.rows, t.filled = rows, true
	t.ids = codexIdentitiesOfRows(from, t.ids)
	return true
}

// keptRecord is the start of a file's record in sessions.json.
type keptRecord struct {
	flags uint64
	agent []byte // the record's own bytes
	row   codexRow
	last  time.Time
}

// codexRow reads a record up to the time of its last line. (*reader).state
// is the whole of it: TestCodexRowsReadWhatStateReads holds this and
// codexIdentity to it.
func (r *reader) codexRow() keptRecord {
	k := keptRecord{flags: r.uvarint(), agent: r.take(r.uvarint())}
	if k.flags&stHead != 0 {
		copy(k.row.head[:], r.take(uint64(len(k.row.head))))
	}
	k.row.headSize = int32(r.varint())
	if k.flags&stContentHash != 0 {
		r.take(uint64(len(digest{})))
	}
	k.row.size, k.row.mod, k.row.off = r.varint(), r.varint(), r.varint()
	r.skipStr() // ID
	r.skipStr() // Cwd
	r.skipStr() // Title
	r.time()
	k.last = r.time()
	return k
}

// codexIdentity reads the rest of k's record, for its identity. r.id is a
// string the identity's id is likely a part of.
func (r *reader) codexIdentity(k *keptRecord, from *codexIdentityFrom) {
	r.skipNamedTokens()
	for range r.count() {
		r.skipStr()
		if r.byte() != 1 {
			continue
		}
		r.skipNamedTokens()
		r.varint()
		for range r.count() {
			r.uvarint()
		}
		r.varint()
		r.varint()
		r.skipNamedInt()
		r.skipNamedInt()
		if k.flags&stPeaks != 0 {
			r.skipNamedTokens()
		}
	}
	r.skipStr() // Entry
	r.skipStr() // BuddyMsg
	r.skipStr()
	r.tokens()
	r.skipStr()
	r.skipStr() // Model
	if k.flags&stTotal != 0 {
		r.tokens()
	}
	r.skipStr() // Provider
	if k.flags&stClaude != 0 {
		r.skipStr()
	}
	if k.flags&stCodexIdentity != 0 {
		if id := readJSON(r, (*jsonIn).identity); id != nil {
			from.identity, from.known, k.row.off = *id, true, -1
		}
	}
	if k.flags&stMore != 0 {
		from.conflict = bytes.Contains(r.take(r.uvarint()), []byte(`"codex_identity_conflict":true`)) && from.known
	}
	if k.flags >= stPeaks<<1 || len(r.b) > 0 {
		r.fail()
	}
}

func (r *reader) skipStr() { r.take(r.uvarint()) }

func (r *reader) skipNamedTokens() {
	for range r.count() {
		r.skipStr()
		r.tokens()
	}
}

func (r *reader) skipNamedInt() {
	for range r.count() {
		r.skipStr()
		r.varint()
	}
}

// lateLine is the time of a file's last line where the file's own time is
// before it: one written with its time held back, or copied with another's.
// The parses said so while they were in memory (CallSource.Latest). Less than
// lateLineLeast isn't noted: a disk that keeps whole seconds has it of nearly
// every file, and callsFor asks that much earlier instead.
type lateLine struct {
	size, mod int64
	last      time.Time
}

const lateLineLeast = time.Second

var lateLines struct {
	sync.Mutex
	at map[string]lateLine
}

func isLate(last time.Time, mod int64) bool {
	return !last.IsZero() && last.UnixNano()-mod >= int64(lateLineLeast)
}

// lateLineOf is the time of f's last line when it is known to be after f's
// own, else zero.
func lateLineOf(f *file) time.Time {
	lateLines.Lock()
	defer lateLines.Unlock()
	if l, ok := lateLines.at[f.path]; ok && l.size == f.size && l.mod == f.mod.UnixNano() {
		return l.last
	}
	return time.Time{}
}

// lateLineAge is how old a rollout's time is for its new lines to be taken
// for later than it.
const lateLineAge = 2 * time.Minute

// noteLateRead notes a rollout that has just been seen to change. Its last
// line isn't read, so one whose time says long ago is taken to end now: a
// summary then reads its calls, and finds out.
func noteLateRead(f *file) {
	now := time.Now()
	lateLines.Lock()
	defer lateLines.Unlock()
	if now.Sub(f.mod.Time()) <= lateLineAge {
		delete(lateLines.at, f.path)
		return
	}
	if lateLines.at == nil {
		lateLines.at = map[string]lateLine{}
	}
	lateLines.at[f.path] = lateLine{f.size, f.mod.UnixNano(), now}
}

// noteLateOf notes what the parses know. What was noted of a file that has
// grown since its parse stays.
func noteLateOf(parses map[string]*state) {
	lateLines.Lock()
	defer lateLines.Unlock()
	late := map[string]lateLine{}
	for path, l := range lateLines.at {
		if s := parses[path]; s == nil || s.Size < l.size {
			late[path] = l
		}
	}
	for path, s := range parses {
		if s == nil || !isLate(s.Last, s.Mod) {
			continue
		}
		if _, ok := late[path]; !ok {
			late[path] = lateLine{s.Size, s.Mod, s.Last}
		}
	}
	lateLines.at = late
}

// codexRowsKept is when the table was last asked. It is let go cacheIdle
// after that, on its own: the parses may have gone long before.
var codexRowsKept struct {
	last  atomic.Int64
	armed atomic.Bool
}

func codexRowsUsed() {
	if cacheKept.off {
		return
	}
	codexRowsKept.last.Store(time.Now().UnixNano())
	if codexRowsKept.armed.CompareAndSwap(false, true) {
		time.AfterFunc(cacheIdle, codexRowsIdleCheck)
	}
}

func codexRowsRested() time.Duration {
	return time.Since(time.Unix(0, codexRowsKept.last.Load()))
}

func codexRowsIdleCheck() {
	if left := cacheIdle - codexRowsRested(); left > 0 {
		time.AfterFunc(left, codexRowsIdleCheck)
		return
	}
	codexRowsKept.armed.Store(false)
	if codexRowsRested() < cacheIdle { // asked just now
		codexRowsUsed()
		return
	}
	codexRows.drop()
	mu.Lock()
	parses := loaded
	mu.Unlock()
	if !parses { // else they go with the parses
		forgetListings()
	}
	debug.FreeOSMemory()
}

// drop lets the table go, and says whether there was one.
func (t *codexTable) drop() bool {
	t.Lock()
	defer t.Unlock()
	had := t.filled
	t.rows, t.ids, t.filled = nil, keptIdentities{}, false
	lateLines.Lock()
	lateLines.at = nil
	lateLines.Unlock()
	return had
}
