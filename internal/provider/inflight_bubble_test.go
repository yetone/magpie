package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// Work in flight that the whole process shares, begun inside a test's
// synctest bubble and waited on from outside it, as #8086's held build
// was: each of these made a channel when it began, and a caller outside
// the bubble waiting on it was a fatal error, "select on synctest
// channel from outside bubble", that took the test binary down (#8090).
// Each now goes through inFlight. outside runs once the bubble's work is
// under way (under), and release then lets that work end.
func acrossABubble(t *testing.T, under func() bool, inside, outside func(), release func()) {
	t.Helper()
	out := make(chan struct{})
	go func() {
		defer close(out)
		defer release()
		for deadline := time.Now().Add(10 * time.Second); !under(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				return
			}
		}
		outside()
	}()
	synctest.Test(t, func(t *testing.T) { inside() })
	select {
	case <-out:
	case <-time.After(30 * time.Second):
		t.Fatal("the caller outside the bubble never had its answer")
	}
}

// The Copilot CLI's sign-in in WSL: the gui's bubbled
// TestGatewayModeStatsNameTheGatewaySessions starts this read in its
// bubble, through the accounts. A caller outside it answers what was read
// before (nothing here) once copilotWSLWait from the read's start has
// gone, which on the bubble's clock is long ago.
func TestCopilotWSLReadInABubbleWaitedOutside(t *testing.T) {
	home := signIn(t)
	os.Remove(filepath.Join(home, ".config", "github-copilot", "apps.json"))
	t.Setenv("COPILOT_HOME", filepath.Join(home, "no-copilot-here"))
	oldSecret, oldDirs := copilotCLISecret, CopilotWSLDirs
	copilotCLISecret = func(string) string { return "" }
	distro := filepath.Join(t.TempDir(), "home", "jia")
	os.MkdirAll(filepath.Join(distro, ".copilot"), 0o700)
	os.WriteFile(filepath.Join(distro, ".copilot", "config.json"), []byte(`{
  "lastLoggedInUser": {"host": "https://github.com", "login": "jia2"},
  "loggedInUsers": [{"host": "https://github.com", "login": "jia2"}],
  "copilotTokens": {"https://github.com:jia2": "gho_wsl"}
}`), 0o600)
	gate := make(chan struct{})
	var reading atomic.Bool
	CopilotWSLDirs = func() []string {
		reading.Store(true)
		<-gate
		return []string{filepath.Join(distro, ".copilot")}
	}
	copilotWSL.Lock()
	copilotWSL.at, copilotWSL.app, copilotWSL.ok = time.Time{}, copilotApp{}, false
	copilotWSL.Unlock()
	t.Cleanup(func() {
		for {
			copilotWSL.Lock()
			busy := copilotWSL.done != nil
			copilotWSL.Unlock()
			if !busy {
				break
			}
			time.Sleep(time.Millisecond)
		}
		copilotCLISecret, CopilotWSLDirs = oldSecret, oldDirs
		copilotWSL.Lock()
		copilotWSL.at = time.Time{}
		copilotWSL.Unlock()
	})
	var outsideOK atomic.Bool
	acrossABubble(t, reading.Load, func() {
		if app, ok := copilotCLILogin(); !ok || app.User != "jia2" {
			t.Errorf("the read in the bubble: %+v %v", app, ok)
		}
	}, func() {
		_, ok := copilotCLILogin()
		outsideOK.Store(ok)
	}, func() { close(gate) })
	if outsideOK.Load() {
		t.Fatal("the caller outside was answered a sign-in the read hadn't given yet")
	}
}

// Codex's sign-in in the macOS keychain: one read at a time, which the
// others join. A reader outside the bubble whose read the bubble began is
// told magpie is waiting for the prompt, as any reader past keychainHold.
func TestCodexKeychainReadInABubbleWaitedOutside(t *testing.T) {
	home := signIn(t)
	k, account := codexInKeychain(t, home, "keyring")
	gate := make(chan struct{})
	k.gate = gate
	var outsideErr error
	acrossABubble(t, func() bool { finds, _ := k.counts(); return finds > 0 }, func() {
		if b, err := askCodexKeychain(account); err != nil || !strings.Contains(string(b), "agent_identity") {
			t.Errorf("the read in the bubble: %s %v", b, err)
		}
	}, func() {
		_, outsideErr = askCodexKeychain(account)
	}, func() { close(gate) })
	if !errors.Is(outsideErr, errKeychainWaiting) {
		t.Fatalf("the reader outside: %v; want told it waits for the prompt", outsideErr)
	}
	if finds, _ := k.counts(); finds != 1 {
		t.Fatalf("%d reads of the secret for one sign-in", finds)
	}
}

