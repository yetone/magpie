package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A provider whose vendor list names image models says which, for its
// editor to list apart from the models agents chat with.
func TestProviderInfoListsImageModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[{"id":"gpt-5.5"},{"id":"gpt-image-2"},{"id":"flux-kontext-pro"}]}`)
	}))
	defer up.Close()
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "key"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	j := providerInfo(p, nil)
	if got := strings.Join(j.DrawIDs, ","); got != "gpt-image-2,flux-kontext-pro" || j.Draws != 2 || j.DrawPicks {
		t.Fatalf("drawIds %q draws %d, vendor picks %v", got, j.Draws, j.DrawPicks)
	}
	for _, m := range j.Models {
		if m.ID != "gpt-5.5" {
			t.Fatalf("image model %s among the chat ones", m.ID)
		}
	}
}

// Unticked image models (HiddenDrawers) stay in DrawIDs so the editor can
// tick them back, but are left out of Draws so the Providers row doesn't
// still say "1 image model" once every chat and image model is unticked
// (#10244). DrawPicks still reflects DrawIDs for the editor hint.
func TestProviderInfoExcludesHiddenImageModelsFromDraws(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[{"id":"gpt-5.5"},{"id":"gpt-image-2"},{"id":"flux-kontext-pro"}]}`)
	}))
	defer up.Close()
	p := provider.Provider{
		ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "key",
		NoModels: true, HiddenDrawers: []string{"flux-kontext-pro"},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	j := providerInfo(p, nil)
	if got := strings.Join(j.DrawIDs, ","); got != "gpt-image-2,flux-kontext-pro" || j.Draws != 1 || strings.Join(j.HiddenDrawers, ",") != "flux-kontext-pro" {
		t.Fatalf("one hidden: drawIds %q draws %d hidden %v", got, j.Draws, j.HiddenDrawers)
	}

	p.HiddenDrawers = []string{"gpt-image-2", "flux-kontext-pro"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	j = providerInfo(p, nil)
	if got := strings.Join(j.DrawIDs, ","); got != "gpt-image-2,flux-kontext-pro" || j.Draws != 0 || len(j.HiddenDrawers) != 2 {
		t.Fatalf("all hidden: drawIds %q draws %d hidden %v", got, j.Draws, j.HiddenDrawers)
	}
	raw, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"draws":`) {
		t.Fatalf("all hidden: json still carries draws: %s", raw)
	}

	// ChatGPT (vendor-picked drawer): unticking its image model drops Draws
	// to 0 while DrawPicks stays true for the editor's image-model note.
	cg := provider.Provider{
		ID: "openai", Name: "ChatGPT", Preset: "openai",
		Responses: "https://chatgpt.com/backend-api/codex",
		Account:   &provider.Account{Agent: "codex", User: "u@example.com"},
		NoModels:  true, HiddenDrawers: []string{"gpt-image-2"},
	}
	j = providerInfo(cg, nil)
	if len(j.DrawIDs) == 0 || j.Draws != 0 || !j.DrawPicks || len(j.HiddenDrawers) != len(j.DrawIDs) {
		t.Fatalf("chatgpt hidden: drawIds %v draws %d drawPicks %v hidden %v", j.DrawIDs, j.Draws, j.DrawPicks, j.HiddenDrawers)
	}
}
