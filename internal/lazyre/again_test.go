package lazyre

import (
	"math/rand"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// What an RE says of a long text is what the expression says, whatever it
// was asked before and however many ask at once.
func TestLongTextsAnsweredAsCompiled(t *testing.T) {
	const src = `(?i)token.{0,3}limit|x[^,]{0,12}(over|past)`
	plain := regexp.MustCompile(src)
	r := rand.New(rand.NewSource(1))
	parts := []string{"token", " limit", "LIMIT", "x", ",", "over", "past", "some words ", "上下文", "\xff"}
	var texts []string
	for range 60 {
		var b strings.Builder
		for size := r.Intn(700); b.Len() < size; {
			b.WriteString(parts[7+r.Intn(3)])
			if r.Intn(6) == 0 {
				b.WriteString(parts[r.Intn(7)] + parts[r.Intn(7)])
			}
		}
		texts = append(texts, b.String())
	}
	yes := 0
	want := map[string]bool{}
	for _, s := range texts {
		if want[s] = plain.MatchString(s); want[s] {
			yes++
		}
	}
	if yes < 10 || yes > 50 {
		t.Fatalf("%d of %d match", yes, len(texts))
	}
	for name, re := range map[string]*RE{"New": New(src), "Gated": Gated(src), "Of": Of(plain)} {
		var wg sync.WaitGroup
		for g := range 4 {
			wg.Go(func() {
				r := rand.New(rand.NewSource(int64(g)))
				for range 3000 {
					s := texts[r.Intn(len(texts))]
					if got := re.MatchString(s); got != want[s] {
						t.Errorf("%s: MatchString(%q) = %v", name, s, got)
					}
					if got := re.Match([]byte(s)); got != want[s] {
						t.Errorf("%s: Match(%q) = %v", name, s, got)
					}
				}
			})
		}
		wg.Wait()
	}
}

// A long text asked about again isn't matched again, and what is kept of it
// takes no memory of its own.
func TestLongTextMatchedOnce(t *testing.T) {
	r := New(`a[^b]{0,40}c`)
	texts := []string{strings.Repeat("a ", 4000), strings.Repeat(" a", 4000)}
	ran := 0
	for range 50 {
		for i := range texts {
			if r.again(uint64(i+1)<<61|7<<8, func() bool { ran++; return i == 1 }) != (i == 1) {
				t.Fatal("another text's answer")
			}
		}
	}
	if ran != 2 {
		t.Errorf("two texts were matched %d times", ran)
	}
	r.MatchString(texts[0])
	if n := testenv.AllocsPerRun(100, func() { r.MatchString(texts[0]) }); n != 0 {
		t.Errorf("%v allocations for a text asked about before", n)
	}
}
