package gateway

import (
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/testenv"
)

// runOnWordsWas is runOnWords' count of words as it was: the unit lowered
// whole, split into every word, counted in a map.
func runOnWordsWas(s string) ([]string, bool) {
	counts := map[string]int{}
	var order []string
	words := 0
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_'
	}) {
		words++
		if counts[w]++; counts[w] == 1 {
			order = append(order, w)
		}
		if len(counts) > runOnDistinct {
			return nil, false
		}
	}
	if words*32 < len(s) {
		return nil, false
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	return order, true
}

// TestRunOnWordsCountsAsBefore: the words counted as they are read are
// the words, the order and the answer the lowered, split unit gave, for
// cased, accented, Turkish and Greek letters, digits, underscores, CJK,
// invalid UTF-8 and every separator among them.
func TestRunOnWordsCountsAsBefore(t *testing.T) {
	pieces := []string{"mcp", "MCP", "Mcp", "the", "The", "ÉCOLE", "école", "İstanbul", "ΣΟΦΊΑ", "σοφία", "x_1", "42", "中文",
		"Ⓐ", "Ⅻ", " ", "  ", ",", ".", "-", "\n", "\t", "\xff", "\xed\xa0\x80", "é", " "}
	rng := rand.New(rand.NewPCG(7, 9))
	compared, looped := 0, 0
	for range 20000 {
		var b strings.Builder
		few := pieces[:rng.IntN(len(pieces))+1]
		for range rng.IntN(300) + 1 {
			b.WriteString(few[rng.IntN(len(few))])
		}
		s := b.String()
		if !hasWord(s) || len(s) >= 4 && 4*minBytePeriod(s) <= len(s) {
			continue // read before the count, unchanged
		}
		want, wantOK := runOnWordsWas(s)
		got, ok := runOnWords(s)
		if ok != wantOK || !slices.Equal(got, want) {
			t.Fatalf("%q: %v %v, was %v %v", s, got, ok, want, wantOK)
		}
		compared++
		if ok {
			looped++
		}
	}
	if compared < 5000 || looped < 500 {
		t.Fatalf("only %d units compared, %d read as a loop: the count is not tested", compared, looped)
	}
}

// TestRunOnWordsReadsProseInPlace: a long unit of prose, read where it is
// written, is found no loop with no allocation; its lowered copy and a
// slice of every word in it were made before.
func TestRunOnWordsReadsProseInPlace(t *testing.T) {
	var b strings.Builder
	rng := rand.New(rand.NewPCG(3, 4))
	for b.Len() < unitMost {
		b.WriteString([]string{"The ", "relay ", "reads ", "each ", "Word ", "of ", "a ", "unit, ", "counts ", "them, ", "stops "}[rng.IntN(11)])
	}
	cur := []byte(b.String())
	if _, ok := runOnWords(bytesStr(cur)); ok {
		t.Fatal("prose read as a loop")
	}
	if n := testenv.AllocsPerRun(50, func() { runOnWords(bytesStr(cur)) }); n != 0 && !raceOn {
		t.Errorf("%.0f allocations a %d-byte unit of prose, want 0", n, len(cur))
	}
}

// TestUnitTextHeadAsRunes: a unit's text, kept for the error, is its first
// 40 runes as []rune gave them, invalid bytes as U+FFFD, whatever follows.
func TestUnitTextHeadAsRunes(t *testing.T) {
	for _, unit := range []string{
		strings.Repeat("abcdefghij", 6),
		strings.Repeat("中文字", 20),
		strings.Repeat("a\xffé\xed\xa0\x80😀", 12),
		"  " + strings.Repeat("Word ", 10) + "  ",
	} {
		var r unitRun
		r.cur = append(r.cur, unit...)
		trimmed := trimSpaceBytes([]byte(unit))
		want := string([]rune(string(trimmed))[:40]) + "…"
		r.end()
		var got string
		for _, c := range r.counts {
			got = c.text
		}
		if got != want {
			t.Errorf("%q: kept %q, want %q", unit, got, want)
		}
	}
}

// TestRunOnTripOutlivesCur: the words a run-on loop is said with are its
// own, not the unit's buffer they were read in, which goes on to the next.
func TestRunOnTripOutlivesCur(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	var r unitRun
	var trip loopTrip
	tripped := false
	for i := 0; i < 8 && !tripped; i++ {
		// a few words in no period, read by the count of its words
		trip, tripped = r.add(fewWords(rng, unitMost+64))
	}
	if !tripped || !trip.runOn || len(trip.units) == 0 {
		t.Fatalf("no run-on loop: %+v", trip)
	}
	said := strings.Split(strings.Join(trip.units, "\x00"), "\x00") // bytes of its own
	// the next unit is written where this one was
	r.resetCur()
	r.add(strings.Repeat("Then other words follow here, ", unitMost/64))
	if !slices.Equal(trip.units, said) {
		t.Fatalf("the loop's words changed to %q, were %q", trip.units, said)
	}
	if !utf8.ValidString(said[0]) || !slices.Contains([]string{"mcp", "tool", "call"}, said[0]) {
		t.Fatalf("the loop said %q", said)
	}
}

// fewWords is n bytes of "MCP", "tool" and "call", in no order.
func fewWords(rng *rand.Rand, n int) string {
	var b strings.Builder
	for b.Len() < n {
		b.WriteString([]string{"MCP ", "tool ", "call "}[rng.IntN(3)])
	}
	return b.String()
}
