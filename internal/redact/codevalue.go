package redact

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// Code has more ways to give a name a text than name = "text", which is what
// the rules read, and a password in them went to the vendor as written:
//
//	password := "hunter2pass9"                       Go, Make, templates
//	'password' => 'hunter2pass9'                     PHP, Ruby
//	const password: string = "hunter2pass9"          a type between the two
//	config["password"] = "hunter2pass9"              the name as an index
//	if password == "hunter2pass9"
//	process.env.DB_PASSWORD || "hunter2pass9"        a default
//	define('DB_PASSWORD', 'hunter2pass9')            a call's two arguments
//
// The value has to be a text in quotes: password := getPassword() is code. It
// is judged as it is right after its name and an equals sign (judged), so what
// is no secret there is none here.

// codeOps stand between a name and a text in code. After a plain = the rules
// read the value themselves, unless a type or an index's bracket is before it.
var codeOps = map[string]bool{
	"=": true, ":=": true, "::=": true, "?=": true, "||=": true, "??=": true, "=>": true,
	"==": true, "===": true, "!=": true, "!==": true,
	"||": true, "??": true, "?:": true,
}

// codeNamed says c can be in a name in code: the rules' own set, and any letter
// that isn't ASCII ('密码' => 'hunter2pass9').
func codeNamed(c byte) bool {
	return c >= 0x80 || c == '_' || c == '.' || c == '-' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z'
}

// codeNames is codeNamed of every byte.
var codeNames = func() (t [256]bool) {
	for c := range t {
		t[c] = codeNamed(byte(c))
	}
	return
}()

// typedRe is a name with its type after it, what is before the equals sign in
// password: string = "x", password: Optional[str] = "x", let password: &'static
// str = "x", var password string = "x" and DECLARE @password VARCHAR(50) = 'x'.
// With only a space between the two the type has to be one of a text's.
var typedRe = lazyre.New(`([A-Za-z0-9_.-]+)[?!]?(?:[ \t]*:[ \t]*(?:&(?:'[a-z]+[ \t]+)?|\*)?[A-Za-z_][A-Za-z0-9_.]*(?:[\[<][A-Za-z0-9_.,&' \t|]*[\]>])?\??(?:[ \t]*\|[ \t]*(?:null|undefined|None))?|` +
	`[ \t]+(?:string|str|text|(?i:n?(?:var)?char)(?:[ \t]*\([ \t]*(?:\d+|(?i:max))[ \t]*\))?))$`)

// codeText says where the text whose opening quote is s[q] ends, or not ok when
// it has a space in it. slashes are the backslashes before the quote, in a text
// that has code in a string; the closing quote has as many. One with fewer ends
// that string, and the text with it, as the end of s does.
func codeText(s string, q, slashes int) (end int, ok bool) {
	run := 0
	for i := q + 1; i-q <= maxMarked; i++ {
		switch {
		case i == len(s):
			return i, true
		case s[i] == '\\':
			run++
			continue
		case s[i] <= ' ':
			return 0, false
		case s[i] == s[q] && run <= slashes:
			return i - run, true
		}
		run = 0
	}
	return 0, false
}

// codeSpaces is s without the spaces and tabs at its end.
func codeSpaces(s string) string { return strings.TrimRight(s, " \t") }

