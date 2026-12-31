package lazyre

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/lazyre/lazyretest"
)

// the words a pattern is looked for by, read from the pattern
func TestWords(t *testing.T) {
	for src, want := range map[string]string{
		`curl`:                          "curl",
		`(?i)\b(?:CURL|wget)\b.*\|\s*b`: "curl wget",
		`https?://`:                     "http:// https:// \u017f",
		`(?:abc|abd)+x`:                 "abc abd",
		`npm\s+install`:                 "install \u017f",
		`a{2,}bc`:                       "bc",
		`(?:foo|foobar)\w`:              "foo",
		`[0-3]+`:                        "0 1 2 3",
		`[ab]cd`:                        "acd bcd",
		`x(?:y|)z`:                      "xyz xz",
		`(?i)star`:                      "star \u017f",
		`(?i)token`:                     "token \u212a",
		`关注|订阅`:                         "关注 订阅",
		// no word every match holds: always run
		`(?:curl)?\s*`:   "",
		`\w+`:            "",
		`curl|\w+`:       "",
		`(?:curl|)`:      "",
		`^\s*$`:          "",
		`(?i)é`:          "",
		`x*`:             "",
		`[^a]`:           "",
		`(?:curl|wget)*`: "",
		"\ufffd":         "",
	} {
		got := Gated(src).Words()
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %q, want %q", src, got, want)
		}
	}
	if w := New(`curl`).Words(); w != nil {
		t.Errorf("an RE of New looks for %q", w)
	}
}

// a gated pattern finds what the plain one does: in texts made to match
// it, in either case and with the letters regexp's (?i) folds to an ASCII
// one, and in ones that are a little off
func TestGatedFindsTheSame(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for _, src := range []string{
		`(?i)\b(?:curl|wget|iwr)\b[^\n|]*\|\s*(?:sudo\s+)?(?:ba|z)?sh\b`, `(?i)ask|risk`, `(?i)stéphane`, `(?i)[ks]x`,
		`(?i:K)elvin`, `https?://[^\s"']+`, `(?:a|b|)c`, `(abc|abd|[xyz]w){2,3}q`, `(?m)^\s*key$`, `[A-Z]{3}_KEY`, `关注|(?i)star`,
		`\x{212A}m`, `(?i)ſee`, `\d+`, `(?:)`, `x*`,
	} {
		plain, gated := New(src), Gated(src)
		matched := 0
		for range 2000 {
			s := lazyretest.Match(src, rnd)
			if n := len(s); n > 0 && rnd.IntN(3) == 0 {
				i := rnd.IntN(n)
				s = s[:i] + s[i+1:] // broken UTF-8 too
			}
			s = strings.Repeat(" ", rnd.IntN(2)) + s
			if plain.MatchString(s) {
				matched++
			}
			for name, f := range map[string]func(*RE) any{
				"MatchString":                func(r *RE) any { return r.MatchString(s) },
				"FindString":                 func(r *RE) any { return r.FindString(s) },
				"FindStringIndex":            func(r *RE) any { return r.FindStringIndex(s) },
				"FindStringSubmatch":         func(r *RE) any { return r.FindStringSubmatch(s) },
				"FindStringSubmatchIndex":    func(r *RE) any { return r.FindStringSubmatchIndex(s) },
				"FindAllString":              func(r *RE) any { return r.FindAllString(s, -1) },
				"FindAllStringIndex":         func(r *RE) any { return r.FindAllStringIndex(s, -1) },
				"FindAllStringSubmatch":      func(r *RE) any { return r.FindAllStringSubmatch(s, -1) },
				"FindAllStringSubmatchIndex": func(r *RE) any { return r.FindAllStringSubmatchIndex(s, -1) },
				"ReplaceAllString":           func(r *RE) any { return r.ReplaceAllString(s, "<$0>") },
				"ReplaceAllLiteralString":    func(r *RE) any { return r.ReplaceAllLiteralString(s, "-") },
				"ReplaceAllStringFunc":       func(r *RE) any { return r.ReplaceAllStringFunc(s, strings.ToUpper) },
				"Split":                      func(r *RE) any { return r.Split(s, -1) },
			} {
				if p, g := f(plain), f(gated); !reflect.DeepEqual(p, g) {
					t.Fatalf("%s: %s of %q: %#v, plain %#v (words %q)", src, name, s, g, p, gated.Words())
				}
			}
		}
		if matched < 500 {
			t.Errorf("%s: only %d of 2000 texts match it", src, matched)
		}
	}
}

// manyWordsSrc needs enough words for the look at three bytes at once: some
// of two bytes, one that holds a long s, one of characters that aren't ASCII
const manyWordsSrc = `(?i)crontab|launchctl|systemctl|schtasks|autostart|\.zshrc|\.bashrc|xmrig|registry|uv|-k\b|user|ignore|forget|bypass|refuse|reject|without|owner|操作|关注|/etc/|index-url|--yolo|t-rex|\$profile|q7|settings`

// a pattern with many words finds what the plain one does, wherever its
// word stands
func TestManyWordsFindTheSame(t *testing.T) {
	plain, gated := New(manyWordsSrc), Gated(manyWordsSrc)
	if g := gated.made().gate; len(g.words) < manyWords || g.three == nil {
		t.Fatalf("%d words, not enough for what this tests", len(g.words))
	}
	rnd := rand.New(rand.NewPCG(7, 8))
	some := []string{"", " ", "a", "cr", "reg", "u", "-", "关", "\xe5", "\xff", "\u017f", "\u212a", "K", "etc", "Q", "\n"}
	matched, not := 0, 0
	for range 40000 {
		s := lazyretest.Match(manyWordsSrc, rnd)
		if n := len(s); rnd.IntN(2) == 0 {
			i := rnd.IntN(n)
			s = s[:i] + s[i+1:] // broken UTF-8 too
		}
		for range rnd.IntN(4) {
			s = some[rnd.IntN(len(some))] + s
		}
		for range rnd.IntN(3) {
			s += some[rnd.IntN(len(some))]
		}
		want := plain.FindStringIndex(s)
		if got := gated.FindStringIndex(s); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: %v, plain %v", s, got, want)
		}
		// and WordAt is the first of them, found the slow way
		first := -1
		for _, w := range gated.Words() {
			for i := range len(s) {
				if startsFold(s[i:], w) && (first < 0 || i < first) {
					first = i
				}
			}
		}
		if at := gated.WordAt(s); at != first {
			t.Fatalf("WordAt(%q) = %d, want %d", s, at, first)
		}
		if want == nil {
			not++
		} else {
			matched++
		}
	}
	if matched < 5000 || not < 5000 {
		t.Errorf("%d texts matched and %d did not: too few of one", matched, not)
	}
}

// WordAt says where the first word stands, and nothing of a pattern
// without words
func TestWordAt(t *testing.T) {
	r := Gated(`(?i)\b(?:curl|wget)\b.*\|\s*sh`)
	for s, want := range map[string]int{"": -1, "ls -l": -1, "a WGET b": 2, "curl": 0, "xx curl, wget": 3} {
		if got := r.WordAt(s); got != want {
			t.Errorf("WordAt(%q) = %d, want %d", s, got, want)
		}
	}
	if got := Gated(`\w+`).WordAt("?"); got != 0 {
		t.Errorf("a pattern that needs no word: %d, want 0", got)
	}
}
