package gitrepo

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// looks stands in for the disk: of answers for a folder. Every look a test
// starts is over when it ends.
func looks(t *testing.T, of func(dir string, open bool) Answer) *atomic.Int32 {
	t.Helper()
	n := new(atomic.Int32)
	was := look
	forget(t)
	look = func(d string, open bool) Answer { n.Add(1); return of(d, open) }
	t.Cleanup(func() {
		idle(t)
		look = was
		forget(t)
	})
	return n
}

// forget is magpie started again on a computer that kept nothing.
func forget(t *testing.T) {
	t.Helper()
	if err := os.Remove(keptFile()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	again()
}

// again is magpie started again.
func again() {
	disk.Lock()
	defer disk.Unlock()
	disk.loaded, disk.tried = false, time.Time{}
	kept.Lock()
	defer kept.Unlock()
	kept.of, kept.looking, kept.dirty = nil, nil, false
}

// idle waits until no folder is being looked at.
func idle(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		kept.Lock()
		n := kept.workers
		kept.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("a look never ended")
		}
	}
}

// age makes every answer as old as d.
func age(d time.Duration) {
	kept.Lock()
	defer kept.Unlock()
	for k, a := range kept.of {
		a.at = time.Now().Add(-d)
		kept.of[k] = a
	}
}

func abs(t *testing.T, names ...string) (out []string) {
	t.Helper()
	root := filepath.VolumeName(t.TempDir()) + string(filepath.Separator) + "d"
	for _, n := range names {
		out = append(out, filepath.Join(root, n))
	}
	return out
}

func keys(dirs []string, wait time.Duration) map[string]string {
	of, _ := Keys(Ask{Dirs: dirs, Wait: wait})
	return of
}

func found(k string) Answer { return Answer{Key: k, Known: true} }

func written(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(keptFile())
	if err != nil {
		t.Fatal(err)
	}
	of := map[string]string{}
	if err := json.Unmarshal(b, &of); err != nil {
		t.Fatal(err)
	}
	return of
}

// A folder is looked at once, however often and by however many it is
// asked for.
func TestAFolderIsLookedAtOnce(t *testing.T) {
	n := looks(t, func(d string, _ bool) Answer { return found("h.x/o/" + filepath.Base(d)) })
	var dirs []string
	for i := range 300 {
		dirs = append(dirs, abs(t, fmt.Sprint(i))...)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if got := keys(dirs, time.Minute); len(got) != 300 || got[dirs[7]] != "h.x/o/7" {
				t.Errorf("%d folders, %q", len(got), got[dirs[7]])
			}
		})
	}
	wg.Wait()
	if keys(append(dirs, "", "relative"), time.Minute); n.Load() != 300 {
		t.Fatalf("%d looks for 300 folders", n.Load())
	}
}

// A folder that doesn't answer holds nobody past the wait, is waited for
// once, and counts when its answer comes.
func TestASlowFolderHoldsNoReader(t *testing.T) {
	answer := make(chan struct{})
	dirs := abs(t, "slow", "quick")
	looks(t, func(d string, _ bool) Answer {
		if d == dirs[0] {
			<-answer
		}
		return found("h.x/o/" + filepath.Base(d))
	})
	let := sync.OnceFunc(func() { close(answer) })
	t.Cleanup(let)
	if got := keys(dirs[1:], time.Minute); got[dirs[1]] == "" {
		t.Fatal("no answer for the quick one")
	}
	if got := keys(dirs, 20*time.Millisecond); !maps.Equal(got, map[string]string{dirs[1]: "h.x/o/quick"}) {
		t.Fatalf("got %v", got)
	}
	done := make(chan struct{})
	go func() { defer close(done); keys(dirs, time.Hour) }()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("waited for again")
	}
	let()
	idle(t)
	if got := keys(dirs, 0); got[dirs[0]] != "h.x/o/slow" {
		t.Fatalf("the late answer: %v", got)
	}
}

