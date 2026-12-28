package pluginrt

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func home(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_PORTABLE", "")
}

var three = []Manifest{
	{ID: "core", Essential: true, Defaults: map[string]any{"n": 1, "deep": map[string]any{"a": 1, "b": 2}}},
	{ID: "extra"},
	{ID: "used", InUse: func() (int, error) { return 2, nil }},
}

func byID(cs []Composed) map[string]Composed {
	m := map[string]Composed{}
	for _, c := range cs {
		m[c.ID] = c
	}
	return m
}

// The layers, field by field: the default, the preset, the user's rows,
// and in use over them all; each value says where it came from.
func TestCompose(t *testing.T) {
	no := false
	cs := byID(Compose(three, File{Preset: PresetEssentials, Plugins: []Row{
		{ID: "core", Config: map[string]any{"deep": map[string]any{"b": 3}}},
		{ID: "used", Enabled: &no},
	}}))
	if c := cs["core"]; !c.Enabled || c.Source != FromDefault {
		t.Errorf("core: %+v", c)
	}
	if c := cs["core"]; !reflect.DeepEqual(c.Config, map[string]any{"n": 1, "deep": map[string]any{"a": 1, "b": 3}}) || c.Sources["deep"] != FromUser || c.Sources["n"] != FromDefault {
		t.Errorf("core's config: %+v %+v", c.Config, c.Sources)
	}
	if c := cs["extra"]; c.Enabled || c.Source != FromPreset {
		t.Errorf("extra under Essentials: %+v", c)
	}
	if c := cs["used"]; !c.Enabled || c.Chosen || c.Source != FromInUse || c.InUse != 2 {
		t.Errorf("used, turned off: %+v", c)
	}
	// All, or no file at all: every one on
	for _, f := range []File{{Preset: PresetAll}, {}} {
		for _, c := range Compose(three, f) {
			if !c.Enabled {
				t.Errorf("%q: %s off", f.Preset, c.ID)
			}
		}
	}
}

// Every install is written All; the file there is never written over by
// Settle once settled; Set keeps the other rows and the preset, and the
// file it replaces is kept beside it.
func TestSettleAndSet(t *testing.T) {
	home(t)
	if wrote, err := Settle(); err != nil || !wrote {
		t.Fatalf("settle: %v %v", wrote, err)
	}
	if f, there, err := Load(); err != nil || !there || f.Preset != PresetAll || f.Settled != settled {
		t.Fatalf("after settle: %+v %v %v", f, there, err)
	}
	for _, c := range Compose(three, File{Preset: PresetAll}) {
		if !c.Enabled {
			t.Fatalf("a new install: %s off", c.ID)
		}
	}
	if wrote, _ := Settle(); wrote {
		t.Fatal("settled over a plugins.yml there")
	}
	if err := SetPreset(PresetEssentials); err != nil {
		t.Fatal(err)
	}
	if err := Set("extra", true); err != nil {
		t.Fatal(err)
	}
	if err := Set("used", false); err != nil {
		t.Fatal(err)
	}
	if err := Set("extra", false); err != nil {
		t.Fatal(err)
	}
	f, _, err := Load()
	if err != nil || f.Preset != PresetEssentials || len(f.Plugins) != 2 || *f.Plugins[0].Enabled || f.Plugins[0].ID != "extra" {
		t.Fatalf("after sets: %+v %v", f, err)
	}
	if _, err := os.Stat(Path() + ".bak"); err != nil {
		t.Fatalf("no .bak: %v", err)
	}
	// Essentials the user picked is theirs: the next start keeps it
	if wrote, _ := Settle(); wrote {
		t.Fatal("settled over the user's own Essentials")
	}
	if f, _, _ := Load(); f.Preset != PresetEssentials {
		t.Fatalf("the user's Essentials: %+v", f)
	}
}

