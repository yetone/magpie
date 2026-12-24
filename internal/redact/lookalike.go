package redact

import "strings"

// A value found in an image is covered there with its placeholder drawn in
// the box (imgmask), and the model reads the placeholder off the pixels.
// It writes back what it read, which is not always what was drawn: for
// {{PASSWORD_duypnln2}} it wrote {{PASSWORD_duypn1n2}}, a 1 for the l, and
// the answer went to the agent with the placeholder in place of the
// password (rigentei on X). A placeholder's hash is base32, a to z and 2
// to 7, so a 0, 1, 8 or 9 in one is always a misreading.
//
// lookalike puts such a placeholder back: one whose every character looks
// like the one in the same place of a placeholder the model was given
// (given), of the same kind, when exactly one of those does. Two that look
// alike are put back as neither, since which one the model meant is
// unknown.

// A model that reads small text badly does worse than that: of
// {{PHONE_asqtskr7}} it wrote asqtska7, sqtskr7 and asqtskm. miscopied
// puts these back, for one in both its braces only.

// lookClass is the character each one is read as: those in a class look
// alike in a small rendering of the placeholder, in either case.
var lookClass = func() (c [256]byte) {
	for i := range c {
		c[i] = byte(i)
		if i >= 'A' && i <= 'Z' {
			c[i] = byte(i) + 'a' - 'A'
		}
	}
	for _, set := range []string{"o0", "l1i", "z2", "s5", "b68", "g9q", "uv"} {
		for j := 0; j < len(set); j++ {
			c[set[j]] = set[0]
			if up := set[j]; up >= 'a' && up <= 'z' {
				c[up-'a'+'A'] = set[0]
			}
		}
	}
	return c
}()

// lookHash is a hash of eight as lookClass reads it.
type lookHash [8]byte

func lookOf(hash string) (h lookHash) {
	for i := range h {
		h[i] = lookClass[hash[i]]
	}
	return h
}

// What a placeholder's hash may be miscopied by and still be put back:
// slips letters wrong, missing or too many, of one of the givenMost the
// model was given last. Of two hashes made at random, 2 in 10 million are
// that near, so one that isn't any of them is taken for one of them 8 times
// in 10,000 at most. nearMost bounds how many a reply has looked for.
const (
	slips     = 2
	givenMost = 4096
	nearMost  = 256
)

// given is the placeholders one request had put in it, in its text or over
// values in its pictures: what its model can have misread or miscopied.
//
// values is one table for everyone this magpie answers. A placeholder
// copied right says its writer was shown it, since no one can make one up;
// one that is only near, or looks alike, does not. Looked for among all of
// values, somebody with a gateway key had a model repeat a page of made-up
// {{PASSWORD_…}}, and about one in 1,250 came back as a value of another
// person's request. What is behind one of these came with the request itself.
type given struct {
	ps    []string
	most  int                   // the length of the longest of ps
	looks map[lookHash][]string // ps, by how the hash of each looks
	asked map[string]string     // each one miscopied looked for, and which it was: "" for none
}

// givenOf is the last givenMost of ps, nil when none is a placeholder as
// Mask writes it (a made-up key of a value's form is none: Shape).
func givenOf(ps []string) *given {
	g := &given{looks: map[lookHash][]string{}}
	seen := map[string]bool{}
	for i := len(ps) - 1; i >= 0 && len(g.ps) < givenMost; i-- {
		p := ps[i]
		if len(p) < 14 || p[:2] != "{{" || p[len(p)-11] != '_' || p[len(p)-2:] != "}}" || seen[p] {
			continue
		}
		seen[p], g.most = true, max(g.most, len(p))
		h := lookOf(p[len(p)-10 : len(p)-2])
		g.ps, g.looks[h] = append(g.ps, p), append(g.looks[h], p)
	}
	if len(g.ps) == 0 {
		return nil
	}
	return g
}

// lookalike is the placeholder body (KIND_hash, any case, no braces) was
// read as, when one the model was given looks like it, kind and hash, and
// no other does; called with mu held for reading.
func (g *given) lookalike(body string) (string, bool) {
	if g == nil || len(body) < 10 || body[len(body)-9] != '_' {
		return "", false
	}
	kind := body[:len(body)-9]
	found := ""
	for _, p := range g.looks[lookOf(body[len(body)-8:])] {
		k := p[2 : len(p)-11]
		if len(k) != len(kind) || !looksPrefix(k, kind) {
			continue
		}
		if _, ok := values[p]; !ok {
			continue
		}
		if found != "" {
			return "", false // two look alike: which is meant is unknown
		}
		found = p
	}
	return found, found != ""
}

