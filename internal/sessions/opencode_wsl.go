package sessions

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// OpenCode's sessions in a WSL distro (uk.jent on Discord: OpenCode run in
// WSL wasn't on Usage). Its other agents there keep a file per session;
// OpenCode keeps every session in one SQLite database, which SQLite can't
// take a WAL database's locks on through \\wsl.localhost. So it is read as
// the Antigravity app's are there (OpenUntouched): in place while nothing
// waits in its -wal, else from a copy of the two.
//
// A copy of the whole database for each session read would be the same
// bytes over and over, so one is opened for a listing and kept for the
// reads that follow it (wslOCIdle), and a database that changed is copied
// again only so often, the larger the less (wslOCEvery): until then its
// sessions are those of the copy before. A session's size and time are of
// the copy it was listed from, and it is read from that one or a later one,
// so a change between the two is read again, never missed.

// wslOCDir is where OpenCode keeps its data under a distro's home. A
// $XDG_DATA_HOME or $OPENCODE_DB set in the distro can't be read from
// Windows.
var wslOCDir = filepath.Join(".local", "share", "opencode")

var (
	// wslOCIdle is how long a database stays open after its last read.
	wslOCIdle = 2 * time.Minute
	// wslOCEvery is how long a copy of size bytes serves before a changed
	// database is copied again: a minute for each 50 MB.
	wslOCEvery = func(size int64) time.Duration {
		return time.Duration(float64(size) / (50 << 20) * float64(time.Minute))
	}
)

// wslOCs are the distros' databases seen, by path. Its lock is held for a
// look only, so it may be taken under wslSess's; a database's own is held
// while it is copied, and never under wslSess's.
var wslOCs = struct {
	sync.Mutex
	m map[string]*wslOC
}{m: map[string]*wslOC{}}

// wslOC is one distro's OpenCode database.
type wslOC struct {
	sync.Mutex
	path  string
	stamp string    // ocStamp when files was listed
	next  time.Time // a changed one isn't copied for a listing before
	files []file    // its sessions as last listed, nil when never
	h     *wslOCHandle
}

// wslOCHandle is the database open: in place, or a copy.
type wslOCHandle struct {
	db      *sql.DB
	done    func()
	stamp   string // ocStamp before it was opened
	inPlace bool   // stands for the file only while its stamp does
	users   int
	idle    *time.Timer
}

// wslOCOf is the record of the database at path, made when it has none.
func wslOCOf(path string) *wslOC {
	wslOCs.Lock()
	defer wslOCs.Unlock()
	d := wslOCs.m[path]
	if d == nil {
		d = &wslOC{path: path}
		wslOCs.m[path] = d
	}
	return d
}

// inWSLOC is whether path is a distro's OpenCode database: its calls are
// read through withWSLOCDB, not in place.
func inWSLOC(path string) bool {
	wslOCs.Lock()
	defer wslOCs.Unlock()
	return wslOCs.m[path] != nil
}

// forgetWSLOC lets what was read of the distros' databases go (Reset), one
// being copied or listed now once that is done: Reset may be called with
// locks held that readers need. Which paths are a distro's stays known.
func forgetWSLOC() {
	wslOCs.Lock()
	defer wslOCs.Unlock()
	for _, d := range wslOCs.m {
		if d.TryLock() {
			d.forget()
		} else {
			go func() {
				d.Lock()
				d.forget()
			}()
		}
	}
}

// forget lets d's listing and handle go, and unlocks it; a handle being
// read is closed when that is done.
func (d *wslOC) forget() {
	d.files, d.stamp, d.next = nil, "", time.Time{}
	done := d.drop()
	d.Unlock()
	done()
}

// drop takes the open handle off d, which must be locked, and returns what
// closes it: nothing when it is still read, whose leave closes it then.
func (d *wslOC) drop() func() {
	h := d.h
	d.h = nil
	if h == nil || h.users > 0 {
		return func() {}
	}
	if h.idle != nil {
		h.idle.Stop()
	}
	return h.done
}

// use counts a read of d's handle, opening it when it has none or the one
// open no longer stands for the file; d must be locked.
func (d *wslOC) use() (*wslOCHandle, error) {
	if d.h != nil && d.h.inPlace && d.h.stamp != ocStamp(d.path) {
		defer d.drop()()
	}
	if d.h == nil {
		h, err := openWSLOC(d.path)
		if err != nil {
			return nil, err
		}
		d.h = h
	}
	h := d.h
	h.users++
	if h.idle != nil {
		h.idle.Stop()
		h.idle = nil
	}
	return h, nil
}

