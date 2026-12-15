package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// lmio07426558 on X, after v0.1.6375 ("没有持续这个选项"): a relay's
// GPT-6.3 Astra, asked on Responses and Anthropic's Messages with its API
// on Auto, showed 低 中 高 很高 最高 in the provider editor and no 持续.
// The editor's levels are the list's with Persistent where the provider
// asks the model on Responses, and unticking it there keeps it from the
// agents' lists, as any level.
func TestProviderEditorOffersPersistentOnResponses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Responses: "https://relay.invalid/v1", Anthropic: "https://relay.invalid", Models: []string{"gpt-6.3-astra", "gpt-6.3-sol"}},
		{ID: "chatrelay", Name: "Chat relay", Key: "k", Chat: "https://chat.invalid/v1", Models: []string{"gpt-6.3-astra"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		var ms []catalog.Model
		for _, m := range p.Models {
			ms = append(ms, catalog.Model{ID: m, Efforts: levels})
		}
		if err := catalog.SaveLive(p.ID, p.Base(p.Speaks()[0]), ms); err != nil {
			t.Fatal(err)
		}
	}
	editor := func() map[string][]string {
		t.Helper()
		mux := http.NewServeMux()
		providerRoutes(mux, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var state providersJSON
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, p := range state.Providers {
			for _, m := range p.Models {
				out[p.ID+"/"+m.ID] = m.Efforts
			}
		}
		return out
	}
	withPersistent := append(slices.Clone(levels), "persistent")
	got := editor()
	for ref, want := range map[string][]string{"relay/gpt-6.3-astra": withPersistent, "relay/gpt-6.3-sol": levels, "chatrelay/gpt-6.3-astra": levels} {
		if !slices.Equal(got[ref], want) {
			t.Errorf("the editor's levels for %s: %v, want %v", ref, got[ref], want)
		}
	}
	agents := func() []string {
		t.Helper()
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range provider.EntriesOf(*p, []catalog.Model{{ID: "gpt-6.3-astra", Efforts: levels}}) {
			return e.Efforts
		}
		return nil
	}
	if e := agents(); !slices.Contains(e, "persistent") {
		t.Fatalf("the agents' levels: %v", e)
	}
	// 持续 unticked, the rest kept
	if err := provider.SetModelEfforts("relay/gpt-6.3-astra", levels); err != nil {
		t.Fatal(err)
	}
	if e := agents(); slices.Contains(e, "persistent") {
		t.Errorf("unticked, the agents' levels still: %v", e)
	}
}
