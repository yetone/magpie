package filememo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The watch holds a descriptor for each folder and each followed file
// alone, not for every file beside them: fsnotify's kqueue watcher opened
// all of ~/.config/magpie's hundred-odd files and listed and lstat'd them
// all again on each write to any of them.
func TestWatchOpensOnlyWhatItFollows(t *testing.T) {
	dir := t.TempDir()
	for i := range 100 {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("other-%03d.json", i)), []byte("{}"), 0o600)
	}
	settings, made := filepath.Join(dir, "settings.json"), filepath.Join(dir, "plugins.yml")
	os.WriteFile(settings, []byte("{}"), 0o600)
	// names only: os.ReadDir lstats each entry, and on CI's macOS a
	// descriptor /dev/fd lists can't be stat'd there ("fstatat /dev/fd:
	// bad file descriptor")
	open := func() int {
		d, err := os.Open("/dev/fd")
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		names, err := d.Readdirnames(-1)
		if err != nil {
			t.Fatal(err)
		}
		return len(names)
	}
	before := open()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Watch(ctx, settings, made); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); OthersEvery() != othersWatched; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the watch never started")
		}
	}
	// the kqueue, the folder and settings.json
	if n := open() - before; n > 3 {
		t.Fatalf("the watch holds %d descriptors more, want 3 at most: it opened the files beside the followed ones", n)
	}
	// a followed file removed and made again is still followed
	woken := func(name string, write func()) {
		t.Helper()
		w := Written()
		write()
		select {
		case <-w:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s woke nothing", name)
		}
	}
	woken("a followed file removed", func() { os.Remove(settings) })
	woken("a followed file made again", func() { os.WriteFile(settings, []byte(`{"a":1}`), 0o600) })
	woken("the file made again, written in place", func() {
		f, _ := os.OpenFile(settings, os.O_WRONLY|os.O_APPEND, 0)
		f.WriteString(" ")
		f.Close()
	})
	if n := open() - before; n > 4 {
		t.Fatalf("the watch holds %d descriptors more after its files came and went, want 4 at most", n)
	}
	cancel()
	<-done
	if n := open() - before; n != 0 {
		t.Fatalf("%d descriptors left open after the watch ended", n)
	}
}
