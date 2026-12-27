package usage

// The JSONL file remains the ledger. This disposable index keeps immutable,
// compressed blocks of its metadata; appending copies at most the last block.
// Readers decode only blocks which can overlap their time window.
import (
	"bufio"
	"crypto/sha256"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"weak"
)

const (
	logBlockRows   = 512
	logStampSettle = time.Second
	// logFineSettle is logStampSettle for a change time with a fraction of
	// a second, from a clock that ticks in milliseconds: APFS's in
	// nanoseconds, Linux's coarse clock in 1 to 10 ms, NTFS's in ~15.6 ms.
	logFineSettle = 100 * time.Millisecond
)

// The blocks are always kept, however long the history: they are the index
// every reader shares, about 80 bytes a call compressed. Dropping them over a
// size budget (#563) made each read parse the whole file again, 6 s of CPU
// for 750k calls, on every refresh and filter of the Requests page.

type logSnapshot struct {
	bytes   int64
	settled bool
	path    string
	info    os.FileInfo // usage.jsonl's
	base    int64       // where usage.jsonl starts in the log: its parts' bytes
	parts   string      // the parts, as logStream.key
	unknown bool        // the log couldn't be looked at: never read whole
	off     int64
	hash    string // SHA-256 of the log's first off bytes, the ones parsed
	digest  []byte // the hash's running state, which the next parse continues
	version uint64
	blocks  []*rowChunk
	first   time.Time
	// firstOwn is the first call magpie carried itself, leaving out what
	// apps reported (#1874): a backfill reaching back doesn't make the log
	// reach back to a subscription window's start.
	firstOwn     time.Time
	keyProviders map[string]bool
	// probes are the requests magpie sent on its own (SourceProbe), kept
	// out of blocks: every reader of those counts what it reads, and the
	// request log alone lists these (queryPage)
	probes []*rowChunk
	// hosts are the providers by the host their calls went to, as the log
	// recorded them: "" for a host two providers were on. A probe made
	// while a provider was being added, under its host, is that
	// provider's after it is deleted too (probeBlocks; cybercaius).
	hosts map[string]string
	// full is where the full blocks end, for log-v1.bin
	full logFull
	// broke is why its read stopped before the log's end; nil for one read
	// whole, whose last line may be half written
	broke *LogFault
	// again is when one that broke is read again though the log's files
	// look as they did; readLog's, under logIndex
	again time.Time
}

var logIndex struct {
	sync.Mutex
	snapshot *logSnapshot
	version  uint64
	reads    int // how many times the file was opened to be parsed, for the tests
}

var logIndexNow = time.Now
var logRecordHash = logStreamHash

// File writes must never wait for a historical index rebuild.
var logAppends struct {
	sync.Mutex
	path       string
	base, last os.FileInfo
}

// sawHost notes the provider r's call went to by its host. A probe made
// before its provider had an id names the host for both, and says nothing.
func (s *logSnapshot) sawHost(r Record) {
	h, _, _ := strings.Cut(r.Host, " as ") // a subscription's "host as user"
	h = strings.ToLower(strings.TrimSpace(h))
	// an MCP tool call's host is its server's name, not a provider's
	if h == "" || r.Provider == "" || strings.EqualFold(r.Provider, h) || r.IsRejected() || r.Source == SourceMCP {
		return
	}
	if s.hosts == nil {
		s.hosts = map[string]string{}
	}
	if to, ok := s.hosts[h]; !ok {
		s.hosts[h] = r.Provider
	} else if to != r.Provider {
		s.hosts[h] = ""
	}
}

// readLogSnapshot is the log as far as it could be read, for what shows
// it; what holds a cap to it asks for it whole (wholeLog).
func readLogSnapshot() *logSnapshot {
	s, _ := readLog(false)
	return s
}

