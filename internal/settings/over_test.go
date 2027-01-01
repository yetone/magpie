package settings

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

// elsewhere changes settings.json as another magpie or the user's editor
// does, and leaves it with a stamp of its own, old enough to be held.
func elsewhere(t *testing.T, change func(*Settings)) {
	t.Helper()
	var s Settings
	b, err := os.ReadFile(Path())
	if err == nil {
		err = json.Unmarshal(b, &s)
	} else if os.IsNotExist(err) {
		s, err = Defaults(), os.MkdirAll(Dir(), 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
	change(&s)
	if b, err = json.Marshal(s); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	stamp += time.Minute
	old := time.Now().Add(stamp - 24*time.Hour)
	if err := os.Chtimes(Path(), old, old); err != nil {
		t.Fatal(err)
	}
}

var stamp time.Duration

// A save writes what was changed in the settings Load gave, held or not:
// what another place saved since that Load stays.
func TestSaveKeepsWhatWasSavedSinceTheLoad(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		elsewhere(t, func(s *Settings) { s.Theme, s.AgentOrder = "system", []string{"a", "b"} })
		if held {
			defer filememo.Hold()()
		}
		s := Load()
		elsewhere(t, func(s *Settings) { s.Theme, s.AgentOrder = "light", []string{"b", "a"} })
		if held {
			if s = Load(); s.Theme != "system" {
				t.Fatal("not held: the test no longer holds what it is about")
			}
		}
		s.SearchCount = 7
		if err := Save(s); err != nil {
			t.Fatal(err)
		}
		if got := Load(); got.Theme != "light" || !slices.Equal(got.AgentOrder, []string{"b", "a"}) || got.SearchCount != 7 {
			t.Errorf("held %v: theme %q, order %v, search %d", held, got.Theme, got.AgentOrder, got.SearchCount)
		}
	}
}

// The same settings changed back and saved again are a change, and a copy
// kept from before a save undoes that save, neither anything else.
func TestSaveAgainAndUndo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	was := Load()
	s := was
	s.LAN, s.SearchCount = true, 7
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, func(s *Settings) { s.Theme = "light" })
	s.LAN = false
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if got := Load(); got.LAN || got.Theme != "light" || got.SearchCount != 7 {
		t.Fatalf("saved again: lan %v, theme %q, search %d", got.LAN, got.Theme, got.SearchCount)
	}
	if err := Save(was); err != nil {
		t.Fatal(err)
	}
	if got := Load(); got.LAN || got.Theme != "light" || got.SearchCount != 0 {
		t.Fatalf("undone: lan %v, theme %q, search %d", got.LAN, got.Theme, got.SearchCount)
	}
}

// What is kept by a model's name is changed for that model, one taken out
// included, and the Dock's choice, several fields, is one place's whole.
func TestSaveByKeyAndTheDockWhole(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	elsewhere(t, func(s *Settings) {
		s.ModelNames = map[string]string{"p/a": "A", "p/b": "B"}
		s.Dock, s.DockWindow, s.DockNever, s.DockSettled = false, true, false, true
	})
	s := Load()
	elsewhere(t, func(s *Settings) {
		s.ModelNames["p/b"], s.ModelNames["p/c"] = "B2", "C"
		s.Dock, s.DockWindow, s.DockNever = false, false, true
	})
	delete(s.ModelNames, "p/a")
	s.ModelNames["p/d"] = "D"
	s.Dock, s.DockWindow = true, false
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	got := Load()
	if want := map[string]string{"p/b": "B2", "p/c": "C", "p/d": "D"}; !maps.Equal(got.ModelNames, want) {
		t.Errorf("names %v, want %v", got.ModelNames, want)
	}
	if !got.Dock || got.DockWindow || got.DockNever {
		t.Errorf("dock %v, window %v, never %v", got.Dock, got.DockWindow, got.DockNever)
	}
}

// The Claude Magpie folder and that the user chose it are one choice too:
// the user's off, from a Load before magpie turned the folder on for a
// new Claude Magpie, is saved as off, not left on and marked theirs.
func TestSaveTheClaudeFolderChoiceWhole(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	elsewhere(t, func(s *Settings) {})
	s := Load()
	elsewhere(t, func(s *Settings) { s.DesktopIsolatedClaude = true })
	s.DesktopIsolatedClaude, s.DesktopIsolatedClaudeChosen = false, true
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if got := Load(); got.DesktopIsolatedClaude || !got.DesktopIsolatedClaudeChosen {
		t.Errorf("folder %v, chosen %v, want off and chosen", got.DesktopIsolatedClaude, got.DesktopIsolatedClaudeChosen)
	}
}

// A new install has no file to read: what is saved first by another place
// stays there too. Settings made without reading the file, and what Edit
// leaves, are the file whole.
func TestSaveOfANewInstallAndWhole(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := Load()
	elsewhere(t, func(s *Settings) { s.Theme = "light" })
	s.SearchCount = 7
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	was := Load()
	if was.Theme != "light" || was.SearchCount != 7 {
		t.Fatalf("theme %q, search %d", was.Theme, was.SearchCount)
	}
	if err := Save(Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	if got := Load(); !got.LAN || got.Theme != "system" || got.SearchCount != 0 {
		t.Fatalf("whole: lan %v, theme %q, search %d", got.LAN, got.Theme, got.SearchCount)
	}
	if err := Edit(func(s *Settings) error { *s = was; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := Load(); got.LAN || got.Theme != "light" || got.SearchCount != 7 {
		t.Fatalf("put back: lan %v, theme %q, search %d", got.LAN, got.Theme, got.SearchCount)
	}
}

// unnoted is s without what its Load noted (origin), to compare it whole
// with settings that weren't loaded.
func unnoted(s Settings) Settings {
	s.from = nil
	return s
}
