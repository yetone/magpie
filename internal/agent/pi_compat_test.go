package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// Pi's provider compat has two knobs magpie's own fields did not expose:
// promptCacheKeyMode and sessionAffinityFormat. Both belong in fields so the
// Agents part of a sync carries them, and a sync or another tool's change
// keeps the value written in models.json.
func TestPiCompatKnobs(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k",
		Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-4.6"}}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(home, ".pi", "agent", "models.json")
	writeFile(t, filepath.Join(home, ".pi", "agent", "settings.json"),
		`{"defaultProvider":"magpie","defaultModel":"relay/glm-4.6"}`)
	writeFile(t, p, `{"providers":{"magpie":{"name":"magpie","api":"openai-completions","models":[]}}}`)
	setUpInMagpie("pi")
	SyncCatalog()

	a, err := Find("pi")
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]*Field{}
	for _, key := range []string{"prompt_cache_key_mode", "session_affinity_format"} {
		f := a.Field(key)
		if f == nil {
			t.Fatalf("Pi has no %s field", key)
		}
		if f.Own {
			t.Fatalf("%s is the user's own field, so the Agents sync leaves it out", key)
		}
		fields[key] = f
	}
	options := func(f *Field) map[string]bool {
		out := map[string]bool{}
		for _, o := range f.Options(a.Values()) {
			out[o.Value] = true
		}
		return out
	}
	for _, value := range []string{"", "enabled", "disabled"} {
		if !options(fields["prompt_cache_key_mode"])[value] {
			t.Errorf("prompt cache key mode does not offer %q", value)
		}
	}
	// unset is Pi's own default, left unset: a sync doesn't write it out
	if got := fields["prompt_cache_key_mode"].Get(); got != "" {
		t.Fatalf("default prompt cache key mode = %q, want empty", got)
	}
	for _, value := range []string{"", "openai", "openai-nosession", "openrouter"} {
		if !options(fields["session_affinity_format"])[value] {
			t.Errorf("session affinity format does not offer %q", value)
		}
	}

	if err := fields["prompt_cache_key_mode"].Set("enabled"); err != nil {
		t.Fatal(err)
	}
	if err := fields["session_affinity_format"].Set("openai-nosession"); err != nil {
		t.Fatal(err)
	}
	get := func(key string) string {
		v, _ := edit.GetJSON(p, "providers.magpie.compat."+key)
		return v
	}
	if get("promptCacheKeyMode") != "enabled" || get("sessionAffinityFormat") != "openai-nosession" {
		t.Fatalf("compat values not written:\n%s", readFile(p))
	}
	values := a.Values()
	if values["prompt_cache_key_mode"] != "enabled" || values["session_affinity_format"] != "openai-nosession" {
		t.Fatalf("fields a sync captures = %v", values)
	}

	SyncCatalog()
	if get("promptCacheKeyMode") != "enabled" || get("sessionAffinityFormat") != "openai-nosession" {
		t.Fatalf("catalog sync dropped compat values:\n%s", readFile(p))
	}

	if err := edit.SetJSON(p,
		edit.KV{Path: "providers.magpie.compat.promptCacheKeyMode", Value: "auto"},
		edit.KV{Path: "providers.magpie.compat.sessionAffinityFormat", Value: "openrouter"},
	); err != nil {
		t.Fatal(err)
	}
	SyncCatalog()
	if get("promptCacheKeyMode") != "auto" || get("sessionAffinityFormat") != "openrouter" {
		t.Fatalf("catalog sync overwrote compat values set outside magpie:\n%s", readFile(p))
	}

	if err := fields["prompt_cache_key_mode"].Set(""); err != nil {
		t.Fatal(err)
	}
	if err := fields["session_affinity_format"].Set(""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSON(p, "providers.magpie.compat.promptCacheKeyMode"); ok {
		t.Fatalf("promptCacheKeyMode was not reset:\n%s", readFile(p))
	}
	if _, ok := edit.GetJSON(p, "providers.magpie.compat.sessionAffinityFormat"); ok {
		t.Fatalf("sessionAffinityFormat was not reset:\n%s", readFile(p))
	}
	SyncCatalog()
	if _, ok := edit.GetJSON(p, "providers.magpie.compat.promptCacheKeyMode"); ok {
		t.Fatalf("catalog sync put promptCacheKeyMode back:\n%s", readFile(p))
	}
	if _, ok := edit.GetJSON(p, "providers.magpie.compat.sessionAffinityFormat"); ok {
		t.Fatalf("catalog sync put sessionAffinityFormat back:\n%s", readFile(p))
	}

	if err := fields["prompt_cache_key_mode"].Set("always"); err == nil {
		t.Fatal("prompt_cache_key_mode accepted a value Pi does not take")
	}
	if err := fields["session_affinity_format"].Set("anthropic"); err == nil {
		t.Fatal("session_affinity_format accepted a format Pi does not take")
	}
}
