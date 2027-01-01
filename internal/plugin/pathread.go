package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A plugin added by its path is a folder or file of the user's own, and
// reading it can hang. macOS holds an open() under Documents, Desktop or
// Downloads for a process it can't ask the user about (one launchd or an
// update's relaunch started): about 5s, then EINTR, which Go's open tries
// again for ever. A share that went away holds a read the same way. magpie
// read such a plugin's package.json while it started, before the gateway
// (pluginrt.Refresh, the middleware built-in's InUse), and never got past
// it (lzyleo on Discord, 0.1.5437).
//
// So magpie reads a path plugin's files through onPath: one read at a
// time per plugin, waited for at most pathWait. One that hasn't come back
// by then goes on in the background, since an open() can't be called off,
// and the caller gets the answer that plugin's same read last gave. Until
// it comes back nothing waits on that plugin again, and no other read of
// it starts: a stuck read stays one goroutine a plugin, however often the
// plugin is asked about. A plugin in magpie's own folder (npm, git) is
// read as before.

// pathWait is how long a read of a path plugin is waited for, a second
// unless a test of the wait sets it, which it may while a host loads.
var pathWait atomic.Int64

// waitForPath is pathWait as it is now. A test binary waits far longer: its
// plugins are the repo's own, and a machine busy with other suites took over
// a second to read one, so a sign-in test found no plugin (#3100's
// TestSignInDoneOnceTheAccountIsBack, TestPluginSignInGoesThroughItsProxy).
func waitForPath() time.Duration {
	switch {
	case pathWait.Load() > 0:
		return time.Duration(pathWait.Load())
	case os.Getenv(testSandbox) != "":
		return time.Minute
	}
	return time.Second
}

// PathWaitForTest has a path plugin's read waited for d.
func PathWaitForTest(d time.Duration) (restore func()) {
	was := pathWait.Swap(int64(d))
	return func() { pathWait.Store(was) }
}

// ErrPathHeld is a path plugin's read that hasn't come back, with no
// answer from before to give: what the plugin has is unknown.
var ErrPathHeld = errors.New("its files can't be read now")

type pathGate struct {
	busy    chan struct{} // closed when the read under way comes back; nil with none
	started time.Time
	told    bool              // the hold is logged
	reads   int               // reads started, for the tests
	last    map[string]answer // each read's last answer, by key
}

type answer struct {
	v   any
	err error
}

var pathGates = struct {
	sync.Mutex
	m map[string]*pathGate
}{m: map[string]*pathGate{}}

// ownPath is whether target is a plugin of the user's own: outside
// magpie's plugins folder.
func ownPath(target string) bool { return !within(Dir(), target) }

// onPath runs read, a read of the plugin at target that key names, as the
// comment above says.
func onPath[T any](target, key string, read func() (T, error)) (T, error) {
	if !ownPath(target) {
		return read()
	}
	pathGates.Lock()
	g := pathGates.m[target]
	if g == nil {
		g = &pathGate{last: map[string]answer{}}
		pathGates.m[target] = g
	}
	for {
		if g.busy == nil {
			return startRead(g, target, key, read)
		}
		busy, left := g.busy, waitForPath()-time.Since(g.started)
		if left <= 0 {
			defer pathGates.Unlock()
			return lastAnswer[T](g, target, key)
		}
		pathGates.Unlock()
		t := time.NewTimer(left)
		select {
		case <-busy:
		case <-t.C:
		}
		t.Stop()
		pathGates.Lock()
	}
}

// startRead begins read on a goroutine of its own and waits for it at
// most pathWait. Called with pathGates held, which it lets go of.
func startRead[T any](g *pathGate, target, key string, read func() (T, error)) (T, error) {
	done := make(chan struct{})
	g.busy, g.started = done, time.Now()
	g.reads++
	var v T
	var err error
	go func() {
		v, err = read()
		pathGates.Lock()
		if key != "" {
			g.last[key] = answer{v, err}
		}
		g.busy = nil
		if g.told {
			g.told = false
			log.Printf("plugin %s can be read again", target)
		}
		close(done)
		pathGates.Unlock()
	}()
	pathGates.Unlock()
	t := time.NewTimer(waitForPath())
	defer t.Stop()
	select {
	case <-done:
		return v, err
	case <-t.C:
	}
	pathGates.Lock()
	defer pathGates.Unlock()
	if g.busy != done { // back since the timer fired
		return v, err
	}
	return lastAnswer[T](g, target, key)
}

// lastAnswer is key's last answer while a read of target hasn't come back.
// Called with pathGates held.
func lastAnswer[T any](g *pathGate, target, key string) (T, error) {
	if !g.told {
		g.told = true
		log.Printf("plugin %s: %s", target, heldWhy(target))
	}
	if a, ok := g.last[key]; key != "" && ok {
		v, _ := a.v.(T)
		return v, a.err
	}
	var zero T
	return zero, fmt.Errorf("%s: %w", target, ErrPathHeld)
}

// Held says why the plugin at target can't be read now, "" when it can (or
// nothing has tried): a read of it has been under way longer than magpie
// waits for one.
func Held(target string) string {
	pathGates.Lock()
	defer pathGates.Unlock()
	g := pathGates.m[target]
	if g == nil || g.busy == nil || time.Since(g.started) < waitForPath() {
		return ""
	}
	return heldWhy(target)
}

// heldWhy is what the user can do about a read of target that doesn't
// come back: on a Mac, in a folder macOS asks about, give magpie the
// folder or move the plugin out of it.
func heldWhy(target string) string {
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			for _, f := range []struct{ dir, name string }{
				{"Desktop", "Desktop"}, {"Documents", "Documents"}, {"Downloads", "Downloads"},
				{filepath.Join("Library", "Mobile Documents"), "iCloud Drive"},
			} {
				if within(filepath.Join(home, f.dir), target) {
					return fmt.Sprintf("macOS hasn't let magpie read this plugin, which is in your %s folder: allow magpie in System Settings › Privacy & Security › Files & Folders (or Full Disk Access), or move the plugin out of %s", f.name, f.name)
				}
			}
		}
		if within("/Volumes", target) {
			return "reading this plugin hasn't come back: allow magpie its volume in System Settings › Privacy & Security › Files & Folders, or check the disk is still there"
		}
	}
	return "reading this plugin hasn't come back: check its disk or share is still there, or move the plugin to a local folder"
}

// within is whether path is dir or under it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// statAt is os.Stat of path, a file of the plugin at target, through
// onPath.
func statAt(target, path string) (fs.FileInfo, error) {
	return onPath(target, "stat:"+path, func() (fs.FileInfo, error) { return os.Stat(path) })
}

// readAt is os.ReadFile of path, a file of the plugin at target, through
// onPath.
func readAt(target, path string) ([]byte, error) {
	return onPath(target, "read:"+path, func() ([]byte, error) { return os.ReadFile(path) })
}

// StatAt is os.Stat of path, a file of the plugin at target, never held
// up by a plugin of the user's own whose read doesn't come back.
func StatAt(target, path string) (fs.FileInfo, error) { return statAt(target, path) }

// OnPath runs read, which reads the files of the plugin at target, as
// magpie reads a plugin of the user's own: waited for at most pathWait,
// one at a time, with key's last answer while one hasn't come back.
func OnPath[T any](target, key string, read func() (T, error)) (T, error) {
	return onPath(target, key, read)
}

func OnPathFresh[T any](target string, read func() (T, error)) (T, error) {
	return onPath(target, "", read)
}
