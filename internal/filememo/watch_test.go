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

// What another process writes to a followed file wakes the loops waiting
// on Written at once, written whole (a new file put in its place), in
// place, or made where there was none; and while that holds the loops
// look for it themselves only now and then (#3185).
func TestWatchWakesOnOthersWrites(t *testing.T) {
	dir := t.TempDir()
	whole, inPlace, made := filepath.Join(dir, "settings.json"), filepath.Join(dir, "providers.json"), filepath.Join(dir, "plugins.yml")
	os.WriteFile(whole, []byte("{}"), 0o600)
	os.WriteFile(inPlace, []byte("{}"), 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Watch(ctx, whole, inPlace, made); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); OthersEvery() != othersWatched; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the watch never started")
		}
	}
	woken := func(name string, write func()) {
		t.Helper()
		w := Written()
		write()
		select {
		case <-w:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s written by another process woke nothing", name)
		}
	}
	woken("a file written whole", func() {
		tmp := whole + ".tmp"
		os.WriteFile(tmp, []byte(`{"a":1}`), 0o600)
		os.Rename(tmp, whole)
	})
	woken("a file written in place", func() {
		f, _ := os.OpenFile(inPlace, os.O_WRONLY|os.O_APPEND, 0)
		f.WriteString(" ")
		f.Close()
	})
	woken("a file made", func() { os.WriteFile(made, []byte("on: []"), 0o600) })
	cancel()
	<-done
	if OthersEvery() != othersPolled {
		t.Fatalf("with the watch ended the loops look every %v, want %v", OthersEvery(), othersPolled)
	}
}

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

// A write another process made before the folders were watched was told
// to nobody, and a loop waiting then looks again only every minute once
// the watch has begun (#8062: the gateway stayed on [::] after sharing
// was turned off by hand as it started). The loops waiting are woken as
// the watch begins.
func TestWatchWakesTheLoopsAsItBegins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte("{}"), 0o600)
	w := Written()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Watch(ctx, path); close(done) }()
	defer func() { cancel(); <-done }()
	select {
	case <-w:
	case <-time.After(10 * time.Second):
		t.Fatal("a loop waiting as the watch began wasn't woken: what was written before it was told to nobody")
	}
}