// The Essentials a new install was written before settled 1 becomes
// All on the next start, and what the user turned off stays off.
func TestSettleBringsUpAnEssentialsInstall(t *testing.T) {
	home(t)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "preset: essentials\nplugins:\n  - id: extra\n    enabled: false\n"
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if wrote, err := Settle(); err != nil || !wrote {
		t.Fatalf("settle: %v %v", wrote, err)
	}
	f, _, err := Load()
	if err != nil || f.Preset != PresetAll || f.Settled != settled {
		t.Fatalf("after settle: %+v %v", f, err)
	}
	for _, c := range Compose(three, f) {
		if c.Enabled != (c.ID != "extra") {
			t.Fatalf("%s: %+v", c.ID, c)
		}
	}
	if b, _ := os.ReadFile(Path() + ".bak"); string(b) != old {
		t.Fatalf("the old file not kept: %q", b)
	}
}

// A plugins.yml that doesn't parse is an error, never an empty file, and
// is never written over.
func TestBrokenFileIsKept(t *testing.T) {
	home(t)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	broken := []byte("plugins: [ {id: x\n")
	if err := os.WriteFile(Path(), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(); err == nil {
		t.Fatal("a broken file read")
	}
	if err := Set("x", true); err == nil {
		t.Fatal("a broken file written")
	}
	if wrote, _ := Settle(); wrote {
		t.Fatal("a broken file settled over")
	}
	if b, _ := os.ReadFile(Path()); string(b) != string(broken) {
		t.Fatalf("the broken file changed: %q", b)
	}
	if err := os.WriteFile(Path(), []byte("preset: slim\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(); err == nil || !strings.Contains(err.Error(), "slim") {
		t.Fatalf("an unknown preset: %v", err)
	}
}

// A plugin turned off or on in plugins.yml by another process is disposed
// or applied in the one keeping fresh, without a restart; turned off or on
// in that process, at once.
func TestKeepFreshFollowsPluginsYml(t *testing.T) {
	home(t)
	var applied atomic.Int32
	Register(Manifest{ID: "fresh-test", Apply: func(c *Ctx) error {
		applied.Add(1)
		c.OnDispose(func() { applied.Add(-1) })
		return nil
	}})
	keep := func(every time.Duration) (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { KeepFresh(ctx, func() time.Duration { return every }); close(done) }()
		return func() { cancel(); <-done }
	}
	stop := keep(10 * time.Millisecond)
	defer func() { stop(); Set("fresh-test", false); Refresh() }()
	wait := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for applied.Load() != want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if got := applied.Load(); got != want {
			t.Fatalf("applied = %d, want %d", got, want)
		}
	}
	wait(1) // no plugins.yml: every plugin on
	if err := Set("fresh-test", false); err != nil {
		t.Fatal(err)
	}
	wait(0)
	if err := Set("fresh-test", true); err != nil {
		t.Fatal(err)
	}
	wait(1)

	// turned off or on in this process, it follows at once, not on the
	// next look for another process's writes (#3185: those looks woke an
	// idle magpie, so they are seconds apart now)
	stop()
	stop = keep(time.Hour)
	wait(1)
	if err := Set("fresh-test", false); err != nil {
		t.Fatal(err)
	}
	wait(0)
	if err := Set("fresh-test", true); err != nil {
		t.Fatal(err)
	}
	wait(1)
}

// An Optional plugin isn't there until the user installs it, in either
// preset and with nothing said, while every other one is on. In use, it is.
func TestOptionalIsNotThereUntilInstalled(t *testing.T) {
	uses := 0
	ms := []Manifest{{ID: "plain"}, {ID: "opt", Essential: true, Optional: true, InUse: func() (int, error) { return uses, nil }}}
	yes, no := true, false
	for _, preset := range []string{"", PresetAll, PresetEssentials} {
		if c := byID(Compose(ms, File{Preset: preset}))["opt"]; c.Enabled || !c.Optional || c.Source != FromDefault {
			t.Errorf("preset %q: %+v", preset, c)
		}
		if c := byID(Compose(ms, File{Preset: preset, Plugins: []Row{{ID: "opt", Enabled: &yes}}}))["opt"]; !c.Enabled || c.Source != FromUser {
			t.Errorf("installed, preset %q: %+v", preset, c)
		}
	}
	if on := byDefault(ms); !on["plain"] || on["opt"] {
		t.Errorf("by default: %v", on)
	}
	uses = 1
	if c := byID(Compose(ms, File{}))["opt"]; !c.Enabled || c.Source != FromInUse {
		t.Errorf("in use: %+v", c)
	}
	if on := byDefault(ms); !on["opt"] {
		t.Errorf("in use, by default: %v", on)
	}
	if c := byID(Compose(ms, File{Plugins: []Row{{ID: "opt", Enabled: &no}}}))["opt"]; !c.Enabled || c.Chosen {
		t.Errorf("in use, removed: %+v", c)
	}
}

// One in use before it was optional is written as installed at the start,
// so it doesn't leave with its own switch; one that isn't in use, one the
// user removed and one whose use can't be told are left as they are.
// Removing one stops it first, and not where plugins.yml can't be read.
func TestOptionalInstalledWhereInUse(t *testing.T) {
	home(t)
	uses, left := 0, 0
	var unknown error
	Register(Manifest{ID: "optional-test", Optional: true,
		InUse: func() (int, error) { return uses, unknown },
		Leave: func() error { left++; uses = 0; return nil }})
	t.Cleanup(func() {
		regMu.Lock()
		defer regMu.Unlock()
		delete(registry, "optional-test")
	})
	row := func() *bool {
		f, _, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range f.Plugins {
			if r.ID == "optional-test" {
				return r.Enabled
			}
		}
		return nil
	}
	settle := func(want bool) {
		t.Helper()
		if wrote, err := Settle(); err != nil || wrote != want {
			t.Fatalf("settle: %v %v, want %v", wrote, err, want)
		}
	}
	settle(true)
	settle(false)
	if on := row(); on != nil {
		t.Fatalf("installed with nobody asking: %v", *on)
	}
	uses, unknown = 1, os.ErrPermission
	settle(false)
	if on := row(); on != nil {
		t.Fatalf("installed, its use unknown: %v", *on)
	}
	unknown = nil
	settle(true)
	if on := row(); on == nil || !*on {
		t.Fatalf("in use, not written: %v", on)
	}
	uses = 0
	settle(false)
	if on := row(); on == nil || !*on {
		t.Fatalf("switched off on its page, gone: %v", on)
	}
	uses = 1
	if err := Set("optional-test", false); err != nil || left != 1 || uses != 0 {
		t.Fatalf("removed: %v, stopped %d times", err, left)
	}
	uses = 1 // turned on elsewhere: the user's removal stays theirs
	settle(false)
	if on := row(); on == nil || *on {
		t.Fatalf("a removed one written back: %v", on)
	}
	if err := Set("optional-test", true); err != nil || left != 1 {
		t.Fatalf("installed: %v, stopped %d times", err, left)
	}
	if err := os.WriteFile(Path(), []byte("plugins: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Set("optional-test", false); err == nil || left != 1 {
		t.Fatalf("over a broken file: %v, stopped %d times", err, left)
	}

	// nothing read yet: what isn't in use isn't up either
	defMu.Lock()
	was := def
	def = nil
	defMu.Unlock()
	t.Cleanup(func() {
		defMu.Lock()
		defer defMu.Unlock()
		def = was
	})
	uses = 0
	if _, err := Refresh(); err == nil || def.Active("optional-test") {
		t.Fatalf("a broken file at the start: %v, up %v", err, def.Active("optional-test"))
	}

	// no plugins.yml yet, and in use
	if err := os.Remove(Path()); err != nil {
		t.Fatal(err)
	}
	uses = 1
	settle(true)
	if on := row(); on == nil || !*on {
		t.Fatalf("in use, not written in a new plugins.yml: %v", on)
	}
}
