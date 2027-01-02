package redact

import (
	"slices"
	"strings"
)

// The lines of a private key whose file was cut and that stand otherwise
// than in the file: in comments, in strings a program joins, in a list or a
// table, or in one line with spaces between. keyLinesAfter and
// keyLinesBefore know the ones a file and a tool's listing of it have; here
// what is between two lines may be anything short.

const (
	// keyLineMin is the shortest run of base64 that is a line of a key by
	// itself: a key's own are of 64, 70 or 76.
	keyLineMin = 40
	// keyGlueMax is the longest text between two lines: \n" +, a line
	// break, the next one's indent and its quote.
	keyGlueMax = 40
	// keyCutMax is how far from its BEGIN or END a cut key is read: an RSA
	// key of 8192 bits has 6,400 characters, a PGP key with its subkeys a
	// few times that.
	keyCutMax = 64 << 10
)

// cutKeys are the lines of the private keys in s that have no END or no
// BEGIN: what head -5 and tail -5 of a key's file print. Each of the two
// marks is read by itself, up to the next one; a key that has both is found
// whole by its rule, which begins before what is found here and so wins.
func cutKeys(s string) (found []span) {
	heads, tails := keyBlockHead.FindAllStringIndex(s, -1), keyBlockTail.FindAllStringIndex(s, -1)
	add := func(a, b int) {
		if b > a {
			found = append(found, span{a, b, "PRIVATE_KEY", ByRule, 0, false, knownByUnknown, ""})
		}
	}
	last := 0 // the end of the mark before
	for len(heads)+len(tails) > 0 {
		if len(tails) == 0 || len(heads) > 0 && heads[0][0] < tails[0][0] {
			next := len(s)
			if len(heads) > 1 {
				next = heads[1][0]
			}
			if len(tails) > 0 {
				next = min(next, tails[0][0])
			}
			last = heads[0][1]
			add(cutKeyAfter(s, last, next))
			heads = heads[1:]
			continue
		}
		add(cutKeyBefore(s, last, tails[0][0]))
		last, tails = tails[0][1], tails[1:]
	}
	return found
}

// keyEscapes takes the line breaks written out in a text, as long as they
// were: the n of a string's \n and of PowerShell's `n is no part of the
// line of a key after it.
var keyEscapes = strings.NewReplacer(`\n`, "\n\n", `\r`, "\n\n", `\t`, "\n\n", "`n", "\n\n", "`r", "\n\n", "`t", "\n\n")

// cutKeyAfter is from the first to the last of the lines of the key whose
// BEGIN ends at s[i], before s[end].
func cutKeyAfter(s string, i, end int) (from, to int) {
	from, to = keyLinesAfter(s[:end], i)
	t := keyEscapes.Replace(s[i:min(end, i+keyCutMax)])
	reach, head := keyGlueMax, -1
	for _, name := range []string{"Proc-Type: ", "DEK-Info: ", "Version: ", "Comment: "} {
		if at := strings.Index(t[:min(len(t), 4*keyGlueMax)], name); at >= 0 && (head < 0 || at < head) {
			reach, head = 8*keyGlueMax, at // past an encrypted or a PGP key's headers
		}
	}
	a, b := firstPiece(t, 0, reach, head >= 0)
	if b == 0 {
		return from, to
	}
	// the text before its second line is the text before its first, or the
	// end of it: a PGP key has an empty line between the two
	glue := t[:a]
	if head >= 0 {
		glue = t[:head]
	}
	for i := range glue {
		if glue[i] == glue[0] && pastGlue(t[b:], glue[i:]) > 0 {
			glue = glue[i:]
			break
		}
	}
	b, _ = keyPieces(t, b, glue, b-a, 0)
	if a += i; to <= from || a < from {
		from = a
	}
	return from, max(to, i+b)
}

// cutKeyBefore is the same of the key whose END begins at s[i], after
// s[start]. It reads backwards, from the END on: its last line, which may be
// a short one, and a PGP key's checksum after that.
func cutKeyBefore(s string, start, i int) (from, to int) {
	t := []byte(keyEscapes.Replace(s[max(start, i-keyCutMax):i]))
	slices.Reverse(t)
	back := string(t)
	a, n, words := 0, 0, false // between it and the END
	for ; ; words = words || keyGlueWord(back[a:a+n]) {
		for a += n; a < len(back) && !keyByte(back[a]); a++ {
		}
		if n = keyRun64(back[a:]); n == 0 || a > keyGlueMax {
			return 0, 0
		}
		if v := back[a : a+n]; keyPiece(v) || n > 3 && !words && !plainWord(v) {
			break
		}
	}
	longer := 1 // the line before the last one
	if n == 5 && back[a+4] == '=' {
		longer = 2 // after a checksum too
	}
	b, most := keyPieces(back, a+n, back[:a], n, longer)
	most = surer(most, back[a:a+n])
	// an END named in a text has words before it: a whole line has to be there
	if !keyLine(most) && (words || !keyPiece(most)) {
		return 0, 0
	}
	return i - b, i - a
}

