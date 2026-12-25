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

// MiPoNianYou on X: a custom provider's Astra had no Persistent and there
// was nowhere to give it one. The page is told a key's provider may be
// given it (persists), a model whose levels aren't known offers it beside
// them where the provider has a Responses URL, and one the user set shows
// with the rest, until the model is asked on Chat, which can't say it.
func TestProviderEditorGivesPersistentByHand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	given := append(slices.Clone(levels), "persistent")
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Responses: "https://relay.invalid/v1", Chat: "https://relay.invalid/v1", Models: []string{"house-day", "house-plain"}},
		{ID: "chatrelay", Name: "Chat relay", Key: "k", Chat: "https://chat.invalid/v1", Models: []string{"house-plain"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, p.Base(p.Speaks()[0]), []catalog.Model{{ID: "house-day", Efforts: levels}, {ID: "house-plain"}}); err != nil {
			t.Fatal(err)
		}
	}
	editor := func() (map[string]modelJSON, map[string]bool) {
		t.Helper()
		mux := http.NewServeMux()
		providerRoutes(mux, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var state providersJSON
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		out, persists := map[string]modelJSON{}, map[string]bool{}
		for _, p := range state.Providers {
			persists[p.ID] = p.Persists
			for _, m := range p.Models {
				out[p.ID+"/"+m.ID] = m
			}
		}
		return out, persists
	}
	got, persists := editor()
	if !persists["relay"] || !persists["chatrelay"] {
		t.Errorf("persists: %v", persists)
	}
	if m := got["relay/house-day"]; !slices.Equal(m.Efforts, levels) || m.Override {
		t.Errorf("with nobody's word: %v, override %v", m.Efforts, m.Override)
	}
	if m := got["relay/house-plain"]; !m.Given || !slices.Contains(m.Efforts, "persistent") || len(m.Kept) != 0 {
		t.Errorf("a model whose levels aren't known: %v, given %v, kept %v", m.Efforts, m.Given, m.Kept)
	}
	if m := got["chatrelay/house-plain"]; !m.Given || slices.Contains(m.Efforts, "persistent") {
		t.Errorf("one at a provider with a Chat URL alone: %v, given %v", m.Efforts, m.Given)
	}
	if err := provider.SetModelPrefs("relay", map[string]provider.ModelPref{"house-day": {Override: &given}, "house-plain": {Efforts: &[]string{"high", "persistent"}}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		api       string
		day, kept []string
	}{{"", given, []string{"high", "persistent"}}, {"chat", levels, []string{"high"}}} {
		for _, m := range []string{"house-day", "house-plain"} {
			if err := provider.SetModelAPI("relay/"+m, c.api); err != nil {
				t.Fatal(err)
			}
		}
		got, _ = editor()
		if m := got["relay/house-day"]; !slices.Equal(m.Efforts, c.day) || !m.Override || !slices.Equal(m.ListedEfforts, levels) {
			t.Errorf("asked on %q: %v over the list's %v, override %v", c.api, m.Efforts, m.ListedEfforts, m.Override)
		}
		if m := got["relay/house-plain"]; !slices.Equal(m.Kept, c.kept) {
			t.Errorf("asked on %q: %v kept, want %v", c.api, m.Kept, c.kept)
		}
	}
}
