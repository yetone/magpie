//go:build !darwin

package filememo

import (
	"context"
	"log"
	"path/filepath"

	"github.com/fsnotify/fsnotify"
)

// watcher tells of changes to the followed files of its folders.
type watcher struct {
	*fsnotify.Watcher
	ours map[string]bool
	seen func(string) // a followed file changed
	tell func()       // after a change, or the watch lost
}

// watchAdd adds a folder to a watcher (a test's stands in).
var watchAdd = (*fsnotify.Watcher).Add

// watchDirs is a watcher of dirs telling of ours, or the folder it
// couldn't watch ("" for none: no watcher) and why.
func watchDirs(dirs, ours map[string]bool, seen func(string), tell func()) (*watcher, string, error) {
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
	return &watcher{Watcher: w, ours: ours, seen: seen, tell: tell}, "", nil
}

// run has each change to a followed file seen at once, until ctx ends or
// the watch can't go on.
func (w *watcher) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			if p := filepath.Clean(e.Name); w.ours[p] {
				w.seen(p)
				w.tell()
			}
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			// a change may be lost (the queue overflowed): looked for at
			// once, and every few seconds again from here
			log.Printf("filememo: watching for changes: %v", err)
			w.tell()
			return
		}
	}
}
