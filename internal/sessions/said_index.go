package sessions

// What was said in every agent's sessions, searched at once (cryingLiu on
// X): the Sessions page's search across agents, and the magpie-sessions
// MCP server's search_sessions, which lets an agent find what was said in
// another agent's session.
//
// Reading every session file for each query is what the one-agent search
// does (SearchSession over the agent's sessions, 8 s at most), and over
// every agent it would be tens of gigabytes a query: this computer's
// Claude Code history is 29 GB in 7,390 files, Codex's 8 GB. So the words
// in them (the user's and the model's text, and the tools called and what
// they answered, as read_session shows them; not the model's thinking)
// are kept in an index, said-v3.db beside sessions.json: an SQLite FTS5
// table that keeps no text, only which words are in which session
// (content='', detail='none'). It is made the first time a search asks,
// in the background, the newest sessions first, and kept up to date from
// then on as sessions.json is: a Claude Code or Codex file that grew is
// read from where the last read ended, any other session again whole
// when its files changed. A search asks the index which sessions hold
// every word, then reads only those, the newest first, with
// SearchSession, for the hit and the words round it; the index is never
// the answer, only which files are worth reading.
//
// Words are a letter-or-digit run, matched by their start ("auth" finds
// "authentication", not "oauth"); Chinese, Japanese and Korean have no
// spaces, so each two characters side by side are a word there. Text
// with URL escapes is kept with them undone too. An agent
// magpie may not read (Reads) is left out of the index the next time it
// is brought up to date, and out of every answer at once.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/sqlitedb"
)

// SaidHit is one session a search found, and the words round where.
type SaidHit struct {
	Session Session `json:"session"`
	Hit     Hit     `json:"hit"`
}

// SaidFound is what a search over every agent's sessions found: hits,
// the newest session first. Indexed of Total sessions are in the index;
// fewer while it is first made, when only those were searched. Cut: there
// may be more hits than were looked for. Listing: the sessions to index
// are still being found, the first time on a long history, so Indexed and
// Total don't say yet how much was searched.
type SaidFound struct {
	Hits    []SaidHit `json:"hits"`
	Indexed int       `json:"indexed"`
	Total   int       `json:"total"`
	Cut     bool      `json:"cut,omitempty"`
	// Slow: the search's time to read the sessions ran out before it
	// read all that may say it (Cut too); a higher limit finds no more
	Slow    bool `json:"slow,omitempty"`
	Listing bool `json:"listing,omitempty"`
	// Searched is how many of them were searched: when it was Cut, only
	// those last used since the last one read
	Searched int `json:"-"`
	// LeftOut are the sessions that ran the search (SearchSaidSince's
	// not) and say it too, as agent:id
	LeftOut []string `json:"left_out,omitempty"`
}

// ErrNoWords: a search with no letter or digit to look for.
var ErrNoWords = errors.New("nothing to search for")

const (
	// saidStale: an index brought up to date this recently is searched
	// as it is (the page searches as the reader types)
	saidStale = 10 * time.Second
	// saidWait is how long a search waits for the index to be brought up
	// to date; one still being made first is searched as far as it got
	saidWait = 2 * time.Second
	// saidChunk is how many words of one read go in one row
	saidChunk = 50_000
	// saidRowBytes is how much of a file that grows a row's words are read
	// from at most, but for a longer line
	saidRowBytes = 4 << 20
	// saidWordMax is the runes of a word kept: a long run (a hash, base64)
	// is found by its start
	saidWordMax = 32
)

type saidIndex struct {
	where func() string // the index's file
	list  func() []saidSession
	whole func([]*saidSession) []Session // those of list, whole

	idle time.Duration // how long it stays open unread, 0 for ever (a test's)

	mu       sync.Mutex
	db       *sql.DB
	conn     *sql.Conn // a refresh's, which version is of
	version  int64     // SQLite's data_version when the last refresh began
	file     string
	running  chan struct{} // closed when the refresh running ends
	at       time.Time     // when the last refresh began
	sessions []saidSession // the last refresh's list, only read since
	indexed  int
	total    int
	listed   bool        // the sessions to index were found once
	quit     atomic.Bool // the refresh running stops at its next session
	using    int         // searches that read db now
	used     time.Time   // when the last of them ended
	watched  bool        // idleCheck is to run
	// relist is closed once the sessions idleCheck let go of are listed again
	relist chan struct{}
}

