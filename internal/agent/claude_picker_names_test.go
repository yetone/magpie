package agent

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// love1sbug on X: switching Names in agents' lists between Off, Not on
// names I set and On changed nothing in Claude Code's /model, as its
// modelPicker labelled every model by its name alone. Each row is now
// labelled as every agent's list names the model (provider.Labels), and
// written again when the setting changes; a description that would repeat
// the provider the label says is left "via magpie". Under Model IDs as
// names (#8645) each row is its id, "relay/glm-4.6", which says the
// provider too.
func TestClaudePickerFollowsSuffixMode(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-4.6", "glm-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName("relay/glm-5", "My GLM"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "mix", Name: "Mix", Members: []string{"relay/glm-4.6", "relay/glm-5"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"theme":"dark"}`)
	if err := claude(home).Apply("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	catalog.Changed = SyncCatalog
	t.Cleanup(func() { catalog.Changed = nil })
	rows := func() map[string][2]string {
		t.Helper()
		var p struct {
			Options []struct{ Model, Label, Description string }
		}
		raw, _ := edit.GetJSON(path, "modelPicker")
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatalf("modelPicker: %v\n%s", err, readFile(path))
		}
		out := map[string][2]string{}
		for _, o := range p.Options {
			out[o.Model] = [2]string{o.Label, o.Description}
		}
		return out
	}
	for _, c := range []struct {
		mode            string
		glm, mine, mix  string
		glmNote, mixNot string
	}{
		{provider.SuffixOn, "GLM-4.6 · Relay", "My GLM · Relay", "Mix · routing group", "via magpie", "via magpie"},
		{provider.SuffixOwn, "GLM-4.6 · Relay", "My GLM", "Mix", "via magpie", "routing group · via magpie"},
		{provider.SuffixOff, "GLM-4.6", "My GLM", "Mix", "Relay · via magpie", "routing group · via magpie"},
		{provider.SuffixID, "relay/glm-4.6", "My GLM", "group/mix", "via magpie", "routing group · via magpie"},
		{provider.SuffixOn, "GLM-4.6 · Relay", "My GLM · Relay", "Mix · routing group", "via magpie", "via magpie"},
	} {
		if err := provider.SetSuffixMode(c.mode); err != nil {
			t.Fatal(err)
		}
		got := rows()
		want := map[string][2]string{
			"relay/glm-4.6": {c.glm, c.glmNote},
			"relay/glm-5":   {c.mine, ""},
			"group/mix":     {c.mix, c.mixNot},
		}
		for id, w := range want {
			g, ok := got[id]
			if !ok {
				for k := range got {
					if k == id+"[1m]" {
						g, ok = got[k], true
					}
				}
			}
			if !ok || g[0] != w[0] || w[1] != "" && g[1] != w[1] {
				t.Fatalf("%s: %s is %q, want %q (%v)", c.mode, id, g, w, got)
			}
		}
	}
}

// #1136 (cjyrainbow): a subscription's row in Claude Code's /model said
// its account and not its provider once the label was left plain (Off, or
// a name the user gave), so two subscriptions' models were told apart only
// by remembering whose email is whose. The provider is in every row: in
// the label by default, in the description otherwise. The account isn't
// (#8645, imty42: "ChatGPT · user@example.com · via magpie" beside
// "codex/gpt-6.2-sol"): it is said only where two rows read alike
// (TestPickerNote), and every row of one subscription said the same email.
func TestClaudePickerSubscriptionSaysItsProvider(t *testing.T) {
	home := syncHome(t)
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      claims(map[string]any{"email": "me@example.com"}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r-1", "account_id": "acct-1"}})
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), auth, 0o600)
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"models":[{"slug":"gpt-5.5","display_name":"GPT-5.5","priority":1}]}`), 0o644)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-4.6"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{}`)
	if err := claude(home).Apply("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	catalog.Changed = SyncCatalog
	t.Cleanup(func() { catalog.Changed = nil })
	for _, c := range []struct{ mode, label, note string }{
		{provider.SuffixOn, "GPT-5.5 · ChatGPT", "via magpie"},
		{provider.SuffixOff, "GPT-5.5", "ChatGPT · via magpie"},
		{provider.SuffixID, "codex/gpt-5.5", "via magpie"},
	} {
		if err := provider.SetSuffixMode(c.mode); err != nil {
			t.Fatal(err)
		}
		var p struct {
			Options []struct{ Model, Label, Description string }
		}
		raw, _ := edit.GetJSON(path, "modelPicker")
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatalf("modelPicker: %v\n%s", err, readFile(path))
		}
		found := false
		for _, o := range p.Options {
			if o.Model == "codex/gpt-5.5" || o.Model == "codex/gpt-5.5[1m]" {
				found = true
				if o.Label != c.label || o.Description != c.note {
					t.Errorf("%s: the subscription's row is %q / %q, want %q / %q", c.mode, o.Label, o.Description, c.label, c.note)
				}
			}
		}
		if !found {
			t.Fatalf("%s: no codex/gpt-5.5 row: %+v", c.mode, p.Options)
		}
	}
}

// #8645 (imty42): a row's description says what its label doesn't, and
// "via magpie", which is how magpie knows the rows it wrote. An account
// is said only where another row reads the same.
func TestPickerNote(t *testing.T) {
	key := Option{Ref: "relay/glm-5", Group: "Relay", Note: "Relay · via magpie"}
	sub := Option{Ref: "codex/gpt-5.5", Group: "ChatGPT", Note: "me@example.com · via magpie"}
	grp := Option{Ref: "group/mix", Group: RoutingGroups, Note: "routing group · via magpie"}
	noted := grp
	noted.described = "fast, cheap"
	for _, c := range []struct {
		o     Option
		label string
		alike bool
		want  string
	}{
		{key, "GLM-5 · Relay", false, "via magpie"},
		{key, "GLM-5 · Relay › OpenRouter", false, "via magpie"},
		{key, "GLM-5", false, "Relay · via magpie"},
		{key, "relay/glm-5", false, "via magpie"},
		{key, "relayer/glm-5", false, "Relay · via magpie"},
		{key, "GLM-5", true, "Relay · via magpie"},
		{sub, "GPT-5.5 · ChatGPT", false, "via magpie"},
		{sub, "GPT-5.5", false, "ChatGPT · via magpie"},
		{sub, "codex/gpt-5.5", false, "via magpie"},
		{sub, "GPT-5.5 · ChatGPT", true, "me@example.com · via magpie"},
		{sub, "GPT-5.5", true, "ChatGPT · me@example.com · via magpie"},
		{grp, "Mix · routing group", false, "via magpie"},
		{grp, "Mix", false, "routing group · via magpie"},
		{grp, "group/mix", false, "routing group · via magpie"},
		// the user's note on the group in place of "routing group"
		// (asterwyx on X); magpie's picker keeps its Note
		{noted, "Mix", false, "fast, cheap · via magpie"},
		{noted, "group/mix", false, "fast, cheap · via magpie"},
		{Option{Ref: "x/y", Group: "X", Note: "the user's own"}, "Y", false, "the user's own"},
	} {
		if got := pickerNote(c.o, c.label, c.alike); got != c.want {
			t.Errorf("%q (alike %v) of %+v: %q, want %q", c.label, c.alike, c.o, got, c.want)
		}
		if got := pickerNote(c.o, c.label, c.alike); c.o.Note != "the user's own" && !strings.HasSuffix(got, " · via magpie") && got != "via magpie" {
			t.Errorf("%q: %q is not marked magpie's", c.label, got)
		}
	}
}
