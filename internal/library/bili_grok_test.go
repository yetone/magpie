package library

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

func TestBiliGrokThroughPrefix(t *testing.T) {
	h := sandbox(t)
	f := newFakeBili(t, h)
	holdCLI(t, h, "grok")
	cfg := filepath.Join(h, ".grok", "config.toml")
	gw := gateway.URL() + "/v1"
	write(t, cfg, "[models]\ndefault = \"magpie/fake/m1\"\n\n[model.\"magpie/fake/m1\"]\nmodel = \"fake/m1\"\nbase_url = \""+gw+"\"\napi_key = \"magpie\"\n\n[model.mine]\nbase_url = \"https://mine.example/v1\"\n")
	serving, served, stopped := false, 0, 0
	was := []any{biliServe, biliStop, biliServing}
	biliServe = func(string) error { served++; serving = true; return nil }
	biliStop = func() { stopped++; serving = false }
	biliServing = func() bool { return serving }
	t.Cleanup(func() {
		biliServe = was[0].(func(string) error)
		biliStop = was[1].(func())
		biliServing = was[2].(func() bool)
	})

	if on, ok := biliOnFor(t)["grok"]; !ok || on {
		t.Fatalf("Grok offered %v, on %v", ok, on)
	}
	v, err := SetBili("grok", true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Restart, []string{"grok"}) || v.Backup == "" {
		t.Fatalf("restart %v, backup %q", v.Restart, v.Backup)
	}
	check := func(want string, on bool) {
		t.Helper()
		m, err := edit.GetTOMLTable(cfg, `model."magpie/fake/m1"`)
		if err != nil {
			t.Fatal(err)
		}
		if m["base_url"] != want || biliOnFor(t)["grok"] != on {
			t.Fatalf("base_url %q, want %q, on %v", m["base_url"], want, on)
		}
		own, err := edit.GetTOMLTable(cfg, "model.mine")
		if err != nil || own["base_url"] != "https://mine.example/v1" {
			t.Fatalf("own table %v, error %v", own, err)
		}
	}
	check(biliPrefix+gw, true)
	if _, err := SetBili("grok", false); err != nil {
		t.Fatal(err)
	}
	check(gw, false)
	if served != 1 || stopped != 1 || len(filter(f.runs, "plugin install", "plugin remove")) != 0 {
		t.Fatalf("served %d, stopped %d, bili ran %v", served, stopped, f.runs)
	}
}
