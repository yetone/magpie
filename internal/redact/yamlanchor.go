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
//
// !!str says the value is text and stands in the same place, before the anchor
// or after it: password: !!str hunter2pass9. The other tags are left: what is
// after !secret, !Ref or !vault is a name, or encrypted.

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

// strTag is YAML's tag for a text.
const strTag = "!!str"

// strTagAt says strTag is at s[a] as a word of its own.
func strTagAt(s string, a int) bool {
	b := a + len(strTag)
	return a >= 0 && b <= len(s) && s[a:b] == strTag &&
		(a == 0 || strings.IndexByte(" \t\r\n[", s[a-1]) >= 0) && (b == len(s) || strings.IndexByte(" \t\r\n", s[b]) >= 0)
}

// propsIn are the anchors and the !!str tags in s, those with only spaces
// between them as one: password: !!str &pw hunter2pass9.
func propsIn(s string) []anchor {
	all := anchorsIn(s, '&')
	n := len(all)
	for i := 0; ; i++ {
		at := strings.Index(s[i:], strTag)
		if at < 0 {
			break
		}
		if i += at; strTagAt(s, i) {
			all = append(all, anchor{i, i + len(strTag)})
		}
	}
	if n == len(all) {
		return all
	}
	slices.SortFunc(all, func(a, b anchor) int { return a.start - b.start })
	out := all[:1]
	for _, p := range all[1:] {
		if last := &out[len(out)-1]; strings.Trim(s[last.end:p.start], " \t") == "" {
			last.end = p.end
		} else {
			out = append(out, p)
		}
	}
	return out
}

// anchoredSpans are the values that have an anchor or !!str between them and
// their label: password: &dbpass2 hunter2pass9. They are found in a copy of the
// line with what is between read as spaces, as boldSpans does with marks, and
// no part of s is in more than two copies.
func anchoredSpans(s string) []span {
	var found []span
	props := propsIn(s)
	flow := false // in {password: &pw hunter2pass9, user: root}
	for i, a := range props {
		from, next := max(0, a.start-maxLabel), len(s)
		if i > 0 {
			from = max(from, props[i-1].end)
		}
		if i+1 < len(props) {
			next = props[i+1].start
		}
		if n := strings.LastIndexAny(s[from:a.start], "\r\n"); n >= 0 || i == 0 {
			from, flow = from+n+1, false
		}
		label := strings.TrimRight(s[from:a.start], " \t")
		flow = flow || strings.IndexByte(label, '{') >= 0
		if !strings.HasSuffix(label, ":") || !containsAny(lowerASCII(label), labelWords()) {
			continue
		}
		at := a.end // where the value's part of the copy starts
		rest := s[at:next]
		rest = rest[:lineEnd(rest)]
		if strings.Trim(rest, " \t") == "" {
			if at, rest = valueBelow(s[:next], from, a.end); rest == "" {
				continue
			}
		} else if rest[0] != ' ' && rest[0] != '\t' {
			continue
		}
		if value := strings.TrimLeft(rest, " \t"); flow && value[0] != '"' && value[0] != '\'' {
			// hunter2pass9, in one ends at its comma; the rules take a word
			// with a comma after it for a name in code
			if n := strings.IndexAny(rest, ",}"); n >= 0 {
				rest = rest[:n]
			}
		}
		for _, f := range labelled(s[from:a.start] + strings.Repeat(" ", at-a.start) + rest) {
			f.start += from
			f.end += from
			if f.start >= a.end {
				found = append(found, f)
			}
		}
	}
	return found
}

// valueBelow is where the value on the line after s[end] starts, and the
// value, or "": the line is further in than the label's, which s[from] is on,
// has one word or one string in quotes, and no other line is as far in.
//
//	password: &dbpass2
//	  hunter2pass9
func valueBelow(s string, from, end int) (int, string) {
	in := func(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }
	line := func(at int) (int, string) { // the line after the one s[at] is on
		at += lineEnd(s[at:])
		if strings.HasPrefix(s[at:], "\r\n") {
			at++
		}
		if at >= len(s) || s[at] != '\n' {
			return at, ""
		}
		at++
		return at, s[at : at+lineEnd(s[at:])]
	}
	at, below := line(end)
	value := strings.Trim(below, " \t")
	deep := in(below)
	if value == "" || deep <= in(s[strings.LastIndexByte(s[:from], '\n')+1:]) || deep > maxLabel {
		return 0, ""
	}
	if q := value[0]; q == '"' || q == '\'' {
		if strings.IndexByte(value[1:], q) != len(value)-2 {
			return 0, ""
		}
	} else if strings.IndexByte("|>[]{}#!%@`,", q) >= 0 || yamlName(s, at+deep) > 0 && (q == '&' || q == '*') || strings.ContainsAny(value, " \t") || value[len(value)-1] == ':' {
		return 0, ""
	}
	if _, after := line(at); strings.Trim(after, " \t") != "" && in(after) >= deep {
		return 0, ""
	}
	return at + deep, value
}

// noAnchors is found without the names of anchors s has an alias of, and of
// aliases s has the anchor of, and without !!str. What the user chose (their
// words, their rules) and a rule pack's finds stay theirs.
func noAnchors(s string, found []span) []span {
	if len(found) == 0 {
		return found
	}
	if strings.Contains(s, strTag) {
		found = slices.DeleteFunc(found, func(f span) bool {
			return f.by != ByWord && !f.yours() && !f.plugin() && f.end-f.start == len(strTag) && strTagAt(s, f.start)
		})
	}
	if strings.IndexByte(s, '&') < 0 || strings.IndexByte(s, '*') < 0 {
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