// readLog is the log's snapshot and, when the log is there and couldn't be
// read to its end, why. whole reads on from one that broke off, though the
// log is as it was then: that is what is asked about. What shows it reads
// on after a while (logFaultRest).
func readLog(whole bool) (*logSnapshot, *LogFault) {
	s, unread, sound := readLogOnce(whole)
	if !sound {
		s, unread, _ = readLogOnce(whole)
	}
	return s, unread
}

// readLogOnce is readLog, sound false when a block it goes on from no
// longer has what was read of the file it is mapped of: that snapshot is
// let go, for the log to be read again.
func readLogOnce(whole bool) (_ *logSnapshot, unread *LogFault, sound bool) {
	began := time.Now()
	// the clients the user counts as agents, read once for the pass the
	// snapshot is read for (#1958)
	readClientAgents()
	logIndex.Lock()
	defer logIndex.Unlock()
	path := Path()
	defer func() { noteLogUnread(path, unread) }()
	start := logIndexNow()
	stream, err := statLogStream(path)
	var info os.FileInfo
	if err == nil {
		if info = stream.info; info == nil {
			err = fs.ErrNotExist
		}
	}
	settled := settledLogStamp(info, start)
	old := logIndex.snapshot
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// A stat that failed but for the log's absence (a busy disk, a share
		// that blinked, a part that can't be read) says nothing of the log:
		// the last good read stays, or every page reads an empty ledger
		// until the next good stat. With none, the log is unknown, not
		// empty: a snapshot that never reached its end.
		fault := logFaultOf(path, err)
		if old != nil && old.path == path {
			return old, fault, true
		}
		// (Its info is usage.jsonl's, or its folder's, so a reader that
		// asks whether it was read whole is told no.)
		unknown := &logSnapshot{path: path, unknown: true, version: logIndex.version, keyProviders: map[string]bool{}, hosts: map[string]string{}}
		if unknown.info, err = statLogFile(path); err != nil {
			unknown.info, _ = os.Stat(filepath.Dir(path))
		}
		return unknown, fault, true
	}
	size := stream.size()
	unchanged := old != nil && old.path == path && old.parts == stream.key && (err != nil && old.info == nil || err == nil && sameLogInfo(old.info, info))
	if unchanged && old.broke != nil && !whole && began.Before(old.again) {
		return old, old.broke, true
	}
	if unchanged && info != nil {
		if !old.settled && !settled && old.hash != "" && logChangeStamp(info) != "" {
			// Still in the stamp's tick: hashing the log again proves nothing
			// a read a moment earlier wouldn't have, and every reader an
			// append wakes (the menu bar, the pages) hashed the whole log
			// once more (#4368). The first read once it settles verifies it,
			// before anything is built on it, as below.
		} else if logChangeStamp(info) == "" || !old.settled {
			unchanged = old.hash != "" && logRecordHash(path, old.off) == old.hash
			if unchanged && settled {
				promoted := *old
				promoted.info, promoted.settled = info, true
				old = &promoted
				logIndex.snapshot = old
			}
		} else {
			unchanged = old.settled && settled
		}
	}
	if unchanged && old.broke == nil {
		ownLogRead(path, info, began)
		return old, nil, true
	}
	logIndex.version++

	next := &logSnapshot{path: path, info: info, base: stream.base, parts: stream.key, settled: settled, version: logIndex.version, keyProviders: map[string]bool{}, hosts: map[string]string{}}
	if err != nil {
		logIndex.snapshot = next
		return next, nil, true // there is none, which isn't one that can't be read
	}
	logAppends.Lock()
	notePath, noteBase, noteLast := logAppends.path, logAppends.base, logAppends.last
	logAppends.Unlock()
	sameParts := old != nil && old.parts == stream.key
	trusted := sameParts && old.settled && logChangeStamp(info) != "" && notePath == path && sameLogInfo(oldInfo(old), noteBase) && sameLogInfo(info, noteLast)
	// usage.jsonl moved into a part (or a part gzipped) is the same log,
	// the same bytes at the same offsets: what was read of it stands
	// while its hash says so
	continued := old != nil && old.path == path && old.info != nil &&
		(sameParts && sameLogFile(old.info, info) && (size > old.size() || old.broke != nil && size == old.size()) && (trusted || old.hash != "" && logRecordHash(path, old.off) == old.hash) ||
			!sameParts && old.off <= size && old.hash != "" && logRecordHash(path, old.off) == old.hash)
	// The parse is the fingerprint: it hashes the lines it reads, continuing
	// the old snapshot's hash when it continues its blocks.
	sum := sha256.New()
	if continued && resumeLogHash(sum, old.digest) {
		next.off, next.first, next.firstOwn = old.off, old.first, old.firstOwn
		next.blocks = slices.Clone(old.blocks)
		next.keyProviders = maps.Clone(old.keyProviders)
		next.probes = slices.Clone(old.probes) // the last reopened as a copy (probeRows.add)
		next.hosts = maps.Clone(old.hosts)
		next.full = old.full
	} else if old == nil {
		// a start: the blocks kept, and the lines after them
		if d := logDiskRead(path, size); d != nil && resumeLogHash(sum, d.full.digest) {
			next.full = d.full
			next.off, next.first, next.firstOwn = d.full.off, d.full.first, d.full.firstOwn
			next.blocks, next.probes = d.blocks, d.probes
			next.keyProviders, next.hosts = maps.Clone(d.full.keyProviders), maps.Clone(d.full.hosts)
			logDiskKept(path, d.full.off)
			if logDiskLoaded != nil {
				logDiskLoaded(d.full.n + d.full.probes)
			}
		}
	}
	logIndex.reads++
	// never publish an incomplete read as current, nor hand one to a reader
	// while there is a good one: what stands is kept
	kept := func() *logSnapshot {
		if old != nil && old.path == path {
			return old
		}
		return next
	}
	f, err := stream.open(next.off)
	if err != nil {
		return kept(), logFaultOf(path, err), true
	}
	defer f.Close()
	var tail *rowChunk
	probes := probeRows{blocks: next.probes}
	routes := routeRows{}
	if n := len(next.blocks); n > 0 && next.blocks[n-1].Count < logBlockRows {
		tail = next.blocks[n-1].writable()
		next.blocks = next.blocks[:n-1]
		for i := range tail.Rows {
			routes.seen(tail, i)
		}
	}
	// full marks where the full blocks end: every gateway row up to here
	// is in a full block, and every probe in a full probe block or in the
	// probe tail after them
	full := func() {
		n := 0
		for n < len(probes.blocks) && probes.blocks[n].Count == logBlockRows {
			n++
		}
		next.full = logFull{n: len(next.blocks), probes: n, off: next.off, hash: fmt.Sprintf("%x", sum.Sum(nil)), digest: marshalLogHash(sum),
			first: next.first, firstOwn: next.firstOwn, keyProviders: maps.Clone(next.keyProviders), hosts: maps.Clone(next.hosts)}
	}
	rd := bufio.NewReaderSize(f, 64<<10)
	// one record and the reader's own buffer for every line: a Record a
	// line, which Unmarshal's pointer puts on the heap, and a copy of each
	// line were ~42 MB of a real log's first read (#2278)
	var r Record
	var long []byte
	for next.off < size {
		var b []byte
		var e error
		b, long, e = readLine(rd, long)
		if e != nil {
			if e != io.EOF {
				next.broke = logFaultOf(path, e)
			}
			break
		} // a partial final line is read again after it completes
		next.off += int64(len(b))
		sum.Write(b)
		r = Record{}
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		next.sawHost(r)
		if r.IsProbe() {
			if !quietProbe(r) { // a model list answered is no row (ferock)
				probes.add(r, next.off)
				if probes.tail == nil && tail == nil {
					full() // a probe block filled, with no gateway row after the full blocks
				}
			}
			continue
		}
		if tail == nil {
			tail = &rowChunk{}
		}
		routes.handedOn(tail, &r)
		tail.add(Row{Record: r, Source: r.Source}, "", next.off, false)
		routes.seen(tail, len(tail.Rows)-1)
		if !r.IsRejected() && (next.first.IsZero() || r.Time.Before(next.first)) {
			next.first = r.Time
		}
		if !r.IsRejected() && !r.IsReported() && (next.firstOwn.IsZero() || r.Time.Before(next.firstOwn)) {
			next.firstOwn = r.Time
		}
		if r.ProviderKeyID != "" {
			next.keyProviders[r.Provider] = true
		}
		if len(tail.Rows) == logBlockRows {
			next.blocks = append(next.blocks, tail.freeze())
			tail = nil
			clear(routes)
			full()
		}
	}
	if next.off == size && next.broke == nil {
		// a gzipped part is checked at its end, past its last line
		if _, e := rd.Peek(1); e != nil && e != io.EOF {
			next.broke = logFaultOf(path, e)
		}
	}
	if next.broke != nil {
		next.again = time.Now().Add(next.broke.rest(time.Since(began)))
		if unchanged && next.off <= old.off {
			old.again = next.again
			return old, next.broke, true // no further than before: nothing to publish
		}
		if old != nil && old.path == path && next.off < old.off {
			// a file that can't be opened for now: the calls read of it
			// before stay on the pages, and are read on from when it can
			// be, its hash saying they are still the log's
			stands := *old
			stands.info, stands.base, stands.parts, stands.settled = next.info, next.base, next.parts, false
			stands.version, stands.broke, stands.again = next.version, next.broke, next.again
			logIndex.snapshot = &stands
			return &stands, stands.broke, true
		}
	}
	if tail != nil {
		next.blocks = append(next.blocks, tail.freeze())
	}
	next.probes = probes.done()
	next.hash, next.digest = fmt.Sprintf("%x", sum.Sum(nil)), marshalLogHash(sum)
	// A rewrite during the read must not give old blocks the new content's
	// hash. A read inside the stamp's tick is checked when it settles
	// instead (no settled snapshot is made of it unchecked, and one
	// continued from it hashes its prefix first): checked now, it hashed
	// the whole log twice for each append, once now and again on
	// settling (#4368).
	if settled && !trusted && next.hash != logRecordHash(path, next.off) {
		next.hash, next.digest = "", nil
		next.settled = false
		next.full = logFull{}
	}
	logAppends.Lock()
	// Preserve writes which arrived while this immutable snapshot was built.
	if logAppends.path == path && (sameLogInfo(logAppends.last, info) || sameLogInfo(logAppends.base, info) || notePath == path && sameLogInfo(noteLast, info) && sameLogInfo(noteBase, logAppends.base)) {
		logAppends.base = info
	} else if logAppends.last == nil {
		logAppends.path, logAppends.base, logAppends.last = path, info, info
	}
	logAppends.Unlock()
	for _, c := range next.blocks {
		next.bytes += c.Bytes
	}
	logIndex.snapshot = next
	if next.broke != nil {
		return next, next.broke, true
	}
	ownLogRead(path, info, began)
	if !logDiskWrite(next) {
		logIndex.snapshot = nil
		return next, nil, false
	}
	return next, nil, true
}

