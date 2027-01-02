package redact

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// Chat text is Markdown, and what is written there has its labels in bold:
// **Password:** hunter2pass9, - **密码**：hunter2pass9, | __API key__: … |.
// The label rules read a name, a separator and a value with nothing but a
// quote between them, so the marks hid the name from its value and the
// password went to the vendor as written.
//
// The marks are read as spaces: what is after a label in bold, in italics or
// both is judged as it is after the same label without them, in a copy of the
// text as long as the text, so a place in one is the same place in the other
// and the marks stay where they are round the placeholder. Only a value right
// after such a label is found here (boldSpans); all else is ruleSpans' as
// before.

// emphasis is text with the marks Markdown puts round it: s[open:from] and
// s[to:end] are the marks, s[from:to] the text.
type emphasis struct{ open, from, to, end int }

// maxLabel is the longest text between marks read as a label.
const maxLabel = 128

// emphases are the pairs of marks in s, each on one line: *x*, **x**, ***x***,
// the same with _, and the two mixed (_**x**_). What code writes with the same
// characters has no pair: a list's star and a product's (2 * 3) have a space
// after them, snake_case and a*b a letter before, and a pointer's
// (password:*v1.Secret) is right after a colon and before a letter.
func emphases(s string) []emphasis {
	var out []emphasis
	var e emphasis
	opened := false
	star, under := -1, -1 // the next of each, or len(s)
	next := func(i int, mark byte) int {
		if n := strings.IndexByte(s[i:], mark); n >= 0 {
			return i + n
		}
		return len(s)
	}
	for i := 0; ; {
		if star < i {
			star = next(i, '*')
		}
		if under < i {
			under = next(i, '_')
		}
		at := min(star, under)
		if at == len(s) {
			return out
		}
		// a label is on one line, and no longer than maxLabel
		opened = opened && at-e.from <= maxLabel && strings.IndexByte(s[i:at], '\n') < 0 && strings.IndexByte(s[i:at], '\r') < 0
		for i = at; i < len(s) && (s[i] == '*' || s[i] == '_'); {
			i++
		}
		marks := s[at:i]
		before, after := byte(' '), byte(' ')
		if at > 0 {
			before = s[at-1]
		}
		if i < len(s) {
			after = s[i]
		}
		switch {
		case opened && before > ' ' && marks == mirror(s[e.open:e.from]) &&
			!(alnumByte(after) && (len(marks) == 1 || marks[0] == '_')):
			e.to, e.end = at, at+len(marks)
			out = append(out, e)
			opened = false
		case after > ' ' && !alnumByte(before) && len(marks) <= 3:
			e.open, e.from = at, at+len(marks)
			opened = true
		}
	}
}

// mirror is the mark that closes what mark opens: _** is closed by **_.
func mirror(mark string) string {
	b := []byte(mark)
	slices.Reverse(b)
	return string(b)
}

// The tables below are made when a text first asks for them: every launch of
// magpie runs this package's init, and most mask nothing.

// labelWords are what a label the rules know has in it, in lower case.
var labelWords = sync.OnceValue(func() []string {
	return slices.Concat([]string{"pass", "secret", "token", "key", "credential", "pwd", "pin"}, cjkLabels())
})

// cjkLabels are the labels a value can follow with no separator (密码
// hunter2pass9).
var cjkLabels = sync.OnceValue(func() []string {
	return slices.Concat(lowerAll(cjkPasswordNames), foldKeyNames())
})

// labelRules are the rules that read a value after a label.
var labelRules = sync.OnceValue(func() (out []rule) {
	for _, r := range rules {
		if r.field {
			out = append(out, r)
		}
	}
	return out
})

// labelSeps stand between a label and its value, and labelJoints are all that may
// be there: a separator, spaces, a quote, and marks round the value
// (**Token:** **…**).
const (
	labelSeps   = ":=：为為是は는"
	labelJoints = " \t\"'\\*_“「" + labelSeps
)

// labelledBytes counts what labelled has read (a test reads it).
var labelledBytes atomic.Uint64

// boldLabel is a label between marks and where the first value after it can
// start.
type boldLabel struct {
	emphasis
	value int
}

