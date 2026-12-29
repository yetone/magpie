package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// GokoShiki on Discord: Claude Desktop's connection check, asked for a
// model another computer's magpie serves, was put on a model that magpie
// no longer knew, and Desktop was told "magpie knows no model
// "codex/gpt-6.2-sol"": the list kept here still had it. The check asks
// whether the gateway answers, so it goes on to the model Desktop named.
func TestClaudeDesktopCheckPastAModelTheOtherMagpieLost(t *testing.T) {
	freshRemoteTurns(t)
	freshDicts(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	hop := &hopLog{}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		hop.add(r)
		if m := fmt.Sprint(hop.body(hop.n() - 1)["model"]); m != "fake/m1" {
			writeError(w, provider.Anthropic, http.StatusNotFound, unknownModel(r, m, ""))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"."}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	t.Cleanup(remote.Close)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "rk", Models: []string{"fake/m1", "codex/gpt-6.2-sol"},
		Chat: remote.URL + "/v1", Responses: remote.URL + "/v1", Anthropic: remote.URL}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	if err := provider.SaveGroup(provider.Group{ID: "far", Name: "far", Members: []string{"office/codex/gpt-6.2-sol"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	old := desktopSelectorRoots
	desktopSelectorRoots = func() []string { return []string{root} }
	t.Cleanup(func() { desktopSelectorRoots = old })
	dir := filepath.Join(root, "local-agent-mode-sessions", "a", "b")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	menu := func(m string) {
		t.Helper()
		desktopPicked.Lock()
		desktopPicked.model, desktopPicked.from = "", ""
		desktopPicked.Unlock()
		if err := os.WriteFile(filepath.Join(dir, "cowork_account_settings.json"), []byte(`{"__model_selector_state":{"code":{"model":"`+m+`"}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(why, asked string, want int, hops ...string) string {
		t.Helper()
		noRests() // a model refused before rests, and is then asked last
		at := hop.n()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"`+asked+`","max_tokens":1,"messages":[{"role":"user","content":"."}]}`))
		req.RemoteAddr = "127.0.0.1:5555"
		req.Header.Set("x-api-key", Token+"-claude-desktop")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0) Claude/2.7032.0 Chrome/140.0 Electron/38.0")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var got []string
		for i := at; i < hop.n(); i++ {
			got = append(got, fmt.Sprint(hop.body(i)["model"]))
		}
		if rec.Code != want || strings.Join(got, " ") != strings.Join(hops, " ") {
			t.Errorf("%s: %d %s; asked the other magpie for %q, want %d and %q", why, rec.Code, rec.Body, got, want, hops)
		}
		return rec.Body.String()
	}

	menu("office/codex/gpt-6.2-sol")
	check("the menu's model gone there", "office/fake/m1", 200, "codex/gpt-6.2-sol", "fake/m1")
	menu("group/far")
	check("the menu's group of one gone there", "office/fake/m1", 200, "codex/gpt-6.2-sol", "fake/m1")
	menu("")
	if err := provider.SetModelOrder("claude-desktop", []string{"office/codex/gpt-6.2-sol", "office/fake/m1"}); err != nil {
		t.Fatal(err)
	}
	check("the first listed gone there", "office/fake/m1", 200, "codex/gpt-6.2-sol", "fake/m1")

	// one that is there is asked alone, and a check asked for the gone
	// model itself says so
	menu("office/fake/m1")
	check("the menu's model there", "office/codex/gpt-6.2-sol", 200, "fake/m1")
	menu("office/codex/gpt-6.2-sol")
	if said := check("asked for the gone one", "office/codex/gpt-6.2-sol", 404, "codex/gpt-6.2-sol"); !strings.Contains(said, "gpt-6.2-sol") {
		t.Errorf("asked for the gone one: %s", said)
	}
}
