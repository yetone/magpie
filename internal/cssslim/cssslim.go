// Package cssslim takes the comments and the indentation out of the page's
// own stylesheets in a release build (build/assetpack), and writes what is
// left in ASCII.
//
// WebKit keeps a stylesheet as it was downloaded for as long as a page uses
// it, and reads it as two bytes a character when a single character is above
// U+00FF. A fifth of the page's styles was comments, which only their source
// needs, and nearly all such characters stood in them.
package cssslim

import (
	"bytes"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Of says whether the asset name (its path under assets/) is packed slim: a
// stylesheet of the page's own. A vendored one keeps its licence and its
// bytes.
func Of(name string) bool {
	return path.Ext(name) == ".css" && !strings.HasPrefix(name, "vendor/")
}

// Slim gives src without comments, without the spaces and tabs at either end
// of a line and without empty lines. Strings and url(…) stay as they are. A
// comment that alone parts two characters stays as /**/: a space there would
// say something else (.a/**/.b is one element, .a .b two). One that begins
// with /*! is a licence and stays whole.
//
// A character above U+007F becomes the escape that reads as it.
func Slim(src []byte) []byte {
	out := make([]byte, 0, len(src))
	// the end of the last string, address or escape: a space at its end is a
	// part of it, not of the space between two things
	whole := 0
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '"' || c == '\'':
			end := stringEnd(src, i)
			out = ascii(out, src[i:end])
			whole, i = len(out), end
		case bareURL(src, i):
			end := i + bytes.IndexByte(src[i:], ')') + 1
			if end == i {
				end = len(src)
			}
			out = ascii(out, src[i:end])
			whole, i = len(out), end
		case bytes.HasPrefix(src[i:], []byte("/*")):
			end := len(src)
			if n := bytes.Index(src[i+2:], []byte("*/")); n >= 0 {
				end = i + 2 + n + 2
			}
			switch {
			case bytes.HasPrefix(src[i:], []byte("/*!")):
				out = append(out, src[i:end]...)
			case parts(out, whole, src[end:]):
				out = append(out, "/**/"...)
			}
			i = end
		case c == '\n' || c == '\r' || c == '\f':
			out = append(out[:whole], bytes.TrimRight(out[whole:], " \t")...)
			if n := len(out); n > 0 && out[n-1] != '\n' {
				out = append(out, '\n')
			}
			i++
		case c == ' ' || c == '\t':
			if n := len(out); n > 0 && out[n-1] != '\n' {
				out = append(out, c)
			}
			i++
		case c == '\\' || c >= utf8.RuneSelf:
			end := escapeEnd(src, i)
			out = ascii(out, src[i:end])
			whole, i = len(out), end
		default:
			out = append(out, c)
			i++
		}
	}
	return out
}

// parts says that a comment between out and rest is all that parts them.
func parts(out []byte, whole int, rest []byte) bool {
	return len(out) > 0 && len(rest) > 0 &&
		(len(out) == whole || !strings.ContainsRune(" \t\n", rune(out[len(out)-1]))) &&
		!strings.ContainsRune(" \t\r\n\f", rune(rest[0])) &&
		!bytes.HasSuffix(out, []byte("/**/"))
}

// stringEnd is where the string that opens at src[i] ends.
func stringEnd(src []byte, i int) int {
	for at := i + 1; at < len(src); at++ {
		switch src[at] {
		case '\\':
			at++
		case src[i]:
			return at + 1
		}
	}
	return len(src)
}

// escapeEnd is where the escape or the character above U+007F at src[i]
// ends: an escape is a character, or up to six hexadecimal digits and the
// space that ends them.
func escapeEnd(src []byte, i int) int {
	if src[i] != '\\' {
		_, n := utf8.DecodeRune(src[i:])
		return i + n
	}
	at := i + 1
	for at < len(src) && at <= i+6 && strings.IndexByte("0123456789abcdefABCDEF", src[at]) >= 0 {
		at++
	}
	switch {
	case at == len(src):
		return at
	case at > i+1:
		if strings.IndexByte(" \t\n", src[at]) >= 0 {
			at++
		}
		return at
	}
	_, n := utf8.DecodeRune(src[at:])
	return at + n
}

// bareURL says that url( with no quote after it opens at src[i], in which
// /* is a part of the address.
func bareURL(src []byte, i int) bool {
	if len(src)-i < 4 || !bytes.EqualFold(src[i:i+4], []byte("url(")) {
		return false
	}
	rest := bytes.TrimLeft(src[i+4:], " \t\r\n\f")
	return len(rest) > 0 && rest[0] != '"' && rest[0] != '\''
}

// ascii adds src to out with each character above U+007F as an escape: its
// number and the space that ends it, which is a part of the escape. The
// backslash that escaped the character itself goes.
func ascii(out, src []byte) []byte {
	for i := 0; i < len(src); {
		if src[i] < utf8.RuneSelf {
			n := 1
			if src[i] == '\\' && i+1 < len(src) {
				if src[i+1] >= utf8.RuneSelf {
					i++
					continue
				}
				n = 2
			}
			out = append(out, src[i:i+n]...)
			i += n
			continue
		}
		r, n := utf8.DecodeRune(src[i:])
		if r == utf8.RuneError && n == 1 {
			out = append(out, src[i])
			i++
			continue
		}
		out = append(out, '\\')
		out = strconv.AppendInt(out, int64(r), 16)
		out = append(out, ' ')
		i += n
	}
	return out
}
