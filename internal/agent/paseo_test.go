package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Paseo lists only settings.json's model and tiers, so magpie writes its
// models into ~/.paseo/config.json's agents.providers.claude.additionalModels
// (ProviderProfileModelSchema: id, label, description), leaves the user's own
// entries and keys, and takes out only its own (@TheMist016 on X).
func TestPaseoAdditionalModels(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PASEO_HOME", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".paseo")
	path := filepath.Join(dir, "config.json")
	a := paseo(home)
	if a.Detected() {
		t.Fatal("found with no ~/.paseo")
	}
	if !slices.ContainsFunc(All(), func(x *Agent) bool { return x.ID == "paseo" }) {
		t.Fatal("Paseo is not among the agents")
	}
	os.MkdirAll(dir, 0o755)
	user := `{"version":1,"daemon":{"listen":"127.0.0.1:6767"},"agents":{"providers":{"claude":{"additionalModels":[{"id":"mine/x","label":"Mine"}],"env":{"A":"b"}},"codex":{"enabled":true}}}}`
	os.WriteFile(path, []byte(user), 0o600)
	f := a.Field("provider")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if f.Get() != magpieID {
		t.Fatalf("get: %q", f.Get())
	}
	type doc struct {
		Daemon map[string]any `json:"daemon"`
		Agents struct {
			Providers map[string]struct {
				Additional []struct {
					ID    *string `json:"id"`
					Label *string `json:"label"`
					Desc  string  `json:"description"`
				} `json:"additionalModels"`
				Env     map[string]string `json:"env"`
				Enabled bool              `json:"enabled"`
			} `json:"providers"`
		} `json:"agents"`
	}
	read := func() doc {
		var d doc
		if err := json.Unmarshal([]byte(readFile(path)), &d); err != nil {
			t.Fatalf("%v\n%s", err, readFile(path))
		}
		return d
	}
	d := read()
	c := d.Agents.Providers["claude"]
	if d.Daemon["listen"] != "127.0.0.1:6767" || c.Env["A"] != "b" || !d.Agents.Providers["codex"].Enabled {
		t.Errorf("the user's own keys changed: %s", readFile(path))
	}
	var ids []string
	for _, e := range c.Additional {
		if e.ID == nil || e.Label == nil || *e.ID == "" || *e.Label == "" {
			t.Errorf("an entry Paseo's schema turns away: %+v", e)
		}
		ids = append(ids, *e.ID)
	}
	if len(ids) < 2 || ids[0] != "mine/x" || !slices.Contains(ids, "deepseek/pro") {
		t.Errorf("ids: %v", ids)
	}
	for _, e := range c.Additional[1:] {
		if !strings.HasSuffix(e.Desc, paseoMark) {
			t.Errorf("not marked as magpie's: %+v", e)
		}
	}
	n := len(ids)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if len(read().Agents.Providers["claude"].Additional) != n {
		t.Error("a sync changed the list")
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" {
		t.Fatal("still wired after off")
	}
	c = read().Agents.Providers["claude"]
	if len(c.Additional) != 1 || *c.Additional[0].ID != "mine/x" || c.Env["A"] != "b" {
		t.Errorf("after off: %s", readFile(path))
	}
	// off, a sync leaves it off
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if len(read().Agents.Providers["claude"].Additional) != 1 {
		t.Error("a sync put it back")
	}
	// on again with no file at all, then off leaves no empty key behind
	os.Remove(path)
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if len(read().Agents.Providers["claude"].Additional) < 1 {
		t.Error("no models in a new file")
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readFile(path), "additionalModels") {
		t.Errorf("left behind: %s", readFile(path))
	}
}

