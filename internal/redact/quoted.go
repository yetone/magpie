package redact

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// What a tool printed is often text written for a program to read: JSON
// with the .env it read inside a string, a log line with its newlines
// escaped, a redirect's address in an address, a terminal's colours. Read
// as it stands, the n of a \n is the first letter of the word after it,
// so OPENAI_API_KEY was nOPENAI_API_KEY, an sk-proj-… key was the middle
// of a longer word, and each line of that .env but the first went to the
// vendor as it was. The model reads the escapes without trouble.
//
// quotedSpans is found with what the rules find in raw once its escapes
// are read as what they stand for (quotedView), placed in raw. It adds to
// what they find in raw as it stands and takes nothing away: a \n is the
// start of a word too, in C:\Users\nick.
func quotedSpans(raw string, found []span, o Options, escaped bool) []span {
	view, at := quotedView(raw)
	if at == nil {
		return found
	}
	more := at.inText(notSecrets(view, slices.Clone(ruleSpans(view, o)))) // the memo's own
	if len(more) == 0 {
		return found
	}
	o.touch()
	if escaped {
		more = inStrings(raw, outsideEscapes(raw, more))
	}
	// a value both find ends where it does in raw as it stands, but for one
	// raw's ends at an escape in the middle of: a\u0026b
	whole := make(map[int]bool, len(found))
	for _, f := range found {
		if _, cut := slices.BinarySearch(at.heads, f.end); !cut {
			whole[f.start] = true
		}
	}
	more = slices.DeleteFunc(more, func(m span) bool { return whole[m.start] })
	// njane@corp.cn as it stands is \n and jane@corp.cn: masked with the n,
	// it is another address than the same one elsewhere, and its lone
	// backslash would make the JSON around it none
	reach := make(map[int]int, len(more)) // how far what begins there goes
	for _, m := range more {
		reach[m.start] = max(reach[m.start], m.end)
	}
	found = slices.DeleteFunc(slices.Clone(found), func(f span) bool {
		end, in := at.escape(f.start)
		return in && reach[end] >= f.end
	})
	return append(found, more...)
}

// viewPlaces tells where a place in a quotedView is in the text it is of.
type viewPlaces struct {
	ends  []int // where each escape's reading ends in the view, in order
	raws  []int // where the escape ends in the text
	heads []int // where it starts in the text
}

// raw is the place in the text of place p in the view.
func (v *viewPlaces) raw(p int) int {
	i, exact := slices.BinarySearch(v.ends, p)
	if exact {
		return v.raws[i]
	}
	if i == 0 {
		return p
	}
	return v.raws[i-1] + p - v.ends[i-1]
}

// inText is found in the view, placed in the text.
func (v *viewPlaces) inText(found []span) []span {
	for i, f := range found {
		found[i].start, found[i].end = v.raw(f.start), v.raw(f.end)
	}
	return found
}

// escape is where the escape that p is in ends, past its first character.
func (v *viewPlaces) escape(p int) (end int, in bool) {
	i, _ := slices.BinarySearch(v.raws, p+1)
	if i == len(v.raws) || p <= v.heads[i] {
		return 0, false
	}
	return v.raws[i], true
}

// quotedView is s with its escapes read as what they stand for, however
// deep they are escaped, and its places in s; nil where s has none. They
// are a string's (\n, \", \/, \x3d, \u5bc6), an address's (%3D) and a
// terminal's colours, which are read as a space.
func quotedView(s string) (string, *viewPlaces) {
	i := strings.IndexAny(s, "\\%\x1b")
	if i < 0 {
		return s, nil
	}
	var b strings.Builder
	at := &viewPlaces{}
	from := 0 // what of s is in b
	for i < len(s) {
		text, n := readEscape(s[i:])
		if n == 0 {
			// nothing to read here: past the backslashes, or the one % or ESC
			for i++; s[i-1] == '\\' && i < len(s) && s[i] == '\\'; i++ {
			}
		} else {
			if len(at.ends) == 0 {
				b.Grow(len(s))
			}
			b.WriteString(s[from:i])
			b.WriteString(text)
			at.heads = append(at.heads, i)
			i += n
			at.ends, at.raws = append(at.ends, b.Len()), append(at.raws, i)
			from = i
		}
		next := strings.IndexAny(s[i:], "\\%\x1b")
		if next < 0 {
			break
		}
		i += next
	}
	if len(at.ends) == 0 {
		return s, nil
	}
	b.WriteString(s[from:])
	return b.String(), at
}

// readEscape is what the escape s begins with stands for and how long it
// is, 0 where s begins with none.
func readEscape(s string) (string, int) {
	text, n := "", 0
	switch s[0] {
	case '%':
		// what stands between an address's words: %DB_PASS% is a variable
		// and %02x a format
		if c, ok := hexByte(s, 1); ok && strings.IndexByte(" \t\r\n\"'#$&(),/:;<=>?@[]{}", c) >= 0 {
			return string([]byte{c}), 3
		}
		return "", 0
	case '\x1b':
		text, n = "\x1b", 1
	case '\\':
		for n < len(s) && s[n] == '\\' {
			n++
		}
		if n == len(s) {
			return "", 0
		}
		c := s[n]
		n++
		switch c {
		case 'n':
			text = "\n"
		case 'r':
			text = "\r"
		case 't':
			text = "\t"
		case 'b', 'f', 'v':
			text = " "
		case '"', '\'', '/':
			text = s[n-1 : n]
		case 'e':
			text = "\x1b"
		case '0':
			if !strings.HasPrefix(s[n:], "33") {
				return "", 0
			}
			text, n = "\x1b", n+2
		case 'x':
			c, ok := hexByte(s, n)
			if !ok {
				return "", 0
			}
			text, n = string([]byte{c}), n+2
		case 'u':
			hi, ok := hexByte(s, n)
			lo, ok2 := hexByte(s, n+2)
			if !ok || !ok2 {
				return "", 0
			}
			r := rune(hi)<<8 | rune(lo)
			if text = " "; utf8.ValidRune(r) { // half of a pair: an emoji's
				text = string(r)
			}
			n += 4
		default:
			return "", 0
		}
	}
	if text != "\x1b" {
		return text, n
	}
	// a colour or another of a terminal's codes: ESC [ 1 ; 3 2 m
	i := n
	if i == len(s) || s[i] != '[' {
		return "", 0
	}
	for i++; i < len(s) && i-n < 32 && s[i] >= ' ' && s[i] < '@'; i++ {
	}
	if i == len(s) || s[i] < '@' || s[i] > '~' {
		return "", 0
	}
	return " ", i + 1
}

// afterEscape says an escape ends right before s[a], so that what stands
// there starts a word: the finders that look for a value they have already
// (known.go, the user's words, the model's) look in the text as it stands.
func afterEscape(s string, a int) bool {
	from := max(0, a-40)
	i := strings.LastIndexAny(s[from:a], "\\%\x1b")
	if i < 0 {
		return false
	}
	_, n := readEscape(s[from+i:])
	return n > 0 && from+i+n == a
}

// hexByte is the byte the two hex digits at s[i] write.
func hexByte(s string, i int) (byte, bool) {
	if i+2 > len(s) {
		return 0, false
	}
	var c byte
	for _, d := range []byte(s[i : i+2]) {
		switch {
		case d >= '0' && d <= '9':
			d -= '0'
		case d|0x20 >= 'a' && d|0x20 <= 'f':
			d = d | 0x20 - 'a' + 10
		default:
			return 0, false
		}
		c = c<<4 | d
	}
	return c, true
}