var saidIdx = &saidIndex{where: SaidPath, list: saidSessions, whole: saidWhole, idle: saidIdle}

// SaidPath is the index's file.
//
// said-v1.db held the words of the text alone, so a word only a tool's
// call or answer had wasn't found (cryingLiu on X: tool output can be
// read but not searched); v2 holds them too, made anew, and v1's files
// are taken away when it is opened. v3 holds the words of text with URL
// escapes undone too (lucgry on Discord: api.example.com didn't find
// %2Fapi.example.com), which v2 never read, so it is made anew again.
// v4 keeps where in its session's file each row's words were read, so a
// search reads those lines alone and not a file that may be gigabytes, and
// never held the base64 of the pictures a Codex tool answered with, which
// made v3 as large as gigabytes itself (#2278).
func SaidPath() string { return filepath.Join(filepath.Dir(CachePath()), "said-v4.db") }

// saidOld are the files of the indexes before SaidPath's.
var saidOld = []string{"said-v1.db", "said-v2.db", "said-v3.db"}

// SearchSaid finds needle (NeedleOf) in what was said in every agent's
// sessions, or in agent's alone when it is given, leaving out not's when
// it is given: at most limit hits. not's are left out before limit
// counts, so that the Sessions page's Other agents isn't filled by the
// agent shown above it (cryingLiu on X: 30 newer Codex sessions took
// every hit, and the one older Claude Code session wasn't shown on the
// Codex page).
func SearchSaid(ctx context.Context, needle, agent, not string, limit int) (SaidFound, error) {
	return saidIdx.searchPick(ctx, needle, saidPick{agent: agent, not: not}, limit)
}

// SearchSaidTyped is SearchSaid of only what the user typed in each
// session (SearchSessionTyped).
func SearchSaidTyped(ctx context.Context, needle, agent, not string, limit int) (SaidFound, error) {
	return saidIdx.searchPick(ctx, needle, saidPick{agent: agent, not: not, typed: true}, limit)
}

// SearchSaidSince is SearchSaid of the sessions last used at since or
// after (`magpie sessions search --days`), leaving out the sessions it
// is run from (not, CallersOf): those that say needle are named in
// LeftOut instead.
func SearchSaidSince(ctx context.Context, needle, agent string, since time.Time, limit int, not ...Caller) (SaidFound, error) {
	return saidIdx.searchSince(ctx, needle, agent, since, limit, not...)
}

// SaidReady brings the index up to date as a search does, but waits for
// it at most wait, not saidWait: a command run once (`magpie sessions
// search`) has no next search to find the rest by. progress, when
// given, is told every second how far it got.
func SaidReady(ctx context.Context, wait time.Duration, progress func(indexed, total int)) error {
	return saidIdx.ready(ctx, wait, progress)
}

func (x *saidIndex) ready(ctx context.Context, wait time.Duration, progress func(indexed, total int)) error {
	db, done, err := x.use()
	if err != nil {
		return err
	}
	defer done()
	if progress != nil {
		done, gone := make(chan struct{}), make(chan struct{})
		// progress is not told anything once this returns
		defer func() { close(done); <-gone }()
		go func() {
			defer close(gone)
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					x.mu.Lock()
					n, of, listed := x.indexed, x.total, x.listed
					x.mu.Unlock()
					if listed {
						progress(n, of)
					}
				}
			}
		}()
	}
	x.fresh(ctx, db, wait)
	return nil
}

