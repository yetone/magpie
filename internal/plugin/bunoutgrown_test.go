package plugin

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// oldBun puts a Bun older than BunVersion where magpie keeps its own, as
// the magpie before an update that raised BunVersion left it.
func oldBun(t *testing.T) {
	t.Helper()
	exe := bunExeOf("1.0.0")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func openGate() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// addFake lists testdata's fake plugin, by its path: no Bun is needed.
func addFake(t *testing.T) {
	t.Helper()
	abs, err := filepath.Abs("testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add(context.Background(), abs); err != nil {
		t.Fatal(err)
	}
}

// magpie 0.1.7187 raised BunVersion from 1.4.2 to 1.5.0. Opening a page
// whose plugin runs a local service then started no host, since the only
// Bun here was the old one, and said nothing: the page went to a service
// that wasn't there. It gets the new Bun and starts the host.
func TestWarmReplacesAnOutgrownBun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the downloaded bun is a shell script")
	}
	real := testenv.Bun(t)
	bunHome(t, BunVersion, time.Now())
	asked := heldBunReleases(t, []byte("#!/bin/sh\nexec "+real+" \"$@\"\n"), openGate(), false)
	readyWait(t, 30*time.Second)
	addFake(t)
	oldBun(t)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := Warm(ctx); err != nil {
		t.Fatal(err)
	}
	if !Running() {
		t.Fatal("no host is up after Warm with only an outgrown Bun here")
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("Bun %s downloaded %d times, want once", BunVersion, n)
	}
}

// A page opened while the new Bun is still downloading, for longer than a
// call for the host waits (bunReadyWait), gets its host once Bun is here:
// nothing else starts it until the page is opened again.
func TestWarmWaitsOutASlowBunDownload(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the downloaded bun is a shell script")
	}
	real := testenv.Bun(t)
	bunHome(t, BunVersion, time.Now())
	gate := make(chan struct{})
	asked := heldBunReleases(t, []byte("#!/bin/sh\nexec "+real+" \"$@\"\n"), gate, false)
	readyWait(t, 50*time.Millisecond)
	addFake(t)
	oldBun(t)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	warmed := make(chan error, 1)
	go func() { warmed <- Warm(ctx) }()
	waitWithin(t, "Bun's download", 30*time.Second, func() bool { return asked.Load() == 1 })
	select {
	case err := <-warmed:
		t.Errorf("Warm ended while Bun was downloading: %v", err)
		warmed <- err
	case <-time.After(500 * time.Millisecond): // ten times bunReadyWait
	}
	close(gate)
	if err := <-warmed; err != nil {
		t.Fatal(err)
	}
	if !Running() {
		t.Fatal("no host is up after Bun's download ended")
	}
}

// Where magpie never had a Bun, opening a page downloads none, as before.
func TestWarmDownloadsNoFirstBun(t *testing.T) {
	bunHome(t, BunVersion, time.Now())
	asked := heldBunReleases(t, []byte("bun"), openGate(), false)
	addFake(t)
	if err := Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := asked.Load(); n != 0 || Running() {
		t.Fatalf("Warm with no Bun here downloaded one %d times, host up: %v", n, Running())
	}
}

// The new Bun is there soon after magpie starts, without a page opened or
// the two minutes KeepBunUpdated waits to look for a release: everything
// that asks HasBun before it goes to the plugins works again.
func TestKeepBunUpdatedReplacesAnOutgrownBun(t *testing.T) {
	bunHome(t, BunVersion, time.Now())
	asked := heldBunReleases(t, []byte("bun"), openGate(), false)

	// neither with no plugin to run on it, nor where there was no Bun
	oldBun(t)
	replaceOutgrownBun(context.Background())
	if err := os.RemoveAll(bunRoot()); err != nil {
		t.Fatal(err)
	}
	addFake(t)
	replaceOutgrownBun(context.Background())
	if n := asked.Load(); n != 0 {
		t.Fatalf("Bun downloaded %d times with nothing to replace", n)
	}

	oldBun(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); KeepBunUpdated(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitWithin(t, "Bun "+BunVersion+" after magpie started with only an outgrown one", 30*time.Second, HasBun)
	if n := asked.Load(); n != 1 {
		t.Fatalf("Bun downloaded %d times, want once", n)
	}
}
