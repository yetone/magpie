package profile

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
)

// Pi's compat fields are the Agents part of a profile, so a value picked on
// one computer reaches the same provider on another through ApplyFields.
func TestPiCompatFieldsSync(t *testing.T) {
	setupPi := func(t *testing.T) string {
		t.Helper()
		home := sandbox(t)
		dir := filepath.Join(home, ".pi", "agent")
		write(t, filepath.Join(dir, "settings.json"), `{"theme":"dark"}`)
		models := filepath.Join(dir, "models.json")
		write(t, models, `{"providers":{"magpie":{"name":"magpie","api":"openai-completions","models":[]}}}`)
		return models
	}

	models := setupPi(t)
	a, err := agent.Find("pi")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Field("prompt_cache_key_mode").Set("enabled"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("session_affinity_format").Set("openai-nosession"); err != nil {
		t.Fatal(err)
	}
	fields := Fields()
	if fields["pi.prompt_cache_key_mode"] != "enabled" || fields["pi.session_affinity_format"] != "openai-nosession" {
		t.Fatalf("profile fields = %v", fields)
	}

	models = setupPi(t)
	if _, err := ApplyFields(map[string]string{
		"pi.prompt_cache_key_mode":   fields["pi.prompt_cache_key_mode"],
		"pi.session_affinity_format": fields["pi.session_affinity_format"],
	}); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"promptCacheKeyMode":    "enabled",
		"sessionAffinityFormat": "openai-nosession",
	} {
		if got, _ := edit.GetJSON(models, "providers.magpie.compat."+key); got != want {
			t.Fatalf("%s = %q, want %q:\n%s", key, got, want, read(t, models))
		}
	}
}
