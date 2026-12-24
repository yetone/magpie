//go:build !windows

package testenv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// HungGit is a git host that asks everyone to sign in, and a credential
// helper of the user's that never answers, as macOS's keychain helper
// doesn't with no one at the screen: git asking the host waits on
// git-remote-http, which waits on the helper.
type HungGit struct {
	URL  string // a repository there
	pids string
}

// NewHungGit starts one, and has every git the test runs use the helper.
// What of it is still running when the test ends is killed.
func NewHungGit(t testing.TB) *HungGit {
	t.Helper()
	dir := t.TempDir()
	h := &HungGit{pids: filepath.Join(dir, "pids")}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	h.URL = srv.URL + "/team/mine.git"
	helper := filepath.Join(dir, "helper")
	// the pids are moved into place: they are never read half written; by
	// their paths, as a test's PATH may hold stand-ins only
	script := "#!/bin/sh\necho $$ $PPID > '" + h.pids + ".new'\n/bin/mv '" + h.pids + ".new' '" + h.pids + "'\nexec /bin/sleep 600\n"
	if err := os.WriteFile(helper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(cfg, []byte("[credential]\n\thelper = \"!'"+helper+"'\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1") // not the computer's own helper too
	t.Setenv("NO_PROXY", "*")
	t.Setenv("no_proxy", "*")
	t.Cleanup(func() {
		for pid := range h.running() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return h
}

// GivenUpOn is a context that ends once git waits on the helper, as a
// timeout does then; not after a time that a busy computer passes before
// git has asked.
func (h *HungGit) GivenUpOn(t testing.TB) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		for end := time.Now().Add(time.Minute); time.Now().Before(end) && ctx.Err() == nil; {
			if _, err := os.Stat(h.pids); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return ctx
}

// Ended fails the test unless the helper was asked, and it and the
// git-remote-http that asked it end.
func (h *HungGit) Ended(t testing.TB) {
	t.Helper()
	if _, err := os.Stat(h.pids); err != nil {
		t.Fatalf("the credential helper was never asked, so this test tests nothing: %v", err)
	}
	var left map[int]string
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if left = h.running(); len(left) == 0 {
			return
		}
	}
	t.Fatalf("git was given up on, and what it started is still running: %v", left)
}

// running are those of the two still running, by pid. No ps: testenv can't
// ask through proc, whose tests use it.
func (h *HungGit) running() map[int]string {
	b, err := os.ReadFile(h.pids)
	if err != nil {
		return nil
	}
	on := map[int]string{}
	for i, f := range strings.Fields(string(b)) {
		pid, err := strconv.Atoi(f)
		if err != nil || pid <= 1 || syscall.Kill(pid, 0) != nil {
			continue
		}
		// killed, and not yet waited for by what took it over (a container
		// whose first process waits for nobody): "pid (name) Z …"
		if stat, err := os.ReadFile("/proc/" + f + "/stat"); err == nil && strings.Contains(string(stat), ") Z ") {
			continue
		}
		on[pid] = [...]string{"the credential helper", "what asked it"}[min(i, 1)]
	}
	return on
}
