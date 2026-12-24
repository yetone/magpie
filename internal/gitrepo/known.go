package gitrepo

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/provider"
)

// How long an answer about a folder is taken before it is read again, by
// then behind the reader: a repository's remote rarely changes, a folder
// with none may be given one, one that is gone may be made again, and one
// that couldn't be read may be there again (a drive plugged in).
const (
	foundFor   = time.Hour
	noneFor    = 10 * time.Minute
	unknownFor = time.Minute
)

// lookers is how many folders are looked at at once. One on a network
// drive that doesn't answer holds its looker, never a reader.
const lookers = 8

// Answer is what a look at a folder came to.
type Answer struct {
	Key string // "" for a folder in no repository with a Key, and for one not Known
	// Known is false for a folder that is Gone, couldn't be read, or was
	// left unread as macOS would ask the user about it (Asks): that says
	// nothing of a repository.
	Known, Gone, Asks bool
}

type answer struct {
	Answer
	at time.Time
}

func (a answer) fresh(open bool, now time.Time) bool {
	d := unknownFor
	switch {
	case a.Asks && open:
		return false
	case a.Known && a.Key != "":
		d = foundFor
	case a.Known, a.Gone, a.Asks:
		d = noneFor
	}
	return now.Sub(a.at) < d
}

type job struct {
	dir  string
	open bool
}

// kept are the answers so far. Nothing is read from a disk under its lock.
var kept struct {
	sync.Mutex
	of      map[string]answer
	looking map[string]chan struct{} // closed when the folder's answer is in
	queue   []job
	workers int
	dirty   bool // an answer keptFile doesn't have
}

// look reads which repository a folder is in; tests stand in for it.
var look = lookIn

// lookIn is the key of the repository dir is in, "" for a folder in none
// or in one with no remote Key takes. Unless open, a folder macOS would ask
// the user about is left unread.
func lookIn(dir string, open bool) Answer {
	if !open && asks(dir) {
		return Answer{Asks: true}
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return Answer{Gone: errors.Is(err, fs.ErrNotExist)}
	}
	root, common, err := Root(dir)
	if err != nil {
		return Answer{}
	}
	if root == "" {
		return Answer{Known: true}
	}
	u, err := Origin(filepath.Join(common, "config"))
	if err != nil {
		return Answer{}
	}
	return Answer{Key: Key(u), Known: true}
}

// Ask is what Keys is asked.
type Ask struct {
	Dirs []string
	// Said are the keys the agents' own session files give their folders,
	// taken for a folder no look tells of: one that is gone, or left unread.
	Said map[string]string
	// Wait is how long the first looks are waited for, in all.
	Wait time.Duration
	// Open is that the user has the page open that shows the answer. A
	// folder macOS asks the user about before a program may read it
	// (Documents, another drive) is looked at only then, never behind them.
	Open bool
}

// Keys are the keys of the repositories the folders are in, by folder,
// those in none (or not known to be in one) left out. A folder is looked at
// once and its answer kept. The first look at one is waited for; a folder
// without an answer by then is unknown until its look is done, and an
// answer read again later is never waited for. What was found is kept on
// disk too (keptFile), so a folder that can't be looked at now is of the
// repository it was of.
//
// unsure are the folders without a key that a later ask may have one for:
// not looked at yet, left unread as macOS would ask the user, or not
// readable now. One that is gone, or in no repository, is not among them.
func Keys(a Ask) (keys map[string]string, unsure []string) {
	load()
	var first []chan struct{}
	kept.Lock()
	now := time.Now()
	if kept.of == nil {
		kept.of = map[string]answer{}
	}
	if kept.looking == nil {
		kept.looking = map[string]chan struct{}{}
	}
	queued := false
	for _, d := range a.Dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		was, had := kept.of[d]
		if had && was.fresh(a.Open, now) {
			continue
		}
		done := kept.looking[d]
		if done == nil {
			done = make(chan struct{})
			kept.looking[d] = done
			kept.queue = append(kept.queue, job{d, a.Open})
			queued = true
		}
		if !had || was.Asks && a.Open && was.Key == "" {
			first = append(first, done)
		}
	}
	if queued {
		// this computer's own folders before a network drive's, which can
		// hold every looker
		slices.SortStableFunc(kept.queue, func(a, b job) int { return far(a.dir) - far(b.dir) })
	}
	for kept.workers < min(lookers, len(kept.queue)) {
		kept.workers++
		go work()
	}
	kept.Unlock()

	if len(first) > 0 {
		t := time.NewTimer(a.Wait)
		defer t.Stop()
	waiting:
		for _, done := range first {
			select {
			case <-done:
			case <-t.C:
				break waiting
			}
		}
	}

	keys = map[string]string{}
	kept.Lock()
	defer kept.Unlock()
	for _, d := range a.Dirs {
		was, had := kept.of[d]
		switch {
		case was.Key != "":
			keys[d] = was.Key
		case was.Known:
		case a.Said[d] != "":
			keys[d] = a.Said[d]
		case !was.Gone && filepath.IsAbs(d):
			unsure = append(unsure, d)
		}
		if (!had || was.Asks && a.Open) && kept.looking[d] != nil {
			// not waited for again by the next read
			was.Asks, was.at = false, time.Now()
			kept.of[d] = was
		}
	}
	return keys, unsure
}

