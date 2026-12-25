package settings

import (
	"os"
	"slices"
	"testing"
)

// What the allowance cards leave off (CardHide, Yi_timeL on X): kept as
// the parts magpie knows, once each, in the card's order; a file without
// it, or with none known, shows every part, as before.
func TestCardHideKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(`{"chineseUnits":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := Load()
	if s.CardHide != nil {
		t.Fatalf("a file from before: %v", s.CardHide)
	}
	s.CardHide = []string{"cost", "reset", "pace", "cost"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if s = Load(); !slices.Equal(s.CardHide, []string{"pace", "cost"}) {
		t.Fatalf("saved: %v", s.CardHide)
	}
	// the resets row (Yi_timeL again) after the reset line's parts; "reset",
	// the reset time, is never one
	s.CardHide = []string{"resets", "reset", "whole"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if s = Load(); !slices.Equal(s.CardHide, []string{"whole", "resets"}) {
		t.Fatalf("saved: %v", s.CardHide)
	}
	// and the Use credits line (Yi_timeL once more), last on the card
	s.CardHide = []string{"credits", "credit", "resets"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if s = Load(); !slices.Equal(s.CardHide, []string{"resets", "credits"}) {
		t.Fatalf("saved: %v", s.CardHide)
	}
	s.CardHide = []string{"reset"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	if s = Load(); s.CardHide != nil {
		t.Fatalf("none known: %v", s.CardHide)
	}
}