// readLine is rd's next line, '\n' included, in rd's own buffer, valid
// until the next read; a line longer than the buffer is gathered in long,
// which is handed back to be used again.
func readLine(rd *bufio.Reader, long []byte) (line, kept []byte, err error) {
	b, err := rd.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return b, long, err
	}
	long = append(long[:0], b...)
	for err == bufio.ErrBufferFull {
		b, err = rd.ReadSlice('\n')
		long = append(long, b...)
	}
	return long, long, err
}

// routeRows are the rows of the block being written, by their route: where
// each route's last row is.
type routeRows map[int64]int

func (o routeRows) seen(c *rowChunk, i int) {
	if id := c.Rows[i].RouteID; id != 0 {
		o[id] = i
	}
}

// handedOn tells, of a log written before Record.HandedOn was, the row of
// a try that failed and handed its request on: a failed row of r's route
// before r, whose outcome r is. r then ends a request with a try before
// it. Only rows in the same block are told, which is where the gateway's
// rows of one request land but for one in 512 at a block's edge.
func (o routeRows) handedOn(c *rowChunk, r *Record) {
	if r.RouteID == 0 {
		return
	}
	j, ok := o[r.RouteID]
	if !ok {
		return
	}
	p := &c.Rows[j]
	if p.Flags&rowHandedOn != 0 || p.Flags&4 != 0 || !(p.Status >= 400 || c.text(p, rowError) != 0) {
		return
	}
	p.Flags |= rowHandedOn
	r.Tries = max(r.Tries, 2)
}