// work looks at the folders queued until there are none.
func work() {
	kept.Lock()
	defer kept.Unlock()
	for {
		for len(kept.queue) > 0 {
			j := kept.queue[0]
			kept.queue = kept.queue[1:]
			kept.Unlock()
			now := look(j.dir, j.open)
			kept.Lock()
			was := kept.of[j.dir]
			if !now.Known {
				// a worktree deleted since, or a drive unplugged, is of the
				// repository it was of
				now.Key = was.Key
			}
			if now.Key != was.Key {
				kept.dirty = true
			}
			kept.of[j.dir] = answer{now, time.Now()}
			close(kept.looking[j.dir])
			delete(kept.looking, j.dir)
		}
		if kept.workers > 1 || !kept.dirty {
			break
		}
		// the last one writes, and looks at what was asked for meanwhile
		kept.dirty = false
		kept.Unlock()
		ok := save()
		kept.Lock()
		if !ok && len(kept.queue) == 0 { // written after the next look
			kept.dirty = true
			break
		}
	}
	kept.workers--
}

// Rest lets the answers go that are quickly read again: nobody has the page
// open that asks for them.
func Rest() {
	kept.Lock()
	defer kept.Unlock()
	maps.DeleteFunc(kept.of, func(_ string, a answer) bool { return a.Key == "" })
}

// keptFile is where the repositories found are kept, by folder. It is this
// computer's alone: in no backup file, and never synced.
func keptFile() string { return filepath.Join(filepath.Dir(provider.Path()), "repo-folders.json") }

// keptMost is how many folders are kept on disk; past it, those not looked
// at since magpie started go first.
var keptMost = 5000

// disk is held while keptFile is read or written, never with kept's lock.
var disk struct {
	sync.Mutex
	loaded bool
	tried  time.Time
}

// readKept is what keptFile holds, what isn't a key as Key writes it left
// out. A file that can't be read is an error, not an empty one.
func readKept() (map[string]string, error) {
	b, err := os.ReadFile(keptFile())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	of := map[string]string{}
	json.Unmarshal(b, &of)
	maps.DeleteFunc(of, func(_, k string) bool { return k == "" || Key("https://"+k) != k })
	return of, nil
}

// load takes in what keptFile holds, once. While it can't be read, its
// folders are unknown, and it is tried again in a minute.
func load() {
	disk.Lock()
	defer disk.Unlock()
	if disk.loaded || time.Since(disk.tried) < unknownFor {
		return
	}
	disk.tried = time.Now()
	of, err := readKept()
	if err != nil {
		return
	}
	disk.loaded = true
	kept.Lock()
	defer kept.Unlock()
	if kept.of == nil {
		kept.of = map[string]answer{}
	}
	for d, k := range of {
		if a := kept.of[d]; a.Key == "" && !a.Known {
			a.Key = k
			kept.of[d] = a
		}
	}
}

// save writes the repositories found to keptFile, with those another magpie
// put there since. One that can't be read is left as it is; one that isn't
// JSON is kept aside first. False when it wasn't written.
func save() bool {
	disk.Lock()
	defer disk.Unlock()
	of, err := readKept()
	if err != nil {
		return false
	}
	var old []string // what goes first past keptMost
	kept.Lock()
	for d := range of {
		if a, had := kept.of[d]; had && a.Known {
			delete(of, d)
		} else {
			old = append(old, d)
		}
	}
	for d, a := range kept.of {
		if a.Key != "" {
			of[d] = a.Key
		}
	}
	kept.Unlock()
	for d := range of {
		if len(of) <= keptMost {
			break
		}
		if len(old) > 0 {
			d, old = old[0], old[1:]
		}
		delete(of, d)
	}
	b, err := json.Marshal(of)
	if err != nil || lastgood.KeepUnparsed(keptFile(), lastgood.Into[map[string]string]) != nil {
		return false
	}
	return edit.WritePrivate(keptFile(), b) == nil
}

// far is 1 for a folder that may be on a network drive.
func far(dir string) int {
	if runtime.GOOS == "windows" {
		if strings.HasPrefix(dir, `\\`) {
			return 1
		}
		return 0
	}
	for _, p := range []string{"/Volumes/", "/net/", "/mnt/", "/media/"} {
		if strings.HasPrefix(dir, p) {
			return 1
		}
	}
	return 0
}
