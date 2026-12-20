package agent

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// cjyrainbow (#2046): a WSL Claude Code's settings.json held a modelPicker
// magpie had written, but stash.json had no claude@wsl:Ubuntu.model_picker
// mark for it, so writePicker took it for the user's and never touched it
// again: a model added in magpie since was in the gateway's /v1/models and
// not in /model. A picker whose every row is magpie's ("… · via magpie") is
// kept up to date though its mark is gone. A row of the user's own stays as
// it is, with magpie's rows beside it (#2046, Flandern1211).
func TestClaudePickerMagpieWroteIsKeptUpToDateWithoutItsMark(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	root := t.TempDir()
	d := distro{Name: "Ubuntu", Home: "/home/me", Root: root, Running: true, Mirrored: true}

	for _, c := range []struct {
		name string
		at   place
		mark string
	}{
		{"native", here(home), "claude.model_picker"},
		{"wsl", d.place("claude@wsl:Ubuntu"), "claude@wsl:Ubuntu.model_picker"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := provider.Save(provider.Provider{ID: "cpa", Name: "CPA", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"gpt-6-luna", "claude-sonnet-4-6"}}); err != nil {
				t.Fatal(err)
			}
			a := claudeIn(c.at)
			path := filepath.Join(c.at.claudeDir(), "settings.json")
			writeFile(t, path, `{"theme":"dark"}`)
			if err := a.Apply("model", "cpa/gpt-6-luna"); err != nil {
				t.Fatal(err)
			}
			listed := func() []string {
				t.Helper()
				var p struct{ Options []map[string]string }
				raw, _ := edit.GetJSON(path, "modelPicker")
				if err := json.Unmarshal([]byte(raw), &p); err != nil {
					t.Fatalf("modelPicker: %v\n%s", err, readFile(path))
				}
				var out []string
				for _, o := range p.Options {
					out = append(out, strings.TrimSuffix(o["model"], "[1m]"))
				}
				return out
			}
			if !slices.Contains(listed(), "cpa/gpt-6-luna") {
				t.Fatalf("picker after connecting: %v", listed())
			}

			// the reporter's state: the picker magpie wrote, its mark gone
			forget(c.mark)
			if err := provider.Save(provider.Provider{ID: "cpa", Name: "CPA", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"gpt-6-luna", "claude-sonnet-4-6", "gpt-6.1-sol"}}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(listed(), "cpa/gpt-6.1-sol") {
				t.Fatalf("a model added in magpie isn't in /model: %v\n%s", listed(), readFile(path))
			}
			if stashLoad()[c.mark] == "" {
				t.Fatalf("the picker magpie keeps up to date has no %s mark", c.mark)
			}

			// A mixed picker keeps the user's rows and refreshes only magpie's.
			forget(c.mark)
			mine := map[string]any{
				"replaceBuiltInOptions": true,
				"options": []any{
					map[string]any{"model": "gpt-6.2-sol", "label": "GPT 6.2 Sol · Applesay", "description": "via applesay"},
					map[string]any{"model": "step-5", "label": "Step 5 · Applesay", "description": "via applesay"},
					map[string]any{"model": "deepseek-v4.1-flash-1017", "label": "DeepSeek V4.1 Flash 1017 · Applesay", "description": "via applesay"},
					map[string]any{"model": "MiniMax-M4", "label": "MiniMax M4 · Applesay", "description": "via applesay"},
				},
			}
			if err := edit.SetJSON(path, edit.KV{Path: "modelPicker", Value: mine}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			got := listed()
			for _, model := range []string{"gpt-6.2-sol", "step-5", "deepseek-v4.1-flash-1017", "MiniMax-M4", "cpa/gpt-6-luna", "cpa/gpt-6.1-sol"} {
				if !slices.Contains(got, model) {
					t.Fatalf("mixed picker lost %s: %v\n%s", model, got, readFile(path))
				}
			}
			if v, _ := edit.GetJSON(path, "modelPicker.replaceBuiltInOptions"); v != "true" {
				t.Fatalf("mixed picker lost replaceBuiltInOptions: %q\n%s", v, readFile(path))
			}
			if stashLoad()[c.mark] == "" {
				t.Fatalf("mixed picker has no %s mark", c.mark)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			got = listed()
			count := 0
			for _, model := range got {
				if model == "cpa/gpt-6.1-sol" {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("repeated sync duplicated a magpie row: %v", got)
			}
			if err := a.Apply("model", ""); err != nil {
				t.Fatal(err)
			}
			if got := listed(); !slices.Equal(got, []string{"gpt-6.2-sol", "step-5", "deepseek-v4.1-flash-1017", "MiniMax-M4"}) {
				t.Fatalf("disconnect didn't leave only external rows: %v\n%s", got, readFile(path))
			}

			// A list of the user's own gets magpie's rows beside its own while
			// Claude Code runs on magpie, its own row first and as written,
			// and only magpie's go again when it is taken off magpie.
			if err := a.Apply("model", "cpa/gpt-6-luna"); err != nil {
				t.Fatal(err)
			}
			forget(c.mark)
			mine = map[string]any{"options": []any{map[string]any{"model": "my-model", "label": "Mine", "description": "my custom model"}}}
			if err := edit.SetJSON(path, edit.KV{Path: "modelPicker", Value: mine}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if got := listed(); len(got) < 2 || got[0] != "my-model" || !slices.Contains(got, "cpa/gpt-6-luna") {
				t.Fatalf("a list of the user's own didn't get magpie's rows beside it: %v\n%s", got, readFile(path))
			}
			if v, _ := edit.GetJSON(path, "modelPicker.options.0"); !strings.Contains(v, `"my custom model"`) || !strings.Contains(v, `"Mine"`) {
				t.Fatalf("the user's own row was changed: %s", v)
			}
			if err := a.Apply("model", ""); err != nil {
				t.Fatal(err)
			}
			if got := listed(); !slices.Equal(got, []string{"my-model"}) {
				t.Fatalf("taking Claude Code off magpie left more than the user's own row: %v\n%s", got, readFile(path))
			}

			// a list that can't be read is left as it is, and Sync goes on
			if err := a.Apply("model", "cpa/gpt-6-luna"); err != nil {
				t.Fatal(err)
			}
			if err := edit.SetJSON(path, edit.KV{Path: "modelPicker", Value: "not a list"}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatalf("Sync failed on a list it can't read: %v", err)
			}
			if v, _ := edit.GetJSON(path, "modelPicker"); v != "not a list" {
				t.Fatalf("a list that can't be read was written over: %s", v)
			}
		})
	}
}
