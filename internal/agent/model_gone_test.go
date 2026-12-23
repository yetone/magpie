package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// goneAgents are the agents besides Droid that keep a table of each of
// magpie's models in their own config beside the one they start on, and
// say it "is gone" when that one has none.
var goneAgents = []struct {
	name string
	make func(home string) *Agent
	// file is the one magpie writes, when not the agent's own
	file string
	// bare is that file with the model started on and nothing else
	bare string
}{
	{name: "Antigravity CLI", make: agy, file: agyOverride, bare: `{"modelProvider": "gemini", "model": "magpie/deepseek/pro"}`},
	{name: "AtomCode", make: atomcode, bare: "default_provider = \"magpie/deepseek/pro\"\ndefault_model = \"magpie/deepseek/pro\"\n"},
	{name: "Grok Build CLI", make: grok, bare: "[models]\ndefault = \"magpie/deepseek/pro\"\n"},
	{name: "Kigi", make: kigi, bare: "[models]\ndefault = \"magpie/deepseek/pro\"\n"},
	{name: "Kimi Code", make: kimi, bare: "default_model = \"magpie/deepseek/pro\"\n"},
	{name: "PenguinHarness", make: penguin, bare: "default_model = { provider = \"magpie\", model_id = \"deepseek/pro\" }\n"},
}

// eachGoneAgent runs f for each of them in a home of its own, on
// deepseek/pro through magpie.
func eachGoneAgent(t *testing.T, f func(t *testing.T, a *Agent, file, bare string)) {
	for _, g := range goneAgents {
		t.Run(g.name, func(t *testing.T) {
			home := syncHome(t)
			for _, k := range []string{"ATOMCODE_HOME", "GROK_HOME", "KIGI_SHARE_DIR", "KIMI_CODE_HOME", "KIMI_SHARE_DIR", "PENGUIN_HOME", "PENGUIN_PROJECT_ID"} {
				t.Setenv(k, "")
			}
			deepseekServing(t, "pro", "flash")
			a := g.make(home)
			if a.Name != g.name {
				t.Fatalf("%s is named %s", g.name, a.Name)
			}
			file := a.Path
			if g.file != "" {
				file = filepath.Join(a.Dir, g.file)
			}
			if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
				t.Fatal(err)
			}
			goneOn(t, a, "deepseek/pro")
			f(t, a, file, g.bare)
		})
	}
}

// goneOn checks that a starts on ref through magpie and says nothing is
// wrong with it.
func goneOn(t *testing.T, a *Agent, ref string) {
	t.Helper()
	if got := a.Values()["model"]; got != "magpie/"+ref {
		t.Fatalf("on %q, want magpie/%s", got, ref)
	}
	if d := a.Check(); d != "" {
		t.Fatalf("check: %s", d)
	}
}

