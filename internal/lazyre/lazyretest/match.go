// Package lazyretest makes texts that regular expressions match, for the
// tests of lazyre.Gated's words.
package lazyretest

import (
	"math/rand/v2"
	"regexp/syntax"
	"strings"
	"unicode"
)

// Match is a text made by walking src: each choice, repeat, letter's case
// and character is one of those it allows. What src asks for around the
// text (`\b`, `$`) isn't looked at, so src may refuse one.
func Match(src string, rnd *rand.Rand) string {
	re, err := syntax.Parse(src, syntax.Perl)
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	write(&b, re, rnd)
	return b.String()
}

func write(b *strings.Builder, re *syntax.Regexp, rnd *rand.Rand) {
	times := func(lo, hi int) {
		for range lo + rnd.IntN(hi-lo+1) {
			write(b, re.Sub[0], rnd)
		}
	}
	switch re.Op {
	case syntax.OpLiteral:
		for _, c := range re.Rune {
			if re.Flags&syntax.FoldCase != 0 {
				for range rnd.IntN(4) {
					c = unicode.SimpleFold(c)
				}
			}
			b.WriteRune(c)
		}
	case syntax.OpCharClass:
		if len(re.Rune) == 0 {
			return
		}
		i := 2 * rnd.IntN(len(re.Rune)/2)
		lo, hi := re.Rune[i], re.Rune[i+1]
		b.WriteRune(lo + rnd.Int32N(min(hi-lo, 200)+1))
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		some := []rune("aZ 9-/\"é中\u00a0")
		b.WriteRune(some[rnd.IntN(len(some))])
	case syntax.OpBeginLine, syntax.OpEndLine:
		if rnd.IntN(3) == 0 {
			b.WriteByte('\n')
		}
	case syntax.OpCapture:
		write(b, re.Sub[0], rnd)
	case syntax.OpStar:
		times(0, 3)
	case syntax.OpPlus:
		times(1, 3)
	case syntax.OpQuest:
		times(0, 1)
	case syntax.OpRepeat:
		hi := re.Max
		if hi < 0 {
			hi = re.Min + 3
		}
		times(re.Min, hi)
	case syntax.OpConcat:
		for _, s := range re.Sub {
			write(b, s, rnd)
		}
	case syntax.OpAlternate:
		write(b, re.Sub[rnd.IntN(len(re.Sub))], rnd)
	}
}