// ForgetSaid closes the index, so a test's HOME can go: a refresh
// running stops after the session it is reading.
func ForgetSaid() {
	saidIdx.quit.Store(true)
	defer saidIdx.quit.Store(false)
	saidIdx.mu.Lock()
	run := saidIdx.running
	saidIdx.mu.Unlock()
	if run != nil {
		<-run
	}
	saidIdx.mu.Lock()
	defer saidIdx.mu.Unlock()
	saidIdx.close()
	saidIdx.file, saidIdx.indexed, saidIdx.total = "", 0, 0
	saidIdx.listed = false
	saidIdx.listedAgain()
}

// close closes the index's database. x.mu is held.
func (x *saidIndex) close() {
	closeSaid(x.db, x.conn)
	x.db, x.conn, x.sessions, x.at = nil, nil, nil, time.Time{}
}

func closeSaid(db *sql.DB, conn *sql.Conn) {
	if conn != nil {
		conn.Close()
	}
	if db != nil {
		db.Close()
	}
}

// saidTuned has FTS5 write and merge less while the index is filled: it
// gathers up to 4 MB of a batch's words before it writes them as a segment (1
// by itself), and merges segments once there are eight of a size, not four. A
// word is then looked up in a few segments more, which a search doesn't feel.
// The index keeps both, so they are written once.
var saidTuned = []string{
	`INSERT INTO said(said, rank) SELECT 'hashsize', 4194304 WHERE NOT EXISTS (SELECT 1 FROM said_config WHERE k = 'hashsize' AND v = 4194304)`,
	`INSERT INTO said(said, rank) SELECT 'automerge', 8 WHERE NOT EXISTS (SELECT 1 FROM said_config WHERE k = 'automerge' AND v = 8)`,
}

// saidIdle is how long the index stays open once nothing searches it: its
// connections' page caches (~16 MB after a few searches), and the list of the
// sessions, which holds on to the parses the cache lets go of (cacheIdle,
// ~14 MB). The next search opens it again.
const saidIdle = 3 * time.Minute

// use is open for a search, which calls done once it no longer reads db.
func (x *saidIndex) use() (db *sql.DB, done func(), err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if db, err = x.opened(); err != nil {
		return nil, nil, err
	}
	x.using++
	return db, x.unuse, nil
}

func (x *saidIndex) unuse() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.using--
	x.used = time.Now()
	if x.idle > 0 && !x.watched {
		x.watched = true
		time.AfterFunc(x.idle, x.idleCheck)
	}
}

// idleCheck closes the index once nothing has read it for idle, or looks
// again when that will be.
func (x *saidIndex) idleCheck() {
	x.mu.Lock()
	left := x.idle - time.Since(x.used)
	if x.using > 0 || x.running != nil {
		left = x.idle
	}
	if left > 0 {
		time.AfterFunc(left, x.idleCheck)
		x.mu.Unlock()
		return
	}
	x.watched = false
	db, conn := x.db, x.conn
	x.db, x.conn = nil, nil
	x.close()
	if x.listed && x.relist == nil {
		x.relist = make(chan struct{})
	}
	x.mu.Unlock()
	// the last one to close writes what is left in the WAL to the index: a
	// search meanwhile opens it anew, and doesn't wait for this
	closeSaid(db, conn)
	saidGiveBack()
}

// saidGiveBack returns what the index held to the system once it is closed: a
// test's says when.
var saidGiveBack = func() {
	sqlitedb.GiveBack()
	debug.FreeOSMemory()
}

