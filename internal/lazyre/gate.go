package lazyre

import (
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Gated returns an RE that is run only on text holding a word it needs.
//
// A pattern such as `(?i)\b(?:curl|wget)\b.*\|\s*sh` can match nothing
// that has neither "curl" nor "wget", and looking for those two costs a
// small part of what regexp spends finding that out. The words are read
// from the pattern itself (needOf), so they change with it, and what it
// finds is what New's would find. A pattern with no word it always needs
// runs on everything, as New's does.
//
// It is for many patterns tried on many short texts that hold none of
// them, as a scan of a file's lines is. Text in upper and lower case is
// one to it, so a pattern's words may let through text the pattern then
// refuses, never the other way round.
func Gated(src string) *RE {
	r := New(src)
	r.gated = true
	return r
}

// Words are the ones r looks for before it is run: text with none of them
// can't match. nil is a pattern that always runs.
func (r *RE) Words() []string {
	r.Regexp()
	if r.gate == nil {
		return nil
	}
	return r.gate.words
}

// Always makes r run on every text until undo is called, for a test that
// compares what is found with and without its words. Nothing else may use
// r meanwhile.
func (r *RE) Always() (undo func()) {
	r.Regexp()
	was := r.gated
	r.gated = false
	return func() { r.gated = was }
}

// may is whether s can match: false only when none of r's words is in it.
func (r *RE) may(s string) bool {
	if !r.gated {
		return true
	}
	r.Regexp()
	return r.gate == nil || r.gate.in(s)
}

// gate finds whether a text holds one of a few words, ASCII letters in
// either case.
type gate struct {
	words []string
	// first is, by a byte, which of by holds the words that start with
	// it, counted from 1; 0 is none
	first [256]uint8
	by    [][]string // each word without its first byte
}

func newGate(words []string) *gate {
	if len(words) == 0 {
		return nil
	}
	g := &gate{words: words}
	for _, w := range words {
		c := w[0]
		if g.first[c] == 0 {
			g.by = append(g.by, nil)
			g.first[c] = uint8(len(g.by))
			if 'a' <= c && c <= 'z' {
				g.first[c-'a'+'A'] = uint8(len(g.by))
			}
		}
		g.by[g.first[c]-1] = append(g.by[g.first[c]-1], w[1:])
	}
	return g
}

func (g *gate) in(s string) bool {
	for i := 0; i < len(s); i++ {
		k := g.first[s[i]]
		if k == 0 {
			continue
		}
		for _, w := range g.by[k-1] {
			if startsFold(s[i+1:], w) {
				return true
			}
		}
	}
	return false
}

// startsFold is whether s starts with w, which is in lower case.
func startsFold(s, w string) bool {
	if len(s) < len(w) {
		return false
	}
	for i := 0; i < len(w); i++ {
		if lower(s[i]) != w[i] {
			return false
		}
	}
	return true
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c - 'A' + 'a'
	}
	return c
}

// ---- the words a pattern needs --------------------------------------------

const (
	exactMax = 64  // texts one part of a pattern is spelled out to
	needMax  = 256 // words a gate looks for
	classMax = 16  // characters of a class spelled out
)

// needOf is words of which every match of src holds one, in lower case, or
// nil when there are none to be sure of.
func needOf(src string) []string {
	re, err := syntax.Parse(src, syntax.Perl)
	if err != nil {
		return nil // Regexp panics on it
	}
	p := partOf(re)
	need := better(p.need, asNeed(p.exact))
	if need == nil {
		return nil
	}
	for _, w := range need {
		// regexp's (?i) also takes the Kelvin sign for a k and the long s
		// for an s; without (?i) they are only two letters looked for in vain
		if strings.ContainsRune(w, 'k') {
			need = append(need, "\u212a")
			break
		}
	}
	for _, w := range need {
		if strings.ContainsRune(w, 's') {
			need = append(need, "\u017f")
			break
		}
	}
	return need
}

// part is what is known of the text a part of a pattern matches.
type part struct {
	exact []string // all it can be, nil when that isn't known
	need  []string // it holds one of these, nil when that isn't known
}

