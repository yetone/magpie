package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// TestAutoUpdateKeepsTheHostWhileInUse (a Discord user's Mistral Vibe
// cache hit rate): every plugin runs in one host, and the hourly look's
// update of any plugin replaced it, so a plugin's sessions (Mistral Vibe's
// vibe-acp, whose prompt cache is keyed to it) ended about every two
// hours. While a request goes through the plugins, or went within
// quietFor, the update waits and the host stays; once they are quiet, or
// it has waited holdAtMost, it is installed and the host replaced.
func TestAutoUpdateKeepsTheHostWhileInUse(t *testing.T) {
	sandbox(t)
	release := make(chan struct{})
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		if r.URL.Query().Get("slow") != "" {
			<-release
		}
		io.WriteString(w, "data: last\n\n")
	}))
	defer srv.Close()
	let := sync.OnceFunc(func() { close(release) })
	defer let()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// the fake plugin serves requests; a community one beside it updates
	// by itself
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	const ours = "@magpie-community/opencode-zed-auth"
	l := Load()
	l.Plugins = append(l.Plugins, Entry{Spec: ours + "@latest"})
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	installedAt(t, ours, "0.1.2")
	newest := "0.1.4"
	var installed []string
	wasLatest, wasInstall := latestOf, installNewest
	t.Cleanup(func() { latestOf, installNewest = wasLatest, wasInstall })
	latestOf = func(context.Context, []string) map[string]NPM { return versionsOnly(map[string]string{ours: newest}) }
	installNewest = func(_ context.Context, pkg, v string) error {
		installed = append(installed, pkg+"@"+v)
		installedAt(t, pkg, v)
		return nil
	}
	wasFetched := fetchedAt.Load()
	t.Cleanup(func() {
		fetchedAt.Store(wasFetched)
		updateGoes(ours + "@latest")
	})
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	fetch := func(q string) *http.Response {
		t.Helper()
		res, err := Fetch(ctx, FetchRequest{Provider: "fakeco", Model: "fake-1", NPM: "@ai-sdk/openai-compatible",
			URL: srv.URL + "/v1/chat/completions" + q, Method: "POST", Body: []byte(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	answer := func() {
		t.Helper()
		res := fetch("")
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(b), "data: last") {
			t.Fatalf("the reply: %q", b)
		}
	}
	look := func(why string, want ...string) {
		t.Helper()
		installed = nil
		if _, err := CheckUpdates(ctx); err != nil {
			t.Fatalf("%s: %v", why, err)
		}
		if strings.Join(installed, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: installed %v, want %v", why, installed, want)
		}
	}
	quiet := func() { fetchedAt.Store(time.Now().Add(-quietFor - time.Minute).UnixNano()) }

	// a request a moment ago: the update waits, and the host serving the
	// plugins' sessions goes on
	answer()
	gen := generation.Load()
	look("a request a moment ago")
	answer()
	if generation.Load() != gen {
		t.Fatal("an automatic update replaced the host while the plugins were in use: every plugin's sessions ended")
	}
	if Installed(ours+"@latest") != "0.1.2" {
		t.Fatalf("installed %s while it waited", Installed(ours+"@latest"))
	}
	if d := nextLook(updateEvery); d > quietFor || d < quietFor-time.Minute {
		t.Fatalf("held, the next look is in %s, want when the plugins have been quiet %s", d, quietFor)
	}

	// a reply still streaming, begun long ago: in use all the same
	slow := fetch("?slow=1")
	quiet()
	look("a reply streaming")
	if generation.Load() != gen {
		t.Fatal("the host was replaced under a streaming reply")
	}
	let()
	if b, _ := io.ReadAll(slow.Body); !strings.Contains(string(b), "data: last") {
		t.Fatalf("the streaming reply: %q", b)
	}
	slow.Body.Close()
	// its end is a request a moment ago
	look("a reply that just ended")

	// held holdAtMost, it goes in while in use
	heldUpdates.Lock()
	since := heldSince()
	since[ours+"@latest"] = time.Now().Add(-holdAtMost)
	writeHeld(since)
	heldUpdates.Unlock()
	look("held for holdAtMost", ours+"@0.1.4")
	answer()
	if generation.Load() == gen {
		t.Fatal("the update installed, and the host still runs the old version")
	}
	gen = generation.Load()

	// the next update is held from scratch, and goes in once the plugins
	// are quiet
	newest = "0.1.5"
	look("the next update, a request a moment ago")
	if nextLook(updateEvery) < quietFor-time.Minute {
		t.Fatal("the next update kept the last one's hold")
	}
	quiet()
	look("the plugins quiet", ours+"@0.1.5")
	answer()
	if generation.Load() == gen {
		t.Fatal("the update installed once quiet, and the host still runs the old version")
	}
	if d := nextLook(updateEvery); d != updateEvery {
		t.Fatalf("nothing held, the next look is in %s, want %s", d, updateEvery)
	}
}

// With no host running nothing is in use: an update goes in at once.
func TestAutoUpdateWithNoHost(t *testing.T) {
	storeSandbox(t)
	wasFetched := fetchedAt.Load()
	t.Cleanup(func() { fetchedAt.Store(wasFetched) })
	noteFetch()
	if hostInUse() {
		t.Fatal("no host runs, and the plugins count as in use")
	}
	if UpdateWaits("x", "1.0.0") {
		t.Fatal("an update waited with no host running")
	}
}

// TestHeldUpdateCountsAcrossRestarts (Norethcy on X: Antigravity, Kiro and
// WorkBuddy stayed at the versions from before the hold, a day on): when an
// update was first held was kept in memory only, and magpie starts again
// with each of its own updates, so for someone whose agents are never
// quiet for quietFor and who updates magpie more often than holdAtMost, it
// was held from scratch each time and never went in. When it was first
// held is kept on file, and a start goes on counting from it.
func TestHeldUpdateCountsAcrossRestarts(t *testing.T) {
	storeSandbox(t)
	defer InUseForTest(true)()
	wasHold := holdAtMost
	t.Cleanup(func() { holdAtMost = wasHold; updateGoes("p@latest") })
	restart := func() {
		heldUpdates.Lock()
		heldUpdates.since, heldUpdates.said = nil, nil
		heldUpdates.Unlock()
	}

	if !UpdateWaits("p@latest", "1.0.1") {
		t.Fatal("an update went in while the plugins were in use")
	}
	restart()
	if !UpdateWaits("p@latest", "1.0.2") {
		t.Fatal("an update held a moment ago went in at a start")
	}

	// held its holdAtMost, before and after the start: it goes in
	holdAtMost = 0
	restart()
	if UpdateWaits("p@latest", "1.0.2") {
		t.Fatal("magpie started again, and the update was held from scratch: it never goes in while agents run")
	}
	if d := nextLook(updateEvery); d != updateEvery {
		t.Fatalf("nothing held, the next look is in %s, want %s", d, updateEvery)
	}
}

// A plugin removed while its update was held is forgotten by the next
// look: kept on file, it would have every look after come
// lookAgainAtLeast apart, for good.
func TestHeldUpdateOfARemovedPluginIsForgotten(t *testing.T) {
	storeSandbox(t)
	defer InUseForTest(true)()
	t.Cleanup(func() { updateGoes("gone@latest") })
	if !UpdateWaits("gone@latest", "1.0.1") {
		t.Fatal("an update went in while the plugins were in use")
	}
	// held its holdAtMost: the next look would come at once, and every
	// lookAgainAtLeast after it
	heldUpdates.Lock()
	since := heldSince()
	since["gone@latest"] = time.Now().Add(-holdAtMost)
	writeHeld(since)
	heldUpdates.Unlock()
	if _, err := CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := nextLook(updateEvery); d != updateEvery {
		t.Fatalf("the plugin is gone, and the next look is in %s, want %s", d, updateEvery)
	}
	heldUpdates.Lock()
	defer heldUpdates.Unlock()
	if since := heldSince(); len(since) != 0 {
		t.Fatalf("the plugin is gone, and its hold is kept: %v", since)
	}
}

// TestFailedUpdateKeepsHowLongItWaited (yemu2407099285-bit, plugins#2836):
// a fix held its 12 hours, its install met an ECONNRESET, and it was held
// another 12 from scratch, Trae answering nothing meanwhile. It is tried
// again at each look until it is in, an hour apart, not every
// lookAgainAtLeast; the update after it is held from scratch.
func TestFailedUpdateKeepsHowLongItWaited(t *testing.T) {
	storeSandbox(t)
	defer InUseForTest(true)()
	const ours = "@magpie-community/opencode-trae-auth"
	l := Load()
	l.Plugins = append(l.Plugins, Entry{Spec: ours + "@latest"})
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	installedAt(t, ours, "0.2.82")
	newest, fails, tries := "0.2.83", errors.New("ECONNRESET"), 0
	wasLatest, wasInstall := latestOf, installNewest
	t.Cleanup(func() {
		latestOf, installNewest = wasLatest, wasInstall
		updateGoes(ours + "@latest")
	})
	latestOf = func(context.Context, []string) map[string]NPM { return versionsOnly(map[string]string{ours: newest}) }
	installNewest = func(_ context.Context, pkg, v string) error {
		tries++
		if fails == nil {
			installedAt(t, pkg, v)
		}
		return fails
	}
	look := func(why string, want int) {
		t.Helper()
		tries = 0
		_, _ = CheckUpdates(context.Background())
		if tries != want {
			t.Fatalf("%s: tried %d times, want %d", why, tries, want)
		}
	}

	look("just found", 0)
	heldUpdates.Lock()
	since := heldSince()
	since[ours+"@latest"] = time.Now().Add(-holdAtMost)
	writeHeld(since)
	heldUpdates.Unlock()
	look("held for holdAtMost, the install fails", 1)
	if d := nextLook(updateEvery); d != updateEvery {
		t.Fatalf("after a failed install the next look is in %s, want %s", d, updateEvery)
	}
	look("the look after a failed install", 1)
	fails = nil
	look("npm answers again", 1)
	if v := Installed(ours + "@latest"); v != newest {
		t.Fatalf("installed %s, want %s", v, newest)
	}
	newest = "0.2.84"
	look("the update after it", 0)
}
