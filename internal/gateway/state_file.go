package gateway

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
)

// stateFile is what the gateway learns as it goes and a restart shouldn't
// lose, kept in memory and in a JSON file beside providers.json. It is
// written behind the requests, at most once every sticksFlushAfter, and by
// flushSticks as the gateway ends. A file another magpie wrote (the one
// that handed over) is read again, the newer of two records staying; one
// that can't be read adds nothing, and isn't written over.
type stateFile[V any] struct {
	name string            // the file's name
	most int               // how many records are kept, the latest ones
	age  time.Duration     // a record not touched for longer is let go
	at   func(V) time.Time // when a record was last touched
	// lazy: a test binary writes it as flushSticks does only, not at every
	// record, one an answer.
	lazy bool

	// disk is held over a read or a write of the file, never by a reader of
	// recs.
	disk sync.Mutex

	mu   sync.Mutex // guards what follows
	recs map[string]V
	path string    // the file recs belong to: another home's aren't carried over
	seen bool      // path was looked at once, whatever was there
	mod  time.Time // the file as last read or written; zero, none was
	due  bool      // a write waits
	wait *time.Timer
}

func (s *stateFile[V]) file() string {
	return filepath.Join(filepath.Dir(provider.Path()), s.name)
}

// look brings in what the file has that memory hasn't, when it changed
// since the last look: one stat otherwise. It waits for the disk only the
// first time. After that a request finding the file being written goes by
// what is in memory, which is what is being written.
func (s *stateFile[V]) look() {
	if !s.disk.TryLock() {
		path := s.file()
		s.mu.Lock()
		seen := s.seen && s.path == path
		s.mu.Unlock()
		if seen {
			return
		}
		s.disk.Lock()
	}
	defer s.disk.Unlock()
	s.read()
}

// read is look with disk held. It reports whether the file may be written:
// not when it is there and can't be read, which says nothing of what is in
// it.
func (s *stateFile[V]) read() bool {
	path := s.file()
	defer func() {
		s.mu.Lock()
		s.seen = true
		s.mu.Unlock()
	}()
	fi, err := os.Stat(path)
	s.mu.Lock()
	if path != s.path {
		s.recs, s.path, s.seen, s.mod = nil, path, false, time.Time{}
		s.written()
	}
	if errors.Is(err, fs.ErrNotExist) {
		if !s.mod.IsZero() {
			s.recs, s.mod = nil, time.Time{} // removed, to start over
		}
		s.mu.Unlock()
		return true
	}
	known := err == nil && fi.ModTime().Equal(s.mod)
	s.mu.Unlock()
	if known {
		return true
	}
	if err != nil {
		return false
	}
	b, err := steady.ReadFile(path)
	if err != nil {
		return false
	}
	var saved map[string]V
	if json.Unmarshal(b, &saved) != nil {
		saved = nil // not a file of ours any more: the next write replaces it
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mod = fi.ModTime()
	if s.recs == nil {
		s.recs = make(map[string]V, len(saved))
	}
	for k, v := range saved {
		if cur, ok := s.recs[k]; !ok || s.at(cur).Before(s.at(v)) {
			s.recs[k] = v
		}
	}
	return true
}

// get is the record key names.
func (s *stateFile[V]) get(key string) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.recs[key]
	return v, ok
}

// edit changes the records with f, which says whether it did, and has the
// file written. f mustn't call back into s.
func (s *stateFile[V]) edit(f func(recs map[string]V) bool) {
	s.look()
	s.mu.Lock()
	if s.recs == nil {
		s.recs = map[string]V{}
	}
	if !f(s.recs) {
		s.mu.Unlock()
		return
	}
	if len(s.recs) > s.most+s.most/4 {
		s.trim()
	}
	s.due = true
	if sticksFlushAfter > 0 && s.wait == nil {
		s.wait = time.AfterFunc(sticksFlushAfter, s.flush)
	}
	s.mu.Unlock()
	if sticksFlushAfter <= 0 && !s.lazy {
		s.flush()
	}
}

// written has nothing waiting to be written any more. Called with mu held.
func (s *stateFile[V]) written() {
	s.due = false
	if s.wait != nil {
		s.wait.Stop()
		s.wait = nil
	}
}

// trim lets go of what is past age, then of what was touched longest ago
// until most are left. Called with mu held.
func (s *stateFile[V]) trim() {
	now := dynamicClock()
	maps.DeleteFunc(s.recs, func(_ string, v V) bool { return now.Sub(s.at(v)) > s.age })
	if len(s.recs) <= s.most {
		return
	}
	keys := slices.SortedFunc(maps.Keys(s.recs), func(a, b string) int { return s.at(s.recs[b]).Compare(s.at(s.recs[a])) })
	for _, k := range keys[s.most:] {
		delete(s.recs, k)
	}
}

// flush writes the file when a write waits for it.
func (s *stateFile[V]) flush() {
	s.disk.Lock()
	defer s.disk.Unlock()
	ok := s.read()
	s.mu.Lock()
	due := s.due
	s.written()
	if !ok || !due {
		s.due = due // the next record's write takes it along
		s.mu.Unlock()
		return
	}
	s.trim()
	out, path := maps.Clone(s.recs), s.path
	s.mu.Unlock()
	if len(out) == 0 {
		return
	}
	b, err := json.Marshal(out)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	target, err := edit.Target(path) // a symlink stays, its target written
	if err != nil || steady.WriteFile(target, b, 0o600) != nil {
		return
	}
	if fi, err := os.Stat(path); err == nil {
		s.mu.Lock()
		s.mod = fi.ModTime() // what this magpie wrote isn't read back
		s.mu.Unlock()
	}
}

// forget drops what is in memory, as a restart does.
func (s *stateFile[V]) forget() {
	s.mu.Lock()
	s.recs, s.path, s.seen, s.mod = nil, "", false, time.Time{}
	s.written()
	s.mu.Unlock()
}