// leave ends a read of h, closing it when it is the last and d has another
// by now, else after wslOCIdle with none.
func (d *wslOC) leave(h *wslOCHandle) {
	d.Lock()
	h.users--
	if h.users > 0 {
		d.Unlock()
		return
	}
	if d.h != h {
		d.Unlock()
		h.done()
		return
	}
	h.idle = time.AfterFunc(wslOCIdle, func() {
		d.Lock()
		if d.h != h || h.users > 0 {
			d.Unlock()
			return
		}
		d.h = nil
		d.Unlock()
		h.done()
	})
	d.Unlock()
}

// errWSLOCMoving: the database was written into its main file each time it
// was copied.
var errWSLOCMoving = errors.New("OpenCode's database kept changing while it was copied")

// openWSLOC opens the database at path. Its two files are copied one after
// the other, so a copy its writer moved the -wal into the main file during
// holds pages of two times: it is made again.
func openWSLOC(path string) (*wslOCHandle, error) {
	for range 3 {
		stamp := ocStamp(path)
		was, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		wal, err := os.Stat(path + "-wal")
		inPlace := err != nil || wal.Size() == 0
		db, done, err := OpenUntouched(path)
		if err != nil {
			return nil, err
		}
		now, err := os.Stat(path)
		if err == nil && now.Size() == was.Size() && now.ModTime().Equal(was.ModTime()) {
			db.SetMaxOpenConns(4)
			return &wslOCHandle{db: db, done: done, stamp: stamp, inPlace: inPlace}, nil
		}
		done()
	}
	return nil, errWSLOCMoving
}

// withWSLOCDB runs fn on a distro's OpenCode database, false when it
// couldn't be opened.
func withWSLOCDB(path string, fn func(*sql.DB)) bool {
	d := wslOCOf(path)
	d.Lock()
	h, err := d.use()
	d.Unlock()
	if err != nil {
		return false
	}
	defer d.leave(h)
	fn(h.db)
	return true
}

// wslOCFiles are OpenCode's sessions in dir, its data folder in a distro:
// from its database, or an older OpenCode's files.
func wslOCFiles(dir string) []file {
	if !Reads("opencode") || sameDir(dir, OpenCodeDir()) {
		return nil // a link to this computer's own, read as this computer's
	}
	if db := filepath.Join(dir, "opencode.db"); fileExists(db) {
		return wslOCList(db)
	}
	return openCodeJSONFiles(filepath.Join(dir, "storage"))
}

// wslOCList lists the sessions in a distro's database: as they were while
// it hasn't changed, or was copied too recently (wslOCEvery), or can't be
// read now.
func wslOCList(path string) []file {
	d := wslOCOf(path)
	d.Lock()
	defer d.Unlock()
	stamp := ocStamp(path)
	if d.files != nil && (d.stamp == stamp || time.Now().Before(d.next)) {
		return slices.Clone(d.files)
	}
	if d.files == nil && time.Now().Before(d.next) {
		return wslOCKept(path)
	}
	if d.h != nil && d.h.stamp != stamp {
		defer d.drop()()
	}
	h, err := d.use()
	var fs []file
	ok := false
	if err == nil {
		fs, ok = wslOCRows(path, h.db)
		defer func() { go d.leave(h) }() // it takes d's lock
	}
	if err != nil || !h.inPlace {
		var size int64
		for _, p := range []string{path, path + "-wal"} {
			if fi, err := os.Stat(p); err == nil {
				size += fi.Size()
			}
		}
		d.next = time.Now().Add(wslOCEvery(size))
	}
	if !ok {
		if d.files != nil {
			return slices.Clone(d.files)
		}
		return wslOCKept(path)
	}
	d.files, d.stamp = fs, h.stamp
	return slices.Clone(fs)
}

