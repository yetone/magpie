package filememo

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
)

// OthersEvery is how often a loop that follows magpie's files (Written)
// looks for what another process (the CLI, a second magpie) wrote: every
// few seconds, or, while Watch is told of their changes, only now and then
// for one it missed (#3185: the looks woke an idle magpie on each beat,
// a dozen times every five seconds).
func OthersEvery() time.Duration {
	if watching.Load() {
		return othersWatched
	}
	return othersPolled
}

const (
	othersPolled  = 5 * time.Second
	othersWatched = time.Minute
)

// watching is whether a Watch is told of the files' changes.
var watching atomic.Bool

// watchAdd adds a folder to a watcher (a test's stands in).
var watchAdd = (*fsnotify.Watcher).Add

// A folder's watch is tried again watchTries times, watchRetry apart,
// while it fails on a file gone: on macOS (kqueue) adding a folder lists
// its files and opens each, so one removed between the two fails the
// whole add. The magpie handing over to a new one removes handover.json
// as the new one starts, and its watch gave up on that file
// (AlanWu-lab, plugins#1887).
const (
	watchTries = 5
	watchRetry = 200 * time.Millisecond
)

// Watch has a change another process makes to one of paths seen at once,
// as a write of magpie's own is (Written), until ctx ends. Their folders
// are watched, not the files: a file written whole is a new one put in
// its place. Where the folders can't be watched, the loops go on looking
// every few seconds.
func Watch(ctx context.Context, paths ...string) {
	ours := map[string]bool{}
	dirs := map[string]bool{}
	for _, p := range paths {
		p = filepath.Clean(p)
		ours[p] = true
		dirs[filepath.Dir(p)] = true
	}
	var w *fsnotify.Watcher
	for try := 1; ; try++ {
		var d string
		var err error
		w, d, err = watchDirs(dirs)
		if err == nil {
			break
		}
		if d == "" {
			log.Printf("filememo: can't watch for changes: %v", err)
			return
		}
		if !errors.Is(err, fs.ErrNotExist) || try >= watchTries {
			log.Printf("filememo: can't watch %s for changes: %v", d, err)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(watchRetry):
		}
	}
	defer w.Close()
	// a write made before the folders were watched was told to nobody,
	// and a loop that waits from here looks again only every minute: the
	// loops waiting look once now (#8062)
	wake()
	watching.Store(true)
	defer watching.Store(false)
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			if p := filepath.Clean(e.Name); ours[p] {
				Look(p)
				wake()
			}
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			// a change may be lost (the queue overflowed): looked for at
			// once, and every few seconds again from here
			log.Printf("filememo: watching for changes: %v", err)
			wake()
			return
		}
	}
}

// watchDirs is a watcher of dirs, or the folder it couldn't watch ("" for
// none: no watcher) and why.
func watchDirs(dirs map[string]bool) (*fsnotify.Watcher, string, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, "", err
	}
	for d := range dirs {
		if err := watchAdd(w, d); err != nil {
			w.Close()
			return nil, d, err
		}
	}
	return w, "", nil
}
