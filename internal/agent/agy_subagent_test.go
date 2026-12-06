package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// agy's subagents and swarm workers name only agy's own Gemini models, and
// agy has no setting that maps them on the API key magpie starts it with
// (songlairui on X). Its row picks a model of magpie's for them, kept in
// magpie (settings.AgySubagentModel) for the gateway, offered only while
// agy is on magpie's; agy's own files are never touched for it, and a bare
// name, which is no model of magpie's, is turned away.
func TestAgySubagentModelField(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := provider.Save(provider.Provider{ID: "think", Name: "Think", Chat: "https://think.test/v1", Key: "key", Models: []string{"deepseek-v4-flash", "deepseek-v4-pro"}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	path := filepath.Join(dir, "settings.json")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(path, []byte(`{"model":"mine","modelProvider":"vertex"}`), 0o644)
	a, err := Find("agy")
	if err != nil {
		t.Fatal(err)
	}
	f := a.Field("subagent")
	if f == nil {
		t.Fatal("no subagent model field")
	}
	if !f.Live || !f.Quiet || f.Label != "subagent model" {
		t.Fatalf("field %+v: want Desktop's live, quiet subagent model square", *f)
	}
	has := func(v string) bool {
		for _, o := range f.Options(map[string]string{}) {
			if o.Value == v {
				return true
			}
		}
		return false
	}
	if got := f.Options(map[string]string{}); got != nil {
		t.Fatalf("offered %d models while agy is on the user's own model", len(got))
	}
	if err := a.Apply("model", "magpie/think/deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	if !has("think/deepseek-v4-pro") {
		t.Fatalf("on magpie, magpie's models aren't offered by their ids: %+v", f.Options(map[string]string{}))
	}
	files := func() map[string]string {
		out := map[string]string{}
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			out[e.Name()] = string(b)
		}
		return out
	}
	before := files()
	if err := f.Set("think/deepseek-v4-pro"); err != nil {
		t.Fatal(err)
	}
	if got, kept := f.Get(), settings.Load().AgySubagentModel; got != "think/deepseek-v4-pro" || kept != got {
		t.Fatalf("picked: shown %q, kept %q", got, kept)
	}
	if after := files(); len(after) != len(before) {
		t.Errorf("the pick changed agy's files: %v, was %v", after, before)
	} else {
		for k, v := range before {
			if after[k] != v {
				t.Errorf("the pick changed %s", k)
			}
		}
	}
	if err := f.Set("gemini-3.8-flash"); err == nil {
		t.Fatal("a bare name was kept")
	}
	if err := f.Set(""); err != nil || f.Get() != "" {
		t.Fatalf("back to the lead's pick: %v, kept %q", err, f.Get())
	}
}
