package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// splitSrc is an agent like FremontDango's claude-split: a JSON config
// connect writes the gateway into, with an object of its own it writes
// whole (split), and the agent's own settings beside magpie's keys: one
// in that object, one connect also returns a value for, and a text.
const splitSrc = `
export const agent = {
  id: "split", name: "Split", config: "~/.split/settings.json", model: "model",
  settings: [
    { key: "list-models", type: "toggle", default: false, path: "split.listModels",
      label: "Write magpie's models into the prompt", labels: { zh: "把 magpie 的模型列表写进提示词" },
      hint: "The Agent tool's model enum lists them.", hints: { zh: "Agent 工具的 model 枚举会带上这份列表。" } },
    { key: "unlisted", type: "choice", default: "magpie", path: "unlisted",
      label: "Models not in the list go to", labels: { zh: "列表外的模型发往" },
      options: [{ value: "magpie" }, { value: "upstream", label: "Upstream", labels: { zh: "上游" } }] },
    { key: "note", type: "text", label: "Note", advanced: true },
  ],
};
export function connect({ gateway }) {
  return { "env.BASE_URL": gateway.url, "env.TOKEN": gateway.key, split: { on: true }, unlisted: "magpie" };
}
`

func readSplit(t *testing.T, path string) (map[string]any, string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return c, string(b)
}

// A plugin agent's settings are fields of the user's own: one reads ""
// with nothing in its file (the GUI shows the default) and nothing is
// written for it; set, the value goes in the file the type says; magpie's
// wiring writes around it, keeps it through a Sync, and leaves it at
// Disconnect, but for one inside an object magpie made, which goes with
// that object.
func TestPluggedSettings(t *testing.T) {
	home := pluggedHome(t, splitSrc)
	path := filepath.Join(home, ".split", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	mine := `{"theme": "dark"}`
	os.WriteFile(path, []byte(mine), 0o644)

	a, err := Find("split")
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"list-models", "unlisted", "note"}
	for _, k := range keys {
		f := a.Field(k)
		if f == nil || !f.Own || f.Setting == nil || f.Get() != "" || f.Options == nil {
			t.Fatalf("%s: %+v", k, f)
		}
	}
	if l := a.Field("unlisted"); l.Label != "Models not in the list go to" || l.Setting.DefaultText() != "magpie" ||
		len(l.Options(nil)) != 2 || l.Options(nil)[1].Label != "Upstream" {
		t.Fatalf("choice: %+v %+v", l, l.Options(nil))
	}
	a.Values()
	if b, _ := os.ReadFile(path); string(b) != mine {
		t.Fatalf("a read wrote: %s", b)
	}

	// each type writes its own kind of value; a wrong one writes nothing
	if err := a.Apply("list-models", "true"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("unlisted", "upstream"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("note", "  keep it short "); err != nil {
		t.Fatal(err)
	}
	c, raw := readSplit(t, path)
	if c["split"].(map[string]any)["listModels"] != true || c["unlisted"] != "upstream" || c["note"] != "keep it short" || c["theme"] != "dark" {
		t.Fatalf("set:\n%s", raw)
	}
	for k, v := range map[string]string{"list-models": "yes", "unlisted": "elsewhere", "note": "two\nlines"} {
		if err := a.Field(k).Set(v); err == nil {
			t.Errorf("%s took %q", k, v)
		}
	}
	if _, now := readSplit(t, path); now != raw {
		t.Fatalf("a refused value wrote:\n%s", now)
	}
	// a setting never connects the agent, nor is it magpie's to record
	if a.Wired() || appliedOf("split").Fields["unlisted"] != "" {
		t.Fatal("a setting connected the agent or was recorded")
	}

	// connect writes split whole and its own unlisted: the user's stay
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	check := func(when string, listModels any) {
		t.Helper()
		c, raw := readSplit(t, path)
		split, _ := c["split"].(map[string]any)
		if split["on"] != true || split["listModels"] != listModels || c["unlisted"] != "upstream" || c["note"] != "keep it short" ||
			c["env"].(map[string]any)["TOKEN"] != gateway.TokenFor("split") {
			t.Fatalf("%s:\n%s", when, raw)
		}
		if a.Check() != "" {
			t.Fatalf("%s: drift %q", when, a.Check())
		}
	}
	check("connected", true)
	// changed while connected, then the catalog moves: still the user's
	if err := a.Apply("list-models", "false"); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check("synced", false)

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	// split was the user's before magpie's (their list-models in it), so
	// it is theirs again, with what they set in it since
	c, raw = readSplit(t, path)
	if split, _ := c["split"].(map[string]any); len(split) != 1 || split["listModels"] != false ||
		c["unlisted"] != "upstream" || c["note"] != "keep it short" || c["theme"] != "dark" || c["env"].(map[string]any)["TOKEN"] != nil {
		t.Fatalf("disconnected:\n%s", raw)
	}
	// set only inside the object magpie made, it goes with that object
	if err := a.Apply("list-models", ""); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte(mine), 0o644)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("list-models", "true"); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if c, raw := readSplit(t, path); c["split"] != nil || c["theme"] != "dark" {
		t.Fatalf("made by magpie:\n%s", raw)
	}
	// "" takes the value out: the agent's default again
	if err := a.Apply("unlisted", ""); err != nil {
		t.Fatal(err)
	}
	if c, raw := readSplit(t, path); c["unlisted"] != nil || a.Field("unlisted").Get() != "" {
		t.Fatalf("unset:\n%s", raw)
	}
}

// A file that can't be read is unknown: the setting reads "" (the GUI
// shows the default as the default), and setting it writes nothing over
// the file.
func TestPluggedSettingUnreadable(t *testing.T) {
	home := pluggedHome(t, splitSrc)
	path := filepath.Join(home, ".split", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	bad := `{"unlisted": "upstream", "theme": `
	os.WriteFile(path, []byte(bad), 0o644)
	a, err := Find("split")
	if err != nil {
		t.Fatal(err)
	}
	if v := a.Field("unlisted").Get(); v != "" {
		t.Fatalf("read %q from a broken file", v)
	}
	if err := a.Apply("unlisted", "magpie"); err == nil {
		t.Fatal("wrote over a file that doesn't parse")
	}
	if b, _ := os.ReadFile(path); string(b) != bad {
		t.Fatalf("written: %s", b)
	}
}

// A setting in YAML: a toggle is written as a YAML bool, a choice as text,
// beside the user's comments.
func TestPluggedSettingYAML(t *testing.T) {
	home := pluggedHome(t, `
export const agent = { id: "yx", config: "~/.yx.yml", model: "model",
  settings: [
    { key: "fast", label: "Fast", type: "toggle", default: true, path: "opts.fast" },
    { key: "mode", label: "Mode", type: "choice", options: [{ value: "a" }, { value: "b" }] },
  ] };
export function connect({ gateway }) { return { base: gateway.v1 }; }
`)
	path := filepath.Join(home, ".yx.yml")
	os.WriteFile(path, []byte("# mine\nmodel: m1\n"), 0o644)
	a, err := Find("yx")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("fast", "false"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("mode", "b"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if s := string(b); !strings.Contains(s, "# mine") || !strings.Contains(s, "fast: false") || !strings.Contains(s, "mode: b") {
		t.Fatalf("yaml:\n%s", s)
	}
	if a.Field("fast").Get() != "false" || a.Field("mode").Get() != "b" {
		t.Fatalf("read back %q %q", a.Field("fast").Get(), a.Field("mode").Get())
	}
}