// magpie's models go into Paseo's Claude Code menu alone, so its row names
// that menu, and says so when Paseo has Claude turned off: the reporter
// ran Codex there with claude.enabled false and saw none of the 215
// models the row counted (BoYanZh, #9088). Off is only what Paseo reads
// as off (enabled false; missing is on); a file Paseo can't read is
// unknown, said as on. magpie never turns Claude on itself.
func TestPaseoMenuIsClaudeCodes(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PASEO_HOME", "")
	dir := filepath.Join(home, ".paseo")
	path := filepath.Join(dir, "config.json")
	os.MkdirAll(dir, 0o755)
	a := paseo(home)
	if a.MenuIn == nil {
		t.Fatal("Paseo doesn't say whose menu has magpie's models")
	}
	for _, c := range []struct {
		name, file string
		off        bool
	}{
		{"no file", "", false},
		{"claude off", `{"agents":{"providers":{"claude":{"enabled":false},"codex":{"enabled":true}}}}`, true},
		{"claude off, a BOM as Notepad saves", "\ufeff" + `{"agents":{"providers":{"claude":{"enabled":false}}}}`, true},
		{"claude on", `{"agents":{"providers":{"claude":{"enabled":true}}}}`, false},
		{"enabled missing: Paseo's default, on", `{"agents":{"providers":{"claude":{"additionalModels":[]},"codex":{"enabled":false}}}}`, false},
		{"no providers", `{"version":1,"daemon":{"listen":"127.0.0.1:6767"}}`, false},
		{"unparsable: unknown", `{"agents":{"providers":{"claude":{"enabled":false}}`, false},
		{"a value Paseo's schema refuses: unknown", `{"agents":{"providers":{"claude":{"enabled":"false"}}}}`, false},
	} {
		os.Remove(path)
		if c.file != "" {
			os.WriteFile(path, []byte(c.file), 0o600)
		}
		name, off := a.MenuIn()
		if name != "Claude Code" || off != c.off {
			t.Errorf("%s: %q, off %v; want Claude Code, off %v", c.name, name, off, c.off)
		}
	}
	// connecting writes the models and leaves Claude off as the user set it
	os.WriteFile(path, []byte(`{"agents":{"providers":{"claude":{"enabled":false}}}}`), 0o600)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(path), `"enabled":false`) && !strings.Contains(readFile(path), `"enabled": false`) {
		t.Errorf("Claude turned on: %s", readFile(path))
	}
	if _, off := a.MenuIn(); !off {
		t.Error("off no longer said after connecting")
	}
}

// Paseo hands each model in its Claude Code menu to the Claude Code here,
// which answers /login for them until it is on magpie itself: Paseo's row
// says so then, and only then (BoYanZh on Discord). magpie never connects
// Claude Code for it.
func TestPaseoSaysClaudeCodeNotOnMagpie(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PASEO_HOME", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".paseo"), 0o755)
	p := paseo(home)
	if p.MenuOf != "claude" || MenuOfHere(p) != "claude" {
		t.Fatalf("Paseo's menu is %q's", MenuOfHere(p))
	}
	said := func() string { return MenuNotOnSaid(p, All()) }
	if s := said(); s != "" {
		t.Errorf("Paseo not connected, yet says %q", s)
	}
	if err := p.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, cfg, `{}`)
	cc, err := Find("claude")
	if err != nil || !cc.Detected() {
		t.Fatalf("Claude Code not found: %v", err)
	}
	if b := MenuNotOn(p, All()); b == nil || b.ID != "claude" {
		t.Fatalf("Claude Code not connected, yet MenuNotOn is %v", b)
	}
	if s := said(); !strings.Contains(s, "connect Claude Code to magpie first") || !strings.Contains(s, "Paseo's Claude Code menu answer /login") {
		t.Errorf("said %q", s)
	}
	if cc.Wired() || readFile(cfg) != `{}` {
		t.Errorf("Claude Code's config was changed: %s", readFile(cfg))
	}
	if err := cc.Connect(); err != nil {
		t.Fatal(err)
	}
	if !cc.Wired() {
		t.Fatal("Claude Code not connected by Connect")
	}
	if s := said(); s != "" {
		t.Errorf("Claude Code connected, yet says %q", s)
	}
}
