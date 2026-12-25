// Package termsafe keeps text from outside magpie (a vendor's or relay's
// message, an error body) from driving the terminal it is printed to. A
// relay's check-in message reached `magpie accounts checkin` and the TUI as
// it came, so its ESC could set the clipboard (OSC 52), the title, move the
// cursor or clear the screen.
package termsafe

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text is s with every control character but newline and tab dropped:
// ESC, BEL, carriage return, DEL and the C1 controls (U+0080–U+009F, which
// some terminals take as ESC sequences of their own). What an escape
// sequence held is left as plain text.
func Text(s string) string {
	if clean(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !bad(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Line is s as one line of text, for a name or an id from outside: what
// Text drops is dropped, and a line break or a tab is a space, so it can't
// write a line of its own under magpie's.
func Line(s string) string {
	if !strings.ContainsFunc(s, unicode.IsControl) {
		return strings.TrimSpace(s)
	}
	return strings.Join(strings.Fields(Text(s)), " ")
}

// Frame is a whole screen as magpie drew it, kept to what Text keeps plus
// the colour and style sequences (SGR, ESC [ … m) its styles write. Any
// other sequence, from text drawn into it, loses its ESC.
func Frame(s string) string {
	if clean(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			if n := sgr(s[i:]); n > 0 {
				b.WriteString(s[i : i+n])
				i += n
				continue
			}
			i++
			continue
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if !bad(r) {
			b.WriteString(s[i : i+w])
		}
		i += w
	}
	return b.String()
}

// sgr is the length of the SGR sequence s starts with, 0 for none.
func sgr(s string) int {
	if len(s) < 3 || s[1] != '[' {
		return 0
	}
	for i := 2; i < len(s); i++ {
		switch c := s[i]; {
		case c == 'm':
			return i + 1
		case c >= '0' && c <= '9', c == ';', c == ':':
		default:
			return 0
		}
	}
	return 0
}

func bad(r rune) bool {
	return r != '\n' && r != '\t' && unicode.IsControl(r)
}

// clean says whether s holds nothing to drop, the usual case, so it is
// given back as it is.
func clean(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 && c != '\n' && c != '\t' || c == 0x7f || c == 0xc2 {
			return false
		}
	}
	return true
}
