package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// ocrOwnConfig is a config.json as `ocr config provider` writes one: a
// preset of the user's on a model of its own, and a setting beside it.
const ocrOwnConfig = `{
  "provider": "anthropic",
  "model": "claude-sonnet-4-6",
  "language": "zh",
  "providers": {
    "anthropic": {"api_key": "sk-ant-own", "model": "claude-sonnet-4-6"}
  }
}
`

// Picking a model of magpie's for Open Code Review writes the custom
// provider "magpie" (openai protocol, the gateway's /v1, a key naming
// it, the model) and points provider at it; going back puts the user's
// own provider and model back and takes magpie's entry out.
func TestOCRWiring(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	a, err := Find(ocrID)
	if err != nil {
		t.Fatal(err)
	}
	path := a.Path
	if filepath.Base(filepath.Dir(path)) != ".opencodereview" || filepath.Base(path) != "config.json" {
		t.Fatalf("path %s", path)
	}
	hanakoWrite(t, path, ocrOwnConfig, 0o600)
	if !a.Detected() {
		t.Fatal("~/.opencodereview doesn't count as Open Code Review there")
	}
	if v := a.Field("model").Get(); v != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("own model reads %q", v)
	}
	if a.Wired() {
		t.Fatal("the user's own anthropic reads as magpie's")
	}
	opts := a.Field("model").Options(a.Values())
	if !slices.ContainsFunc(opts, func(o Option) bool { return o.Value == "anthropic/claude-sonnet-4-6" }) ||
		!slices.ContainsFunc(opts, func(o Option) bool { return o.Value == "magpie/fake/m1" }) {
		t.Fatalf("options: %+v", opts)
	}

	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"provider":                         "magpie",
		"custom_providers.magpie.protocol": "openai",
		"custom_providers.magpie.url":      gatewayV1(),
		"custom_providers.magpie.api_key":  gateway.TokenFor(ocrID),
		"custom_providers.magpie.model":    "fake/m1",
		"language":                         "zh",
		"providers.anthropic.api_key":      "sk-ant-own",
	} {
		if v, _ := edit.GetJSON(path, k); v != want {
			b, _ := os.ReadFile(path)
			t.Fatalf("%s = %q, want %q in:\n%s", k, v, want, b)
		}
	}
	if v := a.Field("model").Get(); v != "magpie/fake/m1" {
		t.Fatalf("model reads %q", v)
	}
	if !a.Wired() {
		t.Fatalf("not connected after a pick: %v", a.Values())
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift right after a set: %+v", d)
	}
	// another of magpie's models: the stash keeps the user's, not magpie's
	if err := a.Apply("model", "magpie/fake/m2"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, "custom_providers.magpie.model"); v != "fake/m2" {
		t.Fatalf("model %q", v)
	}

	// the url changed by hand: magpie says so
	if err := edit.SetJSON(path, edit.KV{Path: "custom_providers.magpie.url", Value: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	if d := a.Drift(); d == nil {
		t.Fatal("a url that no longer reaches the gateway reads as fine")
	}
	// the gateway's own address without the /v1 still is magpie: it
	// answers there too (Hexguu on X)
	if err := edit.SetJSON(path, edit.KV{Path: "custom_providers.magpie.url", Value: gateway.URL()}); err != nil {
		t.Fatal(err)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("the gateway's address without /v1 reads as not through magpie: %+v", d)
	}
	if err := a.Apply("model", "magpie/fake/m2"); err != nil {
		t.Fatal(err)
	}

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"provider": "anthropic",
		"model":    "claude-sonnet-4-6",
		"language": "zh",
	} {
		if v, _ := edit.GetJSON(path, k); v != want {
			b, _ := os.ReadFile(path)
			t.Fatalf("after Disconnect %s = %q, want %q in:\n%s", k, v, want, b)
		}
	}
	if _, ok := edit.GetJSONRaw(path, "custom_providers"); ok {
		b, _ := os.ReadFile(path)
		t.Fatalf("magpie's entry, or the custom_providers made for it, left behind:\n%s", b)
	}
	if a.Wired() {
		t.Fatal("still connected after Disconnect")
	}
}

// A model of the user's own picked while on magpie goes the way `ocr
// config model` writes it, and magpie's entry goes; a provider OCR hasn't
// set up is turned away rather than written as one it can't reach.
func TestOCROwnPick(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	a, err := Find(ocrID)
	if err != nil {
		t.Fatal(err)
	}
	hanakoWrite(t, a.Path, ocrOwnConfig, 0o600)
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("model", "anthropic/claude-opus-4-6"); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"provider":                  "anthropic",
		"model":                     "claude-opus-4-6",
		"providers.anthropic.model": "claude-opus-4-6",
	} {
		if v, _ := edit.GetJSON(a.Path, k); v != want {
			t.Fatalf("%s = %q, want %q", k, v, want)
		}
	}
	if _, ok := edit.GetJSONRaw(a.Path, "custom_providers.magpie"); ok {
		t.Fatal("magpie's entry left behind")
	}
	if err := a.Apply("model", "nowhere/x"); err == nil {
		t.Fatal("a provider OCR hasn't set up was written")
	}
}