// visit hands fn each record of the log since since. The blocks are
// decoded into one buffer, each over the one before: each decoded into
// rows of its own, the Sessions, Usage and Routing pages' reads of the
// log allocated ~800 MB of rows a minute while calls came in (#2278). A
// record's strings are the block's own, not the buffer's.
func (s *logSnapshot) visit(since time.Time, fn func(Record)) { visitBlocks(s.blocks, since, fn) }

// blockReader reads blocks as visit reads the log's.
func blockReader(blocks []*rowChunk, since time.Time) func(func(Record)) {
	return func(fn func(Record)) { visitBlocks(blocks, since, fn) }
}

func visitBlocks(blocks []*rowChunk, since time.Time, fn func(Record)) {
	rows := chunkRows{}
	defer rows.release()
	for _, packed := range blocks {
		if !since.IsZero() && packed.Latest.Before(since) {
			continue
		}
		c := rows.of(packed)
		for i := range c.Rows {
			p := &c.Rows[i]
			if !p.Time().Before(since) {
				fn(c.row(i).Record)
			}
		}
	}
}

// rowSession and rowNativeSession are the Text slots of a row's session
// and its agent's own conversation id (rowText)
const (
	rowSession       = 13
	rowNativeSession = 14
)

// visitSessions is visit for the rows of the sessions named, by Session
// or NativeSession: a row of another session is passed over by its
// strings' ids, never made a Record. Codex's lead lookup read thirty
// days of the log into a Record a row, for every request a subagent
// sent (#4370).
func (s *logSnapshot) visitSessions(since time.Time, sessions []string, fn func(Record)) {
	if len(sessions) == 0 {
		return
	}
	rows := lentRows() // a matched row's strings are cloned
	defer rows.release()
	var sessSet map[string]struct{}
	if len(sessions) > 4 {
		sessSet = make(map[string]struct{}, len(sessions))
		for _, sid := range sessions {
			sessSet[sid] = struct{}{}
		}
	}
	hasSession := func(sid string) bool {
		if sessSet != nil {
			_, ok := sessSet[sid]
			return ok
		}
		return slices.Contains(sessions, sid)
	}
	var ids []uint32
	var idSet map[uint32]struct{}
	var shapes []bool
	for _, packed := range s.blocks {
		if !since.IsZero() && packed.Latest.Before(since) {
			continue
		}
		if known, ok := blockSessions.of(packed); ok {
			hit := false
			if len(known) < len(sessions) {
				for sid := range known {
					if hasSession(sid) {
						hit = true
						break
					}
				}
			} else {
				for _, sid := range sessions {
					if _, in := known[sid]; in {
						hit = true
						break
					}
				}
			}
			if !hit {
				continue
			}
		}
		if sessionsDecoding != nil {
			sessionsDecoding()
		}
		c := rows.of(packed)
		blockSessions.learn(packed, c)
		// a row a Codex identity names is told its root session as it is
		// read (codexIdentityRow): only a page's copies have them
		named := c.codexIdentities != nil
		ids = ids[:0]
		for id, str := range c.Strings {
			if id != 0 && hasSession(str) {
				ids = append(ids, uint32(id))
			}
		}
		if len(ids) == 0 && !named {
			continue
		}
		if len(ids) > 4 {
			if idSet == nil {
				idSet = make(map[uint32]struct{}, len(ids))
			} else {
				clear(idSet)
			}
			for _, id := range ids {
				idSet[id] = struct{}{}
			}
		}
		shapes = slices.Grow(shapes[:0], len(c.Shapes))[:len(c.Shapes)]
		if len(ids) > 4 {
			for k, t := range c.Shapes {
				_, h1 := idSet[t[rowSession]]
				_, h2 := idSet[t[rowNativeSession]]
				shapes[k] = named || h1 || h2
			}
		} else {
			for k, t := range c.Shapes {
				shapes[k] = named || slices.Contains(ids, t[rowSession]) || slices.Contains(ids, t[rowNativeSession])
			}
		}
		for i := range c.Rows {
			p := &c.Rows[i]
			if int(p.Shape) >= len(shapes) || !shapes[p.Shape] || p.Time().Before(since) {
				continue
			}
			r := c.row(i)
			if named && !hasSession(r.Session) && !hasSession(r.NativeSession) {
				continue
			}
			for _, str := range rowText(&r) {
				*str = strings.Clone(*str)
			}
			fn(r.Record)
		}
	}
}

