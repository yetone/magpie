package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A Jev preset saved with the endpoint its gateway's docs give keeps it —
// Cloudflare's names the account — and one saved without keeps the preset's.
func TestProviderSaveDecideEndpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	const own = "http://127.0.0.1:1/client/v4/accounts/abc123/ai/run"
	post(`{"id":"cloudflare-jev","preset":"cloudflare-jev","key":"k","decide":"` + own + `/ ","new":true}`)
	p, err := provider.Find("cloudflare-jev")
	if err != nil || p.Decide != own {
		t.Fatalf("%v %q", err, p.Decide)
	}
	// saved again without one, as a key-only edit from before: the preset's
	post(`{"id":"cloudflare-jev","from":"cloudflare-jev","preset":"cloudflare-jev"}`)
	pr, _ := provider.FromPreset("cloudflare-jev")
	if p, _ := provider.Find("cloudflare-jev"); p.Decide != pr.Decide {
		t.Fatalf("%q, want %q", p.Decide, pr.Decide)
	}
	// a preset with no decision API isn't given one
	post(`{"id":"deepseek","preset":"deepseek","key":"k","decide":"` + own + `","new":true}`)
	if p, _ := provider.Find("deepseek"); p.Decide != "" {
		t.Fatalf("deepseek got %q", p.Decide)
	}
}

// Anotiaww on X: Google's fetched list names decision models as
// models/gemini-decision-<n> while DecisionModels returns their bare canonical
// ids. The provider editor folds each alias onto its canonical entry (and any
// picked alias onto chosen/exposed) so no duplicate chip sits outside deciders.
func TestProviderInfoFoldsDecisionAliases(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	g, err := provider.FromPreset("google")
	if err != nil {
		t.Fatal(err)
	}
	g.Key = "AIza-test"
	g.Models = []string{"models/gemini-4-neon", "models/gemini-decision-2"}
	if err := provider.Save(g); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("google", provider.AIStudioChat, []catalog.Model{
		{ID: "models/gemini-4-neon", Name: "Gemini 4 Neon"},
		{ID: "models/gemini-decision-1", Name: "Gemini Decision 1"},
		{ID: "models/gemini-decision-2", Name: "Gemini Decision 2"},
	}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("google")
	if err != nil {
		t.Fatal(err)
	}
	info := providerInfo(*p, nil)
	var ids []string
	onByID := map[string]bool{}
	for _, m := range info.Models {
		ids = append(ids, m.ID)
		onByID[m.ID] = m.On
	}
	for _, dup := range []string{"models/gemini-decision-1", "models/gemini-decision-2"} {
		if slices.Contains(ids, dup) {
			t.Errorf("duplicate alias %q kept in info.Models: %v", dup, ids)
		}
	}
	for _, want := range []string{"models/gemini-4-neon", "gemini-decision-1", "gemini-decision-2"} {
		if !slices.Contains(ids, want) {
			t.Errorf("missing %q in info.Models: %v", want, ids)
		}
	}
	if info.Deciders == nil || !slices.Contains(*info.Deciders, "gemini-decision-1") || !slices.Contains(*info.Deciders, "gemini-decision-2") {
		t.Errorf("unexpected deciders: %v", info.Deciders)
	}
	if !onByID["gemini-decision-2"] {
		t.Errorf("picked alias models/gemini-decision-2 did not fold on=true onto gemini-decision-2: %v", onByID)
	}
	if !slices.Contains(info.Chosen, "gemini-decision-2") || slices.Contains(info.Chosen, "models/gemini-decision-2") {
		t.Errorf("chosen did not fold alias: %v", info.Chosen)
	}
}

// Anotiaww on X: switching a model's API in the editor (e.g. to System One)
// and clicking Test this model before Save must probe the staged API without
// writing settings; staging "" clears a saved override back to Auto.
func TestProviderTestUsesStagedModelAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var mu sync.Mutex
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/systemone":
			io.WriteString(w, `{"answers":{"ok":{"type":"noul","noul":0.9}}}`)
		case "/v1/messages":
			io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
		case "/v1/chat/completions":
			io.WriteString(w, `{"id":"c1","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)

	if err := provider.Save(provider.Provider{
		ID:        "relay",
		Name:      "Relay",
		Key:       "k",
		Chat:      up.URL + "/v1",
		Anthropic: up.URL,
		Decide:    up.URL + "/v1",
		Models:    []string{"m1"},
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	runTest := func(body string) (string, bool) {
		t.Helper()
		mu.Lock()
		paths = nil
		mu.Unlock()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/test", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var out struct {
			Results []provider.Result `json:"results"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Results) != 1 {
			t.Fatalf("bad response: %s", w.Body.String())
		}
		return string(out.Results[0].Protocol), out.Results[0].OK
	}
	lastPath := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(paths)
	}

	// Staged System One hits /v1/systemone before Save.
	proto, ok := runTest(`{"id":"relay","typed":true,"test":["m1"],"modelPrefs":{"m1":{"api":"decide"}}}`)
	if !ok || proto != "decide" || !slices.Equal(lastPath(), []string{"/v1/systemone"}) {
		t.Fatalf("staged decide: ok=%v proto=%q paths=%v", ok, proto, lastPath())
	}
	// Staged Anthropic hits /v1/messages before Save.
	proto, ok = runTest(`{"id":"relay","typed":true,"test":["m1"],"modelPrefs":{"m1":{"api":"anthropic"}}}`)
	if !ok || proto != "anthropic" || !slices.Equal(lastPath(), []string{"/v1/messages"}) {
		t.Fatalf("staged anthropic: ok=%v proto=%q paths=%v", ok, proto, lastPath())
	}
	// Nothing was persisted to settings.
	if got := settings.Load().ModelAPIs["relay/m1"]; got != "" {
		t.Fatalf("staged test wrote ModelAPIs: %q", got)
	}
	// Saved decide overridden back to "" (Auto) probes chat again.
	if err := provider.SetModelAPI("relay/m1", "decide"); err != nil {
		t.Fatal(err)
	}
	proto, ok = runTest(`{"id":"relay","typed":true,"test":["m1"],"modelPrefs":{"m1":{"api":""}}}`)
	if !ok || proto != "chat" || !slices.Equal(lastPath(), []string{"/v1/chat/completions"}) {
		t.Fatalf("staged clear to auto: ok=%v proto=%q paths=%v", ok, proto, lastPath())
	}
}
