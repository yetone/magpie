package redact

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// alikeSets are values that share their first bytes by the thousand.
var alikeSets = map[string]func(i int) string{
	"hosts":     func(i int) string { return fmt.Sprintf("Hostname: build-%07d", i) },
	"addresses": func(i int) string { return fmt.Sprintf("customer%07d@ourshop.io", i) },
	"JWTs": func(i int) string {
		return "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyLT" + fmt.Sprintf("%07d", i*7919%10_000_000) + "In0.c2lnbmF0dXJlLW9mLWEtdG9rZW4" + fmt.Sprintf("%07d", i)
	},
	"passwords": func(i int) string { return fmt.Sprintf("password: hx9build-%07d", i) },
}

func lines(from, to int, f func(i int) string) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		b.WriteString(f(i))
		b.WriteByte('\n')
	}
	return b.String()
}

// Each new value was compared with every one held that starts with the same
// 8 bytes, and so was each place in a text with that start: 2 MB of numbered
// hosts took 11 seconds where 1 MB took 3. What a value costs doesn't
// follow how many are held.
func TestManyAlikeValuesCostAsFewDo(t *testing.T) {
	defer Forget()
	o := Options{Secrets: true, Personal: true, Kinds: map[string]bool{"userhost": true}}
	for name, f := range alikeSets {
		tried := 0
		knownTried = func(n int) { tried += n }
		defer func() { knownTried = nil }()
		cost := func(n int) (first, again, one int) {
			Forget()
			tried = 0
			if _, got := Mask(lines(0, n, f), o); got != n {
				t.Fatalf("%s: %d of %d masked", name, got, n)
			}
			first, tried = tried, 0
			Mask(lines(0, n, f)+"and one more line", o)
			again, tried = tried, 0
			Mask("a text with one of them\n"+f(n/2), o)
			return first, again, tried
		}
		const few, many = 500, 16 * 500
		f1, a1, o1 := cost(few)
		f16, a16, o16 := cost(many)
		if a1 == 0 || o1 == 0 {
			t.Fatalf("%s: nothing counted (%d, %d, %d)", name, f1, a1, o1)
		}
		if f16 > 2*16*f1 || a16 > 2*16*a1 {
			t.Errorf("%s: %d values went through %d and again %d; 16 times as many through %d and %d", name, few, f1, a1, f16, a16)
		}
		if o16 > 6*knownFew {
			t.Errorf("%s: one of %d values was looked for among %d", name, many, o16)
		}
	}
}

// knownPlainly is knownSpans with every value held tried at every place.
func knownPlainly(s string, o Options) []span {
	var out []span
	end := 0
	for i := 0; i+minKnown <= len(s); i++ {
		var best *knownPick
		for p, v := range values {
			k := knownValue{v, p, kindOf(p)}
			if len(v) < minKnown || !strings.HasPrefix(s[i:], v) || best != nil && len(v) <= len(best.v) {
				continue
			}
			srcs, sourced := sources[v]
			pick, ok := o.pickKnown(s, i, k, srcs, sourced)
			if !ok || !standsAlone(pick.kind, s, i, i+len(v)) {
				continue
			}
			best = &pick
		}
		if best != nil && i+len(best.v) > end {
			out = append(out, span{i, i + len(best.v), best.kind, ByKnown, best.score, false, best.by, best.cat})
			end = i + len(best.v)
		}
	}
	return out
}

// What is found among many values that start alike is what trying each of
// them finds: values that are the start of others, that part at any byte,
// that end where a text does, in any order they came.
func TestCrowdedValuesFoundAsEachTried(t *testing.T) {
	defer Forget()
	r := rand.New(rand.NewPCG(7, 11))
	word := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "ab-"[r.IntN(3)]
		}
		return string(b)
	}
	o := Options{Secrets: true, Personal: true}
	found, crowds := 0, 0
	for round := range 150 {
		Forget()
		starts := []string{"hx9build", "customer", "customer" + word(20)}
		r.Shuffle(len(starts), func(i, j int) { starts[i], starts[j] = starts[j], starts[i] })
		starts = starts[:1+r.IntN(len(starts))]
		cut := r.IntN(2) == 0 // some are the start of others, shorter than what all share
		var held []string
		for range 1 + r.IntN(200) {
			v := starts[r.IntN(len(starts))]
			if cut && len(held) > 0 && r.IntN(4) == 0 {
				v = held[r.IntN(len(held))] // one that goes on from another
				v = v[:minKnown+r.IntN(len(v)-minKnown+1)]
			}
			v += word(r.IntN(7))
			held = append(held, v)
			placeholder([]string{"SECRET", "PASSPHRASE"}[r.IntN(2)], v)
		}
		crowds += len(crowded)
		var b strings.Builder
		for range 40 {
			b.WriteString(held[r.IntN(len(held))])
			b.WriteString([]string{" ", "", ", ", "-", "a", "\n"}[r.IntN(6)])
		}
		b.WriteString(held[r.IntN(len(held))])
		s := b.String()
		s = s[:len(s)-r.IntN(min(len(s), 24))] // it ends anywhere in the last
		got, want := knownSpans(s, o), knownPlainly(s, o)
		// one value under two kinds goes as one of them; plainly tried, as either
		for i := range want {
			if i < len(got) && got[i].start == want[i].start && got[i].end == want[i].end {
				want[i].kind = got[i].kind
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("round %d, %d values, in %q:\n got %v\nwant %v", round, len(held), s, got, want)
		}
		found += len(got)
	}
	if found < 1000 || crowds < 100 {
		t.Fatalf("%d found among %d crowds", found, crowds)
	}
}

// One value under two kinds goes as the same one of them whichever came
// first, in a crowd as in a list, and as before after others are let go.
func TestCrowdedValueKeepsItsPlaceholder(t *testing.T) {
	defer Forget()
	for _, n := range []int{1, knownFew - 1, knownFew, knownFew + 1, 40, 700} {
		// the first is the start of all the others: a fork's own
		vs := []string{"customer"}
		for i := 1; i < n; i++ {
			vs = append(vs, fmt.Sprintf("customer%05d", i*37%10_000))
		}
		as := func(kinds ...string) map[string]string {
			Forget()
			for _, kind := range kinds {
				for _, v := range vs {
					placeholder(kind, v)
				}
			}
			got := map[string]string{}
			for _, v := range vs {
				sp := knownSpans(v, Options{Secrets: true})
				if len(sp) != 1 || sp[0].end != len(v) {
					t.Fatalf("%d values: %q found as %v", n, v, sp)
				}
				got[v] = sp[0].kind
			}
			return got
		}
		one, other := as("SECRET", "PASSPHRASE"), as("PASSPHRASE", "SECRET")
		if !maps.Equal(one, other) {
			t.Errorf("%d values: %v one way round, %v the other", n, one, other)
		}
		for v, kind := range one {
			if want := kindOf(min(tag("SECRET", v), tag("PASSPHRASE", v))); kind != want {
				t.Errorf("%d values: %q goes as %s, not %s, whose placeholder comes first", n, v, kind, want)
			}
		}
		gen := knownGen.Load()
		for _, v := range vs {
			placeholder("SECRET", v)
			addKnown(tag("SECRET", v), v)
		}
		if knownGen.Load() != gen {
			t.Errorf("%d values: known again, and what is known changed", n)
		}
		mu.Lock()
		reindexKnown()
		mu.Unlock()
		for v, kind := range one {
			if sp := knownSpans(v, Options{Secrets: true}); len(sp) != 1 || sp[0].kind != kind {
				t.Errorf("%d values: %q was %s, and is %v once made again", n, v, kind, sp)
			}
		}
	}
}