// blockSessions are the sessions each packed block's rows name, by
// Session or NativeSession, so a lookup of a session decodes only the
// blocks it is in: decoding every block of a month for each of a
// subagent's requests still took ~20ms (#4370). A packed block isn't
// written again. A block is known by a weak pointer, so the map keeps no
// block the log has let go (a tail block is packed anew as calls come
// in); their entries go when it has 4096.
var blockSessions sessionsByBlock

// sessionsDecoding, in tests, is told each block visitSessions decodes.
var sessionsDecoding func()

type sessionsByBlock struct {
	sync.Mutex
	m map[weak.Pointer[rowChunk]]map[string]struct{}
}

func (b *sessionsByBlock) of(c *rowChunk) (map[string]struct{}, bool) {
	if len(c.Archive) == 0 || c.codexIdentities != nil {
		return nil, false
	}
	b.Lock()
	defer b.Unlock()
	known, ok := b.m[weak.Make(c)]
	return known, ok
}

// learn keeps the sessions of packed, open being its rows
func (b *sessionsByBlock) learn(packed, open *rowChunk) {
	if len(packed.Archive) == 0 || packed.codexIdentities != nil {
		return
	}
	known := map[string]struct{}{}
	for _, t := range open.Shapes {
		for _, slot := range [...]int{rowSession, rowNativeSession} {
			if t[slot] != 0 {
				if s := open.Strings[t[slot]]; s != "" {
					if _, in := known[s]; !in {
						known[strings.Clone(s)] = struct{}{}
					}
				}
			}
		}
	}
	b.Lock()
	defer b.Unlock()
	if b.m == nil || len(b.m) >= 4096 {
		b.m = map[weak.Pointer[rowChunk]]map[string]struct{}{}
	}
	b.m[weak.Make(packed)] = known
}

