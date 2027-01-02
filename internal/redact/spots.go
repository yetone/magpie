package redact

import "strings"

// Where a rule's pattern is run. A pattern run over a whole text costs tens
// of nanoseconds a byte, and a request with new text in it (a conversation's
// first after a start, a sub-agent's, a long file just read) spent most of its
// masking there: the three rules for a field's value alone took 40% of it, over
// texts where next to nothing is a field that holds a secret.
//
// A match of such a rule is made of a few bytes only, a MAC address of hex
// digits, colons and dashes, so it lies within one run of them. The runs are
// found by a look at the bytes, most are too short or lack what a match has,
// and the pattern is run on the few left. What it finds is what it finds in
// the whole text (TestSpotsFindWhatTheTextHas): none of these patterns looks
// at what is around a match, but for the ^ of a field's, whose run is given
// with the character before it.

// spotsOf is the next stretch of s that begins at from or after it and can
// have matches in it, s[a:b], and no match there is reaches out of one; a is
// -1 where there are no more. It is asked again from b.
type spotsOf func(s string, from int) (a, b int)

// The bytes a match can have, a bit for each rule in byteIn. A byte outside
// ASCII is in the field's three: a pattern that takes its words in any case
// has ſ for an s and the Kelvin sign for a k.
const (
	inName     uint16 = 1 << iota // a field's name
	inValue                       // a field's value (secretCh)
	inField                       // a field, from its name to its value
	inMAC                         // a MAC address
	inSSN                         // 123-45-6789
	inPhone                       // a phone number
	inCard                        // a card's number
	inID                          // a Chinese ID
	inIBAN                        // an IBAN
	inEmail                       // an email address
	inScheme                      // a URL's scheme
	inWallet                      // a wallet's key in hex
	inBase58                      // a key in base58
	inBase32                      // a key in base32
	inDial                        // a phone number in groups
	inSpacedID                    // a Chinese ID in groups
)

