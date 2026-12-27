// Package jsascii writes a script in ASCII alone, for the page's scripts in
// a release build (build/assetpack).
//
// WebKit keeps the source of every script a page runs for as long as the
// page lives, and keeps it at two bytes a character when a single character
// is above U+00FF: one … or → in app.js's 1.6 MB made it 3.2 MB, beside the
// bytes as they were downloaded. A script that is ASCII throughout is kept
// as those bytes, once.
package jsascii

import (
	"path"
	"strings"
	"unicode/utf8"
)

const hex = "0123456789abcdef"

// Of says whether the asset name (its path under assets/) is packed as
// ASCII. The words (i18n.js) aren't: they are cut to the page's one language
// line by line, and made ASCII as they are served (gui.wordsOf). Nor is a
// vendored library, whose code isn't ours to know nothing reads it raw.
func Of(name string) bool {
	return path.Ext(name) == ".js" && path.Base(name) != "i18n.js" && !strings.HasPrefix(name, "vendor/")
}

// Escape gives src with each character above U+007F as the \uXXXX (two for
// one above U+FFFF) that a string, a template, a regular expression or a
// name reads as that character. A backslash that escaped the character
// itself (\é, which is é) goes, as \\u00e9 would be a backslash and "u00e9".
// What isn't UTF-8 stays as it is.
//
// The two differ only where a script reads its own source: String.raw, a
// tag's strings.raw. No script of the page does (TestPageScriptsAsASCII).
func Escape(src []byte) []byte {
	i := 0
	for i < len(src) && src[i] < utf8.RuneSelf {
		i++
	}
	if i == len(src) {
		return src
	}
	out := make([]byte, 0, len(src)+len(src)/16)
	from := 0
	unit := func(u rune) {
		out = append(out, '\\', 'u', hex[u>>12&15], hex[u>>8&15], hex[u>>4&15], hex[u&15])
	}
	for i < len(src) {
		if src[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, n := utf8.DecodeRune(src[i:])
		if r == utf8.RuneError && n == 1 {
			i++
			continue
		}
		out = append(out, src[from:i]...)
		back := 0
		for back < i && src[i-1-back] == '\\' {
			back++
		}
		if back%2 == 1 {
			out = out[:len(out)-1]
		}
		if r > 0xffff {
			unit(0xd800 + (r-0x10000)>>10)
			unit(0xdc00 + (r-0x10000)&0x3ff)
		} else {
			unit(r)
		}
		i += n
		from = i
	}
	return append(out, src[from:]...)
}
