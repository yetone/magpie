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
// like the one in the same place of a placeholder this magpie made, of
// the same kind, when exactly one it remembers does. Two that look alike
// are put back as neither, since which one the model meant is unknown.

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

// looks is every placeholder Mask made, by how its hash looks; guarded by
// mu. An entry may name a placeholder values has let go of, or that a
// test's reset left behind: lookalike counts only those values has.
var looks = map[lookHash][]string{}

// addLook indexes p, a placeholder as Mask writes it; called with mu held.
func addLook(p string) {
	body := p[2 : len(p)-2]
	h := lookOf(body[len(body)-8:])
	looks[h] = append(looks[h], p)
}

// reindexLooks makes looks again from values, after some were let go;
// called with mu held.
func reindexLooks() {
	looks = map[lookHash][]string{}
	for p := range values {
		if len(p) > 12 && p[0] == '{' && p[1] == '{' && p[len(p)-1] == '}' {
			addLook(p)
		}
	}
}

// lookalike is the placeholder body (KIND_hash, any case, no braces) was
// read as, when one placeholder values has looks like it, kind and hash,
// and no other does; called with mu held for reading.
func lookalike(body string) (string, bool) {
	if len(body) < 10 || body[len(body)-9] != '_' {
		return "", false
	}
	kind := body[:len(body)-9]
	found := ""
	for _, p := range looks[lookOf(body[len(body)-8:])] {
		k := p[2 : len(p)-11]
		if len(k) != len(kind) || !looksPrefix(k, kind) {
			continue
		}
		if _, ok := values[p]; !ok || p == found {
			continue
		}
		if found != "" {
			return "", false // two look alike: which is meant is unknown
		}
		found = p
	}
	return found, found != ""
}

// What a placeholder's hash may be miscopied by and still be put back:
// slips letters wrong, missing or too many, of one of the lately last used.
// Of two hashes made at random, 2 in 10 million are that near, so one that
// isn't any of the lately is taken for one of them 8 times in 10,000.
const (
	slips  = 2
	lately = 4096
)

// miscopied is the placeholder a model meant by kind and hash, the two
// halves of one it wrote in both its braces: the only one of that kind,
// of those used lately, whose hash is no more than slips from it; called
// with mu held for reading.
func miscopied(kind, hash string) (string, bool) {
	if len(hash) < 8-slips || len(hash) > 8+slips {
		return "", false
	}
	known := false
	for k := range kinds {
		known = known || len(k) == len(kind) && looksPrefix(k, kind)
	}
	if !known {
		return "", false
	}
	found := ""
	for p, at := range used {
		if at+lately <= clock || len(p) != len(kind)+13 || !looksPrefix(p[2:], kind) || !within(p[len(p)-10:len(p)-2], hash) {
			continue
		}
		if _, ok := values[p]; !ok {
			continue
		}
		if found != "" {
			return "", false // two are near: which is meant is unknown
		}
		found = p
	}
	return found, found != ""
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
// placeholder's body as placeholderBody finds one; called with mu held
// for reading.
func meant(s string, a, z int) (string, bool) {
	body := s[a:z]
	cut := strings.LastIndexByte(body, '_')
	if len(body)-cut-1 == 8 {
		p := canonical(body)
		if _, ok := values[p]; ok {
			return p, true
		}
		if p, ok := lookalike(body); ok {
			return p, true
		}
	}
	if !inBraces(s, a, z) {
		return "", false
	}
	return miscopied(body[:cut], body[cut+1:])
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
func miscopiedHeld(b []byte, i int) bool {
	z := i
	for z < len(b) && z-i <= 8+slips && isWordByte(b[z]) && b[z] != '_' {
		z++
	}
	a := i - 1
	for a > 0 && isWordByte(b[a-1]) {
		a--
	}
	if !inBraces(b, a, z) {
		return false
	}
	_, ok := miscopied(string(b[a:i-1]), string(b[i:z]))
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
// placeholder this magpie remembers as a model may have read it: a hash
// that looks like one of its kind's, after a kind that looks like it;
// called with mu held for reading.
func lookHeld(b []byte, i int) bool {
	var h lookHash
	for j := range h {
		h[j] = lookClass[b[i+j]]
	}
	for _, p := range looks[h] {
		k := p[2 : len(p)-11]
		if n := len(k); i-1 >= n && looksPrefix(k, string(b[i-1-n:i-1])) {
			if _, ok := values[p]; ok {
				return true
			}
		}
	}
	return false
}
