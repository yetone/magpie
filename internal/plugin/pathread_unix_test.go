//go:build !windows

package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// heldFolder makes a plugin folder of the user's own whose package.json
// is a FIFO no one writes: opening it blocks, as an open() under a folder
// macOS hasn't let magpie into does (lzyleo on Discord). free hands the
// blocked open contents, through a second name for the FIFO, and leaves
// a package.json of body in its place first, so a read after it answers
// at once. The test ends with free run, so no open outlives it.
func heldFolder(t *testing.T, body string) (dir string, free func()) {
	t.Helper()
	dir = t.TempDir()
	return dir, holdPackage(t, dir, body)
}

// holdPackage puts heldFolder's FIFO at dir's package.json, which isn't
// there yet, and gives its free.
func holdPackage(t *testing.T, dir, body string) (free func()) {
	t.Helper()
	pj := filepath.Join(dir, "package.json")
	if err := syscall.Mkfifo(pj, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := os.Link(pj, fifo); err != nil {
		t.Fatal(err)
	}
	done := false
	free = func() {
		if done {
			return
		}
		done = true
		tmp := filepath.Join(dir, "package.json.tmp")
		if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
			t.Error(err)
		}
		if err := os.Rename(tmp, pj); err != nil {
			t.Error(err)
		}
		// O_NONBLOCK: with no reader blocked it fails at once (ENXIO)
		// rather than wait for one
		f, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			f.WriteString(body)
			f.Close()
		}
	}
	t.Cleanup(free)
	return free
}

// returns runs f and fails the test when it hasn't returned in a minute:
// on a read that blocks for ever it never would.
func returns(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatalf("%s didn't return: it waits on a read of the plugin that doesn't come back", what)
	}
}

func setPathWait(t *testing.T, d time.Duration) {
	t.Cleanup(PathWaitForTest(d))
}

// letGo is free, and the plugin's next read waited for as long as it takes:
// the short wait a test holds a read with is for the held read only. A busy
// machine took longer than it over one that wasn't held (#12138).
func letGo(t *testing.T, free func()) {
	setPathWait(t, time.Minute)
	free()
}

// A read slower than a second is waited for in a test binary, whose machine
// may be running other suites; the user's magpie gives up after a second.
func TestSlowPathPluginReadIsWaitedForInATest(t *testing.T) {
	dir, free := heldFolder(t, `{"name":"slow"}`)
	time.AfterFunc(1300*time.Millisecond, free)
	if b, err := readAt(dir, filepath.Join(dir, "package.json")); err != nil || string(b) != `{"name":"slow"}` {
		t.Fatalf("a read that took 1.3s: %q, %v", b, err)
	}
	t.Setenv(testSandbox, "")
	if d := waitForPath(); d != time.Second {
		t.Fatalf("the user's magpie waits %v for a plugin's read, want 1s", d)
	}
}

