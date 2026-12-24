package agent

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

const geminiOwnSettings = "{\n  \"security\": {\"auth\": {\"selectedType\": \"oauth-personal\"}},\n  \"model\": {\"name\": \"gemini-3-pro\"},\n  \"ui\": {\"theme\": \"Dracula\"}\n}\n"
const geminiOwnEnv = "# mine\nGEMINI_API_KEY=AIza-own\nGOOGLE_CLOUD_PROJECT=p\n"

func geminiHome(t *testing.T) (a *Agent, settings, env string) {
	t.Helper()
	home := syncHome(t)
	settings, env = filepath.Join(home, ".gemini", "settings.json"), filepath.Join(home, ".gemini", ".env")
	writeFile(t, settings, geminiOwnSettings)
	writeFile(t, env, geminiOwnEnv)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	return gemini(home), settings, env
}

// Gemini CLI's two files are written once each: .env, the address and the
// key, before the settings that go by them, and the other way round when
// they go. With .env first at Disconnect too, settings.json still named a
// model of magpie's when the address for it was gone.
func TestGeminiFilesInOrder(t *testing.T) {
	a, settings, env := geminiHome(t)
	names := []string{".env", "settings.json"}
	if got := writeOrder(t, func() error { return a.Apply("model", "fake/m1") }, names...); !slices.Equal(got, names) {
		t.Errorf("connecting wrote %v", got)
	}
	if a.Check() != "" || a.Field("provider").Get() != magpieID {
		t.Fatalf("not connected: %q\n%s\n%s", a.Check(), readFile(settings), readFile(env))
	}
	if got := writeOrder(t, func() error { return a.Apply("model", "fake/m2") }, names...); !slices.Equal(got, names) {
		t.Errorf("another model wrote %v", got)
	}
	if got := writeOrder(t, a.Disconnect, names...); !slices.Equal(got, []string{"settings.json", ".env"}) {
		t.Errorf("Disconnect wrote %v", got)
	}
	if got := readFile(settings); !sameJSONText(t, got, geminiOwnSettings) {
		t.Errorf("settings.json is\n%s", got)
	}
	if v, _ := edit.GetEnvFile(env, "GEMINI_API_KEY"); v != "AIza-own" || strings.Contains(readFile(env), "GOOGLE_GEMINI_BASE_URL") {
		t.Errorf(".env is\n%s", readFile(env))
	}
	if err := a.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	if got := writeOrder(t, func() error { return a.Apply("model", "gemini-3-pro") }, names...); !slices.Equal(got, []string{"settings.json", ".env"}) {
		t.Errorf("a model of Gemini CLI's own wrote %v", got)
	}
}

// A connect whose second file can't be written leaves the first as it was
// too, and nothing kept for giving the user's own back.
func TestGeminiConnectFailsWhole(t *testing.T) {
	a, settings, env := geminiHome(t)
	stash(map[string]string{"another.agent": "kept"})
	injected, err := failRestoreOnce(t, settings, "fake/m1", func() error { return a.Apply("model", "fake/m1") })
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; the change said %v", injected, err)
	}
	if strings.Contains(err.Error(), "\x00") {
		t.Errorf("the error names a file in memory: %q", err)
	}
	if readFile(settings) != geminiOwnSettings || readFile(env) != geminiOwnEnv {
		t.Errorf("the files are\n%s\n%s", readFile(settings), readFile(env))
	}
	if st := stashShared(); !maps.Equal(st, map[string]string{"another.agent": "kept"}) {
		t.Errorf("the stash holds %v", st)
	}
}

// What Gemini CLI saves to settings.json while .env is written (/theme,
// /model) is kept, and the change is made on it.
func TestGeminiSavedMeanwhileIsKept(t *testing.T) {
	a, settings, _ := geminiHome(t)
	saved := false
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if filepath.Base(p) == ".env" && !saved {
			saved = true
			writeFile(t, settings, strings.Replace(geminiOwnSettings, "Dracula", "GitHub", 1))
		}
		return data
	}, func() error { return a.Apply("model", "fake/m1") }); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(settings, "ui.theme"); !saved || v != "GitHub" {
		t.Errorf("the theme is %q (saved: %v)\n%s", v, saved, readFile(settings))
	}
	if a.Check() != "" || a.Field("provider").Get() != magpieID {
		t.Errorf("not connected: %q\n%s", a.Check(), readFile(settings))
	}
}
