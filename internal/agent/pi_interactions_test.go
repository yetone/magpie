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
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// wv4kvKSQAWfm4Nq on X: Copilot's gemini-4-neon answers on
// /v1beta/interactions, but Pi was given it on Chat. Pi's models.json now
// names a Copilot model whose list says "/interactions" on
// google-interactions, at the gateway's /v1beta, and has Pi send the key
// as an Authorization header (authHeader: pi-ai's google-interactions
// sends no apiKey of its own, and from 1.10.0 no model's headers); for a
// Pi of 1.9.0 on alone, in Pi's own folder alone, not where Raft reads
// that folder too, and never over an api or authHeader the user set.
func TestPiCopilotInteractions(t *testing.T) {
	home := syncHome(t)
	t.Setenv("SLOCK_HOME", "")
	provider.ForgetCopilotForTest()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"data":[
		  {"id":"gemini-4-neon","name":"Gemini 4 Neon","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions","/interactions"],"capabilities":{"type":"chat","supports":{"reasoning_effort":["low","medium","high","xhigh"]}}},
		  {"id":"gpt-6-luna","name":"GPT-6 Luna","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions"],"capabilities":{"type":"chat"}}]}`)
	}))
	defer api.Close()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			json.NewEncoder(w).Encode(map[string]any{"token": "sess", "expires_at": time.Now().Add(time.Hour).Unix(), "endpoints": map[string]string{"api": api.URL}})
			return
		}
		io.WriteString(w, `{"copilot_plan":"individual"}`)
	}))
	defer gh.Close()
	oldTok, oldUser := provider.CopilotTokenURL, provider.CopilotUserURL
	provider.CopilotTokenURL, provider.CopilotUserURL = gh.URL+"/token", gh.URL+"/user"
	defer func() { provider.CopilotTokenURL, provider.CopilotUserURL = oldTok, oldUser }()
	cfg := os.Getenv("XDG_CONFIG_HOME")
	os.MkdirAll(filepath.Join(cfg, "github-copilot"), 0o755)
	os.WriteFile(filepath.Join(cfg, "github-copilot", "apps.json"), []byte(`{"github.com:Iv1.x":{"user":"neon","oauth_token":"gho_neon"}}`), 0o600)
	if ls := provider.RefreshLists(context.Background()); !slices.ContainsFunc(ls, func(l provider.Listed) bool { return l.ID == "copilot" && l.Err == nil }) {
		t.Fatalf("Copilot's list wasn't fetched: %+v", ls)
	}
	// the gateway's own memory of what Copilot named is gone, as after a
	// restart: what the kept list says is enough
	provider.ForgetCopilotForTest()

	const gw = "http://127.0.0.1:17325"
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:17325")
	version := "1.10.0"
	old := piVersion
	piVersion = func() string { return version }
	t.Cleanup(func() { piVersion = old })

	modelOf := func(t *testing.T, path, id string) (map[string]any, map[string]any) {
		t.Helper()
		p := providerAt(t, path, "providers")
		for _, raw := range p["models"].([]any) {
			if m := raw.(map[string]any); m["id"] == id {
				return p, m
			}
		}
		t.Fatalf("%s not in %s:\n%s", id, path, readFile(path))
		return nil, nil
	}
	onChat := func(t *testing.T, m map[string]any) {
		t.Helper()
		if m["api"] != nil || m["baseUrl"] != nil || m["headers"] != nil {
			t.Errorf("model is no longer on its provider's Chat: %v", m)
		}
	}

	a := pi(home)
	path := filepath.Join(filepath.Dir(a.Path), "models.json")
	if err := a.Field("model").Set("magpie/copilot/gemini-4-neon"); err != nil {
		t.Fatal(err)
	}
	p, m := modelOf(t, path, "copilot/gemini-4-neon")
	key, _ := p["apiKey"].(string)
	if key == "" || p["api"] != "openai-completions" || p["baseUrl"] != gw+"/v1" {
		t.Fatalf("provider changed: %v", p)
	}
	if m["api"] != "google-interactions" || m["baseUrl"] != gw+"/v1beta" {
		t.Fatalf("gemini-4-neon isn't on google-interactions: %v\n%s", m, readFile(path))
	}
	if p["authHeader"] != true || m["headers"] != nil {
		t.Errorf("Pi isn't handed the key for Interactions: authHeader %v, model headers %v", p["authHeader"], m["headers"])
	}
	// pi-ai's Google resolver takes xhigh on google-interactions
	if l, _ := m["thinkingLevelMap"].(map[string]any); l["xhigh"] == nil {
		t.Errorf("xhigh hidden on google-interactions: %v", m["thinkingLevelMap"])
	}
	_, luna := modelOf(t, path, "copilot/gpt-6-luna")
	onChat(t, luna)

	// a Pi without google-interactions, or one whose version isn't known,
	// is left on Chat
	for _, v := range []string{"1.8.0", ""} {
		version = v
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		_, m = modelOf(t, path, "copilot/gemini-4-neon")
		onChat(t, m)
	}
	version = "1.10.0"

	// Raft's daemon reads Pi's folder with a pi-ai of its own that has no
	// google-interactions (0.83.0): with Raft here the model stays on Chat
	slock := filepath.Join(home, ".slock")
	os.MkdirAll(slock, 0o755)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	_, m = modelOf(t, path, "copilot/gemini-4-neon")
	onChat(t, m)
	os.RemoveAll(slock)

	// an api the user set for the model stays, and gets no header
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	json.Unmarshal([]byte(readFile(path)), &f)
	for _, raw := range f["providers"].(map[string]any)["magpie"].(map[string]any)["models"].([]any) {
		if e := raw.(map[string]any); e["id"] == "copilot/gemini-4-neon" {
			e["api"], e["baseUrl"] = "openai-completions", gw+"/v1"
			delete(e, "headers")
		}
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	writeFile(t, path, string(b))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, m = modelOf(t, path, "copilot/gemini-4-neon"); m["api"] != "openai-completions" || m["baseUrl"] != gw+"/v1" || m["headers"] != nil {
		t.Errorf("the user's api was written over: %v", m)
	}

	// an authHeader the user turned off stays off, and with no key sent
	// on google-interactions every model stays on Chat
	json.Unmarshal([]byte(readFile(path)), &f)
	prov := f["providers"].(map[string]any)["magpie"].(map[string]any)
	prov["authHeader"] = false
	prov["models"] = []any{}
	b, _ = json.MarshalIndent(f, "", "  ")
	writeFile(t, path, string(b))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if p, m = modelOf(t, path, "copilot/gemini-4-neon"); p["authHeader"] != false {
		t.Errorf("the user's authHeader was written over: %v", p["authHeader"])
	}
	onChat(t, m)

	// another Pi's folder is left as it was
	o := omo(home)
	if err := o.Field("model").Set("magpie/copilot/gemini-4-neon"); err != nil {
		t.Fatal(err)
	}
	p, m = modelOf(t, filepath.Join(filepath.Dir(o.Path), "models.json"), "copilot/gemini-4-neon")
	if m["api"] == "google-interactions" || m["headers"] != nil || p["authHeader"] != nil {
		t.Errorf("OmO was given google-interactions: %v, authHeader %v", m, p["authHeader"])
	}
}