// miscopied is the placeholder a model meant by kind and hash, the two
// halves of one it wrote in both its braces: the only one of that kind,
// of those it was given, whose hash is no more than slips from it; called
// with mu held for reading.
func (g *given) miscopied(kind, hash string) (string, bool) {
	if g == nil || len(kind)+13 > g.most || len(hash) < 8-slips || len(hash) > 8+slips {
		return "", false
	}
	as := kind + "_" + hash
	found, asked := g.asked[as]
	if !asked {
		if len(g.asked) >= nearMost {
			return "", false
		}
		if g.asked == nil {
			g.asked = map[string]string{}
		}
		found = g.near(kind, hash)
		g.asked[as] = found
	}
	_, held := values[found]
	return found, held
}

// near is miscopied's look through ps, "" when none is meant.
func (g *given) near(kind, hash string) string {
	found := ""
	for _, p := range g.ps {
		if len(p) != len(kind)+13 || !looksPrefix(p[2:], kind) || !within(p[len(p)-10:len(p)-2], hash) {
			continue
		}
		if _, ok := values[p]; !ok {
			continue
		}
		if found != "" {
			return "" // two are near: which is meant is unknown
		}
		found = p
	}
	return found
}

// within says a and b, as lookClass reads them, are no more than slips
// letters changed, left out or put in apart. Neither is longer than
// 8+slips.
func within(a, b string) bool {
	var row [8 + slips + 1]int
	for j := range len(b) + 1 {
		row[j] = j
	}
	for i := range len(a) {
		diag := row[0]
		row[0] = i + 1
		for j := range len(b) {
			d := diag
			if lookClass[a[i]] != lookClass[b[j]] {
				d++
			}
			diag = row[j+1]
			row[j+1] = min(d, row[j]+1, diag+1)
		}
	}
	return row[len(b)] <= slips
}

// meant is the placeholder values has that a model meant by s[a:z], a
// placeholder's body as placeholderBody finds one, g the ones it was
// given; called with mu held for reading.
func meant(g *given, s string, a, z int) (string, bool) {
	body := s[a:z]
	cut := strings.LastIndexByte(body, '_')
	if len(body)-cut-1 == 8 {
		p := canonical(body)
		if _, ok := values[p]; ok {
			return p, true
		}
		if p, ok := g.lookalike(body); ok {
			return p, true
		}
	}
	if !inBraces(s, a, z) {
		return "", false
	}
	return g.miscopied(body[:cut], body[cut+1:])
}

// inBraces says s[a:z] is between {{ and }}, spaces inside them or not.
func inBraces[T string | []byte](s T, a, z int) bool {
	for a > 0 && (s[a-1] == ' ' || s[a-1] == '\t') {
		a--
	}
	for z < len(s) && (s[z] == ' ' || s[z] == '\t') {
		z++
	}
	return a >= 2 && s[a-1] == '{' && s[a-2] == '{' && z+1 < len(s) && s[z] == '}' && s[z+1] == '}'
}

// miscopiedHeld says b[i-1:], from an _ on, ends a placeholder in both its
// braces that miscopied puts back; called with mu held for reading.
func (g *given) miscopiedHeld(b []byte, i int) bool {
	if g == nil {
		return false
	}
	z := i
	for z < len(b) && z-i <= 8+slips && isWordByte(b[z]) && b[z] != '_' {
		z++
	}
	if z < len(b) && isWordByte(b[z]) {
		return false // goes on, so no brace follows: a word is walked back once
	}
	a := i - 1
	for a > 0 && isWordByte(b[a-1]) {
		a--
	}
	if !inBraces(b, a, z) {
		return false
	}
	_, ok := g.miscopied(string(b[a:i-1]), string(b[i:z]))
	return ok
}

// looksPrefix says s starts with pre as lookClass reads both.
func looksPrefix(s, pre string) bool {
	if len(pre) > len(s) {
		return false
	}
	for i := 0; i < len(pre); i++ {
		if lookClass[s[i]] != lookClass[pre[i]] {
			return false
		}
	}
	return true
}

// lookHeld says b[i-1:i+8], an _ and eight letters and digits, ends a
// placeholder the model was given as it may have read it: a hash that
// looks like one of its kind's, after a kind that looks like it; called
// with mu held for reading.
func (g *given) lookHeld(b []byte, i int) bool {
	if g == nil {
		return false
	}
	var h lookHash
	for j := range h {
		h[j] = lookClass[b[i+j]]
	}
	for _, p := range g.looks[h] {
		k := p[2 : len(p)-11]
		if n := len(k); i-1 >= n && looksPrefix(k, string(b[i-1-n:i-1])) {
			if _, ok := values[p]; ok {
				return true
			}
		}
	}
	return false
}
