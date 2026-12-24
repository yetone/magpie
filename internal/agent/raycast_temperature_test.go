package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #8146: the providers.yaml magpie writes for Raycast said
// abilities.temperature.supported: true for copilot/auto and for models
// whose provider refuses temperature. Copilot's Auto picks its model per
// request, and one it picks (gpt-6-luna) refuses temperature, Copilot
// answering 400 "Unsupported parameter: 'temperature' is not supported
// with this model." Auto and temperature-rejecting models now advertise
// temperature: {supported: false}, while a hand-picked model keeps what
// its catalog says.
func TestRaycastAutoSaysNoTemperature(t *testing.T) {
	home := syncHome(t)
	provider.ForgetCopilotForTest()

	var mu sync.Mutex
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			mu.Lock()
			defer mu.Unlock()
			io.WriteString(w, `{"data":[
			  {"id":"gpt-6-luna","name":"GPT-6 Luna","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions"],"capabilities":{"type":"chat"}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			json.NewEncoder(w).Encode(map[string]any{"token": "sess", "expires_at": time.Now().Add(time.Hour).Unix(), "endpoints": map[string]string{"api": api.URL}})
			return
		}
		io.WriteString(w, `{"copilot_plan":"individual","access_type_sku":"free_educational_quota"}`)
	}))
	defer gh.Close()
	oldTok, oldUser := provider.CopilotTokenURL, provider.CopilotUserURL
	provider.CopilotTokenURL, provider.CopilotUserURL = gh.URL+"/token", gh.URL+"/user"
	defer func() { provider.CopilotTokenURL, provider.CopilotUserURL = oldTok, oldUser }()

	cfg := os.Getenv("XDG_CONFIG_HOME")
	os.MkdirAll(filepath.Join(cfg, "github-copilot"), 0o755)
	os.WriteFile(filepath.Join(cfg, "github-copilot", "apps.json"),
		[]byte(`{"github.com:Iv1.x":{"user":"student","oauth_token":"gho_student8146"}}`), 0o600)
	if ls := provider.RefreshLists(context.Background()); !slices.ContainsFunc(ls, func(l provider.Listed) bool { return l.ID == "copilot" && l.Err == nil }) {
		t.Fatalf("Copilot's list wasn't fetched: %+v", ls)
	}

	// also verify a provider model whose live catalog sets temperature: false
	no, yes := false, true
	if err := catalog.SaveLive("relay", "https://relay.example/v1", []catalog.Model{
		{ID: "strict", Name: "Strict", Temperature: &no},
		{ID: "plain", Name: "Plain", Temperature: &yes},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{
		ID: "relay", Name: "Relay", Key: "k",
		Chat: "https://relay.example/v1", Models: []string{"strict", "plain"},
	}); err != nil {
		t.Fatal(err)
	}

	a := raycast(home)
	f := a.Field("provider")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}

	got := raycastRead(t, a.Path)
	m := raycastOf(got, magpieID)
	if m == nil {
		t.Fatalf("magpie's entry is gone:\n%s", readFile(a.Path))
	}
	want := map[string]bool{
		"copilot/auto":       false,
		"copilot/gpt-6-luna": true,
		"relay/strict":       false,
		"relay/plain":        true,
	}
	seen := map[string]bool{}
	for _, x := range m.Models {
		expected, check := want[x.ID]
		if !check {
			continue
		}
		ab, ok := x.Abilities["temperature"]
		if !ok || ab.Supported == nil {
			t.Fatalf("%s missing abilities.temperature.supported:\n%s", x.ID, readFile(a.Path))
		}
		seen[x.ID] = true
		if *ab.Supported != expected {
			t.Errorf("%s temperature.supported = %v, want %v in\n%s", x.ID, *ab.Supported, expected, readFile(a.Path))
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("%s not listed in providers.yaml:\n%s", id, readFile(a.Path))
		}
	}
}
