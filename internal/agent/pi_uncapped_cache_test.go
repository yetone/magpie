package agent

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// 我只会玩单机 on Discord: pi on a ChatGPT sign-in's GPT showed a second
// reply in the same session 270 s into a long one (12:14:54, 12:19:24),
// and another after it. That is Pi's cache warming, which repeats the
// last request asked for one token: the ChatGPT backend refuses
// max_output_tokens, the gateway drops it (codexBody), and each replay
// ran a whole turn. A model or group a ChatGPT sign-in serves declares no
// promptCache, so Pi doesn't warm it; one of an API key keeps its own,
// and a models.json written before is brought back to that on Sync.
func TestPiUncappedRoutesHaveNoPromptCache(t *testing.T) {
	home := syncHome(t)
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      claims(map[string]any{"email": "me@example.com"}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	writeFile(t, filepath.Join(home, ".codex", "auth.json"), string(auth))
	writeFile(t, filepath.Join(home, ".codex", "models_cache.json"), `{"models":[{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":1}]}`)
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	if err := provider.Save(provider.Provider{ID: "keyed", Name: "OpenAI key", Key: "k", Responses: "http://127.0.0.1:2/v1", Models: []string{"gpt-6-sol"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "http", Name: "Stateless Claude", Key: "k", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	a := pi(home)
	// models.json is written once the agent is set to one of magpie's
	if err := a.Field("model").Set("magpie/keyed/gpt-6-sol"); err != nil {
		t.Fatal(err)
	}
	// the ChatGPT sign-in's GPTs, as the written models.json has them
	var codex []string
	for ref := range piCacheEntries(t, home) {
		if strings.HasPrefix(ref, "codex/gpt-") {
			codex = append(codex, ref)
		}
	}
	if len(codex) == 0 {
		t.Fatalf("no ChatGPT sign-in GPT in models.json: %v", keysOf(piCacheEntries(t, home)))
	}
	if err := provider.SaveGroup(provider.Group{ID: "mixed", Name: "Claude then ChatGPT", Members: []string{"http/claude-opus-5-5", codex[0]}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "safe", Name: "Claude", Members: []string{"http/claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		entries := piCacheEntries(t, home)
		for _, ref := range append([]string{"group/mixed"}, codex...) {
			e, ok := entries[ref]
			if !ok {
				t.Fatalf("model %s missing from written models.json", ref)
			}
			if c, set := e["promptCache"]; set {
				t.Errorf("%s, of a ChatGPT sign-in, advertises cache warming: %v", ref, c)
			}
		}
		for ref, want := range map[string]string{"keyed/gpt-6-sol": "openai-responses", codex[0]: "openai-responses"} {
			if got := entries[ref]["api"]; got != want {
				t.Errorf("%s lost its request API: %v", ref, got)
			}
		}
		for _, ref := range []string{"keyed/gpt-6-sol", "group/safe"} {
			if c, ok := entries[ref]["promptCache"].(map[string]any); !ok || c["short"] != float64(300) {
				t.Errorf("%s lost its cache lifetime: %v", ref, entries[ref]["promptCache"])
			}
		}
	}
	check()
	// a models.json written before this, warming them, is written again
	path := filepath.Join(home, ".pi", "agent", "models.json")
	p := providerAt(t, path, "providers")
	for _, raw := range p["models"].([]any) {
		e := raw.(map[string]any)
		if id, _ := e["id"].(string); strings.HasPrefix(id, "codex/gpt-") || id == "group/mixed" {
			e["promptCache"] = map[string]any{"short": 300}
		}
	}
	b, err := json.Marshal(map[string]any{"providers": map[string]any{"magpie": p}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(b))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check()
}

func keysOf(m map[string]map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
