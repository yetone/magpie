package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/testenv"
)

// namesOnlyBefore is namesOnly as it was, splitting the whole text into
// words, the reference the one reading in place must agree with.
func namesOnlyBefore(s string) bool {
	t := s
	for _, c := range []string{"和", "或", "、", "，", "与", "跟"} {
		t = strings.ReplaceAll(t, c, " ")
	}
	n := 0
	for _, w := range strings.FieldsFunc(t, func(r rune) bool {
		return r < utf8.RuneSelf && !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	}) {
		if listJoins[strings.ToLower(w)] {
			continue
		}
		r, _ := utf8.DecodeRuneInString(w)
		if !isASCII(w) || !unicode.IsUpper(r) {
			return false
		}
		n++
	}
	return n >= 2 && n <= 20
}

var namesOnlyCases = []string{
	"Cicada, Mimi, Phosphor, Parakeet, Muesli", "Muesli", "Cicada 和 Mimi", "Cicada和Mimi、Phosphor，Parakeet与Muesli跟Kiwi或Yak",
	"Cicada AND Mimi", "Cicada Or Mimi", "Cicada vs. Mimi", "Cicada VERSUS Mimi", "Cicada nor Mimi", "and or", "",
	"**Cicada** and *Mimi*", "Cicada and mimi", "Cicada and Mimi's", "O'Neil and Cicada", "'Cicada and Mimi",
	"Cicada and 3D", "Cicada and Mimi\n\nPhosphor", "Ünïcode and Mimi", "Cicada and Kor", "Cicada \xe5和 Mimi",
	"Cicada and Mimi \xff", "Cicada versuſ Mimi", "Cicada 和和 Mimi", strings.Repeat("Aa ", 20), strings.Repeat("Aa ", 21),
	strings.Repeat("Aa and ", 25), "Cicada—Mimi", "Cicada · Mimi", "Cicada\tMimi", "Cicada_Mimi Kiwi",
}

func TestNamesOnlyAsBefore(t *testing.T) {
	for _, s := range namesOnlyCases {
		if got, want := namesOnly(s), namesOnlyBefore(s); got != want {
			t.Errorf("namesOnly(%q) = %v, was %v", s, got, want)
		}
	}
	// and random texts of the pieces that decide it
	pieces := []string{"Cicada", "Mimi", "and", "AND", "Or", "vs", "versus", "nor", "x", "3D", "O'Neil", "'", " ", ", ", ".", "*",
		"\n", "和", "或", "、", "，", "与", "跟", "é", "Ünï", "K", "ſ", "\xe5", "\xff", "_", "-", "Aa", "Zz", "…"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 200_000 {
		var b strings.Builder
		for range r.IntN(30) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		s := b.String()
		if got, want := namesOnly(s), namesOnlyBefore(s); got != want {
			t.Fatalf("namesOnly(%q) = %v, was %v", s, got, want)
		}
	}
}

// TestNamesOnlyAllocatesNothing: it was asked of the whole text once per
// name found in it, and each time copied and split the text.
func TestNamesOnlyAllocatesNothing(t *testing.T) {
	text := strings.Repeat("Cicada, Mimi and Phosphor 和 Parakeet. ", 200)
	if n := testenv.AllocsPerRun(100, func() { namesOnly(text); namesOnly("Cicada and Mimi") }); n != 0 {
		t.Errorf("namesOnly allocated %v times a call", n)
	}
}

func BenchmarkNamesOnly(b *testing.B) {
	prose := strings.Repeat("Ask Rina whether Cicada still builds on the new Mac before Friday, then tell Mimi. ", 120)
	for _, tc := range []struct{ name, s string }{{"prose", prose}, {"names", "Cicada, Mimi, Phosphor, Parakeet 和 Muesli"}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				namesOnly(tc.s)
			}
		})
		b.Run(tc.name+"-before", func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				namesOnlyBefore(tc.s)
			}
		})
	}
}
