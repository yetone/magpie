package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// antigravityTiersUser is the user's file with tiers of their own: a
// flash model and a pro model of their gateway's.
const antigravityTiersUser = `{
  "gateway": {"enabled": true, "url": "https://gateway.cymbal.com", "apiKey": "K", "wireProtocol": "genai"},
  "models": {
    "defaultModelId": "gemini-3.8-flash",
    "tiers": {"flash": ["gemini-3-flash"], "pro": ["gemini-3-pro"]}
  }
}
`

func tierIDs(t *testing.T, path, key string) []string {
	t.Helper()
	raw, _ := edit.GetJSONRaw(path, "models.tiers."+key)
	if raw == "" {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		t.Fatalf("%s tiers.%s: %v (%s)", path, key, err, raw)
	}
	return ids
}

// Antigravity (2.42.0's language server) asks the first model of
// models.tiers.flashLite, else of flash, for its titles and other small
// tasks, and a subagent that asks for a tier gets that tier's model; with
// none set it picks by name from the catalog. Its flash and flash-lite
// fields write those tiers with one of magpie's models, only while the app
// is on magpie, keep the user's own pro tier, and put back the user's
// flash tier when emptied or when magpie steps out (辰林鸭~ on Discord).
func TestAntigravityTiers(t *testing.T) {
	home := antigravityHome(t)
	path := filepath.Join(home, ".antigravity", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(antigravityTiersUser), 0o600)
	a := antigravity(home)
	flash, lite := a.Field("flash"), a.Field("flashlite")
	if flash == nil || lite == nil {
		t.Fatal("no flash or flash-lite field")
	}
	if !flash.Own || !lite.Own {
		t.Error("the tiers aren't the user's own settings (Advanced, kept by Disconnect's own pass)")
	}
	// off magpie: nothing offered, nothing written
	if flash.Options(nil) != nil || flash.Get() != "" {
		t.Errorf("off magpie: offered %v, shown %q", flash.Options(nil), flash.Get())
	}
	if err := flash.Set("magpie/anth/claude-sonnet-5"); err == nil {
		t.Error("a tier was set while the app isn't on magpie")
	}
	if !sameJSON(readFile(path), json.RawMessage(antigravityTiersUser)) {
		t.Fatalf("written off magpie:\n%s", readFile(path))
	}

	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	// on magpie, unset: the user's tiers as they were
	if got := tierIDs(t, path, "flash"); !slices.Equal(got, []string{"gemini-3-flash"}) {
		t.Errorf("the user's flash tier changed on connect: %q", got)
	}
	if flash.Options(nil) == nil {
		t.Fatal("nothing offered on magpie")
	}
	if err := flash.Set("gemini-3-flash"); err == nil {
		t.Error("a model that isn't magpie's was taken")
	}
	if err := flash.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if got := tierIDs(t, path, "flash"); !slices.Equal(got, []string{"anth/claude-sonnet-5"}) {
		t.Errorf("flash tier: %q", got)
	}
	if got := flash.Get(); got != "magpie/anth/claude-sonnet-5" {
		t.Errorf("flash shown as %q", got)
	}
	if got := tierIDs(t, path, "flashLite"); got != nil {
		t.Errorf("flash-lite written with flash: %q (the app falls back to flash itself)", got)
	}
	if got := tierIDs(t, path, "pro"); !slices.Equal(got, []string{"gemini-3-pro"}) {
		t.Errorf("the user's pro tier: %q", got)
	}
	if err := lite.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if got := tierIDs(t, path, "flashLite"); !slices.Equal(got, []string{"anth/claude-sonnet-5"}) {
		t.Errorf("flash-lite tier: %q", got)
	}
	// emptied: the app's own pick again, the user's tier back
	if err := flash.Set(""); err != nil {
		t.Fatal(err)
	}
	if got := tierIDs(t, path, "flash"); !slices.Equal(got, []string{"gemini-3-flash"}) {
		t.Errorf("flash emptied: %q, want the user's", got)
	}
	if err := lite.Set(""); err != nil {
		t.Fatal(err)
	}
	if got := tierIDs(t, path, "flashLite"); got != nil {
		t.Errorf("flash-lite emptied: %q", got)
	}
	// set again, then off magpie: the user's file as it was
	if err := flash.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := lite.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(readFile(path), json.RawMessage(antigravityTiersUser)) {
		t.Errorf("not the user's file after off:\n%s", readFile(path))
	}
	if flash.Get() != "" || flash.Options(nil) != nil {
		t.Errorf("off magpie: shown %q", flash.Get())
	}
}

