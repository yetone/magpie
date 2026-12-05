package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// piSubagentsHome is a sandbox home with Pi's agent folder, its
// settings.json as given, and one provider magpie serves (p/m).
func piSubagentsHome(t *testing.T, settings string) (home, dir string) {
	t.Helper()
	home = syncHome(t)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	dir = filepath.Join(home, ".pi", "agent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if settings != "" {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.Save(provider.Provider{ID: "p", Name: "P", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "small"}}); err != nil {
		t.Fatal(err)
	}
	return home, dir
}

// pi-subagents is found where Pi's own install and its installer put it,
// and only it: a package whose name merely ends in it is another one.
func TestPiSubagentsInstalled(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	for src, want := range map[string]bool{
		`"npm:pi-subagents"`:                                  true,
		`"npm:pi-subagents@0.90.0"`:                           true,
		`{"source":"git:github.com/nicobailon/pi-subagents"}`: true,
		`"https://github.com/nicobailon/pi-subagents.git"`:    true,
		`"git:github.com/nicobailon/pi-subagents@v0.90.0"`:    true,
		`"/home/me/src/pi-subagents"`:                         true,
		`"npm:my-pi-subagents"`:                               false,
		`"npm:pi-subagents-ui"`:                               false,
		`"npm:pi-magpie"`:                                     false,
		`{"source":"npm:pi-subagents-extra","extensions":[]}`: false,
	} {
		os.WriteFile(settings, []byte(`{"packages":[`+src+`]}`), 0o644)
		if got := piSubagentsInstalled(dir, settings); got != want {
			t.Errorf("%s: installed %v, want %v", src, got, want)
		}
	}
	// npx pi-subagents: extensions/subagent, its package.json naming it
	os.WriteFile(settings, []byte(`{}`), 0o644)
	ext := filepath.Join(dir, "extensions", "subagent")
	os.MkdirAll(ext, 0o755)
	os.WriteFile(filepath.Join(ext, "package.json"), []byte(`{"name":"other"}`), 0o644)
	if piSubagentsInstalled(dir, settings) {
		t.Fatal("another extension in extensions/subagent taken for pi-subagents")
	}
	os.WriteFile(filepath.Join(ext, "package.json"), []byte(`{"name":"pi-subagents","version":"0.90.0"}`), 0o644)
	if !piSubagentsInstalled(dir, settings) {
		t.Fatal("npx pi-subagents's folder not found")
	}
	// pi-magpie is still read from the same list
	os.WriteFile(settings, []byte(`{"packages":[{"source":"npm:pi-magpie@0.1.6"}]}`), 0o644)
	if !piMagpieInstalled(settings) {
		t.Fatal("pi-magpie no longer found")
	}
}

// Without pi-subagents there is nothing to pick, so no square; with it,
// the subagents get the main model's list.
func TestPiSubagentOfferedWithTheExtension(t *testing.T) {
	home, _ := piSubagentsHome(t, `{"packages":[]}`)
	f := pi(home).Field("subagent")
	if f == nil {
		t.Fatal("no subagent field")
	}
	if o := f.Options(map[string]string{}); len(o) != 0 {
		t.Fatalf("offered without pi-subagents: %d", len(o))
	}
	// a value the user set by hand is still shown, with the list beside it
	if o := f.Options(map[string]string{"subagent": "anthropic/claude-haiku-4-5"}); len(o) == 0 {
		t.Fatal("nothing offered beside a set value")
	}
	home, _ = piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
	f = pi(home).Field("subagent")
	if f.Follows != "model" || !f.Quiet || f.Label != "subagents" {
		t.Fatalf("field: %+v", f)
	}
	if !slices.ContainsFunc(f.Options(map[string]string{}), func(o Option) bool { return o.Value == "magpie/p/m" }) {
		t.Fatal("magpie's models not offered")
	}
	// OmO keeps Pi's settings but not pi-subagents' key
	if omo(home).Field("subagent") != nil {
		t.Fatal("a Pi fork got Pi's subagent field")
	}
}

