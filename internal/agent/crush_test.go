package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// crushHome is effortHome with Crush's data folder in the sandbox too, and
// the path of the data file Crush reads there: its GlobalConfigData, which
// is ~/.local/share/crush/crush.json, or %LOCALAPPDATA%\crush\crush.json on
// Windows.
func crushHome(t *testing.T) (home, data string) {
	t.Helper()
	home = effortHome(t)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	data = filepath.Join(home, ".local", "share", "crush", "crush.json")
	if runtime.GOOS == "windows" {
		data = filepath.Join(home, "AppData", "Local", "crush", "crush.json")
	}
	return home, data
}

// Crush saves what its own model picker chooses to its data file, and reads
// that after crush.json, so a pick there wins over one in crush.json. Once
// somebody has picked a model in Crush (its first run asks for one), the
// model magpie sets has to go where Crush reads it last, and what magpie
// shows has to be what Crush will use.
func TestCrushPickWhereCrushReadsIt(t *testing.T) {
	home, data := crushHome(t)
	cr := crush(home, filepath.Join(home, ".config"))
	writeFile(t, data, `{"models":{"large":{"model":"m-mine","provider":"mine"}}}`)

	large := cr.Field("model")
	if got := large.Get(); got != "mine/m-mine" {
		t.Fatalf("large reads %q, not the pick Crush uses", got)
	}
	if err := large.Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if p, _ := edit.GetJSON(data, "models.large.provider"); p != "magpie" {
		t.Fatalf("Crush still picks %q from its data file:\n%s", p, readFile(data))
	}
	if m, _ := edit.GetJSON(data, "models.large.model"); m != "deepseek/pro" {
		t.Fatalf("data file model %q:\n%s", m, readFile(data))
	}
	if got := large.Get(); got != "magpie/deepseek/pro" {
		t.Fatalf("large reads %q", got)
	}
	// the provider stays where it was, with the library's MCP servers
	if _, ok := edit.GetJSON(cr.Path, "providers.magpie.base_url"); !ok {
		t.Fatalf("no magpie provider in %s:\n%s", cr.Path, readFile(cr.Path))
	}
	if cr.Check() != "" {
		t.Fatalf("check: %s", cr.Check())
	}

	// the effort is kept with the pick
	effort := cr.Field("effort")
	if err := effort.Set("high"); err != nil {
		t.Fatal(err)
	}
	if e, _ := edit.GetJSON(data, "models.large.reasoning_effort"); e != "high" || effort.Get() != "high" {
		t.Fatalf("effort %q:\n%s", effort.Get(), readFile(data))
	}

	small := cr.Field("small")
	if err := small.Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	// unset, a pick is gone from both files, and the provider goes with
	// the last pick on it
	if err := large.Set(""); err != nil {
		t.Fatal(err)
	}
	if large.Get() != "" || effort.Get() != "" {
		t.Fatalf("large %q, effort %q after unset:\n%s", large.Get(), effort.Get(), readFile(data))
	}
	if _, ok := edit.GetJSON(cr.Path, "providers.magpie"); !ok {
		t.Fatal("the provider went while small still uses it")
	}
	if err := small.Set(""); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{cr.Path, data} {
		if _, ok := edit.GetJSON(f, "models.small"); ok {
			t.Fatalf("a small pick is left in %s:\n%s", f, readFile(f))
		}
	}
	if _, ok := edit.GetJSON(cr.Path, "providers.magpie"); ok {
		t.Fatalf("the provider is left with no pick on it:\n%s", readFile(cr.Path))
	}
}

// On Windows the provider and both picks share a file. Even a reader
// between edits must see the provider and its first or last pick together.
func TestCrushOneFile(t *testing.T) {
	home, path := crushHome(t)
	cr := crushAt(here(home), path, path)
	writeFile(t, path, `{"providers":{"mine":{"type":"openai"}}}`)
	real, err := edit.Target(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		field, value string
		large, small bool
	}{
		{"model", "magpie/deepseek/pro", true, false},
		{"small", "magpie/deepseek/flash", true, true},
		{"model", "", false, true},
		{"small", "", false, false},
		{"connect", "", true, false},
		{"small", "magpie/deepseek/flash", true, true},
		{"disconnect", "", false, false},
	} {
		writes := 0
		err := edit.Filtered(func(p string, b []byte) []byte {
			if p == real {
				writes++
			}
			return b
		}, func() error {
			if step.field == "connect" {
				return cr.Connect()
			}
			if step.field == "disconnect" {
				return cr.Disconnect()
			}
			return cr.Field(step.field).Set(step.value)
		})
		if err != nil {
			t.Fatal(err)
		}
		if writes != 1 || edit.HasJSON(path, "models.large") != step.large ||
			edit.HasJSON(path, "models.small") != step.small ||
			edit.HasJSON(path, "providers.magpie") != (step.large || step.small) ||
			!edit.HasJSON(path, "providers.mine") {
			t.Errorf("%+v: %d writes, got %s", step, writes, readFile(path))
		}
	}
}

