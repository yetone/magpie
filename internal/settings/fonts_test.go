package settings

import (
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/fonts"
	"github.com/yetone/magpie/internal/testenv"
)

func TestFontChoicesPersistAndStayLocal(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	ui := &fonts.Face{Family: "HarmonyOS Sans SC", Name: "Medium", Weight: 500, Style: "normal", Stretch: 100}
	code := &fonts.Face{Family: "Consolas", Name: "Italic", Weight: 400, Style: "italic", Stretch: 100}
	if err := Save(Settings{UIFont: ui, CodeFont: code}); err != nil {
		t.Fatal(err)
	}
	got := Load()
	if !reflect.DeepEqual(got.UIFont, ui) || !reflect.DeepEqual(got.CodeFont, code) {
		t.Fatalf("font choices lost: %#v %#v", got.UIFont, got.CodeFont)
	}
	other := Settings{Theme: "dark"}
	other.KeepOwn(got)
	if !reflect.DeepEqual(other.UIFont, ui) || !reflect.DeepEqual(other.CodeFont, code) {
		t.Fatal("sync replaced this computer's fonts")
	}
	other.KeepOwn(Settings{})
	if other.UIFont != nil || other.CodeFont != nil {
		t.Fatal("sync imported fonts into a computer using defaults")
	}
	bad := *ui
	bad.Weight = 1001
	if Save(Settings{UIFont: &bad}) == nil {
		t.Fatal("saved an invalid font weight")
	}
	if !reflect.DeepEqual(Load().UIFont, ui) {
		t.Fatal("a rejected choice overwrote the saved font")
	}
	if err := Save(Settings{}); err != nil {
		t.Fatal(err)
	}
	if Load().UIFont != nil || Load().CodeFont != nil {
		t.Fatal("default fonts did not persist")
	}
}

// oceanpku on X: a fallback font, drawn after the chosen faces, is kept
// like them: on this computer alone, through sync, and "" is none.
func TestFallbackFontPersistsAndStaysLocal(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	if err := Save(Settings{FallbackFont: "Symbols Nerd Font"}); err != nil {
		t.Fatal(err)
	}
	got := Load()
	if got.FallbackFont != "Symbols Nerd Font" {
		t.Fatalf("fallback font lost: %q", got.FallbackFont)
	}
	other := Settings{Theme: "dark", FallbackFont: "Another Computer's"}
	other.KeepOwn(got)
	if other.FallbackFont != "Symbols Nerd Font" {
		t.Fatalf("sync replaced this computer's fallback font: %q", other.FallbackFont)
	}
	other.KeepOwn(Settings{})
	if other.FallbackFont != "" {
		t.Fatal("sync imported a fallback font into a computer without one")
	}
	for _, bad := range []string{"Symbols\nNerd Font", "   ", string(make([]byte, 513))} {
		if Save(Settings{FallbackFont: bad}) == nil {
			t.Fatalf("saved an invalid fallback font %q", bad)
		}
	}
	if Load().FallbackFont != "Symbols Nerd Font" {
		t.Fatal("a rejected fallback font overwrote the saved one")
	}
	if err := Save(Settings{}); err != nil {
		t.Fatal(err)
	}
	if Load().FallbackFont != "" {
		t.Fatal("no fallback font did not persist")
	}
}
