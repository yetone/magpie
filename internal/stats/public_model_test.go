package stats

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// codexHome is a HOME of the test's own, signed in to Codex, with
// models.dev listing gpt-6-sol and gpt-6-cached, and the vendor itself
// gpt-7-early.
func codexHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	jwt := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		e := base64.RawURLEncoding.EncodeToString
		return e([]byte(`{"alg":"none"}`)) + "." + e(b) + ".x"
	}
	write(t, filepath.Join(home, ".codex", "auth.json"), map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":     jwt(map[string]any{"email": "me@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro", "chatgpt_account_id": "acct-1"}}),
		"access_token": jwt(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())}), "refresh_token": "r", "account_id": "acct-1"}})
	write(t, catalog.CachePath(), map[string]any{"openai": map[string]any{"id": "openai", "models": map[string]any{
		"gpt-6-sol":    map[string]any{"id": "gpt-6-sol", "limit": map[string]any{"context": 400000}},
		"gpt-6-cached": map[string]any{"id": "gpt-6-cached", "limit": map[string]any{"context": 400000}},
	}}})
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if err := catalog.SaveLive("codex", provider.CodexBase, []catalog.Model{{ID: "gpt-7-early", Name: "GPT-7 Early"}}); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, file string, v any) {
	t.Helper()
	b, ok := v.([]byte)
	if !ok {
		b, _ = json.Marshal(v)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func labels(t *testing.T, want map[string]string) {
	t.Helper()
	for ref, w := range want {
		if got := modelLabel(ref); got != w {
			t.Errorf("%s: %q, want %q", ref, got, w)
		}
	}
}

// A model id on a subscription goes by itself only when models.dev or the
// vendor's own answer has it: one typed by hand is "other", saved among
// the provider's models or not, spelt like a known one or not, and so is
// one the user gave a model of the vendor's.
func TestTypedModelOnASubscriptionIsOther(t *testing.T) {
	codexHome(t)
	if err := provider.Save(provider.Provider{ID: "codex", Models: []string{"gpt-6-sol", "gpt-7-early", "acme-saved"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID("codex/gpt-7-early", "acme-renamed"); err != nil {
		t.Fatal(err)
	}
	labels(t, map[string]string{
		"codex/gpt-6-sol":      "codex/gpt-6-sol",
		"codex/gpt-7-early":    "codex/gpt-7-early",
		"codex/acme-typed":     "codex/other",
		"codex/acme-saved":     "codex/other",
		"codex/acme-renamed":   "codex/other",
		"codex/acme/gpt-6-sol": "codex/other",
		"codex/acme-gpt-6-sol": "codex/other",
	})
}

// With the vendor's list unreadable, a model models.dev doesn't have is
// "other"; one it has still goes by its id.
func TestModelIsOtherWhenTheListDoesNotRead(t *testing.T) {
	codexHome(t)
	write(t, catalog.LivePath("codex"), []byte(`{"models":[{"id":"gpt-7-ea`))
	labels(t, map[string]string{
		"codex/gpt-6-cached": "codex/gpt-6-cached",
		"codex/gpt-7-early":  "codex/other",
	})
	// nor models.dev's
	write(t, catalog.CachePath(), []byte(`{"openai":{"id":"ope`))
	catalog.Reset()
	labels(t, map[string]string{"codex/gpt-6-cached": "codex/other", "codex/gpt-7-early": "codex/other"})
}

// So on a plugin: what the official plugin lists goes by its id, a typed
// one doesn't, nor does any id only a list says that isn't the vendor's
// alone: another author's plugin of the same id, or Qoder's and
// WorkBuddy's, which hold an organization's own models.
func TestTypedModelOnAPluginIsOther(t *testing.T) {
	codexHome(t)
	signedIn := func(id, spec string, models ...string) {
		t.Helper()
		write(t, filepath.Join(settings.Dir(), "plugins.json"), map[string]any{"plugins": []map[string]any{{"spec": spec}}})
		write(t, filepath.Join(settings.Dir(), "plugin-auth.json"), map[string]any{id: map[string]any{"type": "api", "key": "k"}})
		pp := plugin.Provider{ID: id, Spec: spec, Name: id, NPM: "@ai-sdk/openai-compatible"}
		for _, m := range models {
			pp.Models = append(pp.Models, plugin.Model{ID: m, Name: m, NPM: pp.NPM})
		}
		plugin.UseCached([]plugin.Provider{pp})
		provider.Changed()
	}
	t.Cleanup(func() { plugin.UseCached(nil); provider.Changed() })

	signedIn("cursor", "@magpie-community/opencode-cursor-auth", "composer-9", "gpt-6-sol")
	labels(t, map[string]string{
		"cursor/composer-9": "plugin:cursor/composer-9",
		"cursor/gpt-6-sol":  "plugin:cursor/gpt-6-sol",
		"cursor/acme-typed": "plugin:cursor/other",
	})
	signedIn("cursor", "somebody-else-cursor", "composer-9")
	labels(t, map[string]string{"cursor/composer-9": "plugin:cursor/other"})
	signedIn("workbuddy", "@magpie-community/opencode-workbuddy-auth", "custom:Acme|Acme", "gpt-6-sol")
	labels(t, map[string]string{
		"workbuddy/custom:Acme|Acme": "plugin:workbuddy/other",
		"workbuddy/gpt-6-sol":        "plugin:workbuddy/gpt-6-sol",
	})
	// the plugin told no list
	signedIn("cursor", "@magpie-community/opencode-cursor-auth")
	labels(t, map[string]string{
		"cursor/composer-9": "plugin:cursor/other",
		"cursor/gpt-6-sol":  "plugin:cursor/gpt-6-sol",
	})
}

// On a key's provider the id goes only when models.dev lists that very id
// for that provider: a path the vendor has is part of it, a word or a path
// put before a listed one makes it another, as does another provider's.
func TestModelIDOnAKeyIsWholeOrOther(t *testing.T) {
	codexHome(t)
	model := func(id string) map[string]any {
		return map[string]any{"id": id, "limit": map[string]any{"context": 400000}}
	}
	write(t, catalog.CachePath(), map[string]any{
		"openai":     map[string]any{"id": "openai", "models": map[string]any{"gpt-6-sol": model("gpt-6-sol")}},
		"openrouter": map[string]any{"id": "openrouter", "models": map[string]any{"moonshotai/kimi-k3": model("moonshotai/kimi-k3"), "openai/gpt-6-sol": model("openai/gpt-6-sol")}},
	})
	catalog.Reset()
	for _, p := range []provider.Provider{
		{ID: "oa", Name: "OA", Preset: "openai", Chat: "https://api.openai.com/v1", Key: "sk-y", Models: []string{"gpt-6-sol", "acme-gpt-6-sol"}},
		{ID: "or", Name: "OR", Preset: "openrouter", Chat: "https://openrouter.ai/api/v1", Key: "sk-z", Models: []string{"moonshotai/kimi-k3"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := provider.SetModelID("or/openai/gpt-6-sol", "acme-renamed"); err != nil {
		t.Fatal(err)
	}
	labels(t, map[string]string{
		"oa/gpt-6-sol":          "openai/gpt-6-sol",
		"oa/acme-gpt-6-sol":     "openai/other",
		"oa/acme/gpt-6-sol":     "openai/other",
		"or/moonshotai/kimi-k3": "openrouter/moonshotai/kimi-k3",
		"or/acme/kimi-k3":       "openrouter/other",
		"or/acme-kimi-k3":       "openrouter/other",
		"or/gpt-6-sol":          "openrouter/other",
		"or/acme-renamed":       "openrouter/other",
	})
	// a listed id, but the user's own for another model
	if _, _, err := provider.SetModelID("oa/acme-gpt-6-sol", "gpt-6-sol"); err != nil {
		t.Fatal(err)
	}
	labels(t, map[string]string{"oa/gpt-6-sol": "openai/other"})
}