// A pick magpie wrote to crush.json before it wrote Crush's data file still
// reads as set where Crush has picked nothing itself, and one Crush's own
// pick hides reads as that pick, since it is the one Crush uses.
func TestCrushPickInCrushJSON(t *testing.T) {
	home, data := crushHome(t)
	cr := crush(home, filepath.Join(home, ".config"))
	if cr.Path == data {
		t.Skip("crush.json is Crush's data file here")
	}
	writeFile(t, cr.Path, `{"providers":{"magpie":{"base_url":"x"}},"models":{"large":{"provider":"magpie","model":"deepseek/pro"}}}`)
	if got := cr.Field("model").Get(); got != "magpie/deepseek/pro" {
		t.Fatalf("large reads %q", got)
	}
	writeFile(t, data, `{"models":{"large":{"model":"m-mine","provider":"mine"}}}`)
	if got := cr.Field("model").Get(); got != "mine/m-mine" {
		t.Fatalf("large reads %q, not the pick Crush uses", got)
	}
}

// Crush's picker saves the whole model object in its data file: the model
// and the settings it picked for that model. A model magpie picks takes the
// whole object's place, so none of those settings ride along to it (a
// max_tokens meant for another model would go upstream with magpie's), and
// magpie's effort row doesn't show an effort magpie never set.
func TestCrushPickReplacesCrushsModelObject(t *testing.T) {
	home, data := crushHome(t)
	cr := crush(home, filepath.Join(home, ".config"))
	writeFile(t, data, `{
  "models": {
    "large": {"model":"gpt-5","provider":"openai","reasoning_effort":"medium","max_tokens":128000,"think":true,"temperature":0.2,"top_p":0.9,"provider_options":{"x":1}},
    "small": {"model":"gpt-5-mini","provider":"openai","max_tokens":4096,"think":true}
  },
  "providers": {"openai": {"api_key": "sk-keep"}},
  "recent_models": {"large": [{"model":"gpt-5","provider":"openai"}]}
}`)

	if err := cr.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := cr.Field("small").Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"large", "small"} {
		raw, _ := edit.GetJSON(data, "models."+typ)
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			t.Fatalf("models.%s: %v\n%s", typ, err, readFile(data))
		}
		if len(obj) != 2 || obj["provider"] != "magpie" {
			t.Fatalf("models.%s after magpie's pick: %s", typ, raw)
		}
	}
	if e := cr.Field("effort").Get(); e != "" {
		t.Fatalf("effort row shows %q, which magpie never set", e)
	}
	// the rest of the data file is Crush's and stays
	if k, _ := edit.GetJSON(data, "providers.openai.api_key"); k != "sk-keep" {
		t.Fatalf("api key gone:\n%s", readFile(data))
	}
	if _, ok := edit.GetJSON(data, "recent_models.large"); !ok {
		t.Fatalf("recent_models gone:\n%s", readFile(data))
	}

	// an effort magpie set stays with its next pick on magpie
	if err := cr.Field("effort").Set("high"); err != nil {
		t.Fatal(err)
	}
	if err := cr.Field("model").Set("magpie/deepseek/max"); err != nil {
		t.Fatal(err)
	}
	if e := cr.Field("effort").Get(); e != "high" {
		t.Fatalf("magpie's own effort %q after a new pick:\n%s", e, readFile(data))
	}

	// once Crush's picker has saved its own object again, magpie's next pick
	// drops all of it, the effort Crush saved too
	writeFile(t, data, `{"models":{"large":{"model":"deepseek/pro","provider":"magpie","reasoning_effort":"low","max_tokens":64000}}}`)
	if err := cr.Field("model").Set("magpie/deepseek/max"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := edit.GetJSON(data, "models.large"); strings.Contains(raw, "max_tokens") || strings.Contains(raw, "reasoning_effort") {
		t.Fatalf("Crush's settings ride along: %s", raw)
	}
}

