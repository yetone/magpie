package gateway

// weekStore keeps what each group's turns did over the last week, one
// sample a turn, in a file of the routing history's folder: a group's
// card on the Routing page says it (deciding.go, corrections.go). The
// file is written whole through a temp file and a rename each time a turn
// adds to it; a turn adds once, and what it waits on takes far longer
// than the write.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	storeWeek = 7 * 24 * time.Hour
	// storeKeep is the most turns a group keeps in one store: enough for a
	// week's percentiles and shares, few enough that a busy group's file
	// stays small
	storeKeep = 1000
)

type weekStore[S any] struct {
	file string
	at   func(S) int64 // when a sample was taken, unix seconds

	mu  sync.Mutex
	dir string // the folder by is read from: a test's own HOME has another
	by  map[string][]S
	// read: the file's time when by was read from it; mine: this process
	// added a turn, so by is ahead of the file and never read again. The
	// app's window may not be the process that serves (OwnerTrace), and
	// then reads the file again once it changed.
	read time.Time
	mine bool
	seq  int64 // the latest change, which a write carries
	// write is held while a change is written, wrote the change it wrote:
	// an older change written after a newer one is no write at all
	write sync.Mutex
	wrote int64
}

// load reads the folder's file, under mu: once in the process that adds
// turns, again when it changed in another. An unreadable or half-written
// file is a week with no turns yet, which the next turn writes over.
func (w *weekStore[S]) load() {
	dir := HistoryDir()
	path := filepath.Join(dir, w.file)
	if w.by != nil && w.dir == dir {
		if w.mine {
			return
		}
		if fi, err := os.Stat(path); err != nil || fi.ModTime().Equal(w.read) {
			return
		}
	}
	w.dir, w.by, w.read, w.mine = dir, map[string][]S{}, time.Time{}, false
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	w.read = fi.ModTime()
	var by map[string][]S
	if json.Unmarshal(b, &by) == nil && by != nil {
		w.by = by
	}
}

// add keeps s as group's latest turn at now, the week's alone and the
// latest storeKeep of them, and writes the file.
func (w *weekStore[S]) add(group string, s S, now time.Time) {
	if group == "" {
		return
	}
	w.mu.Lock()
	w.load()
	w.mine = true
	since := now.Add(-storeWeek).Unix()
	list := w.by[group]
	i := 0
	for i < len(list) && w.at(list[i]) < since {
		i++
	}
	list = append(list[i:], s)
	if n := len(list); n > storeKeep {
		list = list[n-storeKeep:]
	}
	w.by[group] = slices.Clip(list)
	w.seq++
	seq, dir := w.seq, w.dir
	b, err := json.Marshal(w.by)
	w.mu.Unlock()
	if err != nil {
		return
	}
	// written outside the lock the Routing page reads under
	w.write.Lock()
	defer w.write.Unlock()
	if seq <= w.wrote {
		return
	}
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, w.file+".*")
	if err != nil {
		return
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, w.file))
	}
	if err != nil {
		os.Remove(tmp.Name())
		return
	}
	w.wrote = seq
}

// week is group's turns in the week up to now, oldest first.
func (w *weekStore[S]) week(group string, now time.Time) []S {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.load()
	since, until := now.Add(-storeWeek).Unix(), now.Unix()
	var out []S
	for _, s := range w.by[group] {
		if t := w.at(s); t >= since && t <= until {
			out = append(out, s)
		}
	}
	return out
}

// forget drops what is kept in memory, as a new start of the app does.
func (w *weekStore[S]) forget() {
	w.mu.Lock()
	w.by, w.dir, w.mine = nil, "", false
	w.mu.Unlock()
}
