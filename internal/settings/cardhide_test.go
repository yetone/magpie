package settings

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The Usage cards' columns (CardColumns, VIDDsys39 on X): 1 to 4 kept, 0 or
// a file without it as many as fit, any other number turned away, the one
// saved before kept.
func TestCardColumnsKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if n := Load().CardColumns; n != 0 {
		t.Fatalf("unset: %d", n)
	}
	for n := MaxCardColumns; n >= 0; n-- {
		s := Load()
		s.CardColumns = n
		if err := Save(s); err != nil {
			t.Fatal(err)
		}
		if got := Load().CardColumns; got != n {
			t.Errorf("saved %d, read %d", n, got)
		}
	}
	s := Load()
	s.CardColumns = 3
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{-1, MaxCardColumns + 1} {
		s.CardColumns = n
		if err := Save(s); err == nil || !strings.Contains(err.Error(), "1 to 4 columns") {
			t.Errorf("%d columns: %v", n, err)
		}
	}
	if got := Load().CardColumns; got != 3 {
		t.Errorf("after two turned away: %d", got)
	}
}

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
