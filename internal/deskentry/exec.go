// Package deskentry writes a program's path as the Exec line of a Linux
// desktop entry holds it, and reads it back.
package deskentry

import "strings"

// reserved are the characters the Desktop Entry spec has an argument
// quoted for.
const reserved = " \t\n\"'\\><~|&;$*?#()`"

var (
	// quoted, then the escapes every string value of an entry has
	quote   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`)
	escape  = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\t", `\t`, "\r", `\r`)
	percent = strings.NewReplacer(`%`, `%%`)
)

// Word is path as one argument of an Exec line: as it is when nothing in
// it needs quoting, so an entry written before stays the same. Unquoted,
// a path with a space in it is a program and its arguments, and the menu
// entry and magpie:// links open nothing (#11656).
func Word(path string) string {
	if !strings.ContainsAny(path, reserved+"\r") {
		return percent.Replace(path)
	}
	return Quoted(path)
}

// Quoted is Word with every path in quotes.
func Quoted(path string) string {
	return `"` + escape.Replace(quote.Replace(path)) + `"`
}

// Path is the path Word or Quoted wrote as word.
func Path(word string) string {
	in, ok := strings.CutPrefix(word, `"`)
	if !ok {
		return strings.ReplaceAll(word, `%%`, `%`)
	}
	in = strings.TrimSuffix(in, `"`)
	in = unescape(in, func(c byte) byte {
		switch c {
		case 'n':
			return '\n'
		case 't':
			return '\t'
		case 'r':
			return '\r'
		}
		return c
	})
	in = unescape(in, func(c byte) byte { return c })
	return strings.ReplaceAll(in, `%%`, `%`)
}

// unescape takes the backslashes out of s, what follows each as is says.
func unescape(s string, is func(byte) byte) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(is(s[i]))
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