func (c *rowChunk) writable() *rowChunk {
	d := c.unpack()
	if d == nil {
		return &rowChunk{}
	}
	next := *d
	next.Rows, next.Strings, next.Shapes = slices.Clone(d.Rows), slices.Clone(d.Strings), slices.Clone(d.Shapes)
	next.shapeIDs = nil
	next.dict = make(map[string]uint32, len(next.Strings))
	for i, s := range next.Strings {
		next.dict[s] = uint32(i)
	}
	next.Bytes += int64(32 * len(next.Strings))
	return &next
}

func (c *rowChunk) freeze() *rowChunk {
	if c.dict != nil {
		c.dict = nil
		c.Bytes -= int64(32 * len(c.Strings))
	}
	c.shapeIDs = nil
	c = c.pack()
	c.serial = nextChunkSerial()
	return c
}

func resumeLogHash(h hash.Hash, state []byte) bool {
	u, ok := h.(encoding.BinaryUnmarshaler)
	if !ok || state == nil || u.UnmarshalBinary(state) != nil {
		h.Reset()
		return false
	}
	return true
}

func marshalLogHash(h hash.Hash) []byte {
	m, ok := h.(encoding.BinaryMarshaler)
	if !ok {
		return nil
	}
	state, err := m.MarshalBinary()
	if err != nil {
		return nil
	}
	return state
}

