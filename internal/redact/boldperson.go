package redact

import (
	"slices"
	"strings"
	"sync"
)

// What a person or a computer is called has its label in bold in a reply as a
// password has (boldlabel.go): - **SSN:** 536-22-1847, **护照号**：E12345678,
// **Hostname:** build-07. The rules that read such a label (rule.said) want
// their value right after it, and the last two a line with nothing else.
//
// A line with such a label and marks round something in it is read again with
// the marks as spaces, and a list's or a quote's mark before them too.

// saidRules are the rules that read a person's or a computer's label.
var saidRules = sync.OnceValue(func() (out []rule) {
	for _, r := range moreRules {
		if r.said {
			out = append(out, r)
		}
	}
	return out
})

// saidWords are the words of those rules, all together.
var saidWords = sync.OnceValue(func() (words []string) {
	for _, r := range saidRules() {
		words = append(words, r.fold...)
	}
	return words
})

// maxSaidLine is the longest line read so: one with such a label in a reply is
// short, and a page on one line isn't read over again.
const maxSaidLine = 1 << 10

// boldPersonal are the values after such a label that marks hide. lower is s
// in lower case, or "" where no rule has asked for it yet.
func boldPersonal(s, lower string, o Options) []span {
	var on []rule
	for _, r := range saidRules() {
		if o.covers(r.cat) {
			on = append(on, r)
		}
	}
	if len(on) == 0 || strings.IndexByte(s, '*') < 0 && strings.IndexByte(s, '_') < 0 {
		return nil
	}
	if lower == "" {
		lower = lowerASCII(s)
	}
	on = slices.DeleteFunc(on, func(r rule) bool { return !containsAny(lower, r.fold) })
	if len(on) == 0 {
		return nil
	}
	var found []span
	es := emphases(s)
	for len(es) > 0 {
		from := strings.LastIndexAny(s[:es[0].open], "\r\n") + 1
		to := len(s)
		if i := strings.IndexAny(s[es[0].end:], "\r\n"); i >= 0 {
			to = es[0].end + i
		}
		n := 1
		for n < len(es) && es[n].open < to {
			n++
		}
		marks := es[:n]
		es = es[n:]
		if to-from > maxSaidLine || !slices.ContainsFunc(on, func(r rule) bool { return containsAny(lower[from:to], r.fold) }) {
			continue
		}
		line := []byte(s[from:to])
		blank := func(a, b int) {
			for i := a - from; i < b-from; i++ {
				line[i] = ' '
			}
		}
		for _, e := range marks {
			blank(e.open, e.from)
			blank(e.to, e.end)
		}
		if first := marks[0].open; strings.Trim(s[from:first], " \t-*+>.)0123456789") == "" {
			blank(from, first) // - **Hostname:** …, 2. **Hostname:** …
		}
		// nothing before the label: a word on an indented line is ssh config's
		// (User root), and **User** scopes. isn't
		text := strings.TrimLeft(string(line), " \t")
		from = to - len(text)
		low := lowerASCII(text)
		for _, r := range on {
			if !containsAny(low, r.fold) {
				continue
			}
			for _, m := range r.matches(text, low) {
				a, b, ok := r.value(text, m)
				if ok && r.kind == "USERNAME" && strings.Trim(text[a:b], digits) == "" {
					ok = false // **User:** 1200 is what the user said in a chat
				}
				if ok {
					found = append(found, span{from + a, from + b, r.kind, r.by(), 0, false, knownByUnknown, ""})
				}
			}
		}
	}
	return found
}