// One of magpie's picked for the subagents is written where pi-subagents
// reads it, with magpie's provider; reset, the model the user had there
// comes back, and their other subagents settings are never touched.
func TestPiSubagentKeepsTheUsersOwn(t *testing.T) {
	home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"],"defaultProvider":"magpie","defaultModel":"p/m","subagents":{"defaultModel":"anthropic/claude-haiku-4-5","agentOverrides":{"oracle":{"model":"openai/gpt-5"}}}}`)
	settings, models := filepath.Join(dir, "settings.json"), filepath.Join(dir, "models.json")
	a := pi(home)
	if err := a.Field("model").Set("magpie/p/m"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("subagent").Set("magpie/p/small"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.defaultModel"); v != "magpie/p/small" {
		t.Fatalf("subagents.defaultModel: %q", v)
	}
	if _, ok := edit.GetJSON(models, "providers.magpie"); !ok {
		t.Fatalf("no providers.magpie: %s", readFile(models))
	}
	if got := pi(home).Values()["subagent"]; got != "magpie/p/small" {
		t.Fatalf("read back %q", got)
	}
	if err := a.Field("subagent").Set(""); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.defaultModel"); v != "anthropic/claude-haiku-4-5" {
		t.Fatalf("the user's own not put back: %s", readFile(settings))
	}
	if v, _ := edit.GetJSON(settings, "subagents.agentOverrides.oracle.model"); v != "openai/gpt-5" {
		t.Fatalf("agentOverrides touched: %s", readFile(settings))
	}
	// the main model is still on magpie, so its provider stays
	if _, ok := edit.GetJSON(models, "providers.magpie"); !ok {
		t.Fatal("providers.magpie dropped under the main model")
	}
	// a model of the user's own picked in magpie is theirs: Disconnect
	// leaves it
	if err := a.Field("subagent").Set("anthropic/claude-sonnet-4-5"); err != nil {
		t.Fatal(err)
	}
	if err := pi(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.defaultModel"); v != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("Disconnect took the user's own: %s", readFile(settings))
	}
}

