package redact

import "strings"

// What touches a value says whether it is a value of its own or a piece of a
// longer one: a phone number in the middle of 20 digits is none. A dash does
// both. It joins a name's words and a number's groups, and it is also what
// git diff puts before a line taken out (-sk-proj-…), what a shell's default
// has before it (${KEY:-sk-proj-…}) and what an option starts with (-psk-…),
// and there the key after it went to the vendor as written.

// numberCh is the bound of a number that a name, a dash and another number make
// a longer one of. tokenCh is a key's, whose own form (ghp_…, sk-proj-…) tells it
// from the name or the option it is written onto: old-ghp_…, -psk-….
const numberCh = alnum + "-_"

// boundBefore says the character before s[a] makes what starts there a piece of
// something longer, by the bound of the rule that found it.
func boundBefore(s string, a int, bound string) bool {
	if a == 0 || strings.IndexByte(bound, s[a-1]) < 0 {
		return false
	}
	switch c := s[a-1]; {
	case c == '-' || c == '+':
		// a key's own form tells it from the name before it (old-ghp_…); a
		// number's groups are told from each other by nothing but the dash
		return bound != tokenCh && !startsApart(s, a-1) && !lineNumberEnds(s, a-1)
	case c == ':':
		return !lineNumberEnds(s, a-1) && !fileEnds(s, a-1)
	case c == '_':
		return bound != tokenCh
	default:
		return bound != tokenCh || !afterOption(s, a)
	}
}

// boundAfter is boundBefore for the character s[b] after a value.
func boundAfter(s string, b int, bound string) bool {
	if b == len(s) || strings.IndexByte(bound, s[b]) < 0 {
		return false
	}
	return bound != tokenCh || s[b] != '-' && s[b] != '_'
}

// startsApart says the sign at s[i] joins nothing before it to what is after
// it: it starts the line, as a diff's mark does (two of them in a merge's),
// or it is after a space, a quote, a bracket or the : of ${PHONE:-…}.
func startsApart(s string, i int) bool {
	if i > 0 && (s[i-1] == '-' || s[i-1] == '+') {
		i--
		return i == 0 || s[i-1] == '\n' || s[i-1] == '\r'
	}
	return i == 0 || strings.IndexByte(" \t\r\n\"'`:=,;|>([{", s[i-1]) >= 0
}

// afterOption says s[a] is right after an option of one letter, as mysql's -p
// and curl's -u take their value.
func afterOption(s string, a int) bool {
	return a == 2 && s[0] == '-' || a > 2 && s[a-2] == '-' && strings.IndexByte(" \t\r\n\"'`,[(", s[a-3]) >= 0
}

// lineNumberEnds says s[i], a : or a -, is the end of what grep -n puts before
// a line: 12:, notes.txt:12: or, before a line near the one it found,
// notes.txt-12-. A bare 12- is a number's first group as well as a line's.
func lineNumberEnds(s string, i int) bool {
	j := i
	for j > 0 && s[j-1] >= '0' && s[j-1] <= '9' {
		j--
	}
	if n := i - j; n == 0 || n > 7 {
		return false
	}
	if j > 1 && s[j-1] == s[i] {
		return fileEnds(s, j-1)
	}
	return s[i] == ':' && (j == 0 || s[j-1] == '\n')
}

// codeExt are the file extensions grep's lines have before them that fileExt
// leaves out, as top-level domains (.py, .rs, .sh, .md) or as no file's an
// address is taken for.
var codeExt = map[string]bool{
	"go": true, "py": true, "rb": true, "rs": true, "php": true, "java": true, "kt": true, "swift": true, "c": true, "h": true,
	"cc": true, "cpp": true, "hpp": true, "cs": true, "m": true, "mm": true, "vue": true, "svelte": true, "dart": true, "lua": true,
	"sh": true, "bash": true, "zsh": true, "ps1": true, "bat": true, "sql": true, "md": true, "mdx": true, "rst": true,
	"ini": true, "conf": true, "cfg": true, "env": true, "properties": true, "local": true, "example": true, "bak": true, "lock": true,
	"out": true, "err": true, "ipynb": true, "jsonl": true, "ndjson": true, "srt": true, "vcf": true, "eml": true, "ics": true,
}

// fileEnds says a file's name ends at s[i]: notes.txt, app.env, .env.local.
func fileEnds(s string, i int) bool {
	dot := strings.LastIndexByte(s[max(0, i-16):i], '.')
	if dot < 0 {
		return false
	}
	ext := strings.ToLower(s[max(0, i-16)+dot+1 : i])
	return fileExt[ext] || codeExt[ext]
}

// layoutTags are the elements of HTML, and of a document's or a sheet's XML,
// that say where a text stands and not what it is, as <phone> and <id> do.
var layoutTags = map[string]bool{
	"td": true, "th": true, "tr": true, "li": true, "ul": true, "ol": true, "dd": true, "dt": true, "p": true, "div": true, "span": true,
	"b": true, "strong": true, "em": true, "i": true, "u": true, "s": true, "a": true, "br": true, "hr": true, "font": true, "small": true,
	"big": true, "mark": true, "code": true, "pre": true, "kbd": true, "samp": true, "label": true, "option": true, "button": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "body": true, "section": true, "article": true, "main": true,
	"center": true, "blockquote": true, "caption": true, "figcaption": true, "summary": true, "textarea": true,
	"t": true, "v": true, "w:t": true, "a:t": true, "text:p": true, "text:span": true, "string": true, "text": true,
}

// namesNothing says a field's name is none of its value's: grep's line number
// (12:13834465645), or its file's name (contacts.txt:13834465645).
func namesNothing(name string) bool {
	return strings.Trim(name, digits) == "" || fileEnds(name, len(name))
}

// refreshTokenAt says the 1//0… at s[a:b] starts where a token does. After a :
// or a - with nothing between, as grep's line and a diff's have it, only one
// made up as Google's are is taken for one.
func refreshTokenAt(s string, a, b int) bool {
	if a == 0 || strings.IndexByte(tokenCh+":/.", s[a-1]) < 0 {
		return true
	}
	return (s[a-1] == ':' || s[a-1] == '-') && madeUpToken(s[a:b])
}