var byteIn = func() (t [256]uint16) {
	put := func(in uint16, bytes string) {
		for i := range len(bytes) {
			t[bytes[i]] |= in
		}
	}
	const digits, hex = "0123456789", "0123456789abcdefABCDEF"
	put(inName|inValue|inField|inEmail|inScheme, alnum)
	put(inName|inValue|inField|inEmail, "_.-")
	put(inValue|inField, "/+=~!@#%^&*")
	put(inField, "\\\"' \t:")
	put(inMAC, hex+":-")
	put(inSSN, digits+"-")
	put(inPhone, digits+"+- ")
	put(inCard, digits+"- ")
	put(inID, digits+"Xx")
	put(inIBAN, digits+"ABCDEFGHIJKLMNOPQRSTUVWXYZ ")
	put(inEmail, "%+@")
	put(inScheme, "+.-")
	put(inDial, digits+"+- .()")
	put(inSpacedID, digits+"- Xx")
	put(inWallet, hex+"xX")
	put(inBase58, b58Alphabet)
	put(inBase32, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")
	for c := 0x80; c < 0x100; c++ {
		t[c] |= inName | inValue | inField
	}
	return t
}()

// runsOf are the runs of at least least bytes, all of them in, that can says
// a match may be in.
func runsOf(in uint16, least int, can func(string) bool) spotsOf {
	return func(s string, from int) (int, int) {
		for a := from; a+least <= len(s); {
			// from the end of the least a run can be: a byte that isn't in
			// it there passes over all before it at once
			i := a + least - 1
			for i >= a && byteIn[s[i]]&in != 0 {
				i--
			}
			if i >= a {
				a = i + 1
				continue
			}
			b := a + least
			for b < len(s) && byteIn[s[b]]&in != 0 {
				b++
			}
			if can == nil || can(s[a:b]) {
				return a, b
			}
			a = b
		}
		return -1, -1
	}
}

// emailSpots are the runs with an @ and, after it, what a domain has at least.
func emailSpots(s string, from int) (int, int) {
	for {
		i := strings.IndexByte(s[from:], '@')
		if i < 0 {
			return -1, -1
		}
		i += from
		a, b := i, i+1
		for a > from && byteIn[s[a-1]]&inEmail != 0 {
			a--
		}
		for b < len(s) && byteIn[s[b]]&inEmail != 0 {
			b++
		}
		if b-i > len("x.io") && strings.IndexByte(s[i:b], '.') > 0 {
			return a, b
		}
		from = b
	}
}

// urlPasswordSpots are the URLs with a user's password before their host,
// from the scheme to the last @ that ends one.
func urlPasswordSpots(s string, from int) (int, int) {
	for {
		i := strings.Index(s[from:], "://")
		if i < 0 {
			return -1, -1
		}
		i += from
		colon, end := -1, -1
	host:
		for b := i + len("://"); b < len(s); b++ {
			switch s[b] {
			case '/', '?', '#', '"', '\'', '<', '>', ' ', '\t', '\n', '\f', '\r':
				break host
			case ':':
				if colon < 0 {
					colon = b
				}
			case '@':
				if colon >= 0 && b-colon > 3 {
					end = b + 1
				}
			}
		}
		if end < 0 {
			from = i + len("://")
			continue
		}
		a := i
		for a > from && byteIn[s[a-1]]&inScheme != 0 {
			a--
		}
		return a, end
	}
}

// fieldSpots are the runs with a : or an = that has a name named takes before
// it and a value of at least least characters after it, each in quotes or not.
func fieldSpots(least int, named func(name string) bool) spotsOf {
	return func(s string, from int) (int, int) {
		for i := from; i < len(s); i++ {
			if s[i] != ':' && s[i] != '=' || !valueAt(s, i+1, least) {
				continue
			}
			if name := fieldNameAt(s, from, i); name == "" || !named(name) {
				continue
			}
			a, b := i, i+1
			for a > from && byteIn[s[a-1]]&inField != 0 {
				a--
			}
			for b < len(s) && byteIn[s[b]]&inField != 0 {
				b++
			}
			if a > from {
				a-- // what is before the name, which a pattern may look for
			}
			return a, b
		}
		return -1, -1
	}
}

// headerSpots are the lines with a header whose name ends in one of names, as
// far as its colon, with the line's end before them: what a pattern may look
// for before the header.
func headerSpots(names ...string) spotsOf {
	return func(s string, from int) (int, int) {
		for i := from; ; i++ {
			n := strings.IndexByte(s[i:], ':')
			if n < 0 {
				return -1, -1
			}
			i += n
			name := fieldNameAt(s, from, i)
			if !beyondASCII(name) && !endsFold(name, names) {
				continue
			}
			a, b := from, len(s)
			if n := strings.LastIndexByte(s[from:i], '\n'); n > 0 {
				a = from + n
			}
			if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
				b = i + n
			}
			return a, b
		}
	}
}

// endsFold says name ends in one of ends, in any case.
func endsFold(name string, ends []string) bool {
	for _, end := range ends {
		if n := len(name) - len(end); n >= 0 && strings.EqualFold(name[n:], end) {
			return true
		}
	}
	return false
}

// valueAt says a value of at least least characters can begin at s[i], after
// spaces and a quote if it has them.
func valueAt(s string, i, least int) bool {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i < len(s) && s[i] == '\\' {
		i++
	}
	if i < len(s) && (s[i] == '"' || s[i] == '\'') {
		i++
	}
	if i+least > len(s) {
		return false
	}
	for _, c := range []byte(s[i : i+least]) {
		if byteIn[c]&inValue == 0 {
			return false
		}
	}
	return true
}

// fieldNameAt is the name that ends before s[i], none of it before from: what
// is there without spaces and a quote.
func fieldNameAt(s string, from, i int) string {
	for i > from && (s[i-1] == ' ' || s[i-1] == '\t') {
		i--
	}
	if i > from && (s[i-1] == '"' || s[i-1] == '\'') {
		i--
		if i > from && s[i-1] == '\\' {
			i--
		}
	}
	a := i
	for a > from && byteIn[s[a-1]]&inName != 0 {
		a--
	}
	return s[a:i]
}

// secretNamed says a name can have one of secretNames in it, in any case.
func secretNamed(name string) bool {
	return containsAny(lowerASCII(name), secretFold) || beyondASCII(name)
}

// envNamed says a name ends as an env var that holds a secret does.
func envNamed(name string) bool {
	return strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_PASS")
}

// keyNamed says a name can be key and no more.
func keyNamed(name string) bool {
	name = strings.TrimLeft(name, "-") // a diff's line taken out
	return len(name) == len("key") && strings.EqualFold(name, "key") || beyondASCII(name)
}

func beyondASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}
