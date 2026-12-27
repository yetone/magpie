package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// What the Plugins and Usage pages read on every visit, up to 1 MB, is sent
// once while it is the same: asked with the tag of the answer the page has,
// it comes with no body, and whole once it changed.
func TestPageGoneBackToIsSentOnce(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	now := time.Now().UTC().Truncate(time.Second)
	left := func(user string, n int, ago time.Duration) {
		t.Helper()
		seed := fmt.Sprintf(`{%q:{"5 hours":[{"at":%q,"left":%d}]}}`, "codex|"+user, now.Add(-ago).Format(time.RFC3339), n)
		if err := provider.MergeQuotaHistory([]byte(seed), now); err != nil {
			t.Fatal(err)
		}
	}
	left("a@x.com", 90, 3*time.Hour)
	left("b@x.com", 50, 3*time.Hour)

	mux := http.NewServeMux()
	pluginRoutes(mux, folderOnly{})
	usageRoutes(mux, folderOnly{})
	get := func(path, had string) *httptest.ResponseRecorder {
		t.Helper()
		return askedAgain(t, mux, path, had)
	}
	const history = "/api/usage/quotas/history?days=45"
	tags := map[string]string{}
	for _, path := range []string{"/api/plugins/listings", "/api/plugins/github?wait=1", history} {
		first := get(path, "")
		tag := first.Header().Get("X-Magpie-Tag")
		if tag == "" || first.Body.Len() == 0 {
			t.Fatalf("%s: the first answer has tag %q and %d bytes", path, tag, first.Body.Len())
		}
		tags[path] = tag
		if again := get(path, tag); again.Header().Get("X-Magpie-Same") != "1" || again.Body.Len() != 0 {
			t.Errorf("%s: asked with the answer's own tag, got same %q and %d bytes", path, again.Header().Get("X-Magpie-Same"), again.Body.Len())
		}
	}
	// a reading more: its account alone is sent again
	left("b@x.com", 40, time.Hour)
	wantRowsAgain(t, get(history, tags[history]), "accounts", `[0,1]`, "")
}

// The Sessions page's list, ~500 KB, is asked for on every visit, and every
// 1.5 s while a file of it is still being read: a row that changed is sent
// alone, the others as where they are in the list the page has.
func TestSessionsPageSendsRowsThatChanged(t *testing.T) {
	h := sandboxHome(t)
	claude := filepath.Join(h, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	said := func(id, text string, at time.Time) {
		t.Helper()
		f := filepath.Join(claude, "projects", "-work-app", id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		w, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(w, `{"type":"user","timestamp":%q,"message":{"role":"user","content":%q},"cwd":"/work/app","sessionId":%q}`+"\n", at.Format(time.RFC3339), text, id)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 4 {
		said(fmt.Sprintf("sess%d", i), "a plan", at.Add(-time.Duration(i)*time.Minute))
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	const path = "/api/sessions/manage?agent=claude&limit=500&effort=0"
	var tag string
	var first struct {
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
		Total int `json:"total"`
	}
	// a listing may answer with rows still pending: until it stands
	for range 100 {
		w := askedAgain(t, mux, path, tag)
		if w.Header().Get("X-Magpie-Same") == "1" {
			break
		}
		tag = w.Header().Get("X-Magpie-Tag")
		if w = askedAgain(t, mux, path, ""); json.Unmarshal(w.Body.Bytes(), &first) != nil {
			t.Fatal(w.Body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(first.Sessions) != 4 || first.Total != 4 {
		t.Fatalf("the list has %d sessions of %d, want 4", len(first.Sessions), first.Total)
	}
	if w := askedAgain(t, mux, path, tag); w.Header().Get("X-Magpie-Same") != "1" || w.Body.Len() != 0 {
		t.Fatalf("asked with its own tag: same %q and %d bytes", w.Header().Get("X-Magpie-Same"), w.Body.Len())
	}
	last := first.Sessions[3].ID
	said(last, "and another", at.Add(-30*time.Minute))
	wantRowsAgain(t, askedAgain(t, mux, path, tag), "sessions", `[0,3]`, last)
}

// askedAgain is path's answer, asked with the tag of one the page has.
func askedAgain(t *testing.T, mux http.Handler, path, had string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	if had != "" {
		r.Header.Set("X-Magpie-Had", had)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	return w
}

// wantRowsAgain holds w's list, key, to run, the rows the page has, and one
// row sent, with id when given.
func wantRowsAgain(t *testing.T, w *httptest.ResponseRecorder, key, run, id string) {
	t.Helper()
	var ans map[string]json.RawMessage
	var rows []json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &ans); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	json.Unmarshal(ans[key], &rows)
	if d := w.Header().Get("X-Magpie-Delta"); d != key || len(rows) != 2 || string(rows[0]) != run || rows[1][0] != '{' {
		t.Fatalf("one row changed: delta %q and %d rows, want %q with %s and the row: %s", d, len(rows), key, run, w.Body)
	}
	var row struct {
		ID string `json:"id"`
	}
	json.Unmarshal(rows[1], &row)
	if row.ID != id {
		t.Errorf("the row sent is %q's, want %q's", row.ID, id)
	}
}
