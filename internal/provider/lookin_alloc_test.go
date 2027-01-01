package provider

import (
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// lookIn reads the providers where they are and copies only the one it
// finds: ranged by value and returned by address, every provider it looked
// at by name was copied to the heap first, on every Find.
func TestLookInCopiesOnlyTheFound(t *testing.T) {
	all := make([]Provider, 60)
	for i := range all {
		all[i] = Provider{ID: "p" + strconv.Itoa(i), Name: "Provider " + strconv.Itoa(i), Was: []string{"old" + strconv.Itoa(i)}}
	}
	if p := lookIn(all, "Provider 41"); p == nil || p.ID != "p41" {
		t.Fatalf("by name: %v", p)
	}
	if p := lookIn(all, "old59"); p == nil || p.ID != "p59" {
		t.Fatalf("by an old id: %v", p)
	}
	if n := testenv.AllocsPerRun(50, func() { lookIn(all, "nobody") }); n != 0 {
		t.Fatalf("looking through %d providers for one not there allocated %v times", len(all), n)
	}
	if n := testenv.AllocsPerRun(50, func() { lookIn(all, "old59") }); n > 1 {
		t.Fatalf("finding the last of %d providers by an old id allocated %v times", len(all), n)
	}
	// the one found is a copy, as before: changing it leaves the list alone
	lookIn(all, "provider 3").Name = "x"
	if all[3].Name != "Provider 3" {
		t.Fatal("lookIn gave the list's own provider")
	}
}

// lowerIs says what strings.ToLower(s) == lower says, for every kind of
// name: ASCII, letters whose lower case is longer or shorter in UTF-8,
// ones ToLower maps out of their fold (İ), and invalid bytes.
func TestLowerIsToLower(t *testing.T) {
	names := []string{"", "a", "A", "OpenRouter", "openrouter", "İstanbul", "istanbul", "i\u0307stanbul",
		"ſ", "s", "S", "K", "\u212a", "k", "ΣΑΣ", "σασ", "σας", "Ⱥ", "ⱥ", "\xff", "\ufffd", "a\xffb", "a\ufffdb", "ÄBC", "äbc", "äb", "äbcd"}
	for _, s := range names {
		for _, q := range names {
			for _, l := range []string{q, strings.ToLower(q)} {
				if got, want := lowerIs(s, l), strings.ToLower(s) == l; got != want {
					t.Errorf("lowerIs(%q, %q) = %v, ToLower says %v", s, l, got, want)
				}
			}
		}
	}
}
