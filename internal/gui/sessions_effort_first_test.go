package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// TestSessionsAnswerBeforeCodexEffort: Norethcy on X waited minutes for a
// first Sessions open on All. Codex's effort is the ledger of all
// history, and after an update that re-keys the request index its first
// build reads every call file again. The list and the overview are
// answered while it is built, without it, and the next ask has it: the
// list's tag moves when it comes, so the page's "same as you have" never
// keeps the answer that went without. While the warm-up isn't over, a page
// begins no build of its own: the warm-up's last step is that build.
func TestSessionsAnswerBeforeCodexEffort(t *testing.T) {
	home := sandboxHome(t)
	codex := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codex)
	now := holdUsageClock(t, time.Now())
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	sessions.Reset()
	forgetStats()
	t.Cleanup(func() { sessions.Reset(); forgetStats() })
	writeCodexAPITestThread(t, codex, "main-a", "shared-session", "", []codexTestCall{
		{response: "r1", model: "main-model", effort: "high", at: now.Add(-time.Hour), input: 20, output: 5},
	})

	var kept atomic.Bool
	var builds atomic.Int32
	var startOnce, doneOnce sync.Once
	started := make(chan struct{})
	finished := make(chan struct{})
	release := make(chan struct{})
	oldOf, oldHas, oldWait := codexEffortOf, codexEffortHas, effortFirstWait
	t.Cleanup(func() { codexEffortOf, codexEffortHas, effortFirstWait = oldOf, oldHas, oldWait })
	codexEffortHas = func(usage.Period) bool { return kept.Load() }
	codexEffortOf = func(usage.Period) map[string][]sessions.ModelEffort {
		if !kept.Load() {
			builds.Add(1)
			startOnce.Do(func() { close(started) })
		}
		<-release
		kept.Store(true)
		doneOnce.Do(func() { close(finished) })
		return map[string][]sessions.ModelEffort{"main-a": {{Model: "effort-only-model", Effort: "high"}}}
	}
	effortFirstWait = 0

	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	get := func(path, had string) *httptest.ResponseRecorder {
		t.Helper()
		got := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", path, nil)
			if had != "" {
				r.Header.Set("X-Magpie-Had", had)
			}
			mux.ServeHTTP(w, r)
			got <- w
		}()
		select {
		case w := <-got:
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, w.Code, w.Body)
			}
			return w
		case <-time.After(30 * time.Second):
			t.Fatalf("%s waited for Codex's effort to be built", path)
			return nil
		}
	}

	// the warm-up isn't over: the page's answer begins no build
	wasTaken, wasOver := coldTurnsTaken, coldTurns.over.Load()
	coldTurnsTaken = true
	coldTurns.over.Store(false)
	cold := get("/api/sessions", "")
	coldTurnsTaken = wasTaken
	coldTurns.over.Store(wasOver)
	if n := builds.Load(); n != 0 {
		t.Fatalf("a page's ask began %d builds while the warm-up was under way", n)
	}
	if strings.Contains(cold.Body.String(), "effort-only-model") || !strings.Contains(cold.Body.String(), "main-a") {
		t.Fatalf("list during the warm-up: %s", cold.Body)
	}

	first := get("/api/sessions", cold.Header().Get("X-Magpie-Tag"))
	if first.Header().Get("X-Magpie-Same") != "" {
		// the same answer as the one before, both without the effort
		first = get("/api/sessions", "")
	}
	if strings.Contains(first.Body.String(), "effort-only-model") || !strings.Contains(first.Body.String(), "main-a") {
		t.Fatalf("first list: %s", first.Body)
	}
	over := get("/api/sessions/overview?days=0", "")
	if strings.Contains(over.Body.String(), "effort-only-model") || !strings.Contains(over.Body.String(), "main-a") {
		t.Fatalf("first overview: %s", over.Body)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no build was begun for the page")
	}

	close(release)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("background build did not finish")
	}
	next := get("/api/sessions", first.Header().Get("X-Magpie-Tag"))
	if next.Header().Get("X-Magpie-Same") != "" {
		t.Fatal("the list was told the same as the one without the effort")
	}
	if !strings.Contains(next.Body.String(), "effort-only-model") {
		t.Fatalf("the list after the build has no effort: %s", next.Body)
	}
	if over := get("/api/sessions/overview?days=0", ""); !strings.Contains(over.Body.String(), "effort-only-model") {
		t.Fatalf("the overview after the build has no effort: %s", over.Body)
	}
}