// `devin models list`: a caller with nothing known waits for the read
// under way, and one outside the bubble that began it takes what it read.
func TestDevinListInABubbleWaitedOutside(t *testing.T) {
	home := claudeHome(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	exe := filepath.Join(home, "devin")
	fakeDevin(t, exe)
	oldImages := devinImagesAt
	devinImagesAt = func(context.Context, string) map[string]bool { return nil }
	gate := filepath.Join(home, "gate")
	testenv.Program(t, exe, "#!/bin/sh\nwhile [ ! -e '"+gate+"' ]; do sleep 0.01; done\n"+
		`echo '{"families":[{"family_label":"SWE-2","family_uid":"swe-2","variants":[{"model_uid":"swe-2","label":"SWE-2"}]}]}'`+"\n")
	resetDevin := func() {
		for {
			devinFamiliesCache.Lock()
			busy := devinFamiliesCache.asking != nil
			if !busy {
				devinFamiliesCache.families, devinFamiliesCache.at = nil, time.Time{}
				devinFamiliesCache.failed, devinFamiliesCache.err = time.Time{}, nil
			}
			devinFamiliesCache.Unlock()
			if !busy {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	resetDevin()
	t.Cleanup(func() {
		os.WriteFile(gate, nil, 0o600)
		resetDevin()
		devinImagesAt = oldImages
	})
	// the caller outside waits in DevinFamilies' select, beside the
	// bubble's: the read ends only after both wait on it
	bothIn := func() bool {
		buf := make([]byte, 1<<20)
		n := 0
		for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			head, _, _ := strings.Cut(g, "\n")
			if strings.Contains(head, "select") && strings.Contains(g, "provider.DevinFamilies(") {
				n++
			}
		}
		return n >= 2
	}
	var outside []DevinFamily
	var outsideErr error
	acrossABubble(t, func() bool {
		devinFamiliesCache.Lock()
		asking := devinFamiliesCache.asking != nil
		devinFamiliesCache.Unlock()
		return asking
	}, func() {
		if f, err := DevinFamilies(context.Background()); err != nil || len(f) != 1 {
			t.Errorf("the read in the bubble: %v %v", f, err)
		}
	}, func() {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			outside, outsideErr = DevinFamilies(ctx)
		}()
		for deadline := time.Now().Add(10 * time.Second); !bothIn() && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		os.WriteFile(gate, nil, 0o600)
		<-done
	}, func() { os.WriteFile(gate, nil, 0o600) })
	if outsideErr != nil || len(outside) != 1 || outside[0].UID != "swe-2" {
		t.Fatalf("the caller outside: %+v %v; want the bubble's read", outside, outsideErr)
	}
}

// A caller that gives up on the WSL read leaves nothing waiting behind
// it: with a distro that hangs and no sign-in read before, every request
// asks (#6167), and each would have kept a goroutine until the read ended.
func TestCopilotWSLWaitersGivingUpLeaveNothing(t *testing.T) {
	home := signIn(t)
	os.Remove(filepath.Join(home, ".config", "github-copilot", "apps.json"))
	t.Setenv("COPILOT_HOME", filepath.Join(home, "no-copilot-here"))
	oldSecret, oldDirs, oldWait := copilotCLISecret, CopilotWSLDirs, copilotWSLWait
	copilotCLISecret = func(string) string { return "" }
	copilotWSLWait = time.Millisecond
	gate := make(chan struct{})
	CopilotWSLDirs = func() []string { <-gate; return nil }
	copilotWSL.Lock()
	copilotWSL.at, copilotWSL.app, copilotWSL.ok = time.Time{}, copilotApp{}, false
	copilotWSL.Unlock()
	t.Cleanup(func() {
		close(gate)
		for {
			copilotWSL.Lock()
			busy := copilotWSL.done != nil
			copilotWSL.Unlock()
			if !busy {
				break
			}
			time.Sleep(time.Millisecond)
		}
		copilotCLISecret, CopilotWSLDirs, copilotWSLWait = oldSecret, oldDirs, oldWait
		copilotWSL.Lock()
		copilotWSL.at = time.Time{}
		copilotWSL.Unlock()
	})
	copilotCLILogin() // starts the read, which hangs
	before := runtime.NumGoroutine()
	for range 50 {
		copilotCLILogin()
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		n := runtime.NumGoroutine()
		if n <= before+5 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines more than before 50 callers gave up on a hung WSL read", n-before)
		}
	}
}

// isOver is false while the work goes on, and true from its end, though
// the channel ended gave may not be closed yet.
func TestInFlightIsOver(t *testing.T) {
	f := newInFlight()
	ended, stop := f.ended()
	defer stop()
	if f.isOver() {
		t.Fatal("over before it ended")
	}
	f.end()
	if !f.isOver() {
		t.Fatal("not over after it ended")
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("ended never closed")
	}
}