// relisted waits for the sessions to be listed again after idleCheck, however
// long that takes: without them a search finds nothing.
func (x *saidIndex) relisted(ctx context.Context) error {
	x.mu.Lock()
	again := x.relist
	x.mu.Unlock()
	if again == nil {
		return nil
	}
	select {
	case <-again:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (x *saidIndex) open() (*sql.DB, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.opened()
}

// listedAgain lets the searches that wait for the list go on. x.mu is held.
func (x *saidIndex) listedAgain() {
	if x.relist != nil {
		close(x.relist)
		x.relist = nil
	}
}

// opened is open. x.mu is held.
func (x *saidIndex) opened() (*sql.DB, error) {
	file := x.where()
	if x.db != nil && x.file == file {
		return x.db, nil
	}
	x.close()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	for _, old := range saidOld {
		if old = filepath.Join(filepath.Dir(file), old); old != file {
			for _, f := range []string{old, old + "-wal", old + "-shm"} {
				os.Remove(f)
			}
		}
	}
	// it holds the words of every session
	sqlitedb.KeepPrivate(file)
	db, err := sql.Open("sqlite", sqliteURL(file, "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS files(key TEXT PRIMARY KEY, path TEXT NOT NULL, sig TEXT NOT NULL, upto INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS chunks(rowid INTEGER PRIMARY KEY, key TEXT NOT NULL, lo INTEGER NOT NULL, hi INTEGER NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS chunks_key ON chunks(key)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS said USING fts5(t, content='', contentless_delete=1, detail='none', tokenize='unicode61 remove_diacritics 2')`,
	} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, err
		}
	}
	for _, q := range saidTuned {
		db.Exec(q) // it is only slower without
	}
	x.db, x.file = db, file
	return db, nil
}

// fresh starts bringing the index up to date, unless it was a moment
// ago, and waits for it at most wait.
func (x *saidIndex) fresh(ctx context.Context, db *sql.DB, wait time.Duration) {
	x.mu.Lock()
	run := x.running
	if run == nil && time.Since(x.at) >= saidStale {
		run = make(chan struct{})
		x.running, x.at = run, time.Now()
		go func() {
			defer func() {
				x.mu.Lock()
				x.running = nil
				x.mu.Unlock()
				close(run)
			}()
			x.refresh(db)
		}()
	}
	x.mu.Unlock()
	if run == nil {
		return
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-run:
	case <-t.C:
	case <-ctx.Done():
	}
}

// saidRow is what the index holds of a session.
type saidRow struct {
	path, sig string
	upto      int64
}

// unwritten is the last refresh's list and the connection to write by. The
// list is nil when the index may hold something else than what that
// refresh found and wrote: another magpie wrote to it since, or it is the
// first refresh.
func (x *saidIndex) unwritten(db *sql.DB) (saidConn, []saidSession) {
	x.mu.Lock()
	defer x.mu.Unlock()
	ctx := context.Background()
	if x.conn == nil {
		c, err := db.Conn(ctx)
		if err != nil {
			return db, nil
		}
		x.conn, x.version = c, -1
	}
	was := x.version
	// it is another number once any connection but this one has written
	if err := x.conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&x.version); err != nil {
		x.conn.Close()
		x.conn = nil
		return db, nil
	}
	if x.version != was {
		return x.conn, nil
	}
	return x.conn, x.sessions
}

// refresh brings the index up to date with the sessions listed now: the
// newest first, so a search while it is first made finds the latest.
func (x *saidIndex) refresh(db *sql.DB) {
	list := x.list()
	conn, was := x.unwritten(db)
	todo, gone := saidUnheld(conn, list, was)
	x.mu.Lock()
	x.sessions, x.indexed, x.total, x.listed = list, len(list)-len(todo), len(list), true
	x.listedAgain()
	x.mu.Unlock()
	// gone, or of an agent magpie may no longer read
	for _, k := range gone {
		if !saidDrop(conn, k) {
			x.mu.Lock()
			x.version = -1 // the next refresh looks again
			x.mu.Unlock()
		}
	}
	var words saidWordSet
	batch := saidBatch{db: conn, wrote: func(n int) {
		x.mu.Lock()
		x.indexed += n
		x.mu.Unlock()
	}}
	defer batch.flush()
	for _, t := range todo {
		if x.quit.Load() {
			return
		}
		ss := t.ss
		if !Reads(ss.agent) {
			continue
		}
		w := saidWritten{key: ss.key, path: ss.path, sig: ss.sig(), drop: true}
		from := int64(0)
		if t.had && ss.grow && t.row.path == ss.path && ss.size >= t.row.upto {
			// what it holds stays, and the rest is added
			w.drop, from = false, t.row.upto
		}
		var err error
		if w.upto, err = x.read(ss, from, &words); err == nil {
			w.chunks = words.take()
			batch.add(w)
		} else {
			words.take()
		}
	}
}