// Answers are read again by and by, behind the reader: a repository's
// after an hour, a folder with none sooner. One gone since is still of its
// repository; one that lost its remote isn't.
func TestAnswersAreReadAgain(t *testing.T) {
	dirs := abs(t, "wt", "plain")
	var mu sync.Mutex
	now := map[string]string{dirs[0]: "h.x/o/r"}
	gone := false
	n := looks(t, func(d string, _ bool) Answer {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			return Answer{Gone: true}
		}
		return found(now[d])
	})
	set := func(f func()) { mu.Lock(); defer mu.Unlock(); f() }
	read := func() map[string]string {
		keys(dirs, time.Minute)
		idle(t)
		return keys(dirs, time.Minute)
	}
	if read(); n.Load() != 2 {
		t.Fatalf("%d looks", n.Load())
	}
	age(noneFor + time.Second)
	set(func() { now[dirs[1]] = "h.x/o/new" })
	if got := read(); n.Load() != 3 || got[dirs[1]] != "h.x/o/new" {
		t.Fatalf("a folder given a repository: %v after %d looks", got, n.Load())
	}
	set(func() { gone = true; clear(now) })
	age(foundFor + time.Second)
	if got := read(); n.Load() != 5 || len(got) != 2 {
		t.Fatalf("folders gone since: %v after %d looks", got, n.Load())
	}
	set(func() { gone = false })
	age(foundFor + time.Second)
	if got := read(); len(got) != 0 {
		t.Fatalf("folders with no remote any more: %v", got)
	}
	if got := written(t); len(got) != 0 {
		t.Fatalf("still on disk: %v", got)
	}
}

// A folder that couldn't be read isn't remembered as one of no repository.
func TestUnknownIsAskedAgainSoon(t *testing.T) {
	dirs := abs(t, "drive")
	var there atomic.Bool
	looks(t, func(string, bool) Answer {
		if there.Load() {
			return found("h.x/o/r")
		}
		return Answer{}
	})
	if got := keys(dirs, time.Minute); len(got) != 0 {
		t.Fatal(got)
	}
	there.Store(true)
	age(unknownFor + time.Second)
	keys(dirs, time.Minute)
	idle(t)
	if got := keys(dirs, time.Minute); got[dirs[0]] != "h.x/o/r" {
		t.Fatalf("a drive plugged in: %v", got)
	}
}

// What the agents' own files say is taken only for a folder no look tells
// of.
func TestTheFilesWordIsForFoldersNotLookedAt(t *testing.T) {
	dirs := abs(t, "gone", "none", "other", "asks")
	said := map[string]string{}
	for _, d := range dirs {
		said[d] = "h.x/said/r"
	}
	looks(t, func(d string, _ bool) Answer {
		return map[string]Answer{dirs[0]: {Gone: true}, dirs[1]: found(""), dirs[2]: found("h.x/looked/r"), dirs[3]: {Asks: true}}[d]
	})
	want := map[string]string{dirs[0]: "h.x/said/r", dirs[2]: "h.x/looked/r", dirs[3]: "h.x/said/r"}
	if got, unsure := Keys(Ask{Dirs: dirs, Said: said, Wait: time.Minute}); !maps.Equal(got, want) || len(unsure) != 0 {
		t.Fatalf("got %v, unsure %v, want %v", got, unsure, want)
	}
	idle(t)
	if got := written(t); len(got) != 1 {
		t.Fatalf("on disk: %v", got)
	}
}

// Unsure are the folders a later ask may tell of, not those told of.
func TestUnsureFoldersAreSaid(t *testing.T) {
	dirs := append(abs(t, "gone", "none", "found", "asks", "unread", "slow"), "not/absolute")
	hold := make(chan struct{})
	looks(t, func(d string, _ bool) Answer {
		if d == dirs[5] {
			<-hold
		}
		return map[string]Answer{dirs[0]: {Gone: true}, dirs[1]: found(""), dirs[2]: found("h.x/o/r"), dirs[3]: {Asks: true}, dirs[5]: found("h.x/o/slow")}[d]
	})
	keys(dirs[:5], time.Minute)
	if _, unsure := Keys(Ask{Dirs: dirs}); !slices.Equal(unsure, dirs[3:6]) {
		t.Errorf("unsure %v, want %v", unsure, dirs[3:6])
	}
	close(hold)
	idle(t)
	if got, unsure := Keys(Ask{Dirs: dirs}); got[dirs[5]] != "h.x/o/slow" || !slices.Equal(unsure, dirs[3:5]) {
		t.Errorf("once looked at: %v, unsure %v", got, unsure)
	}
}