// Crush keeps API keys in its data file, so when magpie is first to make it
// the file is readable by its owner only.
func TestCrushDataFileMadePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permission bits")
	}
	home, data := crushHome(t)
	cr := crush(home, filepath.Join(home, ".config"))
	if err := cr.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(data)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", st.Mode().Perm())
	}
}

// Crush in a WSL distro has the same data file over its crush.json, in the
// distro's home: <distro home>/.local/share/crush/crush.json, whatever
// Windows' own XDG_DATA_HOME or LOCALAPPDATA say. A pick made in magpie goes
// there and is read back from there.
func TestCrushInWSLPicksInTheDistrosDataFile(t *testing.T) {
	home, _ := crushHome(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "windows-data"))
	root := t.TempDir()
	d := distro{Name: "Ubuntu", Home: "/home/me", Root: root, Running: true, Mirrored: true}
	cr := crushIn(d.place("crush@wsl:Ubuntu"))
	data := d.local("/home/me/.local/share/crush/crush.json")
	if want := d.local("/home/me/.config/crush/crush.json"); cr.Path != want {
		t.Fatalf("config %s, want %s", cr.Path, want)
	}
	writeFile(t, data, `{"models":{"large":{"model":"m-mine","provider":"mine"}}}`)

	large := cr.Field("model")
	if got := large.Get(); got != "mine/m-mine" {
		t.Fatalf("large reads %q, not the pick in the distro's data file", got)
	}
	if err := large.Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if p, _ := edit.GetJSON(data, "models.large.provider"); p != "magpie" {
		t.Fatalf("the distro's Crush still picks %q:\n%s", p, readFile(data))
	}
	if got := large.Get(); got != "magpie/deepseek/pro" {
		t.Fatalf("large reads %q", got)
	}
	for _, other := range []string{
		filepath.Join(home, "windows-data", "crush", "crush.json"),
		filepath.Join(home, ".local", "share", "crush", "crush.json"),
		filepath.Join(home, "AppData", "Local", "crush", "crush.json"),
	} {
		if _, err := os.Stat(other); err == nil {
			t.Fatalf("the distro's pick went to this machine's %s", other)
		}
	}
}

// Crush takes a model's image input from catwalk's supports_attachments
// (capabilities.vision once Crush 0.99 migrates the file): without it its
// view tool answers "does not support image data", its file picker is
// hidden and a pasted image is left out, for every model through magpie
// (Novello42 on X, #6515). A model that takes images says so in the
// crush.json magpie writes; one that doesn't says it doesn't.
func TestCrushModelsSayTheyTakeImages(t *testing.T) {
	home, _ := crushHome(t)
	// images only where the model takes them itself, not where magpie's
	// vision model describes them (those say true as well)
	was := provider.Described
	provider.Described = func() bool { return false }
	t.Cleanup(func() { provider.Described = was })
	if err := provider.Save(provider.Provider{ID: "see", Name: "See", Chat: "https://example.test/v1", Key: "key",
		Models: []string{"looks", "blind"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("see", "https://example.test/v1", []catalog.Model{
		{ID: "looks", Images: true, InputModalities: []string{"text", "image"}},
		{ID: "blind", InputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}
	cr := crush(home, filepath.Join(home, ".config"))
	if err := cr.Field("model").Set("magpie/see/looks"); err != nil {
		t.Fatal(err)
	}
	var f struct {
		Providers map[string]struct {
			Models []map[string]any `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(readFile(cr.Path)), &f); err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, m := range f.Providers["magpie"].Models {
		if id, _ := m["id"].(string); strings.HasPrefix(id, "see/") {
			v, ok := m["supports_attachments"]
			if !ok {
				t.Fatalf("%s has no supports_attachments: %v", id, m)
			}
			got[id] = v
		}
	}
	if got["see/looks"] != true || got["see/blind"] != false {
		t.Fatalf("supports_attachments %v in:\n%s", got, readFile(cr.Path))
	}
}
