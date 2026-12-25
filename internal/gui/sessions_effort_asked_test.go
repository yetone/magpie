package gui

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// With ?effort=0, what the window's pages say, the Codex rows of every
// sessions answer go without model_effort and are otherwise the same, and
// nothing builds it: it reads every call in the request index.
func TestCodexEffortNotBuiltUnasked(t *testing.T) {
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
	// a thread that says nothing of its place: its role is still named
	writeCodexAPITestThread(t, codex, "main-b", "", "", []codexTestCall{
		{response: "r2", model: "main-model", effort: "low", at: now.Add(-time.Hour), input: 30, output: 6},
	})

	var reads atomic.Int32
	oldOf, oldHas := codexEffortOf, codexEffortHas
	t.Cleanup(func() { codexEffortOf, codexEffortHas = oldOf, oldHas })
	codexEffortHas = func(p usage.Period) bool { reads.Add(1); return oldHas(p) }
	codexEffortOf = func(p usage.Period) map[string][]sessions.ModelEffort { reads.Add(1); return oldOf(p) }

	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	sessionManageRoutes(mux, folderOnly{})
	get := func(path, had string) *httptest.ResponseRecorder {
		t.Helper()
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)
		r.Header.Set("X-Magpie-Had", had)
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	for _, path := range []string{
		"/api/sessions?",
		"/api/sessions?limit=1&",
		"/api/sessions/one?key=codex:main-a&",
		"/api/sessions/manage?agent=codex&",
		"/api/sessions/manage?agent=" + sessions.EveryAgent + "&",
		"/api/sessions/overview?days=0&",
		"/api/sessions/overview?days=7&",
	} {
		reads.Store(0)
		without := get(path+"effort=0", "")
		if n := reads.Load(); n != 0 {
			t.Errorf("%seffort=0 asked for Codex's effort %d times", path, n)
		}
		if strings.Contains(without.Body.String(), "model_effort") {
			t.Errorf("%seffort=0 names the effort: %s", path, without.Body)
		}
		with := get(path, "")
		if reads.Load() == 0 || !strings.Contains(with.Body.String(), `"model_effort":[`) {
			t.Errorf("%s has no effort: %s", path, with.Body)
		}
		if a, b := withoutEffort(t, without), withoutEffort(t, with); !reflect.DeepEqual(a, b) {
			t.Errorf("%seffort=0 is otherwise not the same:\n%v\n%v", path, a, b)
		}
		// and the one asked for with it is never told it has it already
		if tag := without.Header().Get("X-Magpie-Tag"); tag != "" {
			if again := get(path, tag); again.Header().Get("X-Magpie-Same") != "" {
				t.Errorf("%s was told the same as the answer without the effort", path)
			}
			if again := get(path+"effort=0", tag); again.Header().Get("X-Magpie-Same") == "" {
				t.Errorf("%seffort=0 is read again though the page has it", path)
			}
		}
	}
}

func withoutEffort(t *testing.T, w *httptest.ResponseRecorder) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	var drop func(any)
	drop = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			delete(v, "model_effort")
			for _, m := range v {
				drop(m)
			}
		case []any:
			for _, m := range v {
				drop(m)
			}
		}
	}
	drop(v)
	return v
}

// The pages say ?effort=0 in each read of the sessions: they draw no
// Codex thread's effort.
func TestPagesAskForNoCodexEffort(t *testing.T) {
	ask := regexp.MustCompile("(?s)(?:(?:api|readOnce)\\([\"'`]sessions[\"'`?]|[\"'`]sessions/(?:one|manage|overview)\\?)[^;]*")
	found := map[string]int{}
	err := fs.WalkDir(assets, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "vendor" {
			return fs.SkipDir
		}
		if d.IsDir() || filepath.Ext(p) != ".js" || strings.HasSuffix(p, "i18n.js") {
			return nil
		}
		b, err := fs.ReadFile(assets, p)
		if err != nil {
			return err
		}
		for _, m := range ask.FindAllString(string(b), -1) {
			found[p]++
			if !strings.Contains(m, "effort=0") {
				t.Errorf("%s reads the sessions with Codex's effort, which no page draws: %.120s", p, m)
			}
			if strings.Contains(string(b), "model_effort") {
				t.Errorf("%s reads model_effort: ask for it", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found["assets/plugins/sessions/client.js"] == 0 || found["assets/plugins/usage/page.js"] < 3 {
		t.Fatalf("the pages' reads weren't found: %v", found)
	}
}