// With no tiers of the user's, a tier set and magpie turned off leaves no
// tiers object, nor a models object, behind; picking a model of the
// user's own takes magpie's tier out too.
func TestAntigravityTiersTidy(t *testing.T) {
	home := antigravityHome(t)
	path := filepath.Join(home, ".antigravity", "settings.json")
	a := antigravity(home)
	model, flash := a.Field("model"), a.Field("flash")
	if err := model.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := flash.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := flash.Set(""); err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	json.Unmarshal(antigravityFile(t, path)["models"], &m)
	if _, ok := m["tiers"]; ok {
		t.Errorf("an empty tiers object left: %s", readFile(path))
	}
	if err := flash.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := model.Set(""); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(readFile(path), map[string]any{}) {
		t.Errorf("left behind:\n%s", readFile(path))
	}
	if err := model.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := flash.Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := model.Set("gemini-3.1-pro-preview"); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(readFile(path), map[string]any{"models": map[string]any{"defaultModelId": "gemini-3.1-pro-preview"}}) {
		t.Errorf("magpie's tier left on the user's own model:\n%s", readFile(path))
	}
}

// A tier the user writes by hand after magpie set one is theirs: off
// magpie, it stays.
func TestAntigravityTierWrittenSince(t *testing.T) {
	home := antigravityHome(t)
	// config.json, the file 2.30 and later read, and the one shown
	path := filepath.Join(home, ".gemini", "config", "config.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(antigravityTiersUser), 0o600)
	a := antigravity(home)
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("flash").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "models.tiers.flash", Value: []string{"gemini-4-flash"}}); err != nil {
		t.Fatal(err)
	}
	if got := a.Field("flash").Get(); got != "gemini-4-flash" {
		t.Errorf("shown as %q", got)
	}
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if got := tierIDs(t, path, "flash"); !slices.Equal(got, []string{"gemini-4-flash"}) {
		t.Errorf("the user's own tier: %q", got)
	}
}

// Both files the app reads (config.json from 2.30, settings.json before)
// get the tier, and a model the catalog lists once a level is named at a
// level it lists, following the effort picked.
func TestAntigravityTiersLevelsAndFiles(t *testing.T) {
	home := antigravityHome(t)
	cfg := filepath.Join(home, ".gemini", "config", "config.json")
	legacy := filepath.Join(home, ".antigravity", "settings.json")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("{}"), 0o600)
	if err := provider.Save(provider.Provider{ID: "think", Name: "Think", Chat: "https://think.test/v1", Key: "key", Models: []string{"gemini-3.8-flash"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("think", "https://think.test/v1", []catalog.Model{{ID: "gemini-3.8-flash", Efforts: []string{"low", "high"}}}); err != nil {
		t.Fatal(err)
	}
	a := antigravity(home)
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("flash").Set("magpie/think/gemini-3.8-flash"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cfg, legacy} {
		if got := tierIDs(t, p, "flash"); !slices.Equal(got, []string{"think/gemini-3.8-flash:low"}) {
			t.Errorf("%s flash tier: %q, want the level the catalog lists", p, got)
		}
	}
	if got := a.Field("flash").Get(); got != "magpie/think/gemini-3.8-flash" {
		t.Errorf("shown as %q, want it without the level", got)
	}
	if err := a.Field("effort").Set("high"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cfg, legacy} {
		if got := tierIDs(t, p, "flash"); !slices.Equal(got, []string{"think/gemini-3.8-flash:high"}) {
			t.Errorf("%s flash tier after high: %q", p, got)
		}
	}
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(readFile(cfg), map[string]any{}) {
		t.Errorf("config.json left behind:\n%s", readFile(cfg))
	}
}

// Disconnect leaves the tiers to the model's own way off magpie, which
// takes magpie's out with the gateway.
func TestAntigravityTiersDisconnect(t *testing.T) {
	home := antigravityHome(t)
	path := filepath.Join(home, ".antigravity", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(antigravityTiersUser), 0o600)
	a := antigravity(home)
	if err := a.Pick("model", "magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("flash", "magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(readFile(path), json.RawMessage(antigravityTiersUser)) {
		t.Errorf("not the user's file after Disconnect:\n%s", readFile(path))
	}
}
