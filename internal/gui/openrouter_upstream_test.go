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

type upstreamFake func(*http.Request) (*http.Response, error)

func (f upstreamFake) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// weir2009 on X: an OpenRouter provider's model is sent to one provider of
// OpenRouter's from its Model settings. /api/providers says which
// providers pick one (picksUpstream) and each model's pick, the editor's
// save keeps it (modelPrefs' upstream) and gives OpenRouter's choice back
// with "", and the Upstream menu's list comes from OpenRouter's public
// endpoints (its real reply, faked here: nothing reaches the network).
func TestOpenRouterUpstreamPick(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	fixture, err := os.ReadFile("../provider/testdata/openrouter_endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = upstreamFake(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "openrouter.ai" && r.URL.Path == "/api/v1/models/deepseek/deepseek-chat-v3.1/endpoints" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(fixture))), Request: r}, nil
		}
		// the save reads OpenRouter's list again
		if r.URL.Host == "openrouter.ai" && r.URL.Path == "/api/v1/models" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"deepseek/deepseek-chat-v3.1","name":"DeepSeek: DeepSeek V3.1","context_length":163840}]}`)), Request: r}, nil
		}
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	or, err := provider.FromPreset("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	or.ID, or.Key, or.Models = "openrouter", "sk-or-v1-test", []string{"deepseek/deepseek-chat-v3.1"}
	for _, p := range []provider.Provider{or, {ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1", Models: []string{"deepseek/deepseek-chat-v3.1"}}} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	do := func(method, path, body string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	info := func(id string) providerJSON {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil)
	}
	upstreamOf := func() string {
		t.Helper()
		for _, m := range info("openrouter").Models {
			if m.ID == "deepseek/deepseek-chat-v3.1" {
				return m.Upstream
			}
		}
		t.Fatal("the model isn't listed")
		return ""
	}
	if !info("openrouter").PicksUpstream || info("relay").PicksUpstream {
		t.Fatal("picksUpstream: OpenRouter's should, the relay's shouldn't")
	}

	var list []provider.Upstream
	if err := json.Unmarshal([]byte(do("GET", "/api/openrouter/endpoints?provider=openrouter&model=deepseek/deepseek-chat-v3.1", "", 200)), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Slug != "deepinfra/fp4" || list[0].Name != "DeepInfra" {
		t.Fatalf("list %+v", list)
	}
	do("GET", "/api/openrouter/endpoints?provider=relay&model=deepseek/deepseek-chat-v3.1", "", 400)

	const base = `"id":"openrouter","from":"openrouter","name":"OpenRouter","preset":"openrouter","key":""`
	do("POST", "/api/provider/save", `{`+base+`,"modelPrefs":{"deepseek/deepseek-chat-v3.1":{"upstream":"deepinfra/fp4"}}}`, 200)
	if got := upstreamOf(); got != "deepinfra/fp4" {
		t.Fatalf("saved %q", got)
	}
	do("POST", "/api/provider/save", `{`+base+`,"modelPrefs":{"deepseek/deepseek-chat-v3.1":{"upstream":""}}}`, 200)
	if got := upstreamOf(); got != "" {
		t.Fatalf("OpenRouter's choice left %q", got)
	}
	do("POST", "/api/provider/save", `{"id":"relay","from":"relay","name":"Relay","key":"","chat":"https://relay.example/v1","modelPrefs":{"deepseek/deepseek-chat-v3.1":{"upstream":"deepinfra"}}}`, 400)
}
