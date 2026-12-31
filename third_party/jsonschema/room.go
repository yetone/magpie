package jsonschema

import (
	"encoding/json"
	"math/big"
	"regexp/syntax"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Added by magpie: how much work compiling a schema, or checking a value
// against one, may take. A schema of a few KB can ask for hours of it and
// for gigabytes: definitions that each refer twice to the next, a pattern
// of repeats, a long name over many children. See MAGPIE.md.

// TooMuchWorkError is given when a schema takes more work than the caller
// allowed: see [Compiler.MostWork] and [Schema.ValidateWithin].
type TooMuchWorkError struct{}

func (*TooMuchWorkError) Error() string {
	return "it takes too much work to check"
}

// MostWork bounds what all of this compiler's Compile calls may take
// together. One unit is about 0.1µs, or 10 bytes kept. A Compile over it
// gives [TooMuchWorkError], and the compiler isn't used again.
func (c *Compiler) MostWork(units int) {
	c.roots.room = &room{left: units}
}

// ValidateWithin is [Schema.Validate] bounded to units of work, counted as
// [Compiler.MostWork] does. Over it, the error is a [TooMuchWorkError]: the
// value is neither valid nor invalid.
func (sch *Schema) ValidateWithin(v any, units int) (err error) {
	r := &room{left: units}
	defer r.bound(&err)
	return sch.validate(v, nil, nil, nil, false, nil, r)
}

// room is the work left. A nil one has no bound.
type room struct{ left int }

// noRoom is what spend panics with. Only bound recovers it.
type noRoom struct{}

func (r *room) spend(units int) {
	if r == nil {
		return
	}
	if r.left -= units; r.left < 0 {
		panic(noRoom{})
	}
}

// bound is deferred where work begins.
func (r *room) bound(err *error) {
	if r == nil {
		return
	}
	switch p := recover().(type) {
	case nil:
	case noRoom:
		*err = &TooMuchWorkError{}
	default:
		panic(p)
	}
}

// deepest is how many schemas may be inside one another while a value is
// checked. Each takes a few hundred bytes of stack.
const deepest = 5000

func (r *room) enter(scp *scope) {
	if r != nil && scp.depth > deepest {
		panic(noRoom{})
	}
}

// number is the work of reading v as an exact fraction: 1e999999 is one of
// a million digits.
func (r *room) number(v any) {
	n, ok := v.(json.Number)
	if r == nil || !ok {
		return
	}
	units := 5 + len(n)/2 + len(n)*(len(n)/1000)/100
	if i := strings.IndexAny(string(n), "eE"); i != -1 {
		exp, err := strconv.Atoi(string(n[i+1:]))
		if exp < 0 {
			exp = -exp
		}
		if err != nil || exp < 0 || exp > mostExp {
			exp = 0 // big.Rat refuses it unread
		}
		units += 20 + exp/4
	}
	r.spend(units)
}

// mostExp is the largest exponent big.Rat.SetString takes.
const mostExp = 1e6

// quo is the work of dividing a by b: the fraction is brought to its
// lowest terms, which takes the product of their lengths.
func (r *room) quo(a, b *big.Rat) {
	if r == nil {
		return
	}
	words := func(n *big.Rat) int { return 1 + (n.Num().BitLen()+n.Denom().BitLen())/64 }
	r.spend(1 + words(a)*words(b)/32)
}

// children is how many values obj's keywords hold, one level down.
func children(obj map[string]any) int {
	n := len(obj)
	for _, v := range obj {
		switch v := v.(type) {
		case map[string]any:
			n += len(v)
		case []any:
			n += len(v)
		}
	}
	return n
}

// regexp compiles s with engine once its size is paid for.
func (r *room) regexp(engine RegexpEngine, s string) (Regexp, error) {
	if r == nil {
		return engine(s)
	}
	size := r.pattern(s)
	re, err := engine(s)
	if err != nil {
		return nil, err
	}
	return &sizedRegexp{re, size}, nil
}

// sizedRegexp is a Regexp that knows about how many instructions it has.
type sizedRegexp struct {
	Regexp
	size int
}

// match runs re over s when even the slowest run of its kind, every
// instruction alive at every character, fits what is left. Few patterns
// come near that, so what it costs is the time it took.
func (r *room) match(re Regexp, s string) bool {
	sized, ok := re.(*sizedRegexp)
	if r == nil || !ok {
		return re.MatchString(s)
	}
	worst := 1 + sized.size*(len(s)+1)/8
	if worst > r.left {
		panic(noRoom{})
	}
	at := time.Now()
	matched := re.MatchString(s)
	r.spend(min(worst, 1+int(time.Since(at)/unit)))
	return matched
}

// unit is about how long one unit of work takes.
const unit = 100 * time.Nanosecond

// pattern pays for compiling s and gives about how many instructions it
// comes to. What parsing alone can take is paid for before s is parsed.
func (r *room) pattern(s string) int {
	if r == nil {
		return 0
	}
	r.spend(1 + len(s))
	r.spend(800 * (strings.Count(s, `\p`) + strings.Count(s, `\P`)))
	r.spend(60000 * wideFolds(s))
	re, err := syntax.Parse(s, syntax.Perl)
	if err != nil {
		return 0 // the engine says what is wrong with it
	}
	size, runes := patternSize(re)
	r.spend(4*size + runes/3)
	return size
}

// wideFolds counts the ranges of a case-insensitive pattern that may reach
// past ASCII: syntax.Parse walks each of their characters.
func wideFolds(s string) int {
	fold := false
	for rest := s; ; {
		_, after, ok := strings.Cut(rest, "(?")
		if !ok {
			break
		}
		flags := strings.TrimLeft(after, "msU")
		if strings.HasPrefix(flags, "i") {
			fold = true
			break
		}
		rest = after
	}
	if !fold {
		return 0
	}
	n := 0
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '-' && (s[i+1] == '\\' || s[i+1] >= utf8.RuneSelf) {
			n++
		}
	}
	return n
}

// mostSize is past anything that fits a room.
const mostSize = 1 << 40

// patternSize is about how many instructions re compiles to, and how many
// characters its classes hold. A repeat copies the instructions, not the
// characters.
func patternSize(re *syntax.Regexp) (size, runes int) {
	size, runes = 1, len(re.Rune)
	if re.Op == syntax.OpLiteral {
		size, runes = 1+len(re.Rune), len(re.Rune)
	}
	for _, sub := range re.Sub {
		n, c := patternSize(sub)
		size += n
		runes += c
	}
	if re.Op == syntax.OpRepeat {
		times := re.Max
		if times < re.Min { // no upper bound
			times = re.Min
		}
		size *= times + 1
	}
	return min(size, mostSize), runes
}
