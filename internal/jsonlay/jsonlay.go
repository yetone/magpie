// Package jsonlay lays JSON that came from elsewhere out to be read, as
// json.Indent does, and never makes much more of it than there is: each
// element stands on a line of its own behind two spaces for every level it
// is down, and JSON may go down 10,000 levels, so a megabyte of a deep
// array's numbers laid out is ten gigabytes.
package jsonlay

import (
	"bytes"
	"encoding/json"
)

// Indent is raw laid out with indent for each level, or nil when it isn't
// JSON or would come to more than most bytes.
func Indent(raw []byte, indent string, most int) []byte {
	n := size(raw, len(indent), most)
	if n > most {
		return nil
	}
	var out bytes.Buffer
	out.Grow(n)
	if json.Indent(&out, raw, "", indent) != nil {
		return nil
	}
	return out.Bytes()
}

// Marshal is v as JSON, laid out as Indent does when that comes to no more
// than most bytes, and in one line otherwise.
func Marshal(v any, indent string, most int) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if out := Indent(b, indent, most); out != nil {
		return out, nil
	}
	return b, nil
}

// size is how many bytes json.Indent makes of raw, by the same rules, or
// some number past most as soon as it is more than that. What it says of
// raw that isn't JSON means nothing: json.Indent refuses it.
func size(raw []byte, indent, most int) int {
	n, down := 0, 0
	opened := false // the last thing was a { or [, whose line isn't broken yet
	line := func() { n += 1 + max(down, 0)*indent }
	for i := 0; i < len(raw) && n <= most; i++ {
		c := raw[i]
		switch c {
		case ' ', '\t', '\r', '\n':
			continue
		}
		if opened && c != ']' && c != '}' {
			opened = false
			down++
			line()
		}
		n++
		switch c {
		case '"':
			from := i
			for i++; i < len(raw) && raw[i] != '"'; i++ {
				if raw[i] == '\\' {
					i++
				}
			}
			n += min(i, len(raw)-1) - from
		case '{', '[':
			opened = true
		case ',':
			line()
		case ':':
			n++
		case '}', ']':
			if opened {
				opened = false // nothing in it: it stays on its line
			} else {
				down--
				line()
			}
		}
	}
	// json.Indent keeps the white space raw ends with
	return n + len(raw) - len(bytes.TrimRight(raw, " \t\r\n"))
}