// quotedName is the name s ends with in quotes, 'password' or \"password\",
// and what is before it; "" when it ends with none.
func quotedName(s string) (name, before string) {
	if s == "" || strings.IndexByte("\"'`", s[len(s)-1]) < 0 {
		return "", s
	}
	q := s[len(s)-1]
	t := strings.TrimRight(s[:len(s)-1], `\`)
	from := len(t)
	for from > 0 && codeNamed(t[from-1]) {
		from--
	}
	open := t[:from]
	if from == len(t) || open == "" || open[len(open)-1] != q {
		return "", s
	}
	return t[from:], strings.TrimRight(open[:len(open)-1], `\`)
}

// bareName is the name s ends with.
func bareName(s string) string {
	from := len(s)
	for from > 0 && codeNamed(s[from-1]) {
		from--
	}
	return s[from:]
}

// nameInCode is the name that head, the code before a text in quotes, gives the
// text; "" when it gives none, or when the rules read it there themselves.
func nameInCode(head string) string {
	head = codeSpaces(head)
	if head == "" {
		return ""
	}
	switch head[len(head)-1] {
	case ',': // define('DB_PASSWORD', 'x'), os.getenv("DB_PASSWORD", "x")
		name, before := quotedName(codeSpaces(head[:len(head)-1]))
		if before = codeSpaces(before); name == "" || !strings.HasSuffix(before, "(") || bareName(before[:len(before)-1]) == "" {
			return ""
		}
		return name
	case '=', '>', '|', '?', ':':
	default:
		return ""
	}
	from := len(head)
	for from > 0 && len(head)-from < 4 && strings.IndexByte("=:?|!>", head[from-1]) >= 0 {
		from--
	}
	op := head[from:]
	if !codeOps[op] {
		return ""
	}
	named := codeSpaces(head[:from])
	if named == "" || op == "?:" && len(named) == from && named[from-1] != ')' {
		return "" // password?: "x" is a type
	}
	head = named
	switch last := head[len(head)-1]; {
	case last == ']':
		// config["password"], and char password[64]
		open := strings.LastIndexByte(head, '[')
		if open < 0 {
			return ""
		}
		in := strings.Trim(head[open+1:len(head)-1], " \t")
		if name, before := quotedName(in); name != "" && before == "" {
			return name
		}
		if strings.Trim(in, digits) == "" {
			return bareName(codeSpaces(head[:open]))
		}
	case last == ')' && (op == "||" || op == "??" || op == "?:"):
		// env("DB_PASSWORD") ?? "x"
		if name, before := quotedName(codeSpaces(head[:len(head)-1])); strings.HasSuffix(before, "(") {
			return name
		}
		return ""
	}
	if op == "=" {
		if m := typedRe.FindStringSubmatch(head); m != nil {
			return m[1]
		}
		return ""
	}
	if name, _ := quotedName(head); name != "" {
		return name
	}
	return bareName(head)
}

// codeValueSpans are the texts in quotes that code gives a name with a secret's
// word in it, where the rules see no equals sign or colon right between the two.
func codeValueSpans(s string, words *textWords) []span {
	var vs []mdValue
	// labels are the label words s has: a name in it has no other
	var labels []string
	for i := 0; i < len(s); {
		n := strings.IndexAny(s[i:], "\"'`")
		if n < 0 {
			break
		}
		q := i + n
		i = q + 1
		open := q
		for open > 0 && s[open-1] == '\\' {
			open--
		}
		// most quotes close a text or follow a bracket: what is before one
		// is looked at first
		j := open
		for j > 0 && (s[j-1] == ' ' || s[j-1] == '\t') {
			j--
		}
		if j == 0 || strings.IndexByte("=>|?:,", s[j-1]) < 0 {
			continue
		}
		if labels == nil {
			if labels = words.ofFold(labelWords()); labels == nil {
				break
			}
		}
		head := s[max(0, j-maxLabel):j]
		if !containsAny(words.lowered()[j-len(head):j], labels) {
			continue
		}
		end, ok := codeText(s, q, q-open)
		if !ok {
			continue
		}
		name := nameInCode(head)
		if low := lowerASCII(name); !containsAny(low, labels) || strings.Contains(low, "tokeniz") {
			continue // tokenizer == "llama-v3" is a model's
		}
		vs = append(vs, mdValue{name: name, sep: "=", a: q + 1, b: end, kind: labelKindOf(name)})
		i = min(end+1, len(s))
	}
	return judged(s, vs)
}
