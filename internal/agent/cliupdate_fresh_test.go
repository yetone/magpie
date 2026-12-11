package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	syncatomic "sync/atomic"
	"testing"
	"time"
)

// ageLatest moves the kept newest version for key d into the past, as if
// d had gone by since it was asked.
func ageLatest(t *testing.T, key string, d time.Duration) {
	t.Helper()
	latests.mu.Lock()
	defer latests.mu.Unlock()
	e := latests.m[key]
	if e == nil {
		t.Fatalf("nothing kept for %s", key)
	}
	e.until = e.until.Add(-d)
}

// A version published while magpie runs shows its Update button within a
// quarter of an hour, without the Agents page's refresh: the newest was
// kept six hours, so a release seen elsewhere had no button for hours
// (CyberCaius on Discord). npm's registry and Grok's channel are asked
// again after a quarter of an hour, Homebrew's local answer after an
// hour, and not a minute before either.
func TestLatestAskedAgainWithinAQuarterHour(t *testing.T) {
	var asks syncatomic.Int32
	var newest syncatomic.Value
	newest.Store("1.4.0")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		v := newest.Load().(string)
		if r.URL.Path == "/stable" { // Grok's channel: the body is the version
			w.Write([]byte(v + "\n"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"version": v})
	}))
	t.Cleanup(srv.Close)
	useRegistry(t, srv.URL)
	t.Setenv("GROK_HOME", t.TempDir())
	oldGrok, oldBrew := grokReleases, brewLatest
	grokReleases = []string{srv.URL + "/"}
	var brewAsks syncatomic.Int32
	brewLatest = func(*updater) (string, error) {
		brewAsks.Add(1)
		return newest.Load().(string), nil
	}
	latests = memo{}
	t.Cleanup(func() { grokReleases, brewLatest, latests = oldGrok, oldBrew, memo{} })

	for _, c := range []struct {
		name, key string
		latest    func() string
		asked     func() int32
		fresh     time.Duration
	}{
		{"npm", "npm:@google/gemini-cli", func() string { return latestVersion(&updater{via: "npm", pkg: "@google/gemini-cli"}) }, asks.Load, 15 * time.Minute},
		{"grok", "grok:stable", grokLatest, asks.Load, 15 * time.Minute},
		{"brew", "brew:gemini-cli", func() string { return latestVersion(&updater{via: "brew", pkg: "gemini-cli"}) }, brewAsks.Load, time.Hour},
	} {
		newest.Store("1.4.0")
		before := c.asked()
		if got := c.latest(); got != "1.4.0" || c.asked() != before+1 {
			t.Fatalf("%s: latest %q, asked %d times", c.name, got, c.asked()-before)
		}
		newest.Store("1.5.0") // published after magpie asked
		ageLatest(t, c.key, c.fresh-time.Minute)
		if got := c.latest(); got != "1.4.0" || c.asked() != before+1 {
			t.Fatalf("%s: asked again before %v: latest %q, asked %d times", c.name, c.fresh, got, c.asked()-before)
		}
		ageLatest(t, c.key, 2*time.Minute)
		if got := c.latest(); got != "1.5.0" || c.asked() != before+2 {
			t.Fatalf("%s: %v after it was asked: latest %q, asked %d times, want 1.5.0 asked again", c.name, c.fresh+time.Minute, got, c.asked()-before)
		}
	}
}

// While an agent's newest version is asked again, the Agents page keeps
// the row it had: CLIs left out every agent not answered within its wait,
// so the version and Update button went off the row until the registry
// answered, and would each time the newest is asked again.
func TestCLIsKeepsTheRowWhileItsNewestIsAsked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	home := filepath.Join(tmp, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	prefix := filepath.Join(tmp, "node")
	file(t, filepath.Join(prefix, "lib/node_modules/@google/gemini-cli/bundle/gemini.js"), "#!/bin/sh\necho 0.60.0\n")
	file(t, filepath.Join(prefix, "bin/npm"), "#!/bin/sh\nexit 1\n")
	link(t, "../lib/node_modules/@google/gemini-cli/bundle/gemini.js", filepath.Join(prefix, "bin/gemini"))
	t.Setenv("PATH", filepath.Join(prefix, "bin"))

	var newest syncatomic.Value
	newest.Store("0.61.0")
	held := make(chan struct{})
	var holding syncatomic.Bool
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if holding.Load() {
			select {
			case <-held:
			case <-r.Context().Done():
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"version": newest.Load().(string)})
	}))
	t.Cleanup(reg.Close)
	useRegistry(t, reg.URL)
	versions, latests = memo{}, memo{}
	lastCLI.Clear()
	Rescan()
	t.Cleanup(func() { versions, latests = memo{}, memo{}; lastCLI.Clear(); Rescan() })

	rows, pending := CLIs(5 * time.Second)
	if c := rows["gemini"]; pending || c.Version != "0.60.0" || c.Latest != "0.61.0" || !c.Update {
		t.Fatalf("first read: %+v, pending %v", c, pending)
	}
	newest.Store("0.62.0")
	holding.Store(true)
	latests.expireAll() // out of date: asked again on this read
	rows, pending = CLIs(300 * time.Millisecond)
	if c := rows["gemini"]; !pending || c.Version != "0.60.0" || c.Latest != "0.61.0" || !c.Update {
		t.Fatalf("while the registry is asked: %+v, pending %v; want the row read before, pending", c, pending)
	}
	close(held)
	rows, pending = CLIs(5 * time.Second)
	if c := rows["gemini"]; pending || c.Latest != "0.62.0" || !c.Update {
		t.Fatalf("once it answered: %+v, pending %v", c, pending)
	}

	// an update makes the row read before no stand-in for it
	oldRun := runUpdate
	runUpdate = func(context.Context, *updater) ([]byte, error) { return nil, nil }
	t.Cleanup(func() { runUpdate = oldRun })
	(&Agent{ID: "gemini", Name: "Gemini CLI", Bin: "gemini"}).UpdateCLI()
	if c, ok := lastCLI.Load("gemini"); ok {
		t.Errorf("the row before the update is kept: %+v", c)
	}
}