// The model an agent starts on left magpie's list for it while the gateway
// still answers it, and the sync took its table out, as it did Droid's.
func TestDefaultOffTheListKeepsItsTable(t *testing.T) {
	for name, leave := range map[string]func(t *testing.T, id string){
		"listed nowhere any more": func(t *testing.T, _ string) { deepseekServing(t, "flash") },
		"unchecked for the agent": func(t *testing.T, id string) {
			if err := provider.SetHiddenModels(id, []string{"deepseek/pro"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			eachGoneAgent(t, func(t *testing.T, a *Agent, file, _ string) {
				leave(t, a.ID)
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
				goneOn(t, a, "deepseek/pro")
				before := readFile(file)
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
				if got := readFile(file); got != before {
					t.Errorf("a second sync wrote:\n%s\nwas:\n%s", got, before)
				}
				// one that isn't started on leaves with the list
				if err := a.Apply("model", "magpie/deepseek/flash"); err != nil {
					t.Fatal(err)
				}
				goneOn(t, a, "deepseek/flash")
				if got := readFile(file); strings.Contains(got, "deepseek/pro") {
					t.Errorf("deepseek/pro still there:\n%s", got)
				}
			})
		})
	}
}

// A model no list has, set by name, has its table at once.
func TestModelOffTheListGetsItsTable(t *testing.T) {
	eachGoneAgent(t, func(t *testing.T, a *Agent, _, _ string) {
		if err := a.Apply("model", "magpie/deepseek/brand-new"); err != nil {
			t.Fatal(err)
		}
		goneOn(t, a, "deepseek/brand-new")
	})
}

// With every table of magpie's gone and the agent still on its model, the
// next sync writes them again.
func TestSyncPutsBackEveryTable(t *testing.T) {
	eachGoneAgent(t, func(t *testing.T, a *Agent, file, bare string) {
		if err := os.WriteFile(file, []byte(bare), 0o644); err != nil {
			t.Fatal(err)
		}
		if d := a.Drift(); d == nil || d.Kind != "unwired" || d.Unserved || !strings.Contains(d.Detail, "is gone, so it no longer reaches magpie") {
			t.Fatalf("drift with no table: %+v", d)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		goneOn(t, a, "deepseek/pro")
		if got := readFile(file); !strings.Contains(got, "deepseek/flash") {
			t.Errorf("the rest of the list:\n%s", got)
		}
	})
}

// The gateway refuses the model an agent starts on: magpie says so and to
// pick another, and setting it again changes nothing.
func TestDefaultNothingServesSaysSo(t *testing.T) {
	t.Run("unticked in its provider's list", func(t *testing.T) {
		defaultNothingServes(t, func(t *testing.T) { deepseekServing(t, "flash") })
	})
	t.Run("its provider kept to other agents", func(t *testing.T) {
		defaultNothingServes(t, func(t *testing.T) {
			if err := provider.SetOnlyAgents("deepseek", []string{"claude"}); err != nil {
				t.Fatal(err)
			}
		})
	})
}

func defaultNothingServes(t *testing.T, refuse func(t *testing.T)) {
	eachGoneAgent(t, func(t *testing.T, a *Agent, file, _ string) {
		deepseekLists(t, "pro", "flash")
		refuse(t)
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		before := readFile(file)
		want := "magpie can't serve deepseek/pro any more. Pick another model for " + a.Name + "."
		if d := a.Drift(); d == nil || d.Kind != "unwired" || !d.Unserved || d.Detail != want {
			t.Errorf("drift: %+v, want %q", d, want)
		}
		if err := a.Reapply(); err == nil || err.Error() != want {
			t.Errorf("reapply: %v", err)
		}
		if got := readFile(file); got != before {
			t.Errorf("reapply wrote:\n%s\nwas:\n%s", got, before)
		}
		// served again, it is back at the next sync
		deepseekServing(t, "pro", "flash")
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		goneOn(t, a, "deepseek/pro")
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if got := a.Values()["model"]; usesMagpie(got) {
			t.Errorf("disconnected, on %q", got)
		}
	})
}

// A file of Antigravity CLI's that can't be read just now has nothing gone
// from it, and the user's own custom models aren't written away for it.
func TestAgyUnreadableIsNotGone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no unreadable file by mode here")
	}
	home := syncHome(t)
	deepseekServing(t, "pro", "flash")
	own := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(own), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte(`{"customModelsConfig": {"customModels": {"mine": {"modelName": "gemini-3-pro"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := agy(home)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	over := filepath.Join(a.Dir, agyOverride)
	before := readFile(over)
	if !strings.Contains(before, `"mine"`) {
		t.Fatalf("the user's own model isn't in\n%s", before)
	}
	if err := os.Chmod(own, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(own, 0o644) })
	if err := a.Sync(); err == nil {
		t.Error("sync said nothing of a file it couldn't read")
	}
	if got := readFile(over); got != before {
		t.Errorf("written without the user's own:\n%s", got)
	}
}

// A level the model has lost since goes back to the model at its own.
func TestAgyLevelGoneIsItsModel(t *testing.T) {
	home := syncHome(t)
	deepseekServing(t, "pro", "flash")
	a := agy(home)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	over := filepath.Join(a.Dir, agyOverride)
	if err := edit.SetJSON(over, edit.KV{Path: "model", Value: "magpie/deepseek/pro:high"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := jsonGet(over, "model")(); got != "magpie/deepseek/pro" {
		t.Errorf("agy starts on %q", got)
	}
	goneOn(t, a, "deepseek/pro")
}

// A vision model picked among magpie's in PenguinHarness keeps its entry
// off the list too.
func TestPenguinVisionModelKeepsItsEntry(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PENGUIN_HOME", "")
	t.Setenv("PENGUIN_PROJECT_ID", "")
	deepseekServing(t, "pro", "flash")
	a := penguin(home)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetTOMLTop(a.Path, edit.KV{Path: "vision_model", Value: edit.Raw(`{ provider = "magpie", model_id = "deepseek/flash" }`)}); err != nil {
		t.Fatal(err)
	}
	deepseekServing(t, "pro")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	c, err := readPenguin(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range c.Models {
		if m.Provider == magpieID && m.ModelID == "deepseek/flash" {
			return
		}
	}
	t.Errorf("no entry for the vision model:\n%s", readFile(a.Path))
}

// A config that can't be read just now is that, on every agent, not a
// table or a model of magpie's that is gone.
func TestUnreadableConfigIsNotGone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no unreadable file by mode here")
	}
	eachGoneAgent(t, func(t *testing.T, a *Agent, file, _ string) {
		before := readFile(file)
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(file, 0o644) })
		want := "magpie can't read " + a.Name + "'s " + filepath.Base(file) + ": permission denied"
		if d := a.Drift(); d == nil || d.Kind != "unwired" || d.Detail != want {
			t.Errorf("drift: %+v, want %q", d, want)
		}
		if err := os.Chmod(file, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := readFile(file); got != before {
			t.Errorf("written:\n%s\nwas:\n%s", got, before)
		}
		goneOn(t, a, "deepseek/pro")
	})
}
