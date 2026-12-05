package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// ccHahaHome is a sandbox HOME with magpie's deepseek provider, and the
// path of cc-haha's providers.json in it.
func ccHahaHome(t *testing.T) (home, path string) {
	t.Helper()
	home, _ = museHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	return home, filepath.Join(home, ".claude", "cc-haha", "providers.json")
}

func readJSONMap(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	return m
}

// editEntry changes cc-haha's provider at i in place, as the user would in
// cc-haha.
func editEntry(t *testing.T, path string, i int, f func(e map[string]any)) {
	t.Helper()
	m := readJSONMap(t, path)
	f(m["providers"].([]any)[i].(map[string]any))
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// the user's own: a GLM provider active, an entry of cc-haha's Magpie
// preset made in cc-haha on a model since gone, and the order cc-haha keeps
const ccHahaOrig = `{
  "schemaVersion": 11,
  "activeId": "glm",
  "providers": [
    {
      "id": "glm",
      "presetId": "zhipuglm",
      "name": "GLM",
      "apiKey": "sk-mine",
      "baseUrl": "https://open.bigmodel.cn/api/anthropic",
      "apiFormat": "anthropic",
      "models": {"main": "glm-5", "haiku": "glm-5-air", "sonnet": "glm-5", "opus": "glm-5"}
    },
    {
      "id": "mine",
      "presetId": "magpie",
      "name": "Magpie at work",
      "apiKey": "",
      "baseUrl": "http://127.0.0.1:9999",
      "apiFormat": "anthropic",
      "models": {"main": "deepseek/flash", "haiku": "deepseek/flash", "sonnet": "deepseek/flash", "opus": "deepseek/flash"},
      "notes": "kept"
    }
  ],
  "providerOrder": ["glm", "mine", "claude-official", "openai-official", "grok-official", "deepseek-account"],
  "officialProviderModels": {},
  "officialProviderContextWindows": {}
}
`

func TestCcHaha(t *testing.T) {
	home, path := ccHahaHome(t)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(ccHahaOrig), 0o600)
	want := map[string]any{}
	json.Unmarshal([]byte(ccHahaOrig), &want)

	a := ccHaha(home)
	if a.Path != path || !a.Detected() {
		t.Fatalf("path %s, detected %v", a.Path, a.Detected())
	}
	f := a.Field("model")
	if f.Get() != "glm-5" || a.Check() != "" || a.Wired() {
		t.Fatalf("own: %q %q %v", f.Get(), a.Check(), a.Wired())
	}
	var vals []string
	for _, o := range f.Options(a.Values()) {
		vals = append(vals, o.Value)
	}
	if !slices.Contains(vals, "glm-5") || !slices.Contains(vals, "deepseek/pro") {
		t.Fatalf("options: %v", vals)
	}

	for range 2 { // twice: what the user had is stashed once
		if err := f.Set("deepseek/pro"); err != nil {
			t.Fatal(err)
		}
	}
	m := readJSONMap(t, path)
	ps := m["providers"].([]any)
	if len(ps) != 2 || m["activeId"] != "mine" || !reflect.DeepEqual(ps[0], want["providers"].([]any)[0]) {
		t.Fatalf("set: %v", m)
	}
	mine := ps[1].(map[string]any)
	models := mine["models"].(map[string]any)
	if mine["baseUrl"] != gateway.URL() || mine["apiKey"] != "" || mine["apiFormat"] != "anthropic" ||
		mine["name"] != "Magpie at work" || mine["notes"] != "kept" || mine["toolSearchEnabled"] != false ||
		models["main"] != "deepseek/pro" || models["haiku"] != "deepseek/pro" || models["opus"] != "deepseek/pro" || models["fable"] != nil {
		t.Fatalf("entry: %v", mine)
	}
	if !reflect.DeepEqual(m["providerOrder"], want["providerOrder"]) {
		t.Fatalf("order: %v", m["providerOrder"])
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows has no such bits
		t.Fatalf("mode %v", fi.Mode())
	}
	if f.Get() != "deepseek/pro" || a.Check() != "" || !a.Wired() {
		t.Fatalf("on: %q %q %v", f.Get(), a.Check(), a.Wired())
	}

	// a haiku of magpie's the user picked in cc-haha stays on another pick
	setHaiku := func(v string) {
		editEntry(t, path, 1, func(e map[string]any) { e["models"].(map[string]any)["haiku"] = v })
	}
	setHaiku("deepseek/flash")
	if err := f.Set("deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set("deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	// flash was main once, so haiku followed it back to pro
	if ms := readJSONMap(t, path)["providers"].([]any)[1].(map[string]any)["models"].(map[string]any); ms["haiku"] != "deepseek/pro" {
		t.Fatalf("haiku: %v", ms)
	}
	setHaiku("deepseek/flash")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if ms := readJSONMap(t, path)["providers"].([]any)[1].(map[string]any)["models"].(map[string]any); ms["haiku"] != "deepseek/flash" || ms["main"] != "deepseek/pro" {
		t.Fatalf("kept haiku: %v", ms)
	}

	// magpie's entry pointed elsewhere, and a sync bringing it back
	editEntry(t, path, 1, func(e map[string]any) { e["baseUrl"] = "http://elsewhere" })
	if !strings.Contains(a.Check(), "http://elsewhere") {
		t.Fatalf("check: %q", a.Check())
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if a.Check() != "" {
		t.Fatalf("synced: %q", a.Check())
	}

	// the desktop app copied magpie's env into its settings.json
	settings := filepath.Join(filepath.Dir(path), "settings.json")
	os.WriteFile(settings, []byte(`{
  "theme": "dark",
  "providerEnvOwner": "mine",
  "env": {"ANTHROPIC_BASE_URL": "`+gateway.URL()+`", "ANTHROPIC_AUTH_TOKEN": "magpie-cc-haha", "ANTHROPIC_MODEL": "deepseek/pro", "MY_OWN": "1"}
}
`), 0o600)

	// stepping out puts back what the user had
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if m := readJSONMap(t, path); !reflect.DeepEqual(m, want) {
		t.Fatalf("restore: %v", m)
	}
	if s := readJSONMap(t, settings); s["providerEnvOwner"] != nil || !reflect.DeepEqual(s["env"], map[string]any{"MY_OWN": "1"}) || s["theme"] != "dark" {
		t.Fatalf("settings: %v", s)
	}
	if f.Get() != "glm-5" || a.Wired() {
		t.Fatalf("off: %q %v", f.Get(), a.Wired())
	}
}

// With no Magpie entry of the user's, magpie adds one beside theirs, among
// them in providerOrder, and takes it out again; Anthropic's own sign-in
// (activeId null) comes back.
func TestCcHahaAddsEntry(t *testing.T) {
	home, path := ccHahaHome(t)
	os.MkdirAll(filepath.Dir(path), 0o700)
	orig := `{
  "schemaVersion": 11,
  "activeId": null,
  "providers": [
    {"id": "magpie", "presetId": "custom", "name": "Not magpie's", "apiKey": "k", "baseUrl": "https://x", "apiFormat": "anthropic", "models": {"main": "m", "haiku": "m", "sonnet": "m", "opus": "m"}}
  ],
  "providerOrder": ["magpie", "claude-official", "openai-official", "grok-official", "deepseek-account"],
  "officialProviderModels": {},
  "officialProviderContextWindows": {}
}
`
	os.WriteFile(path, []byte(orig), 0o600)
	a := ccHaha(home)
	f := a.Field("model")
	if f.Get() != "" {
		t.Fatalf("official: %q", f.Get())
	}
	if err := f.Set("deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	m := readJSONMap(t, path)
	ps := m["providers"].([]any)
	if len(ps) != 2 || m["activeId"] != "magpie-2" {
		t.Fatalf("added: %v", m)
	}
	e := ps[1].(map[string]any)
	if e["id"] != "magpie-2" || e["presetId"] != "magpie" || e["name"] != "Magpie" || e["runtimeKind"] != "anthropic_compatible" {
		t.Fatalf("entry: %v", e)
	}
	if got := m["providerOrder"].([]any); len(got) != 6 || got[1] != "magpie-2" {
		t.Fatalf("order: %v", got)
	}
	if f.Get() != "deepseek/flash" {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var got, want any
	json.Unmarshal(b, &got)
	json.Unmarshal([]byte(orig), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("restore: %s", b)
	}
}

// A file magpie made goes again; and while cc-haha still keeps its
// providers in Claude Code's folder from before (the legacy file it moves
// only while its own isn't there), magpie makes none.
func TestCcHahaMadeFile(t *testing.T) {
	home, path := ccHahaHome(t)
	a := ccHaha(home)
	f := a.Field("model")
	if err := f.Set("deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	m := readJSONMap(t, path)
	if m["schemaVersion"] != float64(11) || m["activeId"] != "magpie" {
		t.Fatalf("made: %v", m)
	}
	if got := m["providerOrder"].([]any); len(got) != 5 || got[0] != "magpie" {
		t.Fatalf("order: %v", got)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 { // Windows has no such bits
		t.Fatalf("mode %v", fi.Mode())
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		b, _ := os.ReadFile(path)
		t.Fatalf("made file left: %s", b)
	}

	legacy := filepath.Join(home, ".claude", "providers.json")
	os.WriteFile(legacy, []byte(`{"providers": []}`), 0o600)
	if err := f.Set("deepseek/pro"); err == nil || !strings.Contains(err.Error(), "open cc-haha once") {
		t.Fatalf("legacy: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("made beside the legacy file")
	}

	// a file it can't read is left as it is
	os.Remove(legacy)
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(`{"providers": [`), 0o600)
	if err := f.Set("deepseek/pro"); err == nil {
		t.Fatal("wrote over a broken file")
	}
	if b, _ := os.ReadFile(path); string(b) != `{"providers": [` {
		t.Fatalf("broken file changed: %s", b)
	}
}

// Each model's window and reply limit go in as cc-haha's own Magpie sync
// writes them, by the gateway's id, within cc-haha's bounds; a Claude
// model with a 1M window is named with [1m], for Claude Code's 1M header.
func TestCcHahaLimits(t *testing.T) {
	home, path := ccHahaHome(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash", "claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("deepseek", "https://api.deepseek.com/v1", []catalog.Model{
		{ID: "pro", Context: 1048576, Output: 393216},
		{ID: "flash", Context: 8000, Output: 512},
		{ID: "claude-opus-5-5", Context: 1000000, Output: 128000},
	}); err != nil {
		t.Fatal(err)
	}
	a := ccHaha(home)
	f := a.Field("model")
	if err := f.Set("deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	e := readJSONMap(t, path)["providers"].([]any)[0].(map[string]any)
	ws, _ := e["modelContextWindows"].(map[string]any)
	os_, _ := e["modelMaxOutputTokens"].(map[string]any)
	if ws["deepseek/pro"] != float64(1048576) || os_["deepseek/pro"] != float64(393216) || ws["deepseek/flash"] != nil || os_["deepseek/flash"] != nil {
		t.Fatalf("limits: %v %v", ws, os_)
	}
	if e["models"].(map[string]any)["main"] != "deepseek/pro" {
		t.Fatalf("pro: %v", e["models"])
	}
	if err := f.Set("deepseek/claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	e = readJSONMap(t, path)["providers"].([]any)[0].(map[string]any)
	if ms := e["models"].(map[string]any); ms["main"] != "deepseek/claude-opus-5-5[1m]" || ms["opus"] != "deepseek/claude-opus-5-5[1m]" {
		t.Fatalf("1m: %v", ms)
	}
	if f.Get() != "deepseek/claude-opus-5-5" || !a.Wired() {
		t.Fatalf("get: %q", f.Get())
	}
}
