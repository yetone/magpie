package filememo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"sync/atomic"
	"time"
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
	begun := false
	err := follow(ctx, paths, Look, wake, func() {
		// a write made before the folders were watched was told to
		// nobody, and a loop that waits from here looks again only every
		// minute: the loops waiting look once now (#8062)
		wake()
		watching.Store(true)
		begun = true
	})
	if begun {
		watching.Store(false)
	}
	if err != nil {
		log.Printf("filememo: %v", err)
	}
}

// Follow calls changed at once when another process changes one of paths
// (written whole, in place, made or removed), until ctx ends, for a loop
// that keeps another app's files: dsh's patch lists, which its Models
// page writes. Nothing it follows wakes the loops waiting on Written.
// changed is called too when the watch can't go on, for the caller to
// look, and Follow returns then; it returns at once, with why, when the
// folders can't be watched. A caller still looks by itself now and then:
// a change can be lost (the queue overflowed).
func Follow(ctx context.Context, changed func(), paths ...string) error {
	return follow(ctx, paths, func(string) {}, changed, func() {})
}

// follow watches the folders of paths, telling seen of each followed
// file that changed and then tell, from once begun has been called until
// ctx ends or the watch can't go on.
func follow(ctx context.Context, paths []string, seen func(string), tell, begun func()) error {
	ours := map[string]bool{}
	dirs := map[string]bool{}
	for _, p := range paths {
		p = filepath.Clean(p)
		ours[p] = true
		dirs[filepath.Dir(p)] = true
	}
	var w *watcher
	for try := 1; ; try++ {
		var d string
		var err error
		w, d, err = watchDirs(dirs, ours, seen, tell)
		if err == nil {
			break
		}
		if d == "" {
			return fmt.Errorf("can't watch for changes: %w", err)
		}
		if !errors.Is(err, fs.ErrNotExist) || try >= watchTries {
			return fmt.Errorf("can't watch %s for changes: %w", d, err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(watchRetry):
		}
	}
	defer w.Close()
	begun()
	w.run(ctx)
	return nil
}