// size is how long the log was when s was read: its parts and usage.jsonl.
func (s *logSnapshot) size() int64 {
	if s.info == nil {
		return s.base
	}
	return s.base + s.info.Size()
}

func oldInfo(s *logSnapshot) os.FileInfo {
	if s == nil {
		return nil
	}
	return s.info
}

// A read in the change stamp's clock tick cannot prove that a later equal
// stamp still names the same bytes. Decide before reading, not at reuse time.
//
// A stamp in whole seconds (HFS+, FAT, a share that keeps no fraction) may
// share its second with a write after the read. One with a fraction comes
// from a clock that ticks in milliseconds, past which a write has a later
// stamp, so it settles in logFineSettle. Under steady traffic each read
// came within a second of the gateway's last append, so each one hashed
// the whole log again: 1.8 times the log for each append and read, so a
// 100 MB history cost ~180 MB of SHA-256 for every request (#3394).
func settledLogStamp(info os.FileInfo, start time.Time) bool {
	c := logChangeTime(info)
	settle := logStampSettle
	if c.Nanosecond() != 0 {
		settle = logFineSettle
	}
	return !c.IsZero() && c.Before(start.Add(-settle))
}

func sameLogInfo(a, b os.FileInfo) bool {
	return a != nil && b != nil && sameLogFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && logChangeStamp(a) == logChangeStamp(b)
}

// Append records the exact file states around its successful write. Contiguous
// writes by this process need no historical prefix scan; external edits still
// go through the fingerprint/rebuild path.
func noteLogAppend(path string, before, after os.FileInfo) {
	logAppends.Lock()
	defer logAppends.Unlock()
	if logAppends.path != path || !sameLogInfo(before, logAppends.last) {
		logAppends.path, logAppends.base = path, before
	}
	logAppends.last = after
	ownLogWrite(path, before, after)
}

// logOwn is how long every write to usage.jsonl has been this process's
// own: a period that began since then, while the log can't be read, has
// no call but those this process counted (logOwnSince). Another magpie on
// the same log, or an edit of it, starts it over.
var logOwn struct {
	sync.Mutex
	path  string
	last  os.FileInfo // usage.jsonl as this process left it, or read it whole
	since time.Time
}

// sameLogContent is sameLogInfo but for the change time, which a change of
// the file's mode moves too: that the log can't be opened any more says
// nothing of who wrote to it.
func sameLogContent(a, b os.FileInfo) bool {
	return a != nil && b != nil && sameLogFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// ownLogWrite notes a write of this process's, before and after it.
func ownLogWrite(path string, before, after os.FileInfo) {
	logOwn.Lock()
	defer logOwn.Unlock()
	if logOwn.path != path || !sameLogContent(before, logOwn.last) {
		logOwn.path, logOwn.since = path, time.Now()
	}
	logOwn.last = after
}

// ownLogRead notes that the log was read whole as info, looked at at at:
// whoever wrote it, its calls until then were counted.
func ownLogRead(path string, info os.FileInfo, at time.Time) {
	logOwn.Lock()
	defer logOwn.Unlock()
	if logOwn.path == path && logOwn.last != nil && info != nil &&
		(sameLogContent(info, logOwn.last) || sameLogFile(info, logOwn.last) && logOwn.last.ModTime().After(info.ModTime())) {
		return // nothing written, or a call of this process's since it was looked at
	}
	logOwn.path, logOwn.last, logOwn.since = path, info, at
}