// A path plugin whose package.json can't be opened is answered as unknown
// after pathWait, by every reader of it, with one read of it under way
// however often it is asked; once the read comes back, its answer is
// what the plugin has.
func TestPathPluginReadThatHangs(t *testing.T) {
	body := `{"magpie":{"middleware":"./x.middleware.js"}}`
	dir, free := heldFolder(t, body)
	if err := os.WriteFile(filepath.Join(dir, "x.middleware.js"), []byte("export default {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// the read that sticks is under way before the short wait is set, which
	// a busy machine can outlast over one that isn't held
	first := make(chan error, 1)
	go func() {
		_, err := readAt(dir, filepath.Join(dir, "package.json"))
		first <- err
	}()
	returns(t, "the first read's start", func() {
		for {
			pathGates.Lock()
			g := pathGates.m[dir]
			pathGates.Unlock()
			if g != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	})
	setPathWait(t, 50*time.Millisecond)
	for range 3 {
		returns(t, "Middleware", func() {
			if f, _ := Middleware(dir); f != "" {
				t.Errorf("Middleware of a plugin that can't be read: %q", f)
			}
		})
		returns(t, "InMagpieOnly", func() { InMagpieOnly(dir) })
		returns(t, "Window", func() { Window(dir) })
		returns(t, "PrivacyModels", func() { PrivacyModels(dir) })
		returns(t, "Agent", func() { Agent(dir) })
		returns(t, "IsPi", func() { IsPi(dir) })
		returns(t, "Version", func() { Version(dir) })
		returns(t, "PackageName", func() { PackageName(dir) })
		returns(t, "InstalledName", func() { InstalledName(dir) })
	}
	if _, err := readAt(dir, filepath.Join(dir, "package.json")); !errors.Is(err, ErrPathHeld) {
		t.Fatalf("a held read with no answer before: %v, want ErrPathHeld", err)
	}
	if Held(dir) == "" {
		t.Fatal("Held says nothing of a plugin whose read hasn't come back")
	}
	pathGates.Lock()
	g := pathGates.m[dir]
	reads, busy := g.reads, g.busy
	pathGates.Unlock()
	if reads != 1 {
		t.Fatalf("%d reads started, want 1: a stuck read is one goroutine a plugin", reads)
	}
	// the host leaves a held plugin out, and starts again with it once
	// it can be read: its stamp says held until then
	if err := os.MkdirAll(filepath.Dir(listPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listPath(), []byte(`{"plugins":[{"spec":"`+dir+`"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(listPath()) })
	stamp := func() string {
		pathsSeen.Lock()
		pathsSeen.at = time.Time{}
		pathsSeen.Unlock()
		return pathsStamp()
	}
	if s := stamp(); !strings.Contains(s, dir+"\x00held") {
		t.Fatalf("a held plugin's stamp: %q", s)
	}
	letGo(t, free)
	select {
	case <-busy:
	case <-time.After(time.Minute):
		t.Fatal("the read didn't come back once the FIFO was written")
	}
	if err := <-first; err != nil && !errors.Is(err, ErrPathHeld) {
		t.Fatalf("the read that stuck: %v", err)
	}
	if why := Held(dir); why != "" {
		t.Fatalf("Held after the read came back: %q", why)
	}
	if f, _ := Middleware(dir); f != filepath.Join(dir, "x.middleware.js") {
		t.Fatalf("Middleware once it can be read: %q", f)
	}
	if s := stamp(); strings.Contains(s, "\x00held") {
		t.Fatalf("the stamp once it can be read: %q", s)
	}
}

// A plugin in magpie's own folder is read as before, never through the
// gate.
func TestOwnFolderNotGated(t *testing.T) {
	setPathWait(t, 50*time.Millisecond)
	dir := filepath.Join(Dir(), "node_modules", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"x","version":"1.2.3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ownPath(dir) {
		t.Fatalf("%s counts as the user's own", dir)
	}
	if v := Version("x"); v != "1.2.3" {
		t.Fatalf("Version: %q", v)
	}
	pathGates.Lock()
	_, gated := pathGates.m[dir]
	pathGates.Unlock()
	if gated {
		t.Fatal("a plugin in magpie's folder went through the gate")
	}
}

// What a held plugin's row and log say: on a Mac, under Documents, how
// to let magpie in; anywhere else, to check the disk.
func TestHeldWhy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got := heldWhy(filepath.Join(home, "Documents", "p"))
	if runtime.GOOS == "darwin" {
		if !strings.Contains(got, "Files & Folders") || !strings.Contains(got, "Documents") {
			t.Fatalf("under Documents on a Mac: %q", got)
		}
	}
	if other := heldWhy("/srv/p"); strings.Contains(other, "Files & Folders") {
		t.Fatalf("outside the folders macOS asks about: %q", other)
	}
}

// A plugin of the user's own whose folder can't be read as the host starts
// is left out of it, and its provider's requests are sent nowhere (#11746).
func TestHeldPluginIsSentNothing(t *testing.T) {
	dir, asked, send := placedPlugin(t, true)
	setPathWait(t, 50*time.Millisecond)
	if err := os.Remove(filepath.Join(dir, "package.json")); err != nil {
		t.Fatal(err)
	}
	free := holdPackage(t, dir, placedPackage)
	Restart()
	b, err := send()
	sentNothing(t, asked)
	var gone *NotLoadedError
	if !errors.As(err, &gone) || gone.Why == "" {
		t.Fatalf("a plugin that can't be read: %q, %v, want a *NotLoadedError with why", b, err)
	}
	letGo(t, free)
	Restart()
	if b, err := send(); err != nil || b != "from the plugin" {
		t.Fatalf("the plugin read again: %q, %v", b, err)
	}
	sentNothing(t, asked)
}