// Once the user moves the subagents from magpie to a model of their own,
// Disconnect leaves that pick and its subagents object, whether magpie made
// it or the user already had an empty or own-model object (#8551).
func TestPiSubagentOwnPickAfterMagpieSurvivesDisconnect(t *testing.T) {
	const own = "anthropic/claude-sonnet-4-5"
	for name, before := range map[string]string{
		"no object":            `{"packages":["npm:pi-subagents"]}`,
		"the user's empty":     `{"packages":["npm:pi-subagents"],"subagents":{}}`,
		"the user's own model": `{"packages":["npm:pi-subagents"],"subagents":{"defaultModel":"anthropic/claude-haiku-4-5"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			home, dir := piSubagentsHome(t, before)
			settings := filepath.Join(dir, "settings.json")
			a := pi(home)
			if err := a.Apply("model", "magpie/p/m"); err != nil {
				t.Fatal(err)
			}
			if err := a.Apply("subagent", "magpie/p/small"); err != nil {
				t.Fatal(err)
			}
			if err := a.Apply("subagent", own); err != nil {
				t.Fatal(err)
			}
			if err := pi(home).Disconnect(); err != nil {
				t.Fatal(err)
			}
			if v, _ := edit.GetJSON(settings, "subagents.defaultModel"); v != own {
				t.Fatalf("Disconnect took the user's own pick: %s", readFile(settings))
			}
		})
	}
}

// The subagents object magpie made stays magpie's after the user picks a
// model of their own in it: reset to the main model's, it goes with the
// key (#8551).
func TestPiSubagentResetAfterTheUsersOwnLeavesNoObject(t *testing.T) {
	home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
	settings := filepath.Join(dir, "settings.json")
	a := pi(home)
	for _, v := range []string{"magpie/p/small", "anthropic/claude-sonnet-4-5", ""} {
		if err := a.Apply("subagent", v); err != nil {
			t.Fatal(err)
		}
	}
	if raw, ok := edit.GetJSONRaw(settings, "subagents"); ok {
		t.Fatalf("magpie's subagents object left as %s: %s", raw, readFile(settings))
	}
}

// A magpie model whose provider is gone since is still magpie's, not the
// user's own: Disconnect takes it out with the provider it named.
func TestPiSubagentGoneMagpieModelIsNotTheUsers(t *testing.T) {
	home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
	settings := filepath.Join(dir, "settings.json")
	a := pi(home)
	if err := a.Apply("model", "magpie/p/m"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("subagent", "magpie/p/small"); err != nil {
		t.Fatal(err)
	}
	if err := provider.Delete("p"); err != nil {
		t.Fatal(err)
	}
	if err := pi(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v, ok := edit.GetJSON(settings, "subagents.defaultModel"); ok {
		t.Fatalf("Disconnect left magpie's model %q: %s", v, readFile(settings))
	}
}

// The subagents on magpie keep its provider while the main model leaves
// it; Disconnect leaves the files as they were before magpie.
func TestPiSubagentHoldsTheProvider(t *testing.T) {
	const was = "{\n  \"packages\": [\"npm:pi-subagents\"],\n  \"defaultProvider\": \"anthropic\",\n  \"defaultModel\": \"claude-sonnet-4-5\"\n}\n"
	home, dir := piSubagentsHome(t, was)
	settings, models := filepath.Join(dir, "settings.json"), filepath.Join(dir, "models.json")
	a := pi(home)
	// picked first, as on the Agents page: Pick connects Pi to magpie
	if err := a.Pick("subagent", "magpie/p/small"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.defaultModel"); v != "magpie/p/small" {
		t.Fatalf("subagents.defaultModel: %s", readFile(settings))
	}
	// the main model back on Pi's default: the subagents still need magpie
	if err := pi(home).Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSON(models, "providers.magpie"); !ok {
		t.Fatalf("providers.magpie dropped while the subagents are on it: %s", readFile(models))
	}
	if !pi(home).Wired() {
		t.Fatal("not wired while the subagents are on magpie")
	}
	if err := pi(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(settings); got != was {
		t.Fatalf("settings.json not as before magpie:\n%s", got)
	}
	if _, ok := edit.GetJSON(models, "providers.magpie"); ok {
		t.Fatalf("providers.magpie left: %s", readFile(models))
	}
	if pi(home).Wired() {
		t.Fatal("still wired")
	}
}

// Clearing the last model field must not take away the catalog explicit
// --model launches still use: Disconnect restores the files, but an empty
// current-model field is not a request to unpublish providers.magpie.
func TestPiCatalogSurvivesClearingTheLastReference(t *testing.T) {
	t.Run("main model", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"],"defaultProvider":"magpie","defaultModel":"p/m"}`)
		models := filepath.Join(dir, "models.json")
		a := pi(home)
		if err := a.Field("model").Set("magpie/p/m"); err != nil {
			t.Fatal(err)
		}
		if err := a.Field("model").Set(""); err != nil {
			t.Fatal(err)
		}
		if _, ok := edit.GetJSON(models, "providers.magpie"); !ok {
			t.Fatalf("providers.magpie dropped: %s", readFile(models))
		}
	})

	t.Run("subagent model", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"],"defaultProvider":"magpie","defaultModel":"p/m","subagents":{"defaultModel":"magpie/p/small"}}`)
		models := filepath.Join(dir, "models.json")
		a := pi(home)
		if err := a.Field("model").Set("magpie/p/m"); err != nil {
			t.Fatal(err)
		}
		if err := a.Field("model").Set("anthropic/claude-sonnet-4-5"); err != nil {
			t.Fatal(err)
		}
		if err := a.Field("subagent").Set("anthropic/claude-haiku-4-5"); err != nil {
			t.Fatal(err)
		}
		if _, ok := edit.GetJSON(models, "providers.magpie"); !ok {
			t.Fatalf("providers.magpie dropped: %s", readFile(models))
		}
	})
}