// keyPieces is the end of the last line of the key that has a line of n
// characters before s[to], with glue before that one, and the surest of the
// lines it found. All the lines of a key are as long as each other, but for
// its last one and the one the text was cut in: a shorter one ends it, and a
// longer one is a line of it only so often as longer says.
func keyPieces(s string, to int, glue string, n, longer int) (end int, most string) {
	for {
		a, b := nextKeyPiece(s, to, glue)
		switch {
		case b == 0, b-a > n+1 && longer == 0:
			return to, most
		case b-a > n+1: // not one with the n of a \n cut in two
			longer--
		case b-a >= n:
			longer = 0
		}
		most = surer(most, s[a:b])
		if b-a < n {
			return b, most
		}
		glue, to, n = s[to:a], b, b-a
	}
}

// nextKeyPiece is the line of a key after s[to]: what stands after the same
// text as the one before it did, what can be nothing else, or the line the
// text was cut in. b is 0 where there is none.
func nextKeyPiece(s string, to int, glue string) (a, b int) {
	a = to + pastGlue(s[to:], glue)
	if n := keyRun64(s[a:]); a > to && !plainWord(s[a:a+n]) {
		return a, a + n
	}
	return firstPiece(s, to, keyGlueMax, false)
}

// firstPiece is the first run of base64 after s[to], no more than reach
// behind it, that is a line of a key: a whole one, or a part of one with no
// word before it, unless words says there may be some.
func firstPiece(s string, to, reach int, words bool) (a, b int) {
	between := false
	for a = to; a < len(s) && a <= to+reach; a++ {
		n := keyRun64(s[a:])
		if n == 0 {
			continue
		}
		v := s[a : a+n]
		if keyLine(v) || (words || !between) && keyPiece(v) || !between && !plainWord(v) && textEnds(s, to, a, a+n) {
			return a, a + n
		}
		between = between || keyGlueWord(v)
		a += n
	}
	return 0, 0
}

// textEnds says the text that holds s[to:a] and the run s[a:b] after it ends
// there, where s does or the string in quotes around them, in a program or in
// a tool's arguments. A name after a $ or in braces is no part of a key.
func textEnds(s string, to, a, b int) bool {
	const quotes = "\"'`"
	return b == len(s) || strings.IndexByte(quotes, s[b]) >= 0 && !strings.ContainsAny(s[to:a], quotes+"${%")
}

// pastGlue is how long the text s begins with is that is glue but for the
// numbers in it, a line's number; 0 where s begins otherwise.
func pastGlue(s, glue string) int {
	digits := func(t string) int { return len(t) - len(strings.TrimLeft(t, "0123456789")) }
	i := 0
	for g := 0; g < len(glue); {
		if n := digits(glue[g:]); n > 0 {
			m := digits(s[i:])
			if m == 0 {
				return 0
			}
			g, i = g+n, i+m
			continue
		}
		if i >= len(s) || s[i] != glue[g] {
			return 0
		}
		g, i = g+1, i+1
	}
	return i
}

// keyGlueWord says v, a run of base64 between two lines of a key, is a word of
// a text: not the br of <br>, the file after an echo's >> or the echo itself,
// which the text before an END has backwards.
func keyGlueWord(v string) bool { return len(v) > 3 && v != "echo" && v != "ohce" }

// surer is the one of two lines that says more surely that they are a key's.
func surer(a, b string) string {
	if p, q := keyPiece(a), keyPiece(b); p != q && p || p == q && len(a) >= len(b) {
		return a
	}
	return b
}

// keyPiece says v, a run of base64, is a line of a key or a part of one: a
// shorter one changes between its capitals, small letters and digits as
// drawn ones do, which a name such as KeyForSigning does not.
func keyPiece(v string) bool {
	if keyLine(v) {
		return true
	}
	var seen [4]bool
	turns, last := 0, 0
	for _, c := range []byte(v) {
		kind := 0 // + and /, which a path has too
		switch {
		case c >= 'a' && c <= 'z':
			kind = 1
		case c >= 'A' && c <= 'Z':
			kind = 2
		case c >= '0' && c <= '9':
			kind = 3
		}
		if seen[kind] = true; kind == 0 {
			continue
		}
		if last != 0 && kind != last {
			turns++
		}
		last = kind
	}
	return len(v) >= 16 && seen[1] && seen[2] && (seen[0] || seen[3]) && turns*4 >= len(v)
}

// plainWord says v, a run of base64, may be a word of the text around a
// key: small letters, but for the ones at its ends.
func plainWord(v string) bool {
	return len(v) < 3 || lowerASCII(v[1:len(v)-1]) == v[1:len(v)-1] && !strings.ContainsAny(v, digits+"+/=")
}

// keyRun64 is how long the run of base64 is that s begins with.
func keyRun64(s string) int {
	i := 0
	for i < len(s) && keyByte(s[i]) {
		i++
	}
	return i
}

// keyLine says v, a run of base64, is a line of a key and not a name, a
// path or a digest in hex: long, with capitals, small letters and digits in
// it and few slashes.
func keyLine(v string) bool {
	return len(v) >= keyLineMin && strings.Count(v, "/") <= len(v)/8 &&
		strings.ContainsAny(v, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") &&
		strings.ContainsAny(v, "abcdefghijklmnopqrstuvwxyz") &&
		strings.ContainsAny(v, digits)
}
