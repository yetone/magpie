package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// star_flow_ai on X: in the Add provider sheet a model couldn't be
// tested; only once the provider was saved and its editor opened again.
// The test action found the provider by its saved id. An Add form's test
// (new) is asked with the form as it stands, a copy's with the key of the
// one it copies, and nothing is written: no provider is added, and a base
// URL answered only under /v1 isn't set on the provider copied.
func TestUnsavedProviderIsTested(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	up := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(rw, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-typed" && r.Header.Get("Authorization") != "Bearer sk-saved" {
			rw.WriteHeader(http.StatusUnauthorized)
			_, _ = rw.Write([]byte(`{"error":{"message":"Invalid token"}}`))
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"choices":[{"message":{"content":"hi"}}]}`))
	}))
	t.Cleanup(up.Close)
	// saved with its base short of the /v1 its API is under
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL, Icon: "generic", Key: "sk-saved", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	ask := func(body map[string]any) []provider.Result {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/test", strings.NewReader(string(b))))
		var out struct{ Results []provider.Result }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK || len(out.Results) == 0 {
			t.Fatalf("%v: %d %s", body, w.Code, w.Body)
		}
		return out.Results
	}

	// a custom provider typed in the Add form: its URL and key
	got := ask(map[string]any{"new": true, "typed": true, "chat": up.URL + "/v1", "key": "sk-typed", "test": []string{"m", "n"}})
	if len(got) != 2 || !got[0].OK || got[0].Model != "m" || !got[1].OK || got[1].Model != "n" {
		t.Fatalf("the typed provider's models: %+v", got)
	}
	// and its key typed wrong is the vendor's refusal, not the form's
	if got := ask(map[string]any{"new": true, "typed": true, "chat": up.URL + "/v1", "key": "sk-wrong", "test": []string{"m"}}); got[0].OK || got[0].Status != http.StatusUnauthorized {
		t.Fatalf("a wrong key typed: %+v", got)
	}

	// a preset's, at the URL typed over its own
	if got := ask(map[string]any{"new": true, "typed": true, "preset": "openai", "name": "Mine", "chat": up.URL + "/v1", "key": "sk-typed", "test": []string{"m"}}); !got[0].OK {
		t.Fatalf("the preset's model: %+v", got)
	}

	// a copy of relay, its key not typed, at relay's URL: answered under
	// /v1, which the copy's form is told (V1) and relay is left without
	got = ask(map[string]any{"new": true, "typed": true, "copyOf": "relay", "chat": up.URL, "test": []string{"m"}})
	if !got[0].OK || got[0].V1 != up.URL+"/v1" {
		t.Fatalf("the copy's model: %+v", got)
	}
	// its endpoints' test, as the Add form's Test asks it
	got = ask(map[string]any{"new": true, "typed": true, "copyOf": "relay", "chat": up.URL + "/v1"})
	if !got[0].OK || got[0].Protocol != provider.Chat {
		t.Fatalf("the copy's endpoints: %+v", got)
	}

	if p, err := provider.Find("relay"); err != nil || p.Chat != up.URL || p.Key != "sk-saved" {
		t.Fatalf("a test wrote to the provider copied: %+v %v", p, err)
	}
	for _, p := range provider.All() {
		if p.ID != "relay" && strings.HasPrefix(p.Chat, up.URL) {
			t.Fatalf("a test added a provider: %+v", p)
		}
	}
}
