package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A vendor is given 30 seconds to answer a renewal (WorkBuddy's plugin's
// limit): a host stopped in the middle of one waits longer than that, or
// the answer is lost with the host and the old refresh token is spent.
func TestStopOutlastsARenewal(t *testing.T) {
	if stopRenewing <= 30*time.Second {
		t.Fatalf("a stopped host is given %v to finish a renewal, a plugin gives the vendor 30s", stopRenewing)
	}
	if stopWait > 2*time.Second {
		t.Fatalf("a host with nothing to save is given %v", stopWait)
	}
}

// heldLock writes the renewal lock of the account at key as another host on
// this machine holding it does, and gives what lets it go.
func heldLock(t *testing.T, key string) func() {
	t.Helper()
	sum := sha256.Sum256([]byte(key))
	p := AuthPath() + ".renew-" + hex.EncodeToString(sum[:])[:16] + ".lock"
	// the test's own pid: alive, and asked after since no host is named
	if err := os.WriteFile(p, fmt.Appendf(nil, `{"pid":%d,"at":%d,"n":"held"}`, os.Getpid(), time.Now().UnixMilli()), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() { os.Remove(p) }
}

// waitingRenewal is a host in which a renewal through magpie waits for the
// account's lock, held elsewhere; log is where a renewal begun is written.
func waitingRenewal(t *testing.T) (h *host, log string, release func()) {
	t.Helper()
	sandbox(t)
	t.Setenv("FAKE_BASE", "http://127.0.0.1:1/v1")
	log = filepath.Join(t.TempDir(), "renewals")
	t.Setenv("RENEW_LOG", log)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/renew/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Minute).UnixMilli()
	key, err := Import(ctx, "renewco", map[string]any{"type": "oauth", "refresh": "r-ok", "access": "old", "expires": soon, "accountId": "me@renew"})
	if err != nil {
		t.Fatal(err)
	}
	if h, err = get(ctx); err != nil {
		t.Fatal(err)
	}
	release = heldLock(t, key)
	t.Cleanup(release)
	callCtx, giveUp := context.WithCancel(ctx)
	called := make(chan error, 1)
	go func() {
		called <- h.call(callCtx, "load", map[string]any{"provider": "renewco", "account": key}, nil)
	}()
	// nothing says a renewal waits for its lock: it does once a renewal
	// that can't have it would long have begun
	time.Sleep(time.Second)
	giveUp()
	<-called
	if b := readFile(log); b != "" {
		t.Fatalf("a renewal began while another host held the lock: %q", b)
	}
	return h, log, release
}

func readFile(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

// A renewal that only waits for its turn has asked the vendor nothing and
// has nothing to save: a stop doesn't wait for it.
func TestStopDoesNotWaitForARenewalNotBegun(t *testing.T) {
	h, log, _ := waitingRenewal(t)
	start := time.Now()
	h.stop()
	<-h.dead
	if d := time.Since(start); d > stopWait+3*time.Second {
		t.Fatalf("stopping took %v with nothing to save", d)
	}
	if b := readFile(log); b != "" {
		t.Fatalf("renewed while being stopped: %q", b)
	}
}

// A host being stopped begins no renewal: one begun near the end of the
// time a stop allows would be cut off with the old token spent.
func TestStoppedHostBeginsNoRenewal(t *testing.T) {
	was := stopWait
	stopWait = 30 * time.Second
	defer func() { stopWait = was }()
	h, log, release := waitingRenewal(t)
	stopped := make(chan struct{})
	go func() { h.stop(); close(stopped) }()
	time.Sleep(2 * time.Second) // the host has read that its stdin closed
	release()
	select {
	case <-h.dead:
	case <-time.After(20 * time.Second):
		t.Error("the host didn't leave once the lock was let go")
	}
	h.kill()
	<-stopped
	if b := readFile(log); b != "" {
		t.Fatalf("began a renewal while being stopped: %q", b)
	}
}

// A magpie that quits gives up on the requests under way, and each tells the
// host so after its input was closed. That failed write had the host taken
// for gone: the stop returned at once in the middle of a renewal, and magpie
// ended (and on Windows the host with it) before the new token was saved.
func TestStopWaitsForARenewalWhoseRequestIsGivenUp(t *testing.T) {
	sandbox(t)
	v := newFamilyVendor(t)
	v.hold = make(chan struct{})
	release := sync.OnceFunc(func() { close(v.hold) })
	t.Cleanup(release)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)
	h, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	callCtx, giveUp := context.WithCancel(ctx)
	defer giveUp()
	sent := make(chan error, 1)
	go func() { sent <- inbandSend(callCtx, key) }()
	<-v.arrived // the vendor has spent r1
	for h.renewing.Load() == 0 {
		if ctx.Err() != nil {
			t.Fatal("magpie never heard the host is renewing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopped := make(chan struct{})
	go func() { h.stop(); close(stopped) }()
	for !h.isStopping() {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // its input is closed
	giveUp()
	<-sent
	select {
	case <-stopped:
		t.Error("the stop returned in the middle of the renewal")
	case <-time.After(stopWait + time.Second):
	}
	release()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("the stop never returned")
	}
	if a := raceStored(key); a["refresh"] != "r2" || a["access"] != "a-r2" {
		t.Fatalf("kept %v: the renewed token was lost with the host", a)
	}
}

// systemd stopping a magpie service sends SIGTERM to every process of the
// service, the plugin host among them. The host ended there and then: a
// sign-in being renewed was lost, its refresh token spent.
func TestHostToldToEndSavesARenewalFirst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGTERM to send on Windows")
	}
	sandbox(t)
	v := newFamilyVendor(t)
	v.hold = make(chan struct{})
	release := sync.OnceFunc(func() { close(v.hold) })
	t.Cleanup(release)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)
	h, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sent := make(chan error, 1)
	go func() { sent <- inbandSend(ctx, key) }()
	<-v.arrived // the vendor has spent r1
	if err := h.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.dead:
		t.Error("the host ended in the middle of the renewal")
	case <-time.After(time.Second):
	}
	release()
	select {
	case <-h.dead:
	case <-ctx.Done():
		t.Fatal("the host told to end never did")
	}
	<-sent
	if a := raceStored(key); a["refresh"] != "r2" || a["access"] != "a-r2" {
		t.Fatalf("kept %v: the renewed token was lost with the host", a)
	}
}

// With no sign-in being renewed, a host told to end does at once.
func TestIdleHostToldToEndEnds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGTERM to send on Windows")
	}
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	h, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.dead:
	case <-time.After(20 * time.Second):
		t.Fatal("the host told to end never did")
	}
}