// wslOCRows are the sessions in db, a distro's database at path; false when
// it holds some and none could be listed.
func wslOCRows(path string, db *sql.DB) ([]file, bool) {
	fs := openCodeDBFilesIn("opencode", path, db, "COUNT(m.id)")
	calls := map[string]int64{}
	for _, f := range openCodeDBFilesIn("opencode", path, db, ocCallSize) {
		calls[f.path] = f.size
	}
	for i := range fs {
		m := fs[i].w()
		s := wslOCStore{path: path, sid: m.sid, calls: calls[fs[i].path]}
		if v2, ok := m.oc.(ocV2DB); ok && m.parent != "" {
			s.kind = v2.agentOf(m.sid)
		}
		m.oc = s
	}
	if len(fs) > 0 {
		return fs, true
	}
	for _, table := range []string{"session_v2", "session"} {
		if !ocHasTable(db, table) {
			continue
		}
		var n int
		if db.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n) != nil || n > 0 && (table == "session_v2" || !ocMigrated(db)) {
			return nil, false
		}
		return []file{}, true
	}
	return nil, false // no database of OpenCode's, or one that can't be read
}

// wslOCKept are the sessions of the database at path the distros' listing
// has of it, from before this magpie started.
func wslOCKept(path string) []file {
	wslSess.Lock()
	defer wslSess.Unlock()
	var out []file
	for _, l := range wslSess.lists {
		for _, e := range l.Files {
			if e.Agent == "opencode" && strings.HasPrefix(e.Path, path+"#") {
				f := file{agent: e.Agent, key: e.Key, path: e.Path, main: e.Main, size: e.Size, mod: modOf(e.Mod)}
				e.openCode(&f)
				out = append(out, f)
			}
		}
	}
	return out
}

// openCode gives f, a session of OpenCode's from a listing, where it is
// read.
func (e *wslEntry) openCode(f *file) {
	m := f.w()
	m.parent = e.Parent
	path, sid, ok := cutLast(e.Path, "#")
	if !ok { // storage/session/<project>/<id>.json
		m.sid = strings.TrimSuffix(filepath.Base(e.Path), ".json")
		m.oc = ocFiles{filepath.Dir(filepath.Dir(filepath.Dir(e.Path)))}
		return
	}
	s := wslOCStore{path: path, sid: sid, kind: e.Kind}
	if e.Calls != nil {
		s.calls = e.Calls.Size
	}
	m.sid, m.oc = sid, s
	wslOCOf(path) // known as a distro's from here on
}

// cutLast is strings.Cut at the last sep.
func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// wslOCStore is a session's store in a distro's database, opened when it is
// read: a listing opens nothing.
type wslOCStore struct {
	path, sid string
	// kind is the agent OpenCode 2 ran a subagent's session as, and calls
	// the session's size as a call source (ocCallSize), both as listed
	kind  string
	calls int64
}

func (s wslOCStore) info(sid string) (info ocInfo, ok bool) {
	withWSLOCDB(s.path, func(db *sql.DB) { info, ok = ocStoreOf(db, sid).info(sid) })
	return info, ok
}

func (s wslOCStore) messages(sid string) (out [][]byte) {
	withWSLOCDB(s.path, func(db *sql.DB) { out = ocStoreOf(db, sid).messages(sid) })
	return out
}

func (s wslOCStore) parts(mid string) (out [][]byte) {
	withWSLOCDB(s.path, func(db *sql.DB) { out = ocStoreOf(db, s.sid).parts(mid) })
	return out
}

// parse is parseOpenCode of f from one copy. One that can't be opened now,
// or hasn't the session, is no session read: it is read again next time,
// not kept as an empty one.
func (s wslOCStore) parse(f file) *state {
	st := &state{}
	withWSLOCDB(s.path, func(db *sql.DB) {
		f.w().oc = ocStoreOf(db, s.sid)
		if read := parseOpenCode(f); read.ID != "" {
			st = read
		}
	})
	return st
}

// wslOCTranscript is openCodeTranscript for a session in a WSL distro.
func wslOCTranscript(s Session, add func(bool, Part) bool) error {
	for _, f := range wslFiles("opencode") {
		m := f.m()
		if m.sid != s.ID || m.wsl != s.WSL {
			continue
		}
		w, ok := m.oc.(wslOCStore)
		if !ok {
			return openCodeTranscriptRows(m.oc, s.ID, add)
		}
		var err error
		if !withWSLOCDB(w.path, func(db *sql.DB) { err = openCodeTranscriptRows(ocStoreOf(db, s.ID), s.ID, add) }) {
			return errors.New("OpenCode's database in " + s.WSL + " couldn't be read")
		}
		return err
	}
	return ErrNoTranscript
}
