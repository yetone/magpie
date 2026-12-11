package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// #8790: T3 Code hands Claude Code no window of a custom model's, so a
// routing group at 344K beside 1M models ran at Claude Code's default
// and showed "/ 1m" in a T3 thread. T3 reads the window from the flag
// settings in the instance's launch arguments (ClaudeAdapterV2's
// resolveAutoCompactWindow: env, then modelSettings.<id>.autoCompactWindow,
// then the top-level), so magpie's --settings tell Claude Code the
// largest window and hold each model below it to its own.
func TestT3CodeTellsEachWindow(t *testing.T) {
	home := syncHome(t)
	t.Setenv("T3CODE_HOME", "")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(provider.Save(provider.Provider{ID: "big", Name: "Big", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"m1"}}))
	must(catalog.SaveLive("big", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "m1", Context: 1000000}}))
	must(provider.Save(provider.Provider{ID: "ds", Name: "DS", Chat: "http://127.0.0.1:2/v1", Key: "k", Models: []string{"v4"}}))
	must(catalog.SaveLive("ds", "http://127.0.0.1:2/v1", []catalog.Model{{ID: "v4", Context: 344000}}))
	must(provider.SaveGroup(provider.Group{ID: "deepseek", Name: "DeepSeek", Members: []string{"ds/v4"}}))
	path := filepath.Join(home, ".t3", "userdata", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(t3User), 0o600)
	a := t3code(home)
	must(a.Field("provider").Set(magpieID))

	inline := func() map[string]any {
		t.Helper()
		args, _ := edit.GetJSON(path, t3Instance+".config.launchArgs")
		return t3SettingsOf(args).inline
	}
	runsAt := func(id string) string {
		t.Helper()
		in := inline()
		env, _ := in["env"].(map[string]any)
		if v, ok := env[claudeCompactEnv]; ok {
			return fmt.Sprint(v)
		}
		per, _ := in["modelSettings"].(map[string]any)
		if e, ok := per[id].(map[string]any); ok {
			if v, ok := e["autoCompactWindow"]; ok {
				return fmt.Sprint(v)
			}
		}
		return ""
	}
	told := func() string {
		env, _ := inline()["env"].(map[string]any)
		return fmt.Sprint(env[claudeContextEnv])
	}
	if told() != "1000000" {
		t.Fatalf("Claude Code is told %s; want the largest, 1000000: %v", told(), inline())
	}
	for _, id := range []string{"group/deepseek", "ds/v4"} {
		if v := runsAt(id); v != "272000" {
			t.Fatalf("%s compacts at %q; want 272000, below its 344K: %v", id, v, inline())
		}
	}
	// the env T3 Code passes the instance stays magpie's
	inst := t3Format(t, []byte(mustGet(t, path, t3Instance)))
	for _, v := range inst.Environment {
		if v.Name == "ANTHROPIC_BASE_URL" && v.Value != gateway.URL() {
			t.Fatalf("environment: %+v", inst.Environment)
		}
	}

	// a window the user typed for T3 Code's models is the one it runs to
	must(provider.SetAgentContexts("t3code", map[string]int{"group/deepseek": 300000}))
	must(a.Sync())
	if v := runsAt("group/deepseek"); v != "300000" {
		t.Fatalf("typed 300K: %q: %v", v, inline())
	}
	must(provider.SetAgentContexts("t3code", nil))
	must(a.Sync())
	if v := runsAt("group/deepseek"); v != "272000" {
		t.Fatalf("typed window taken away: %q: %v", v, inline())
	}

	// a model gone takes magpie's entry with it
	must(provider.DeleteGroup("deepseek"))
	must(a.Sync())
	if v := runsAt("group/deepseek"); v != "" {
		t.Fatalf("group/deepseek gone, its entry kept at %q: %v", v, inline())
	}
	must(provider.SaveGroup(provider.Group{ID: "deepseek", Name: "DeepSeek", Members: []string{"ds/v4"}}))
	must(a.Sync())
	if v := runsAt("group/deepseek"); v != "272000" {
		t.Fatalf("group/deepseek back: %q: %v", v, inline())
	}

	// the user's own entry and their own window in the flag settings stay
	args, _ := edit.GetJSON(path, t3Instance+".config.launchArgs")
	in := t3SettingsOf(args).inline
	per, _ := in["modelSettings"].(map[string]any)
	per["mine/x"] = map[string]any{"autoCompactWindow": 150000}
	per["group/deepseek"] = map[string]any{"autoCompactWindow": 200000}
	b, _ := json.Marshal(in)
	must(edit.SetJSON(path, edit.KV{Path: t3Instance + ".config.launchArgs", Value: "--settings " + t3Quote(string(b))}))
	must(a.Sync())
	if runsAt("mine/x") != "150000" || runsAt("group/deepseek") != "200000" || told() != "1000000" {
		t.Fatalf("the user's own windows: %v", inline())
	}
	before := readFile(path)
	must(a.Sync())
	if readFile(path) != before {
		t.Fatalf("a second sync rewrote it:\n%s\n%s", before, readFile(path))
	}

}

// T3 Code's app by each name its builds take (#8790's reporter runs the
// nightly build).
func TestT3CodeAppNames(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("T3 Code's app is looked for on a Mac")
	}
	for _, n := range []string{"T3 Code (Nightly).app", "T3 Code (Beta).app"} {
		home := syncHome(t)
		if t3App(home) {
			t.Skipf("T3 Code installed in this machine's /Applications")
		}
		must := os.MkdirAll(filepath.Join(home, "Applications", n, "Contents"), 0o755)
		if must != nil {
			t.Fatal(must)
		}
		if !t3App(home) || !t3code(home).Detected() {
			t.Errorf("%s not found", n)
		}
	}
}
