package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The editor's Allowed agents (CyberCaius on Discord: their subscription
// for Claude Code alone) writes through provider/onlyagents: the provider's
// view says them, the provider's own save after it keeps them, an agent
// left out finds the provider among what its list lacks, with why, and none
// lets every agent use it again.
func TestOnlyAgentsRoute(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "https://example.invalid/v1", Key: "sk-0", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(action string, body any) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(string(b))))
		return w
	}
	view := func(w *httptest.ResponseRecorder) []string {
		t.Helper()
		var state providersJSON
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		for _, p := range state.Providers {
			if p.ID == "relay" {
				return p.OnlyAgents
			}
		}
		t.Fatal("no relay in the view")
		return nil
	}
	left := func(agentID string) string {
		for _, l := range agentLeftOut(agentID, nil) {
			if l.ID == "relay" {
				return l.Reason
			}
		}
		return ""
	}
	if got := view(post("onlyagents", map[string]any{"id": "relay", "agents": []string{"claude", "magpie"}})); !slices.Equal(got, []string{"claude", "magpie"}) {
		t.Fatalf("the view says %v", got)
	}
	if codex, claude := left("codex"), left("claude"); codex != "kept" || claude == "kept" {
		t.Errorf("left out of Codex's list: %q, of Claude Code's: %q; want kept for Codex alone", codex, claude)
	}
	// the editor's save, which carries no agents, keeps them
	if got := view(post("save", map[string]any{"id": "relay", "from": "relay", "name": "Relay 2", "chat": "https://example.invalid/v1"})); !slices.Equal(got, []string{"claude", "magpie"}) {
		t.Fatalf("after the editor's save: %v", got)
	}
	if w := post("onlyagents", map[string]any{"id": "relay", "agents": []string{" "}}); w.Code == 200 {
		t.Error("an agent with no name was taken")
	}
	if got := view(post("onlyagents", map[string]any{"id": "relay", "agents": []string{}})); len(got) != 0 {
		t.Fatalf("let go: %v", got)
	}
	if got := left("codex"); got == "kept" {
		t.Error("let go, it is still kept from Codex")
	}
}
