package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// livePanelPlugin writes, in a folder of its own, a plugin added by its
// path as lzyleo's (Discord) is: a panel that reads ui/state/data.js, which
// the plugin writes each time it is loaded, beside a state.json of its own,
// and code in index.js and lib/x.js. When the plugin writes its code
// instead (gen), it rewrites lib/gen.js, which it imports, each load.
func livePanelPlugin(t *testing.T, gen bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "live-panel")
	then := time.Now().Add(-time.Hour)
	files := map[string]string{
		"package.json":  `{"name":"live-panel","version":"0.1.0","main":"index.js","magpie":{"panels":[{"slot":"usage","title":"Live","file":"ui/panel.html"}]}}`,
		"ui/panel.html": `<!doctype html><script src="state/data.js"></script>`,
		"lib/x.js":      "export const v = 1\n",
		"lib/gen.js":    "export const at = 0\n",
		"index.js": `import fs from "node:fs"
import path from "node:path"
import { v } from "./lib/x.js"
import { at } from "./lib/gen.js"
const here = import.meta.dir
const stamp = Date.now() + "-" + Math.random()
fs.mkdirSync(path.join(here, "ui", "state"), { recursive: true })
fs.writeFileSync(path.join(here, "ui", "state", "data.js"), "window.data = " + JSON.stringify({ v, at, stamp }))
fs.writeFileSync(path.join(here, "state.json"), JSON.stringify({ stamp }))
if (` + map[bool]string{true: "true", false: "false"}[gen] + `) fs.writeFileSync(path.join(here, "lib", "gen.js"), "export const at = " + JSON.stringify(stamp) + "\n")
export default async () => ({})
`,
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, then, then); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// pathPluginHost starts a host with the plugin at dir added by its path,
// and gives what looks again as magpie's KeepNoticing does: checkList, and
// the host asked for.
func pathPluginHost(t *testing.T, dir string) (ctx context.Context, look func() []Loaded) {
	t.Helper()
	sandbox(t)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	every := pathsEvery
	pathsEvery = 0 // every look walks: the test is about what is seen, not how often
	t.Cleanup(func() { pathsEvery = every })
	prevStale := hostStale.Swap(false)
	t.Cleanup(func() { hostStale.Store(prevStale) })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	look = func() []Loaded {
		t.Helper()
		checkList()
		ls, err := Plugins(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(ls) != 1 || ls[0].Error != "" {
			t.Fatalf("Plugins = %+v", ls)
		}
		return ls
	}
	look()
	if _, err := os.Stat(filepath.Join(dir, "ui", "state", "data.js")); err != nil {
		t.Fatalf("the plugin didn't write its panel's data: %v", err)
	}
	return ctx, look
}

// TestPathPluginWritingItsFolderRunsOnce (lzyleo on Discord): a plugin
// added by its path writes its panel's data into its own folder as it
// loads. Every file of that folder was looked at for an edit, so the
// write started the host again, which loaded the plugin, which wrote it
// again: a new host every 4 to 6 seconds, load 11, 10 GB of swap. Only
// the files the host loaded as modules, and package.json, are the
// plugin's code now; an edit to one of them still starts the host again,
// once.
func TestPathPluginWritingItsFolderRunsOnce(t *testing.T) {
	dir := livePanelPlugin(t, false)
	_, look := pathPluginHost(t, dir)
	g := generation.Load()
	for range 4 {
		look()
	}
	if n := generation.Load() - g; n != 0 {
		t.Fatalf("the plugin wrote its panel's data, and %d more hosts were started for it", n)
	}

	b, _ := json.Marshal(look()[0])
	var l struct{ Files []string }
	_ = json.Unmarshal(b, &l)
	got := strings.Join(l.Files, "\n")
	for _, want := range []string{"index.js", filepath.Join("lib", "x.js")} {
		if !strings.Contains(got, want) {
			t.Fatalf("the host's loaded files %q leave out %s", l.Files, want)
		}
	}
	if strings.Contains(got, "data.js") || strings.Contains(got, "state.json") || strings.Contains(got, "panel.html") {
		t.Fatalf("the host's loaded files %q hold what the plugin wrote or its panel", l.Files)
	}

	// an edit to its code is taken, once
	at := time.Now().Add(time.Minute)
	x := filepath.Join(dir, "lib", "x.js")
	if err := os.WriteFile(x, []byte("export const v = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(x, at, at)
	look()
	if n := generation.Load() - g; n != 1 {
		t.Fatalf("lib/x.js, which the plugin imports, was edited, and %d hosts were started for it, want 1", n)
	}
	for range 3 {
		look()
	}
	if n := generation.Load() - g; n != 1 {
		t.Fatalf("one edit, and %d hosts were started for it", n)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "ui", "state", "data.js"))
	if !strings.Contains(string(data), `"v":2`) {
		t.Fatalf("the host started again for the edit runs the old code: %s", data)
	}

	// package.json says what is loaded: an edit to it is taken too
	pj := filepath.Join(dir, "package.json")
	b, _ = os.ReadFile(pj)
	if err := os.WriteFile(pj, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	_ = os.Chtimes(pj, at, at)
	look()
	if n := generation.Load() - g; n != 2 {
		t.Fatalf("package.json was edited, and %d hosts were started in all, want 2", n)
	}
}

// TestPathPluginChangingItsCodeBacksOff: a plugin that rewrites a module
// it imports each time it loads has its code changed by every host. The
// first two changes are taken at once, as an edit is; from the third in a
// row the host goes on until it has lived staleNeed, doubled each time,
// and is then replaced by itself (staleLater), not one a second for as
// long as magpie runs.
func TestPathPluginChangingItsCodeBacksOff(t *testing.T) {
	young, floor := staleYoung, staleFloor
	staleYoung, staleFloor = time.Hour, time.Hour
	t.Cleanup(func() { staleYoung, staleFloor = young, floor })
	dir := livePanelPlugin(t, true)
	_, look := pathPluginHost(t, dir)
	// counted from here: the hosts started meanwhile rewrote it too
	staleStop()
	g := generation.Load()
	for range 6 {
		look()
	}
	if n := generation.Load() - g; n != 2 {
		t.Fatalf("a plugin rewriting its code had %d more hosts started, want 2 and then a wait", n)
	}
	hostMu.Lock()
	armed, n := stale.timer != nil, stale.n
	hostMu.Unlock()
	if !armed || n != 2 {
		t.Fatalf("held host: timer armed %v, %d in a row; want armed after 2", armed, n)
	}

	// once the wait is over, the change is taken, and the wait doubles
	staleFloor = 0
	look()
	if n := generation.Load() - g; n != 3 {
		t.Fatalf("the wait was over, and %d more hosts were started, want 3", n)
	}
	staleFloor = time.Hour
	for range 3 {
		look()
	}
	if n := generation.Load() - g; n != 3 {
		t.Fatalf("after the wait, %d more hosts were started at once, want 3", n)
	}
}

var staleTold struct {
	once sync.Once
	n    atomic.Int64
}

// TestStaleWaitTakesTheChange: the timer a held host arms tells of the
// change (changed), so the host is asked for again and replaced; and the
// waits double from staleFloor to staleCap.
func TestStaleWaitTakesTheChange(t *testing.T) {
	storeSandbox(t)
	t.Cleanup(staleStop)
	staleTold.once.Do(func() { OnChangeNow(func() { staleTold.n.Add(1) }) })
	before := staleTold.n.Load()
	hostMu.Lock()
	staleLater(time.Millisecond)
	staleLater(time.Millisecond) // armed once
	hostMu.Unlock()
	deadline := time.Now().Add(30 * time.Second)
	for {
		hostMu.Lock()
		armed := stale.timer != nil
		hostMu.Unlock()
		if !armed && staleTold.n.Load() > before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the held change was never told: armed %v, told %d", armed, staleTold.n.Load()-before)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := staleTold.n.Load() - before; n != 1 {
		t.Fatalf("the held change was told %d times, want 1", n)
	}

	want := []time.Duration{0, 0, staleFloor, 2 * staleFloor, 4 * staleFloor}
	for i, w := range want {
		if got := staleNeed(i); got != w {
			t.Errorf("staleNeed(%d) = %s, want %s", i, got, w)
		}
	}
	if got := staleNeed(100); got != staleCap {
		t.Errorf("staleNeed(100) = %s, want the cap %s", got, staleCap)
	}
}
