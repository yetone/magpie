package proc

import "strings"

// securityLineMax is the longest line, its newline included, that macOS'
// `security -i` reads as one command: a longer one is cut at 4096 bytes
// and its rest read as a second command (security 61123 on macOS 26).
const securityLineMax = 4095

// SecurityLine is args as one line for `security -i`'s standard input, so
// a secret among them is never on a command line, where any process on
// the machine reads it (`ps`). Every byte but a letter, a digit and
// _./:,@%+=- goes behind a backslash, which security's reader takes as
// that byte, as sh does. ok is false when the line would be longer than
// security reads, or an argument is empty or holds a byte the line can't
// carry (a control byte, a newline, a non-ASCII one): the caller then
// gives them as arguments.
func SecurityLine(args ...string) (line string, ok bool) {
	var b strings.Builder
	for i, a := range args {
		if a == "" {
			return "", false
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		for j := 0; j < len(a); j++ {
			c := a[j]
			switch {
			case c < 0x20 || c > 0x7e:
				return "", false
			case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', strings.IndexByte("_./:,@%+=-", c) >= 0:
			default:
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		}
	}
	b.WriteByte('\n')
	if b.Len() > securityLineMax {
		return "", false
	}
	return b.String(), true
}
