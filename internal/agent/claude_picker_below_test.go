package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// #4509 (xiaodankasi): a 1M GLM main, marked [1m], on every tier, and
// /model offering CodeFuse's 200K models with a threshold of 165000 set
// for every one of them. Claude Code was told no window for the [1m] main
// and held every model to CLAUDE_CODE_AUTO_COMPACT_WINDOW 272000, so a
// CodeFuse model picked in /model ran at the 1M it takes a model it
// doesn't know for, past its own 200K, and compacted at 272000, past it
// too; with Claude Desktop's sync off nothing wrote a window for it. A
// model /model offers below the main's window gets the plan Desktop's
// models get: the largest told, each model held to its own.
func TestClaudePickerBelowTheMain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(provider.Save(provider.Provider{ID: "zp", Name: "ZP", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"glm-5"}}))
	must(catalog.SaveLive("zp", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "glm-5", Context: 1000000}}))
	must(provider.Save(provider.Provider{ID: "codefuse", Name: "CodeFuse", Chat: "http://127.0.0.1:2/v1", Key: "k", Models: []string{"cf-a", "cf-b"}}))
	must(catalog.SaveLive("codefuse", "http://127.0.0.1:2/v1", []catalog.Model{{ID: "cf-a", Context: 200000}, {ID: "cf-b", Context: 200000}}))
	must(provider.SetModelCompacts("codefuse", map[string]int{"*": 165000}))
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"theme":"dark"}`)
	a := claude(home)
	get := func(k string) string { v, _ := edit.GetJSON(path, k); return v }

	must(a.Field("model").Set("zp/glm-5[1m]"))
	for _, tier := range []string{"opus", "sonnet", "haiku"} {
		must(a.Field(tier).Set("zp/glm-5[1m]"))
	}
	if get("env."+claudeCompactEnv) != "" || get("env."+claudeContextEnv) != "1000000" {
		t.Fatalf("one window for every model: %s", readFile(path))
	}
	for _, id := range []string{"codefuse/cf-a", "codefuse/cf-b"} {
		if v := claudeRunsAt(path, id); v != "165000" {
			t.Errorf("%s, picked in /model, compacts at %q; want its 165000: %s", id, v, readFile(path))
		}
	}
	if v := claudeRunsAt(path, "zp/glm-5[1m]"); v != "272000" {
		t.Errorf("the GLM compacts at %q; want the working window: %s", v, readFile(path))
	}
	// a sync again changes nothing
	before := readFile(path)
	must(a.Sync())
	if after := readFile(path); after != before {
		t.Fatalf("a second sync rewrote the file:\n%s\n%s", before, after)
	}

	// the main on a CodeFuse model: nothing below it, one window as before
	must(a.Field("model").Set("codefuse/cf-a"))
	for _, tier := range []string{"opus", "sonnet", "haiku"} {
		must(a.Field(tier).Set(""))
	}
	if get("env."+claudeContextEnv) != "200000" || get("env."+claudeCompactEnv) != "165000" || get("modelSettings") != "" {
		t.Fatalf("on CodeFuse: %s", readFile(path))
	}
	if v, _ := edit.GetJSON(path, "theme"); v != "dark" {
		t.Fatal("theme lost")
	}
}