// boldLabels are the labels in s with marks round them: a name the rules know
// between a pair of marks, and a separator in them or right after.
func boldLabels(s string, words *textWords) []boldLabel {
	if strings.IndexByte(s, '*') < 0 && strings.IndexByte(s, '_') < 0 || !words.anyFold(labelWords()) {
		return nil
	}
	var out []boldLabel
	for _, e := range words.emphases() {
		name := s[e.from:e.to]
		if !containsAny(lowerASCII(name), labelWords()) {
			continue
		}
		at := e.end
		for at < len(s) && s[at] != '\n' && s[at] != '\r' {
			r, n := utf8.DecodeRuneInString(s[at:])
			if !strings.ContainsRune(labelJoints, r) {
				break
			}
			at += n
		}
		if at == len(s) || s[at] <= ' ' || s[at] >= 0x80 {
			continue // no value, or one no rule reads
		}
		last, _ := utf8.DecodeLastRuneInString(name)
		if strings.ContainsRune(labelSeps, last) || strings.ContainsAny(s[e.end:at], labelSeps) || at > e.end && containsAny(name, cjkLabels()) {
			out = append(out, boldLabel{e, at})
		}
	}
	return out
}

// boldSpans are the values right after a label that has Markdown's marks
// round it: what the rules that read a label (rule.field) and markedSpans
// find there with the marks read as spaces.
func boldSpans(s string, words *textWords) []span {
	var found []span
	labels := boldLabels(s, words)
	for i, l := range labels {
		// up to where the line ends or the next label starts, and no further
		// past the value than its rules look, so that no part of s is read
		// twice
		end := len(s)
		if i+1 < len(labels) {
			end = labels[i+1].open
		}
		if l.value >= end {
			continue // the next label is all that follows
		}
		if n := strings.IndexAny(s[l.value:end], "\r\n"); n >= 0 {
			end = l.value + n
		}
		b := l.value
		for b < end && valueByte[s[b]] {
			b++
		}
		text := []byte(s[l.open:min(end, b+maxMarked)])
		blank := func(from, to int) {
			for ; from < to; from++ {
				text[from-l.open] = ' '
			}
		}
		blank(l.open, l.from)
		blank(l.to, l.end)
		if identPath.MatchString(s[l.value:b]) {
			// a table's cell and a list go on after a value as code does
			// after a type (notCode), and code has no label in bold
			for b < end && (s[b] == ' ' || s[b] == '\t') {
				b++
			}
			if b < end && strings.IndexByte(codeAfter, s[b]) >= 0 {
				blank(b, b+1)
			}
		}
		for _, f := range labelled(string(text)) {
			f.start += l.open
			f.end += l.open
			if f.start >= l.end && strings.Trim(s[l.end:f.start], labelJoints) == "" && !explains(s, f.start, f.end) {
				found = append(found, f)
			}
		}
	}
	return found
}

// explains says what is at s[a:b] after a label in bold is documentation's
// word on it, no value: a type (**secretKey**: Uint8Array), a length
// (**密码**：8-16 位), or a product's or a format's name that more words follow
// (**数据库用户密码**：Halo 应用使用的密码, **applicationServerKey**：
// Base64-encoded `DOMString`). A word in lower case is masked, as after the
// label alone.
func explains(s string, a, b int) bool {
	v := s[a:b]
	if numberedName(v) || lengthRe.MatchString(v) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimLeft(s[b:], " \t"))
	return (r == '`' || unicode.IsLetter(r)) && productRe.MatchString(v)
}

var (
	lengthRe  = lazyre.New(`^\d{1,3}[-~]\d{1,3}$`)
	productRe = lazyre.New(`^[A-Z][A-Za-z]*(?:32|64)?(?:-[a-z]+)*$`)
)

// labelled are what the rules that read a label, and markedSpans, find in s.
func labelled(s string) []span {
	labelledBytes.Add(uint64(len(s)))
	var words textWords
	words.read(s)
	var found []span
	for _, r := range labelRules() {
		if len(r.markers) > 0 && !words.any(r.markers) || len(r.fold) > 0 && !words.anyFold(r.fold) || r.may != nil && !r.may(s) {
			continue
		}
		if r.ahead > 0 {
			words.lowered()
		}
		for _, m := range r.matches(s, words.lower) {
			if r.takes(s, m[2], m[3], r.ok) {
				found = append(found, span{m[2], m[3], r.kind, r.by(), 0, false, knownByUnknown, ""})
			}
		}
	}
	return append(found, markedSpans(s, &words)...)
}

// unmark is s, the text before a value, without the mark that closes at
// its end (**Password:**). One that opens there (password: *v1.Secret) stays.
func unmark(s string) string {
	t := strings.TrimRight(s, "*_")
	mark := s[len(t):]
	if mark == "" || len(mark) > 3 || t == "" || t[len(t)-1] <= ' ' {
		return s
	}
	line := t[strings.LastIndexByte(t, '\n')+1:]
	if i := strings.LastIndex(line, mirror(mark)); i < 0 || i+len(mark) == len(line) || line[i+len(mark)] <= ' ' {
		return s
	}
	return t
}
