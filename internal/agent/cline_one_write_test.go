package agent

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// clineOwn is what Cline's four files say before magpie, the CLI and the
// extension on a provider of the user's own.
var clineOwn = map[string]string{
	"settings/providers.json": "{\n  \"version\": 1,\n  \"lastUsedProvider\": \"openai-compatible\",\n  \"modes\": {},\n  \"providers\": {\"openai-compatible\": {\"settings\": {\"provider\": \"openai-compatible\", \"apiKey\": \"sk-own\", \"model\": \"glm-4.6\", \"baseUrl\": \"https://llm.example/v1\"}, \"updatedAt\": \"2026-09-01T00:00:00.000Z\", \"tokenSource\": \"manual\"}}\n}\n",
	"settings/models.json":    "{\n  \"version\": 1,\n  \"providers\": {\"openai-compatible\": {\"provider\": {\"name\": \"Mine\", \"baseUrl\": \"https://llm.example/v1\", \"defaultModelId\": \"glm-4.6\"}, \"models\": {\"glm-4.6\": {\"id\": \"glm-4.6\"}}}}\n}\n",
	"globalState.json":        "{\n  \"actModeApiProvider\": \"openai\",\n  \"planModeApiProvider\": \"openai\",\n  \"actModeOpenAiModelId\": \"glm-4.6\",\n  \"planModeOpenAiModelId\": \"glm-4.6\",\n  \"openAiBaseUrl\": \"https://llm.example/v1\",\n  \"welcomeViewCompleted\": true\n}\n",
	"secrets.json":            "{\n  \"openAiApiKey\": \"sk-own\"\n}\n",
}

func clineHome(t *testing.T) (a *Agent, data string) {
	t.Helper()
	home := syncHome(t)
	t.Setenv("CLINE_DIR", "")
	t.Setenv("CLINE_DATA_DIR", "")
	data = filepath.Join(home, ".cline", "data")
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	return cline(home), data
}

func clineOwnFiles(t *testing.T, data string) {
	t.Helper()
	for name, text := range clineOwn {
		writeFile(t, filepath.Join(data, filepath.FromSlash(name)), text)
	}
}

// Cline's four files are written once each: what lastUsedProvider goes by
// before providers.json, and the other way round when magpie goes. In
// between Cline was left with magpie's provider in use and none in the
// file, and one that saves its settings then keeps that.
func TestClineFilesInOrder(t *testing.T) {
	a, data := clineHome(t)
	clineOwnFiles(t, data)
	in := []string{"models.json", "globalState.json", "secrets.json", "providers.json"}
	if got := writeOrder(t, func() error { return a.Apply("model", "magpie/fake/m1") }, in...); !slices.Equal(got, in) {
		t.Errorf("connecting wrote %v", got)
	}
	if a.Check() != "" || a.Field("model").Get() != "magpie/fake/m1" {
		t.Fatalf("not connected: %q\n%s", a.Check(), readFile(filepath.Join(data, "settings", "providers.json")))
	}
	slices.Reverse(in)
	if got := writeOrder(t, a.Disconnect, in...); !slices.Equal(got, in) {
		t.Errorf("Disconnect wrote %v", got)
	}
	for name, text := range clineOwn {
		if got := readFile(filepath.Join(data, filepath.FromSlash(name))); !sameJSONText(t, got, text) {
			t.Errorf("%s is\n%s", name, got)
		}
	}
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	if got := writeOrder(t, func() error { return a.Apply("model", "glm-4.6") }, in...); !slices.Equal(got, in) {
		t.Errorf("a model of Cline's own wrote %v", got)
	}
}

// A connect whose last file can't be written leaves the other three as
// they were, and nothing kept for giving the user's own back.
func TestClineConnectFailsWhole(t *testing.T) {
	a, data := clineHome(t)
	clineOwnFiles(t, data)
	stash(map[string]string{"another.agent": "kept"})
	injected, err := failRestoreOnce(t, filepath.Join(data, "settings", "providers.json"), "fake/m1", func() error { return a.Apply("model", "magpie/fake/m1") })
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; the change said %v", injected, err)
	}
	if strings.Contains(err.Error(), "\x00") {
		t.Errorf("the error names a file in memory: %q", err)
	}
	for name, text := range clineOwn {
		if got := readFile(filepath.Join(data, filepath.FromSlash(name))); got != text {
			t.Errorf("%s is\n%s", name, got)
		}
	}
	if st := stashShared(); !maps.Equal(st, map[string]string{"another.agent": "kept"}) {
		t.Errorf("the stash holds %v", st)
	}
}

// What the extension saves in its state while magpie connects or leaves
// stays in it.
func TestClineSavedMeanwhileIsKept(t *testing.T) {
	a, data := clineHome(t)
	clineOwnFiles(t, data)
	state := filepath.Join(data, "globalState.json")
	during := func(key string, fn func() error) {
		t.Helper()
		saved := false
		if err := edit.Filtered(func(p string, text []byte) []byte {
			if b := filepath.Base(p); !saved && (b == "models.json" || b == "providers.json") {
				saved = true
				var m map[string]any
				if err := json.Unmarshal([]byte(readFile(state)), &m); err != nil {
					t.Error(err)
				}
				m[key] = "saved"
				b, _ := json.MarshalIndent(m, "", "  ")
				if err := os.WriteFile(state, b, 0o600); err != nil {
					t.Error(err)
				}
			}
			return text
		}, fn); err != nil {
			t.Fatal(err)
		}
		if v, _ := edit.GetJSON(state, key); !saved || v != "saved" {
			t.Errorf("%s is %q (saved: %v)\n%s", key, v, saved, readFile(state))
		}
	}
	during("one", func() error { return a.Apply("model", "magpie/fake/m1") })
	if v, _ := edit.GetJSON(state, "actModeOpenAiModelId"); a.Check() != "" || v != "fake/m1" {
		t.Fatalf("not connected: %q\n%s", a.Check(), readFile(state))
	}
	during("two", a.Disconnect)
	if v, _ := edit.GetJSON(state, "actModeOpenAiModelId"); v != "glm-4.6" {
		t.Errorf("the state is\n%s", readFile(state))
	}
}

// The files magpie makes for a Cline that has none are its user's alone to
// read, as Cline makes them: they hold keys.
func TestClineMakesPrivateFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no modes there")
	}
	a, data := clineHome(t)
	writeFile(t, filepath.Join(data, "globalState.json"), "{}\n")
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{"settings": 0o700, "settings/providers.json": 0o600, "settings/models.json": 0o600, "secrets.json": 0o600} {
		st, err := os.Stat(filepath.Join(data, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != want {
			t.Errorf("%s is %o, not %o", name, got, want)
		}
	}
}
