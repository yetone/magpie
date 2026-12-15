package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #8645 (imty42): with Model IDs as names on, magpie's own window names
// each model by the provider/model id the agents' lists give it, so the
// ~500 names of the form "codex/gpt-5.5": "codex/gpt-5.5" kept for that can
// go: a provider's model list and its image and video models, the Agents
// page's list and the Routing page's models. A name the user gave a model
// is kept, as is a routing group's; with the switch off nothing changes.
func TestWindowFollowsModelIDsAsNames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"sol-1", "luna-2"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName("relay/luna-2", "My Luna"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "fast", Name: "Fast", Members: []string{"relay/sol-1"}}); err != nil {
		t.Fatal(err)
	}
	art := provider.Provider{ID: "art", Name: "Art", Responses: "http://127.0.0.1:1/v1", Key: "k"}
	if err := provider.Save(art); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("art", art.Responses, []catalog.Model{{ID: "text"}, {ID: "gpt-image-2", Name: "GPT Image 2", Draws: true}, {ID: "sora-2", Name: "Sora 2", Films: true}}); err != nil {
		t.Fatal(err)
	}
	drawName := func() string {
		p, err := provider.Find("art")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil).DrawNames["gpt-image-2"]
	}
	// its video models likewise (baijiu on Discord)
	filmName := func() string {
		p, err := provider.Find("art")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil).FilmNames["sora-2"]
	}
	codex, err := agent.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	names := func() (checklist, agents, routing map[string]string) {
		t.Helper()
		checklist, agents, routing = map[string]string{}, map[string]string{}, map[string]string{}
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range providerInfo(*p, nil).Models {
			checklist[m.ID] = m.Name
		}
		for _, m := range agentModelList(codex) {
			agents[m.ID] = m.Name
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/groups", nil))
		var g struct{ Models []modelRef }
		if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil {
			t.Fatalf("%v: %s", err, w.Body)
		}
		for _, m := range g.Models {
			routing[m.ID] = m.Name
		}
		return
	}
	c, a, r := names()
	if c["sol-1"] == "relay/sol-1" || a["relay/sol-1"] == "relay/sol-1" || r["relay/sol-1"] == "relay/sol-1" || c["luna-2"] != "My Luna" {
		t.Fatalf("off: checklist %v, agents %v, routing %v", c, a, r)
	}
	if d, f := drawName(), filmName(); d != "GPT Image 2" || f != "Sora 2" {
		t.Fatalf("off: image model %q, video model %q", d, f)
	}
	group := a["group/fast"]
	if err := provider.SetSuffixMode(provider.SuffixID); err != nil {
		t.Fatal(err)
	}
	c, a, r = names()
	if c["sol-1"] != "relay/sol-1" || c["luna-2"] != "My Luna" {
		t.Errorf("provider's list: %v", c)
	}
	if a["relay/sol-1"] != "relay/sol-1" || a["relay/luna-2"] != "My Luna" || a["group/fast"] != group || group == "" {
		t.Errorf("Agents page: %v (the group was %q)", a, group)
	}
	if r["relay/sol-1"] != "relay/sol-1" || r["relay/luna-2"] != "My Luna" {
		t.Errorf("Routing page: %v", r)
	}
	if d := drawName(); d != "art/gpt-image-2" {
		t.Errorf("a provider's image models: %q", d)
	}
	if f := filmName(); f != "art/sora-2" {
		t.Errorf("a provider's video models: %q", f)
	}
}