// Open Code Review has no reasoning effort setting in config.json (Hexguu on X):
// its row picks one kept in magpie (provider.AgentEffort "open-code-review"),
// offered only while wired to magpie, without touching ~/.opencodereview/config.json.
func TestOCREffort(t *testing.T) {
	syncHome(t)
	if err := provider.Save(provider.Provider{ID: "think", Name: "Think", Chat: "https://think.test/v1", Key: "key", Models: []string{"gemini-3.8-flash"}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"google":{"models":{"gemini-3.8-flash":{"reasoning":true,"reasoning_options":[{"type":"effort","values":["low","high"]}]}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	a, err := Find(ocrID)
	if err != nil {
		t.Fatal(err)
	}
	hanakoWrite(t, a.Path, ocrOwnConfig, 0o600)
	f := a.Field("effort")
	if f == nil {
		t.Fatal("no effort field on Open Code Review")
	}
	values := func() []string {
		var out []string
		for _, o := range f.Options(a.Values()) {
			out = append(out, o.Value)
		}
		return out
	}
	if got := values(); len(got) != 0 {
		t.Fatalf("effort offered while on user's own provider: %q", got)
	}
	if err := a.Apply("model", "magpie/think/gemini-3.8-flash"); err != nil {
		t.Fatal(err)
	}
	if got := values(); !slices.Equal(got, []string{"", "low", "high"}) {
		t.Fatalf("offered %q", got)
	}
	before, _ := os.ReadFile(a.Path)
	if err := f.Set("high"); err != nil {
		t.Fatal(err)
	}
	if got, kept := f.Get(), provider.AgentEffort(ocrID); got != "high" || kept != "high" {
		t.Fatalf("picked high: shown %q, kept %q", got, kept)
	}
	if after, _ := os.ReadFile(a.Path); string(after) != string(before) {
		t.Errorf("the pick touched config.json:\n%s\nwas\n%s", after, before)
	}
	if err := f.Set("hard"); err == nil {
		t.Fatal("a word that isn't a level was kept")
	}
	if err := f.Set(""); err != nil || provider.AgentEffort(ocrID) != "" {
		t.Fatalf("back to default: %v, kept %q", err, provider.AgentEffort(ocrID))
	}
}

// `ocr` names other programs too: only one under a folder named for Open
// Code Review is its.
func TestOCRNotOurs(t *testing.T) {
	for bin, ours := range map[string]bool{
		"/usr/local/lib/node_modules/@alibaba-group/open-code-review/bin/ocr": true,
		"/home/u/.opencodereview/bin/ocr":                                     true,
		"/usr/bin/ocr":                                                        false,
		"/opt/homebrew/bin/ocr":                                               false,
	} {
		if got := !ocrNotOurs(bin); got != ours {
			t.Errorf("%s: ours %v, want %v", bin, got, ours)
		}
	}
}

// On Windows npm's and bun's `ocr` launchers sit in their own folders
// (%APPDATA%\npm, ~\.bun\bin), named for no package: npm's ocr.cmd names
// Open Code Review's script, bun's ocr.exe has it in ocr.bunx beside it
// (launches), and either is Open Code Review's.
func TestOCRFoundBehindItsLauncher(t *testing.T) {
	dir := t.TempDir()
	cmd := filepath.Join(dir, "npm", "ocr.cmd")
	writeFile(t, cmd, "@ECHO off\r\n\"%_prog%\"  \"%dp0%\\node_modules\\@alibaba-group\\open-code-review\\bin\\ocr.js\" %*\r\n")
	if ocrNotOurs(cmd) {
		t.Fatal("npm's ocr.cmd not taken")
	}
	exe := filepath.Join(dir, "bun", "ocr.exe")
	writeFile(t, exe, "MZ\x90\x00 bun shim")
	if !ocrNotOurs(exe) {
		t.Fatal("bun's ocr.exe with no ocr.bunx taken")
	}
	var bunx []byte
	for _, r := range `install\global\node_modules\@alibaba-group\open-code-review\bin\ocr.js"` + "\x00" {
		bunx = append(bunx, byte(r), byte(r>>8))
	}
	writeFile(t, filepath.Join(dir, "bun", "ocr.bunx"), string(bunx))
	if ocrNotOurs(exe) {
		t.Fatal("bun's ocr.exe and ocr.bunx not taken")
	}
	other := filepath.Join(dir, "other", "ocr.cmd")
	writeFile(t, other, "@echo off\r\ntesseract %*\r\n")
	if !ocrNotOurs(other) {
		t.Fatal("another program's ocr.cmd taken")
	}
}