// saidDrop takes a session out of the index, and says whether it is out.
func saidDrop(db saidConn, key string) bool {
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	return saidDropIn(tx, key) == nil && tx.Commit() == nil
}

func saidDropIn(tx *sql.Tx, key string) error {
	// a DELETE has FTS5 write the words it gathered, even one of no rows
	var has bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM chunks WHERE key = ?)`, key).Scan(&has); err != nil {
		return err
	}
	if !has {
		_, err := tx.Exec(`DELETE FROM files WHERE key = ?`, key)
		return err
	}
	if _, err := tx.Exec(`DELETE FROM said WHERE rowid IN (SELECT rowid FROM chunks WHERE key = ?)`, key); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM chunks WHERE key = ?`, key); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM files WHERE key = ?`, key)
	return err
}

// read gathers the words said in a session, from the byte from on when it
// grows, and says up to which byte it was read.
func (x *saidIndex) read(ss *saidSession, from int64, words *saidWordSet) (upto int64, err error) {
	add := func(_ bool, p Part) bool {
		words.text(p)
		return true
	}
	upto = ss.size
	if ss.grow {
		upto = lineEnd(ss.path, ss.size)
		c := Call{Agent: ss.agent, File: ss.path, From: from, To: upto}
		if ss.agent == "codex" {
			err = codexContentOf(c, codexIndexLine, words.lineAt, add)
		} else {
			err = claudeContentOf(c, nil, words.lineAt, add)
		}
	} else {
		err = readTranscriptOf(x.whole([]*saidSession{ss})[0], nil, add)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	return upto, nil
}

// indexed says whether the index keeps a part's words: what the user or
// the model said, and a tool's call and its answer, which read_session
// shows too; not the model's thinking, nor what searched leaves out.
func indexed(p Part) bool {
	return said(p) || searched(p) && (p.Kind == "tool_use" || p.Kind == "tool_result")
}

// cxReasoning is the type of a Codex reasoning item's line, which holds
// its thoughts encrypted; a word in a JSON string has its quotes escaped,
// so a line holding this is that item
var cxReasoning = []byte(`"type":"reasoning"`)

// codexIndexLine: a line the index reads, any but reasoning
func codexIndexLine(b []byte) bool { return !bytes.Contains(b, cxReasoning) }

// lineEnd is where the last whole line of a file ends, at or before size:
// a line still being written is read when it is whole.
func lineEnd(path string, size int64) int64 {
	f, err := os.Open(path)
	if err != nil {
		return size
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	for end := size; end > 0; {
		start := max(0, end-int64(len(buf)))
		n, err := f.ReadAt(buf[:end-start], start)
		if err != nil && !errors.Is(err, io.EOF) {
			return size
		}
		for i := n - 1; i >= 0; i-- {
			if buf[i] == '\n' {
				return start + int64(i) + 1
			}
		}
		end = start
	}
	return 0
}

// cjk is a letter written without spaces between words.
func cjk(r rune) bool {
	switch {
	case r < 0x1100: // Hangul's first
		return false
	case r >= 0x4e00 && r <= 0x9fff: // CJK Unified Ideographs
		return true
	}
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// saidKind is what a word saidWords tells is.
type saidKind uint8

const (
	saidRun   saidKind = iota // a run of letters and digits
	saidPair                  // two CJK characters side by side
	saidLast                  // the last CJK character of several
	saidAlone                 // a CJK character with none beside it
)

// saidLow is an ASCII letter or digit as the index keeps it, lowered; 0
// for any other character.
var saidLow = func() (low [utf8.RuneSelf]byte) {
	for c := range low {
		switch {
		case 'a' <= c && c <= 'z' || '0' <= c && c <= '9':
			low[c] = byte(c)
		case 'A' <= c && c <= 'Z':
			low[c] = byte(c) + 'a' - 'A'
		}
	}
	return low
}()

// saidWords tells emit each word of text, as the index keeps them: a run
// of letters and digits, lowered (its first saidWordMax runes), and in
// Chinese, Japanese and Korean each two characters side by side, and the
// last one of a run alone, so that one character is found by its start.
// word is emit's until it returns. Every byte of every session goes
// through here when the index is first made, so no word is a string yet.
func saidWords(text string, emit func(word []byte, kind saidKind)) {
	var room [saidWordMax * utf8.UTFMax]byte
	run := room[:0] // the run's first runes, or the CJK character before
	n := 0          // the run's runes
	han := false
	end := func() {
		switch {
		case n == 0:
			return
		case !han:
			emit(run, saidRun)
		case n == 1:
			emit(run, saidAlone)
		default:
			emit(run, saidLast)
		}
		run, n = run[:0], 0
	}
	for i := 0; i < len(text); {
		if c := text[i]; c < utf8.RuneSelf {
			i++
			low := saidLow[c]
			if low == 0 {
				if n > 0 {
					end()
				}
				continue
			}
			if han {
				end()
				han = false
			}
			if n < saidWordMax {
				run = append(run, low)
			}
			n++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		switch {
		case cjk(r):
			if !han {
				end()
				han = true
			}
			one := len(run)
			run = utf8.AppendRune(run, r)
			if n++; n > 1 {
				emit(run, saidPair)
				run = run[:copy(run, run[one:])]
			}
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			if han {
				end()
				han = false
			}
			if n < saidWordMax {
				run = utf8.AppendRune(run, unicode.ToLower(r))
			}
			n++
		default:
			end()
		}
	}
	end()
}

// saidTerms are the FTS5 queries a needle's words make, each to be held
// by a session: a word by its start, two CJK characters side by side as
// they are, and one standing alone by its start.
func saidTerms(needle string) []string {
	var out []string
	saidWords(needle, func(word []byte, kind saidKind) {
		q := `"` + string(word) + `"`
		switch kind {
		case saidRun, saidAlone:
			q += "*"
		case saidLast:
			return // the pair before holds it
		}
		if !slices.Contains(out, q) {
			out = append(out, q)
		}
	})
	return out
}

// saidFind are the sessions that have a row holding every term, and where in
// their files those rows were read, in the order they were. The words of a
// part are all in one row, so one with some of the terms alone can't be it.
func saidFind(ctx context.Context, db *sql.DB, terms []string) (map[string][]saidSpan, error) {
	rs, err := db.QueryContext(ctx, `SELECT c.key, c.lo, c.hi FROM said JOIN chunks c ON c.rowid = said.rowid WHERE said MATCH ? ORDER BY said.rowid`, strings.Join(terms, " AND "))
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	at := map[string][]saidSpan{}
	for rs.Next() {
		var k string
		var s saidSpan
		if err := rs.Scan(&k, &s.lo, &s.hi); err != nil {
			return nil, err
		}
		if s.hi > 0 {
			at[k] = append(at[k], s)
		} else {
			at[k] = nil
		}
	}
	return at, rs.Err()
}

// searchFound is searchSession of a session the index found the needle's
// words in, reading the lines they are in alone when its file is as the
// index read it, or longer. Once up is done those of them give what they have.
func searchFound(ctx context.Context, db *sql.DB, ss *saidSession, s Session, at []saidSpan, needle string, typed bool, up context.Context) (Hit, bool, error) {
	var path string
	var upto int64
	if len(at) == 0 || !ss.grow ||
		db.QueryRowContext(ctx, `SELECT path, upto FROM files WHERE key = ?`, ss.key).Scan(&path, &upto) != nil ||
		path != ss.path || upto > ss.size {
		return searchSession(ctx, s, needle, typed)
	}
	return searchLines(ctx, s, at, needle, typed, up)
}

// saidReadMost is how long a search reads the files the index named.
const saidReadMost = 6 * time.Second

// saidReading is done when that time is up. A var for tests, as
// saidReadOnce is.
var saidReading = func(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, saidReadMost)
}

// saidReadOnce is how much of a session searchLines reads before it looks
// at the time again: a disk others are at gives no more than this in 100 ms.
var saidReadOnce int64 = 8 << 20

func (x *saidIndex) search(ctx context.Context, needle, agent string, limit int) (SaidFound, error) {
	return x.searchPick(ctx, needle, saidPick{agent: agent}, limit)
}

func (x *saidIndex) searchSince(ctx context.Context, needle, agent string, since time.Time, limit int, not ...Caller) (SaidFound, error) {
	return x.searchPick(ctx, needle, saidPick{agent: agent, since: since}, limit, not...)
}

// saidPick is which sessions a search reads: agent's alone when it is
// given, none of not's when it is, and those last used at since or after;
// and what of them, all that was said or what the user typed.
type saidPick struct {
	agent, not string
	since      time.Time
	typed      bool // only what the user typed (SearchSessionTyped)
}

func (p saidPick) has(ss *saidSession) bool {
	return (p.agent == "" || ss.agent == p.agent) && (p.not == "" || ss.agent != p.not) && !ss.last.Before(p.since)
}

func (x *saidIndex) searchPick(ctx context.Context, needle string, pick saidPick, limit int, not ...Caller) (SaidFound, error) {
	out := SaidFound{Hits: []SaidHit{}}
	terms := saidTerms(needle)
	if len(terms) == 0 {
		return out, ErrNoWords
	}
	if limit <= 0 {
		limit = 20
	}
	db, done, err := x.use()
	if err != nil {
		return out, err
	}
	defer done()
	x.fresh(ctx, db, saidWait)
	if err := x.relisted(ctx); err != nil {
		return out, err
	}
	in, err := saidFind(ctx, db, terms)
	if err != nil {
		return out, err
	}
	x.mu.Lock()
	list := x.sessions
	out.Indexed, out.Total, out.Listing = x.indexed, x.total, !x.listed
	x.mu.Unlock()
	var found, self []*saidSession
	out.Searched = out.Indexed
	for i := range list {
		ss := &list[i]
		if _, ok := in[ss.key]; !ok || !pick.has(ss) || !Reads(ss.agent) {
			continue
		}
		// left out before the reads, so that limit counts other
		// sessions only
		if calledFrom(Session{Agent: ss.agent, ID: ss.id}, not) {
			self = append(self, ss)
		} else {
			found = append(found, ss)
		}
	}
	slices.SortStableFunc(found, func(a, b *saidSession) int { return b.last.Compare(a.last) })
	first, stopped := context.WithCancel(ctx) // no more than a first hit
	stopped()
	for i, s := range x.whole(self) {
		if _, ok, err := searchFound(ctx, db, self[i], s, in[self[i].key], needle, pick.typed, first); err == nil && ok {
			out.LeftOut = append(out.LeftOut, SessionRef(s))
		}
	}
	var whole []Session // those of found read next
	up, cancel := saidReading(ctx)
	defer cancel()
	stop := len(found) // the one not read to its end
	for i := range found {
		if len(out.Hits) == limit {
			out.Cut = true
			stop = i
			break
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if up.Err() != nil {
			out.Cut, out.Slow = true, true
			stop = i
			break
		}
		if len(whole) == 0 {
			whole = x.whole(found[i:min(len(found), i+min(limit, 20))])
		}
		s := whole[0]
		whole = whole[1:]
		read := ctx
		if len(out.Hits) > 0 { // a search with nothing yet reads this one to its end
			read = up
		}
		h, ok, err := searchFound(read, db, found[i], s, in[found[i].key], needle, pick.typed, up)
		late := read.Err() != nil && ctx.Err() == nil
		if ok && (err == nil || late) {
			out.Hits = append(out.Hits, SaidHit{Session: s, Hit: h})
		}
		if late {
			out.Cut, out.Slow = true, true
			stop = i
			break
		}
	}
	if stop < len(found) {
		// newest first: what is newer than the one it stopped at was searched
		out.Searched = 0
		for i := range list {
			if list[i].last.After(found[stop].last) {
				out.Searched++
			}
		}
	}
	return out, nil
}
