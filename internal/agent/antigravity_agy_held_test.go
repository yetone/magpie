package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// agy reads its gateway from the app's ~/.gemini/config/config.json too,
// with no setting of its own to stay off it. A sync that found only the
// legacy ~/.antigravity/settings.json wired wrote magpie's gateway into
// config.json, and an agy signed in to Google went onto magpie with
// nothing said: its own commands gone, its saved model swapped for
// magpie's first (Melvin on Discord). With agy on the machine, a sync
// leaves config.json as it is, the row says why without a Reconnect, and
// only picking a model on the row wires it.
func TestAntigravitySyncLeavesAgysFileAlone(t *testing.T) {
	home := antigravityHome(t)
	cfg := filepath.Join(home, ".gemini", "config", "config.json")
	legacy := filepath.Join(home, ".antigravity", "settings.json")
	os.MkdirAll(filepath.Dir(legacy), 0o755)
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte(antigravityConfig), 0o600)
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	os.MkdirAll(agyDir, 0o755)
	os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"model":"Gemini 4 Hydrogen (XHigh)"}`), 0o600)

	a := antigravity(home)
	// connected by a magpie before config.json: its record, and the
	// legacy file alone wired
	if err := a.Apply("model", "magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(cfg, []byte(antigravityConfig), 0o600)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(cfg); got != antigravityConfig {
		t.Fatalf("a sync wrote the config.json agy reads:\n%s", got)
	}
	if s := agy(home).ThroughSaid(); s != "" {
		t.Errorf("agy reads as on magpie through the app: %q", s)
	}
	if s := a.Check(); s != "" {
		t.Errorf("the file left alone reads as wiring gone, which Rewire would set again: %q", s)
	}
	if a.Outside == nil || a.Outside() != noticeAntigravityHeld.String() {
		t.Errorf("the row doesn't say why config.json is left alone")
	}
	if d := a.Drift(); d == nil || d.Kind != "outside" {
		t.Errorf("drift: %+v", d)
	}
	// the user's own pick on the row puts both on magpie
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if !newAgyFile(cfg).wired() {
		t.Fatalf("picking a model on the row left config.json off magpie:\n%s", readFile(cfg))
	}
	if s := a.Outside(); s != "" {
		t.Errorf("still said held: %q", s)
	}
	if s := agy(home).ThroughSaid(); s == "" {
		t.Error("agy on the app's gateway doesn't say so")
	}
}

// The gateway is told what agy is set to start on, and the app's start
// model, from the files agy reads (gateway.agyFellBack); nothing for an
// agy started on its own row's model, which it takes by --model.
func TestAgySavedForTheGateway(t *testing.T) {
	home := antigravityHome(t)
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	cfg := filepath.Join(home, ".gemini", "config", "config.json")
	os.MkdirAll(dir, 0o755)
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"model":"Gemini 4 Hydrogen (XHigh)"}`), 0o600)
	os.WriteFile(cfg, []byte(`{"models":{"defaultModelId":"anth/claude-sonnet-5"}}`), 0o600)
	if alias, start := gateway.AgySaved(); alias != "Gemini 4 Hydrogen (XHigh)" || start != "anth/claude-sonnet-5" {
		t.Fatalf("got %q, %q", alias, start)
	}
	os.WriteFile(filepath.Join(dir, agyOverride), []byte(`{"model":"magpie/anth/claude-sonnet-5"}`), 0o600)
	if alias, _ := gateway.AgySaved(); alias != "" {
		t.Errorf("agy on its own row's model: %q", alias)
	}
}
