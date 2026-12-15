package agent

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// One GPT model shows one mark in Codex's row (keshen754041 on X): its own
// list draws Codex's ChatGPT models with OpenAI's mark, and the same models
// through magpie (codex/…, the ChatGPT subscription Codex is signed in to)
// were drawn with the subscription's logo, the Codex app's: on the
// subagent model beside the model, and on a model Codex hides in the one
// group of Codex's picker. The subscription's logo still heads its group in
// the rail, and another agent's picker still draws the ChatGPT rows with it.
func TestOwnSubscriptionModelsOneMark(t *testing.T) {
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	me, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      claims(map[string]any{"email": "me@example.com"}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	home, _ := codexHome(t, string(me), "model = \"gpt-a\"\n")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"models":[
		{"slug":"gpt-a","display_name":"GPT-A","priority":1},
		{"slug":"gpt-h","display_name":"GPT-H","priority":2,"visibility":"hide"}]}`), 0o644)
	if err := provider.Save(provider.Provider{ID: "codex", Models: []string{"gpt-a", "gpt-h"}}); err != nil {
		t.Fatal(err)
	}
	a := codex(home)
	marks := map[string]map[string]bool{} // model → the marks drawn for it
	mark := func(where string, o Option) {
		m := strings.TrimPrefix(o.Value, "codex/")
		if own := codexOwnOf(o.Value); own != "" {
			m = own
		}
		if m != "gpt-a" && m != "gpt-h" {
			return
		}
		if marks[m] == nil {
			marks[m] = map[string]bool{}
		}
		marks[m][o.Icon] = true
		if o.Icon != "openai" {
			t.Errorf("%s: %s (%q, group %q) drawn with %q, not OpenAI's mark", where, o.Value, o.Label, o.Group, o.Icon)
		}
	}
	for _, key := range []string{"model", "subagent_model", "compact_model"} {
		f := a.Field(key)
		if f == nil {
			t.Fatalf("Codex has no %s field", key)
		}
		n := 0
		for _, o := range f.Options(nil) {
			mark(key, o)
			if strings.HasPrefix(o.Value, "codex/") {
				n++
				if key != "model" && o.GroupIcon != "codex-color" {
					t.Errorf("%s: %s's group %q has %q in the rail, want the subscription's codex-color", key, o.Value, o.Group, o.GroupIcon)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s offers no codex/… model", key)
		}
	}
	if len(marks["gpt-a"]) != 1 || len(marks["gpt-h"]) != 1 {
		t.Fatalf("marks per model: %v", marks)
	}
	// another agent's picker: the ChatGPT rows keep the subscription's logo
	for _, o := range viaMagpie("claude", "") {
		if o.Value == "codex/gpt-a" && o.Icon != "codex-color" {
			t.Fatalf("Claude Code's picker draws codex/gpt-a with %q, want codex-color", o.Icon)
		}
	}
}
