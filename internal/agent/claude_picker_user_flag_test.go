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

// #2046: with a row of the user's own in modelPicker, replaceBuiltInOptions
// is theirs, and magpie's rows follow what it says. A list of theirs that
// hides Claude Code's lineup gets a row per tier, as one magpie writes
// does, or the tiers magpie routes were in /model nowhere; one that keeps
// the lineup gets none, or each tier was listed twice.
func TestClaudePickerTierRowsFollowTheUsersFlag(t *testing.T) {
	home := syncHome(t)
	shell := claudeShellEnv
	claudeShellEnv = func(string) string { return "" }
	t.Cleanup(func() { claudeShellEnv = shell })
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-4.6", "glm-5"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"theme":"dark"}`)
	picker := func() (models []string, replace bool) {
		t.Helper()
		raw, _ := edit.GetJSON(path, "modelPicker")
		var p struct {
			Options []struct {
				Model string `json:"model"`
			} `json:"options"`
			Replace *bool `json:"replaceBuiltInOptions"`
		}
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatalf("modelPicker: %v\n%s", err, readFile(path))
		}
		for _, o := range p.Options {
			models = append(models, strings.TrimSuffix(o.Model, "[1m]"))
		}
		return models, p.Replace != nil && *p.Replace
	}
	tiers := []string{"opus", "sonnet", "haiku"}
	for _, c := range []struct {
		name string
		flag bool
	}{{"lineup hidden", true}, {"lineup shown", false}} {
		t.Run(c.name, func(t *testing.T) {
			mine := map[string]any{"options": []any{map[string]any{"model": "my-model", "label": "Mine", "description": "my custom model"}}}
			if c.flag {
				mine["replaceBuiltInOptions"] = true
			}
			if err := edit.SetJSON(path, edit.KV{Path: "modelPicker", Value: mine}); err != nil {
				t.Fatal(err)
			}
			if err := claude(home).Apply("model", "relay/glm-4.6"); err != nil {
				t.Fatal(err)
			}
			ms, replace := picker()
			if replace != c.flag {
				t.Fatalf("replaceBuiltInOptions is %v, the user's was %v\n%s", replace, c.flag, readFile(path))
			}
			if len(ms) == 0 || ms[0] != "my-model" || !slices.Contains(ms, "relay/glm-4.6") {
				t.Fatalf("rows %v, want the user's first and magpie's beside it", ms)
			}
			for _, tier := range tiers {
				if slices.Contains(ms, tier) != c.flag {
					t.Fatalf("rows %v: tier row %q there is %v, want %v (lineup hidden: %v)", ms, tier, !c.flag, c.flag, c.flag)
				}
			}
		})
	}
}
