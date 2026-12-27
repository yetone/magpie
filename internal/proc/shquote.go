package proc

import (
	"fmt"
	"strings"
)

// ShellQuote is s as one word a user can paste into their own shell: sh,
// bash, zsh and fish all read it back as s.
//
// Between '…' fish, unlike the others, takes \' for a quote and \\ for a
// backslash, so a folder named a\'; cmd # ended its word there and the
// rest of its name ran. Both characters go outside the quotes, where
// every one of them reads \' and \\ alike.
//
// A control character pasted into a terminal is a key pressed there: ^C
// drops the line and what follows is typed at a new one, and ESC [201~
// ends the paste early. printf writes it instead; a line break stays,
// which inside quotes only continues the line.
//
// PowerShell's is PowerShellQuote.
func ShellQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '\'', c == '\\':
			b.WriteString(`'\` + string(rune(c)) + `'`)
		case c != '\n' && c < ' ', c == 0x7f:
			fmt.Fprintf(&b, `'"$(printf '\%03o')"'`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('\'')
	return b.String()
}
