package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Alex on Discord, magpie in Docker: a Claude account added in the
// browser UI by setup-token or by import never ran the sign-in that
// downloads Claude Code, and its requests asked for `magpie claude-code
// install` typed into the container. Adding one starts magpie's download
// (provider.FetchClaudeCode); a file that adds no Claude account doesn't.
func TestClaudeAccountAddedStartsClaudeCodeDownload(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	old := fetchClaudeCode
	t.Cleanup(func() { fetchClaudeCode = old })
	started := 0
	fetchClaudeCode = func() (bool, error) { started++; return true, nil }
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		return w
	}

	if w := post("/api/signin/claude-token", map[string]string{"token": "sk-ant-oat01-fetch-abcdefghijklmnopqrstuvwxyz0123456789"}); w.Code != 200 {
		t.Fatalf("setup-token: %d %s", w.Code, w.Body)
	}
	if started != 1 {
		t.Fatalf("a setup-token account started %d downloads, want 1", started)
	}

	if w := post("/api/signin/claude-token", map[string]string{"token": "not a token"}); w.Code == 200 {
		t.Fatalf("a bad token: %d %s", w.Code, w.Body)
	}
	// the statuses of an import's results
	statuses := func(w *httptest.ResponseRecorder) []string {
		var out struct {
			Results []struct {
				Status string `json:"status"`
			} `json:"results"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		var st []string
		for _, r := range out.Results {
			st = append(st, r.Status)
		}
		return st
	}
	if w := post("/api/signin/import", map[string]any{"agent": "claude", "files": []string{"nothing to import"}}); w.Code == 200 && slices.Contains(statuses(w), "added") {
		t.Fatalf("a file with no account: %d %s", w.Code, w.Body)
	}
	if started != 1 {
		t.Fatalf("no account added, yet %d downloads started", started-1)
	}

	w := post("/api/signin/import", map[string]any{"agent": "claude", "files": []string{"sk-ant-oat01-import-abcdefghijklmnopqrstuvwxyz0123456789"}})
	if w.Code != 200 || !slices.Equal(statuses(w), []string{"added"}) {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	if started != 2 {
		t.Fatalf("an imported Claude account started %d downloads, want 1", started-1)
	}
}
