package redact

import (
	"slices"
	"strings"
)

// YAML gives a value a name where it is written and writes the name where the
// value is used again:
//
//	password: &dbpass2 hunter2pass9
//	replica:
//	  password: *dbpass2
//
// The rules took the name for the password: &dbpass2 was masked and
// hunter2pass9, which is what the label is for, went to the vendor as written.
// The value after an anchor is judged as it is right after the label
// (anchoredSpans), and a name the same text has as an anchor and as an alias
// is no secret (noAnchors). A password can start with & or * too, so a name
// without the other half is judged as before.

// yamlName is the end of the anchor's or the alias's name whose & or * is at
// s[a], or 0: a space or the line's start is before it and what can end a
// value in YAML, or a string it is in, after it.
func yamlName(s string, a int) int {
	if a > 0 && strings.IndexByte(" \t\r\n[", s[a-1]) < 0 {
		return 0
	}
	b := a + 1
	for b < len(s) && labelByte[s[b]] {
		b++
	}
	if b == a+1 || b < len(s) && strings.IndexByte(" \t\r\n,]}\\\"'", s[b]) < 0 {
		return 0
	}
	return b
}

// anchor is an anchor or an alias: s[start] is its & or *, s[start+1:end] its
// name.
type anchor struct{ start, end int }

// anchorsIn are the anchors in s, or the aliases where sign is *.
func anchorsIn(s string, sign byte) (out []anchor) {
	for i := 0; ; i++ {
		n := strings.IndexByte(s[i:], sign)
		if n < 0 {
			return out
		}
		i += n
		if end := yamlName(s, i); end > 0 {
			out = append(out, anchor{i, end})
		}
	}
}

// anchorNames are the names of anchorsIn.
func anchorNames(s string, sign byte) map[string]bool {
	names := map[string]bool{}
	for _, a := range anchorsIn(s, sign) {
		names[s[a.start+1:a.end]] = true
	}
	return names
}

// anchoredSpans are the values that have an anchor between them and their label:
// password: &dbpass2 hunter2pass9. They are found in a copy of the line with
// the anchor read as spaces, as boldSpans does with marks, and no part of s is
// in more than two copies.
func anchoredSpans(s string) []span {
	var found []span
	anchors := anchorsIn(s, '&')
	flow := false // in {password: &pw hunter2pass9, user: root}
	for i, a := range anchors {
		from, next := max(0, a.start-maxLabel), len(s)
		if i > 0 {
			from = max(from, anchors[i-1].end)
		}
		if i+1 < len(anchors) {
			next = anchors[i+1].start
		}
		if n := strings.LastIndexAny(s[from:a.start], "\r\n"); n >= 0 || i == 0 {
			from, flow = from+n+1, false
		}
		label := strings.TrimRight(s[from:a.start], " \t")
		flow = flow || strings.IndexByte(label, '{') >= 0
		if !strings.HasSuffix(label, ":") || !containsAny(lowerASCII(label), labelWords()) {
			continue
		}
		rest := s[a.end:next]
		rest = rest[:lineEnd(rest)]
		if rest == "" || rest[0] != ' ' && rest[0] != '\t' {
			continue // nothing on its line
		}
		if value := strings.TrimLeft(rest, " \t"); flow && value != "" && value[0] != '"' && value[0] != '\'' {
			// hunter2pass9, in one ends at its comma; the rules take a word
			// with a comma after it for a name in code
			if n := strings.IndexAny(rest, ",}"); n >= 0 {
				rest = rest[:n]
			}
		}
		for _, f := range labelled(s[from:a.start] + strings.Repeat(" ", a.end-a.start) + rest) {
			f.start += from
			f.end += from
			if f.start >= a.end {
				found = append(found, f)
			}
		}
	}
	return found
}

// noAnchors is found without the names of anchors s has an alias of, and of
// aliases s has the anchor of. What the user chose (their words, their rules)
// and a rule pack's finds stay theirs.
func noAnchors(s string, found []span) []span {
	if len(found) == 0 || strings.IndexByte(s, '&') < 0 || strings.IndexByte(s, '*') < 0 {
		return found
	}
	var anchors, aliases map[string]bool
	return slices.DeleteFunc(found, func(f span) bool {
		if f.by == ByWord || f.yours() || f.plugin() {
			return false
		}
		a := f.start
		if a > 0 && s[a] != '&' && s[a] != '*' {
			a--
		}
		if s[a] != '&' && s[a] != '*' {
			return false
		}
		b := yamlName(s, a)
		if b == 0 || f.end > b {
			return false
		}
		if anchors == nil {
			anchors, aliases = anchorNames(s, '&'), anchorNames(s, '*')
		}
		if s[a] == '&' {
			return aliases[s[a+1:b]]
		}
		return anchors[s[a+1:b]]
	})
}