func partOf(re *syntax.Regexp) part {
	switch re.Op {
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText,
		syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return part{exact: []string{""}}
	case syntax.OpLiteral:
		return literalPart(re)
	case syntax.OpCharClass:
		return classPart(re)
	case syntax.OpCapture:
		return partOf(re.Sub[0])
	case syntax.OpQuest:
		if p := partOf(re.Sub[0]); p.exact != nil {
			return part{exact: clean(append(slices.Clone(p.exact), ""))}
		}
	case syntax.OpPlus:
		p := partOf(re.Sub[0])
		return part{need: better(p.need, asNeed(p.exact))}
	case syntax.OpRepeat:
		if re.Min > 0 {
			p := partOf(re.Sub[0])
			return part{need: better(p.need, asNeed(p.exact))}
		}
	case syntax.OpConcat:
		return concatPart(re.Sub)
	case syntax.OpAlternate:
		return alternatePart(re.Sub)
	}
	return part{} // any character, a star, nothing at all: no word in it
}

// literalPart is a run of characters. One that has another form in the
// other case and isn't ASCII is any text under (?i), and so is the
// character regexp reads a broken byte as.
func literalPart(re *syntax.Regexp) part {
	var subs []part
	var run strings.Builder
	flush := func() {
		if run.Len() > 0 {
			subs = append(subs, part{exact: []string{run.String()}})
			run.Reset()
		}
	}
	for _, c := range re.Rune {
		if c == utf8.RuneError || c >= utf8.RuneSelf && re.Flags&syntax.FoldCase != 0 && unicode.SimpleFold(c) != c {
			flush()
			subs = append(subs, part{})
			continue
		}
		run.WriteString(lowerRune(c))
	}
	flush()
	return join(subs)
}

func classPart(re *syntax.Regexp) part {
	var out []string
	for i := 0; i+1 < len(re.Rune); i += 2 {
		lo, hi := re.Rune[i], re.Rune[i+1]
		if int(hi-lo)+len(out) >= classMax {
			return part{}
		}
		for c := lo; c <= hi; c++ {
			if c == utf8.RuneError {
				return part{}
			}
			out = append(out, lowerRune(c))
		}
	}
	return part{exact: clean(out)}
}

func lowerRune(c rune) string {
	if c < utf8.RuneSelf {
		return string(rune(lower(byte(c))))
	}
	return string(c)
}

func concatPart(sub []*syntax.Regexp) part {
	parts := make([]part, len(sub))
	for i, s := range sub {
		parts[i] = partOf(s)
	}
	return join(parts)
}

// join is parts one after another: neighbours that are spelled out make
// longer words, and of all the words the parts need the best are kept.
func join(parts []part) part {
	cur, whole := []string{""}, true
	var need []string
	for _, p := range parts {
		next := cross(cur, p.exact)
		if next != nil {
			cur = next
			continue
		}
		whole = false
		need = better(better(need, asNeed(cur)), p.need)
		if cur = p.exact; cur == nil {
			cur = []string{""}
		}
	}
	if whole {
		return part{exact: cur}
	}
	return part{need: better(need, asNeed(cur))}
}

// cross is each of a followed by each of b, or nil when b isn't known or
// that is too many.
func cross(a, b []string) []string {
	if b == nil || len(a)*len(b) > exactMax {
		return nil
	}
	out := make([]string, 0, len(a)*len(b))
	for _, x := range a {
		for _, y := range b {
			out = append(out, x+y)
		}
	}
	return clean(out)
}

func alternatePart(sub []*syntax.Regexp) part {
	var exact, need []string
	spelled, needed := true, true
	for _, s := range sub {
		p := partOf(s)
		if p.exact == nil {
			spelled = false
		}
		exact = append(exact, p.exact...)
		n := better(p.need, asNeed(p.exact))
		if n == nil {
			needed = false
		}
		need = append(need, n...)
	}
	var out part
	if exact = clean(exact); spelled && len(exact) <= exactMax {
		out.exact = exact
	}
	if needed {
		out.need = asNeed(clean(need))
	}
	return out
}

// asNeed is words as ones to look for: none that holds another of them,
// and nil when one is empty, which any text holds.
func asNeed(words []string) []string {
	if len(words) == 0 || slices.Contains(words, "") {
		return nil
	}
	var out []string
	for _, w := range words {
		if !slices.ContainsFunc(words, func(o string) bool { return o != w && strings.Contains(w, o) }) {
			out = append(out, w)
		}
	}
	if len(out) > needMax {
		return nil
	}
	return out
}

// better is the one of two sets of words fewer texts hold: the one whose
// shortest word is longer, then the smaller one.
func better(a, b []string) []string {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	x, y := shortest(a), shortest(b)
	if y > x || y == x && len(b) < len(a) {
		return b
	}
	return a
}

func shortest(words []string) int {
	n := len(words[0])
	for _, w := range words {
		n = min(n, len(w))
	}
	return n
}

func clean(words []string) []string {
	slices.Sort(words)
	return slices.Compact(words)
}
