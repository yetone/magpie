package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/settings"
)

// testdata/yi-agent/yi-agent.agent.js is @yi-agent/magpie-agent-yi-agent
// 0.3.0's agent module byte for byte (its tarball's sha512 is npm's
// integrity). Yi Agent keeps its startup model in models.json beside the
// user's own models, and the plugin names it as agent.startup with no
// keys of its own: default_model is both the model and the mark that
// says the file is on magpie.

// yiMine is ~/.yi-agent/models.json as Yi Agent writes it
// (yi-agent-runtime's ModelCatalog), on a model of the user's own.
const yiMine = `{
  "default_model": "my-gpt",
  "subagent_model": "my-gpt",
  "subagent_role_models": {
    "explore": "my-gpt"
  },
  "models": [
    {
      "name": "my-gpt",
      "provider": "openai",
      "api_url": "https://example.invalid/v1",
      "api_key": "sk-mine",
      "model": "gpt-x"
    }
  ]
}
`

// yiHome is a home with the Yi Agent plugin and models.json as mine has
// it; the agent, models.json's path and the overlay magpie writes.
func yiHome(t *testing.T, mine string) (*Agent, string, string) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "yi-agent", "yi-agent.agent.js"))
	if err != nil {
		t.Fatal(err)
	}
	home := pluggedHome(t, string(src))
	dir := filepath.Join(home, ".yi-agent")
	os.MkdirAll(dir, 0o755)
	models := filepath.Join(dir, "models.json")
	if err := os.WriteFile(models, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := Find("yi-agent")
	if err != nil {
		t.Fatal(err)
	}
	setUpInMagpie(a.ID)
	return a, models, filepath.Join(dir, "magpie.models.json")
}

// yiPicks writes model as Yi Agent's own picker does (model/setDefault):
// default_model alone, the rest of the file as it was.
func yiPicks(t *testing.T, path, from, to string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	was := `"default_model": "` + from + `"`
	if !strings.Contains(string(b), was) {
		t.Fatalf("%s has no %s:\n%s", path, was, b)
	}
	os.WriteFile(path, []byte(strings.Replace(string(b), was, `"default_model": "`+to+`"`, 1)), 0o644)
}

// What the user had as Yi Agent's default_model when magpie connected it
// is put back by Disconnect, after another of magpie's models was picked
// in Yi Agent's own picker, whether or not a catalog Sync ran in between
// (ZY-WANG-0304, magpie-community/plugins#2091). The Sync used to take
// the pick for the user's, stash magpie's model as what they had, and
// Disconnect then took default_model out altogether; with no Sync,
// Disconnect forgot the stash and left magpie's model there.
func TestPluggedStartupMagpiePickKeepsWhatUserHad(t *testing.T) {
	for _, sync := range []bool{true, false} {
		t.Run(map[bool]string{true: "sync", false: "no sync"}[sync], func(t *testing.T) {
			a, models, _ := yiHome(t, yiMine)
			f := a.Field("model")
			if err := f.Set("magpie/deepseek/pro"); err != nil {
				t.Fatal(err)
			}
			if m := readJSONFile(t, models); m["default_model"] != "magpie/deepseek/pro" || m["subagent_model"] != "my-gpt" {
				t.Fatalf("models.json connected: %v", m)
			}
			yiPicks(t, models, "magpie/deepseek/pro", "magpie/deepseek/flash")
			if f.Get() != "magpie/deepseek/flash" || !a.Wired() || a.Check() != "" || a.Drift() != nil {
				t.Fatalf("picked in Yi Agent: get %q, wired %v, check %q, drift %+v", f.Get(), a.Wired(), a.Check(), a.Drift())
			}
			if sync {
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
				if v := readJSONFile(t, models)["default_model"]; v != "magpie/deepseek/flash" || f.Get() != "magpie/deepseek/flash" {
					t.Fatalf("after sync: default_model %v, get %q", v, f.Get())
				}
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			fileAsMine(t, models, yiMine)
			if a.Wired() || f.Get() != "my-gpt" {
				t.Fatalf("after disconnect: wired %v, get %q", a.Wired(), f.Get())
			}
			if _, ok := stashLoad()["plugin:yi-agent:"+models]; ok {
				t.Fatal("the startup stash outlived the wiring")
			}
		})
	}
}

// With no default_model of the user's, Disconnect takes out only the one
// magpie wrote, after a pick in Yi Agent and a Sync too.
func TestPluggedStartupMagpiePickNoneHad(t *testing.T) {
	mine := strings.Replace(yiMine, "  \"default_model\": \"my-gpt\",\n", "", 1)
	a, models, _ := yiHome(t, mine)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(models)
	os.WriteFile(models, []byte(strings.Replace(string(b), `"magpie/deepseek/pro"`, `"magpie/deepseek/flash"`, 1)), 0o644)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	m := readJSONFile(t, models)
	if _, ok := m["default_model"]; ok {
		t.Fatalf("default_model left: %v", m)
	}
	if m["subagent_model"] != "my-gpt" || len(m["models"].([]any)) != 1 || m["subagent_role_models"].(map[string]any)["explore"] != "my-gpt" {
		t.Fatalf("the user's own keys: %v", m)
	}
}

// A model of the user's own picked in Yi Agent stays theirs: Disconnect
// leaves it, as before.
func TestPluggedStartupYiOwnPickKept(t *testing.T) {
	a, models, overlay := yiHome(t, yiMine)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	yiPicks(t, models, "magpie/deepseek/pro", "my-gpt")
	if a.Field("model").Get() != "my-gpt" || !a.Wired() || !a.Beside() {
		t.Fatalf("own pick: get %q, wired %v, beside %v", a.Field("model").Get(), a.Wired(), a.Beside())
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	fileAsMine(t, models, yiMine)
	if m := readJSONFile(t, overlay); len(m) != 0 {
		t.Fatalf("magpie.models.json after disconnect: %v", m)
	}
}

// The plugin gone from disk, `magpie yi-agent default` puts back the
// user's default_model from the stash alone after another of magpie's
// models was picked in Yi Agent: the file no longer has the model magpie
// wrote, and is magpie's wiring all the same.
func TestPluggedStartupMagpiePickRestoreGone(t *testing.T) {
	a, models, _ := yiHome(t, yiMine)
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	yiPicks(t, models, "magpie/deepseek/pro", "magpie/deepseek/flash")
	os.RemoveAll(a.Plugin)
	os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[]}`), 0o644)
	agentplug.Reload()
	g, ok, err := RestoreGone("yi-agent")
	if err != nil || !ok {
		t.Fatalf("restored %+v, %v, %v", g, ok, err)
	}
	fileAsMine(t, models, yiMine)
}
