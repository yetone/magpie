//go:build !darwin

package filememo

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

// AlanWu-lab (plugins#1887): right after a rolling update the new magpie
// logged `filememo: can't watch ~/.config/magpie for changes:
// "~/.config/magpie/handover.json": lstat … no such file or directory`
// and looked every few seconds from then on. kqueue lists a folder's
// files as it is added and lstats each; the magpie handing over removed
// handover.json between the two. A file gone so is tried again, and the
// watch starts.
func TestWatchStartsPastAFileGoneAsItIsAdded(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	os.WriteFile(settings, []byte("{}"), 0o600)
	gone := 0
	old := watchAdd
	watchAdd = func(w *fsnotify.Watcher, d string) error {
		if gone < 2 {
			gone++
			// fsnotify's kqueue watchDirectoryFiles, word for word
			path := filepath.Join(d, "handover.json")
			return fmt.Errorf("%q: %w", path, &fs.PathError{Op: "lstat", Path: path, Err: syscall.ENOENT})
		}
		return old(w, d)
	}
	t.Cleanup(func() { watchAdd = old })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Watch(ctx, settings); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); OthersEvery() != othersWatched; time.Sleep(5 * time.Millisecond) {
		select {
		case <-done:
			t.Fatal("the watch gave up on a file gone as its folder was added")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the watch never started")
		}
	}
	w := Written()
	os.WriteFile(settings, []byte(`{"a":1}`), 0o600)
	select {
	case <-w:
	case <-time.After(10 * time.Second):
		t.Fatal("a write after the watch started woke nothing")
	}
}