// A folder macOS would ask about is looked at when the page is open, not
// before; what that found is known to everyone after, magpie started again
// or not.
func TestAGuardedFolderWaitsForThePage(t *testing.T) {
	dirs := abs(t, "Documents")
	n := looks(t, func(_ string, open bool) Answer {
		if open {
			return found("h.x/o/r")
		}
		return Answer{Asks: true}
	})
	for range 3 {
		if got := keys(dirs, time.Minute); len(got) != 0 {
			t.Fatal(got)
		}
	}
	if n.Load() != 1 {
		t.Fatalf("%d looks behind the user", n.Load())
	}
	if got, _ := Keys(Ask{Dirs: dirs, Wait: time.Minute, Open: true}); got[dirs[0]] != "h.x/o/r" {
		t.Fatalf("with the page open: %v", got)
	}
	idle(t)
	again()
	if got := keys(dirs, 0); got[dirs[0]] != "h.x/o/r" {
		t.Fatalf("after a start: %v", got)
	}
	idle(t)
	if got := keys(dirs, 0); got[dirs[0]] != "h.x/o/r" {
		t.Fatalf("looked at again behind the user: %v", got)
	}
}

// The file is the user's alone, holds no more than keptMost, and drops
// first what wasn't looked at.
func TestTheFileIsPrivateAndBounded(t *testing.T) {
	was := keptMost
	keptMost = 5
	t.Cleanup(func() { keptMost = was })
	looks(t, func(d string, _ bool) Answer { return found("h.x/o/" + filepath.Base(d)) })
	keys(abs(t, "a", "b", "c", "d"), time.Minute)
	idle(t)
	again()
	now := abs(t, "e", "f", "g")
	keys(now, time.Minute)
	idle(t)
	got := written(t)
	if len(got) != 5 {
		t.Fatalf("%d folders kept: %v", len(got), got)
	}
	for _, d := range now {
		if got[d] == "" {
			t.Fatalf("%s went before the old ones: %v", d, got)
		}
	}
	if fi, err := os.Stat(keptFile()); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi.Mode(), err)
	}
}

// A file that can't be read is unknown: left as it is, and read when it can
// be. One that isn't JSON is kept aside, and one with an address that isn't
// a key gives none.
func TestAnUnreadableFileIsNotEmpty(t *testing.T) {
	dirs := abs(t, "a", "b")
	looks(t, func(d string, _ bool) Answer {
		if d == dirs[0] {
			return found("h.x/o/a")
		}
		return Answer{Gone: true}
	})
	// a folder in its place fails to be read on every system
	if err := os.MkdirAll(filepath.Join(keptFile(), "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(keptFile()) })
	if got := keys(dirs[:1], time.Minute); got[dirs[0]] == "" {
		t.Fatal(got)
	}
	idle(t)
	if _, err := os.Stat(filepath.Join(keptFile(), "x")); err != nil {
		t.Fatal("written over: ", err)
	}
	if err := os.RemoveAll(keptFile()); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{dirs[1]: "h.x/o/kept", dirs[1] + "2": "u:pw@h.x/o/r", dirs[1] + "3": "/Users/me/r"}) // the last two are no keys
	put(t, keptFile(), string(b))
	disk.Lock()
	disk.tried = time.Time{}
	disk.Unlock()
	if got := keys([]string{dirs[1], dirs[1] + "2"}, 0); !maps.Equal(got, map[string]string{dirs[1]: "h.x/o/kept"}) {
		t.Fatalf("read when it can be: %v", got)
	}
	idle(t)
	if got := written(t); got[dirs[0]] != "h.x/o/a" || got[dirs[1]+"3"] != "" {
		t.Fatalf("on disk: %v", got)
	}

	again()
	put(t, keptFile(), "{half")
	if got := keys(dirs, time.Minute); len(got) != 1 {
		t.Fatal(got)
	}
	idle(t)
	if got := written(t); len(got) != 1 {
		t.Fatalf("on disk: %v", got)
	}
	aside, _ := filepath.Glob(keptFile() + ".*")
	for _, p := range aside {
		defer os.Remove(p)
	}
	if len(aside) != 1 {
		t.Fatalf("kept aside: %v", aside)
	}
}

// Two magpies on one computer keep each other's folders.
func TestTwoMagpiesShareTheFile(t *testing.T) {
	looks(t, func(d string, _ bool) Answer { return found("h.x/o/" + filepath.Base(d)) })
	dirs := abs(t, "mine")
	keys(nil, 0)
	put(t, keptFile(), `{"/other":"h.x/o/theirs"}`)
	keys(dirs, time.Minute)
	idle(t)
	if got := written(t); got["/other"] != "h.x/o/theirs" || got[dirs[0]] == "" {
		t.Fatalf("on disk: %v", got)
	}
}