// The catalog the last model field leaves behind keeps Pi connected, so
// Disconnect still takes it out and puts the user's files back (#8392):
// the main model cleared, or moved to one of Pi's own with the subagents
// after it, as the Agents page picks them.
func TestPiDisconnectTakesTheKeptCatalog(t *testing.T) {
	const was = "{\n  \"packages\": [\"npm:pi-subagents\"],\n  \"defaultProvider\": \"anthropic\",\n  \"defaultModel\": \"claude-sonnet-4-5\"\n}\n"
	for name, leave := range map[string]func(a *Agent) error{
		"main model cleared": func(a *Agent) error { return a.Pick("model", "") },
		"subagents moved off last": func(a *Agent) error {
			if err := a.Pick("model", "anthropic/claude-sonnet-4-5"); err != nil {
				return err
			}
			return a.Pick("subagent", "anthropic/claude-haiku-4-5")
		},
	} {
		t.Run(name, func(t *testing.T) {
			home, dir := piSubagentsHome(t, was)
			settings, models := filepath.Join(dir, "settings.json"), filepath.Join(dir, "models.json")
			if err := pi(home).Pick("model", "magpie/p/m"); err != nil {
				t.Fatal(err)
			}
			if err := pi(home).Pick("subagent", "magpie/p/small"); err != nil {
				t.Fatal(err)
			}
			if err := leave(pi(home)); err != nil {
				t.Fatal(err)
			}
			if _, ok := edit.GetJSON(models, "providers.magpie"); !ok {
				t.Fatalf("providers.magpie dropped: %s", readFile(models))
			}
			if !pi(home).Wired() {
				t.Fatal("not connected while providers.magpie is kept")
			}
			if err := pi(home).Disconnect(); err != nil {
				t.Fatal(err)
			}
			if _, ok := edit.GetJSON(models, "providers.magpie"); ok {
				t.Fatalf("providers.magpie left after Disconnect: %s", readFile(models))
			}
			// the subagents moved to one of Pi's own leave an empty
			// subagents object behind (#8551); the main model's case is
			// the file as before magpie
			if got := readFile(settings); got != was && name == "main model cleared" {
				t.Fatalf("settings.json not as before magpie:\n%s", got)
			}
			if v, _ := edit.GetJSON(settings, "defaultProvider"); v != "anthropic" {
				t.Fatalf("main model not put back:\n%s", readFile(settings))
			}
			if pi(home).Wired() {
				t.Fatal("still connected after Disconnect")
			}
		})
	}
}

