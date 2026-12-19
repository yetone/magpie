package filememo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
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

// Follow tells its own caller of another process's write to a file it
// follows (dsh's Models page saving a patch list), and nobody else: the
// loops waiting on Written are not woken by another app's files, and
// magpie's own files are not taken as watched by it.
func TestFollowTellsItsCallerAlone(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "cordis.patch.yml"), filepath.Join(dir, "settings.yaml")
	os.WriteFile(path, []byte("[]\n"), 0o644)
	told := make(chan struct{}, 8)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Follow(ctx, func() { told <- struct{}{} }, path) }()
	defer func() { cancel(); <-done }()
	w := Written()
	// a write made before the folder is watched is told to nobody: one
	// still untold a moment on is made again
	deadline := time.Now().Add(10 * time.Second)
	for wrote := false; !wrote; {
		os.WriteFile(path, []byte("- id: llm-pi-ai\n"), 0o644)
		select {
		case <-told:
			wrote = true
		case <-time.After(200 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("a write to a followed file was told to nobody")
			}
		}
	}
	if OthersEvery() != othersPolled {
		t.Fatalf("Follow took magpie's files as watched: they are looked at every %v", OthersEvery())
	}
	select {
	case <-w:
		t.Fatal("Follow woke the loops waiting on magpie's own files")
	default:
	}
	// wait until any second notice of path's write above (on macOS kqueue,
	// open(O_TRUNC) and write can deliver two events, or a second loop write
	// can land late) has settled, instead of draining once (#10775)
	settle := time.NewTimer(150 * time.Millisecond)
	for quiet := false; !quiet; {
		select {
		case <-told:
			if !settle.Stop() {
				select {
				case <-settle.C:
				default:
				}
			}
			settle.Reset(150 * time.Millisecond)
		case <-settle.C:
			quiet = true
		}
	}
	// a file of the folder it doesn't follow is not told
	os.WriteFile(other, []byte("x: 1\n"), 0o644)
	os.WriteFile(path+".tmp", []byte("x"), 0o644)
	select {
	case <-told:
		t.Fatal("a file Follow doesn't follow was told")
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Follow ended with %v", err)
	}
	done <- nil
}

// follow's seen callback reports only the followed file, even when
// unfollowed files in the same folder are written between two followed
// writes (#10775).
func TestFollowSeenNamesFollowedAlone(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "cordis.patch.yml"), filepath.Join(dir, "settings.yaml")
	os.WriteFile(path, []byte("[]\n"), 0o644)
	seen := make(chan string, 16)
	begun := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- follow(ctx, []string{path}, func(p string) { seen <- p }, func() {}, func() { close(begun) })
	}()
	defer func() { cancel(); <-done }()
	select {
	case <-begun:
	case <-time.After(10 * time.Second):
		t.Fatal("follow never began")
	}
	os.WriteFile(other, []byte("x: 1\n"), 0o644)
	os.WriteFile(path+".tmp", []byte("x"), 0o644)
	os.WriteFile(path, []byte("- id: llm-pi-ai\n"), 0o644)
	select {
	case p := <-seen:
		if p != path {
			t.Fatalf("follow reported unfollowed file %q, want %q", p, path)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("follow never saw the followed file")
	}
	for {
		select {
		case p := <-seen:
			if p != path {
				t.Fatalf("follow reported unfollowed file %q, want %q", p, path)
			}
		case <-time.After(150 * time.Millisecond):
			cancel()
			if err := <-done; err != nil {
				t.Fatalf("follow ended with %v", err)
			}
			done <- nil
			return
		}
	}
}
