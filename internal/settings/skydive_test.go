package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Skydive is off until it is turned on, is saved alone, and turns back
// off the same way.
func TestSetSkydive(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if Load().Skydive {
		t.Fatal("Skydive is on by default")
	}
	s := Load()
	s.Theme = "dark"
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		if err := SetSkydive(on); err != nil {
			t.Fatal(err)
		}
		if got := Load(); got.Skydive != on || got.Theme != "dark" {
			t.Fatalf("after SetSkydive(%v): %v, theme %q", on, got.Skydive, got.Theme)
		}
	}
}

// A settings file that can't be read is left as it is, and reads as off.
func TestSetSkydiveLeavesAnUnreadFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Settings{Skydive: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetSkydive(true); err == nil {
		t.Fatal("SetSkydive saved over a file it couldn't read")
	}
	if b, _ := os.ReadFile(Path()); string(b) != "{not json" {
		t.Fatalf("the unread file was written: %q", b)
	}
	if Load().Skydive {
		t.Fatal("an unread file turned Skydive on")
	}
}

// The use of this computer's screen and mouse is asked for on it: a synced
// or restored bundle neither turns it on here nor off.
func TestSkydiveOwn(t *testing.T) {
	from := Settings{Skydive: true, SkydivePrefs: SkydivePrefs{Folder: "/there"}, Theme: "dark"}
	from.KeepOwn(Settings{})
	if from.Skydive || from.SkydivePrefs != (SkydivePrefs{}) {
		t.Fatal("another computer's settings turned Skydive on here, or its choices came along")
	}
	from.KeepOwn(Settings{Skydive: true})
	if !from.Skydive || from.Theme != "dark" {
		t.Fatalf("KeepOwn dropped it: %v, theme %q", from.Skydive, from.Theme)
	}
}

// The window's choices are saved alone and come back as given; one it
// doesn't know is refused with the file untouched.
func TestSetSkydivePrefs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Settings{Skydive: true, Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(Path()); strings.Contains(string(b), "skydivePrefs") {
		t.Errorf("choices nobody made are in the file: %s", b)
	}
	want := SkydivePrefs{By: "claude/m 1", Model: "fastest", Speed: "deliberate", Display: 7, Instructions: "Speak briefly.",
		Folder: "/tmp/out", SeeComposer: true, Shortcut: SkydiveNoShortcut, Account: "me@example.com", NoMemory: true, Language: "zh"}
	if err := SetSkydivePrefs(want); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []SkydivePrefs{{By: " m"}, {By: "a\nb"}, {By: strings.Repeat("x", 301)}, {Model: "slowest"}, {Speed: "warp"}, {Instructions: strings.Repeat("x", SkydiveInstructionsMost+1)},
		{Account: "a\r\nX-Other: 1"}, {Account: "é"}, {Account: strings.Repeat("x", 201)},
		{Language: "zh-CN"}, {Language: "Z1"}, {Language: "中"}} {
		if err := SetSkydivePrefs(bad); err == nil {
			t.Errorf("took %.40v", bad)
		}
	}
	if got := Load(); got.SkydivePrefs != want || !got.Skydive || got.Theme != "dark" {
		t.Errorf("read back %+v, on %v, theme %q", got.SkydivePrefs, got.Skydive, got.Theme)
	}
	if err := SetSkydivePrefs(SkydivePrefs{}); err != nil || Load().SkydivePrefs != (SkydivePrefs{}) {
		t.Errorf("not set back: %v, %+v", err, Load().SkydivePrefs)
	}
}

// Who had Skydive on when no display chosen was the main one alone doesn't
// know that it is all of them now, whatever else they save; who turns it on
// since does, and keeps knowing.
func TestSkydiveKnowsAll(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(`{"skydive":true,"skydivePrefs":{"speed":"fast"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetSkydive(true); err != nil {
		t.Fatal(err)
	}
	if err := SetOnTop(true); err != nil {
		t.Fatal(err)
	}
	if s := Load(); !s.Skydive || s.SkydivePrefs != (SkydivePrefs{Speed: "fast"}) {
		t.Fatalf("on since before the change, it has %+v", s.SkydivePrefs)
	}
	for _, on := range []bool{false, true, true, false} {
		if err := SetSkydive(on); err != nil {
			t.Fatal(err)
		}
		if on && Load().SkydivePrefs != (SkydivePrefs{Speed: "fast", KnowsAll: true}) {
			t.Fatalf("turned on, it has %+v", Load().SkydivePrefs)
		}
	}
	if !Load().SkydivePrefs.KnowsAll {
		t.Error("forgotten as it was turned off")
	}
}