// Reset with nothing of the user's to put back, the key goes, and the
// subagents object with it when magpie made it; one the user had stays.
// The provider remains available to explicit --model launches.
func TestPiSubagentResetLeavesNoObject(t *testing.T) {
	home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
	settings := filepath.Join(dir, "settings.json")
	f := pi(home).Field("subagent")
	if err := f.Set("magpie/p/small"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSONRaw(settings, "subagents"); ok {
		t.Fatalf("magpie's subagents object left: %s", readFile(settings))
	}
	if _, ok := edit.GetJSON(filepath.Join(dir, "models.json"), "providers.magpie"); !ok {
		t.Fatal("providers.magpie left with explicit --model launches still depending on it")
	}
	os.WriteFile(settings, []byte(`{"packages":["npm:pi-subagents"],"subagents":{}}`), 0o644)
	f = pi(home).Field("subagent")
	if err := f.Set("magpie/p/small"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if raw, ok := edit.GetJSONRaw(settings, "subagents"); !ok || strings.TrimSpace(raw) != "{}" {
		t.Fatalf("the user's own subagents object went: %s", readFile(settings))
	}
}

// The subagents' thinking level is pi-subagents' defaultThinking, offered
// with the extension whether or not a subagent model is set; reset, it
// goes, the subagents object with it when magpie made it, and the user's
// other subagents settings stay as they were.
func TestPiSubagentEffort(t *testing.T) {
	home, dir := piSubagentsHome(t, `{"packages":[]}`)
	settings := filepath.Join(dir, "settings.json")
	f := pi(home).Field("subagent_effort")
	if f == nil {
		t.Fatal("no subagent_effort field")
	}
	if o := f.Options(map[string]string{}); len(o) != 0 {
		t.Fatalf("offered without pi-subagents: %d", len(o))
	}
	if omo(home).Field("subagent_effort") != nil {
		t.Fatal("a Pi fork got Pi's subagent effort")
	}
	os.WriteFile(settings, []byte(`{"packages":["npm:pi-subagents"]}`), 0o644)
	a := pi(home)
	f = a.Field("subagent_effort")
	if f.Label != "subagent effort" || !f.Quiet {
		t.Fatalf("field: %+v", f)
	}
	var levels []string
	for _, o := range f.Options(map[string]string{}) {
		levels = append(levels, o.Value)
	}
	if !slices.Equal(levels, []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("levels %v", levels)
	}
	if err := f.Set("loud"); err == nil {
		t.Fatal("a level Pi doesn't have written")
	}
	if err := f.Set("high"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.defaultThinking"); v != "high" {
		t.Fatalf("subagents.defaultThinking: %s", readFile(settings))
	}
	if _, ok := edit.GetJSON(settings, "subagents.defaultModel"); ok {
		t.Fatal("a model written beside the level")
	}
	if got := pi(home).Values()["subagent_effort"]; got != "high" {
		t.Fatalf("read back %q", got)
	}
	// the model set and reset beside it leaves the level, and the level
	// reset last takes magpie's object
	if err := a.Field("subagent").Set("magpie/p/small"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("subagent").Set(""); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.defaultThinking"); v != "high" {
		t.Fatalf("the model's reset took the level: %s", readFile(settings))
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSONRaw(settings, "subagents"); ok {
		t.Fatalf("magpie's subagents object left: %s", readFile(settings))
	}
	// the user's own object keeps its other keys
	os.WriteFile(settings, []byte(`{"packages":["npm:pi-subagents"],"subagents":{"agentOverrides":{"oracle":{"thinking":"max"}}}}`), 0o644)
	f = pi(home).Field("subagent_effort")
	if err := f.Set("low"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "subagents.agentOverrides.oracle.thinking"); v != "max" {
		t.Fatalf("agentOverrides touched: %s", readFile(settings))
	}
	if _, ok := edit.GetJSON(settings, "subagents.defaultThinking"); ok {
		t.Fatalf("level left: %s", readFile(settings))
	}
}

// A subagent model on a provider that is gone, by any way that isn't
// Reseat (here provider.Delete alone), is one pi-subagents refuses for
// every run ("Unknown subagent model", netube99 on X). The catalog sync
// takes it off: to the same model elsewhere, else to the field's default,
// the user's own value from before magpie's included. It shows the pick
// as gone and puts it back when the model is given to Pi again; a pick of
// the user's since stays.
func TestPiSubagentGoneModelFallsBackAtSync(t *testing.T) {
	sub := func(t *testing.T, settings string) string {
		t.Helper()
		v, _ := edit.GetJSON(settings, piSubagentKey)
		return v
	}
	sync := func(t *testing.T, home string) {
		t.Helper()
		if err := pi(home).Sync(); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(home string) string { return pi(home).Field("subagent").Gone() }
	small := provider.Provider{ID: "p", Name: "P", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "small"}}

	t.Run("to the lead's model, and back", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
		settings := filepath.Join(dir, "settings.json")
		mustSave(t, provider.Provider{ID: "q", Name: "Q", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"other"}})
		a := pi(home)
		mustApply(t, a, "model", "magpie/q/other")
		mustApply(t, a, "subagent", "magpie/p/small:high")
		sync(t, home)
		if v := sub(t, settings); v != "magpie/p/small:high" {
			t.Fatalf("a sync with the model there moved it: %q", v)
		}
		if err := provider.Delete("p"); err != nil {
			t.Fatal(err)
		}
		sync(t, home)
		if v, ok := edit.GetJSON(settings, piSubagentKey); ok {
			t.Fatalf("the gone model stayed for pi-subagents to refuse: %q\n%s", v, readFile(settings))
		}
		if _, ok := edit.GetJSONRaw(settings, "subagents"); ok {
			t.Fatalf("the subagents object magpie made stayed empty: %s", readFile(settings))
		}
		if g := gone(home); g != "magpie/p/small:high" {
			t.Fatalf("Gone: %q", g)
		}
		if d := pi(home).Drift(); d != nil && d.Field == "subagent" {
			t.Fatalf("the sync's own move reads as drift: %+v", d)
		}
		// a sync again leaves it as it is
		sync(t, home)
		if v := sub(t, settings); v != "" || gone(home) != "magpie/p/small:high" {
			t.Fatalf("a second sync: %q, gone %q", v, gone(home))
		}
		mustSave(t, small)
		sync(t, home)
		if v := sub(t, settings); v != "magpie/p/small:high" {
			t.Fatalf("not put back once p is there again: %q\n%s", v, readFile(settings))
		}
		if g := gone(home); g != "" {
			t.Fatalf("Gone after it is back: %q", g)
		}
	})

	t.Run("to the same model elsewhere", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
		settings := filepath.Join(dir, "settings.json")
		mustSave(t, provider.Provider{ID: "r", Name: "R", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"small"}})
		a := pi(home)
		mustApply(t, a, "model", "magpie/r/small")
		mustApply(t, a, "subagent", "magpie/p/small")
		if err := provider.Delete("p"); err != nil {
			t.Fatal(err)
		}
		sync(t, home)
		if v := sub(t, settings); v != "magpie/r/small" {
			t.Fatalf("not moved to r's small: %q", v)
		}
		mustSave(t, small)
		sync(t, home)
		if v := sub(t, settings); v != "magpie/p/small" {
			t.Fatalf("not put back: %q", v)
		}
	})

	t.Run("to the user's own from before, kept for a reset", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"],"subagents":{"defaultModel":"anthropic/claude-haiku-4-5"}}`)
		settings := filepath.Join(dir, "settings.json")
		a := pi(home)
		mustApply(t, a, "subagent", "magpie/p/small")
		if err := provider.Delete("p"); err != nil {
			t.Fatal(err)
		}
		sync(t, home)
		if v := sub(t, settings); v != "anthropic/claude-haiku-4-5" {
			t.Fatalf("the user's own not put back: %q", v)
		}
		mustSave(t, small)
		sync(t, home)
		if v := sub(t, settings); v != "magpie/p/small" {
			t.Fatalf("not put back: %q", v)
		}
		// the user's own is still the one a reset gives
		if err := pi(home).Apply("subagent", ""); err != nil {
			t.Fatal(err)
		}
		if v := sub(t, settings); v != "anthropic/claude-haiku-4-5" {
			t.Fatalf("reset lost the user's own: %q", v)
		}
	})

	t.Run("a pick since stays", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
		settings := filepath.Join(dir, "settings.json")
		mustSave(t, provider.Provider{ID: "q", Name: "Q", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"other"}})
		mustApply(t, pi(home), "subagent", "magpie/p/small")
		if err := provider.Delete("p"); err != nil {
			t.Fatal(err)
		}
		sync(t, home)
		mustApply(t, pi(home), "subagent", "magpie/q/other")
		if g := gone(home); g != "" {
			t.Fatalf("Gone after a pick: %q", g)
		}
		mustSave(t, small)
		sync(t, home)
		if v := sub(t, settings); v != "magpie/q/other" {
			t.Fatalf("the pick since was undone: %q", v)
		}
	})

	t.Run("renamed", func(t *testing.T) {
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
		settings := filepath.Join(dir, "settings.json")
		mustSave(t, provider.Provider{ID: "q", Name: "Q", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"other"}})
		mustApply(t, pi(home), "subagent", "magpie/p/small")
		if err := provider.Delete("p"); err != nil {
			t.Fatal(err)
		}
		sync(t, home)
		if _, err := pi(home).RenameRefs("p", "p2"); err != nil {
			t.Fatal(err)
		}
		mustSave(t, provider.Provider{ID: "p2", Name: "P2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"small"}})
		sync(t, home)
		if v := sub(t, settings); v != "magpie/p2/small" {
			t.Fatalf("not put back under the new name: %q", v)
		}
	})
}

func mustSave(t *testing.T, p provider.Provider) {
	t.Helper()
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}
