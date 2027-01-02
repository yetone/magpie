package redact

import (
	"strings"
	"sync"
)

// A HAR file (what a browser's DevTools saves of a page's requests), a
// Playwright storageState.json and a Postman collection hold a session's
// cookies and credentials as name and value pairs in arrays:
//
//	"cookies": [{"name": "sid", "value": "8f3k…", "path": "/"}]
//	"headers": [{"name": "Authorization", "value": "Bearer …"}]
//	"queryString": [{"name": "access_token", "value": "…"}]
//
// No rule sees a secret there: the value is a bare string after the word
// value, and the name that says what it is sits apart from it, before or
// after. harSpans finds them by where they sit: every value in a cookies
// array, and the value of a headers' entry whose name is a secret's
// header (SecretHeader), or a query's or a form's whose name is a
// secret's (SecretName). It reads the text as JSON as far as it goes, so
// a file cut short by a tool's limit, or with a line number before each
// line as an agent's Read tool gives it, is read up to where it stops;
// written inside a JSON string (\"cookies\": …), it is read the same.

// harArrays are the arrays read, each with how its entries' names are
// judged: nil for every value (a cookie's).
var harArrays = []struct {
	name  string
	judge func(string) bool
}{
	{"cookies", nil},
	{"headers", SecretHeader},
	{"header", SecretHeader}, // a Postman collection's
	{"queryString", SecretName},
	{"params", SecretName}, // a HAR's postData
	{"query", SecretName},  // a Postman url's
}

// harNames are harArrays' names.
var harNames = sync.OnceValue(func() []string {
	var names []string
	for _, arr := range harArrays {
		names = append(names, arr.name)
	}
	return names
})

// harSpans are the values s holds in such arrays.
func harSpans(s string) []span {
	if !strings.Contains(s, "value") {
		return nil
	}
	var found []span
	for _, arr := range harArrays {
		name, judge := arr.name, arr.judge
		for off := 0; ; {
			i := strings.Index(s[off:], name)
			if i < 0 {
				break
			}
			i += off
			off = i + len(name)
			found = append(found, harArray(s, i, i+len(name), judge)...)
		}
	}
	return found
}

// harArray reads the array whose key's name is s[a:b], when it is one: a
// key in quotes, a colon and a [. Its key's quote says how it is written:
// " in a file, \" inside a JSON string.
func harArray(s string, a, b int, judge func(string) bool) []span {
	esc := false
	switch {
	case a >= 2 && s[a-1] == '"' && s[a-2] == '\\':
		esc = true
	case a >= 1 && s[a-1] == '"':
	default:
		return nil
	}
	i := b
	if esc {
		if !strings.HasPrefix(s[i:], `\"`) {
			return nil
		}
		i += 2
	} else {
		if i >= len(s) || s[i] != '"' {
			return nil
		}
		i++
	}
	i = harSpace(s, i)
	if i >= len(s) || s[i] != ':' {
		return nil
	}
	i = harSpace(s, i+1)
	if i >= len(s) || s[i] != '[' {
		return nil
	}
	i++
	var found []span
	// the entry being read: its name, and where its value is
	var name string
	va, vb := -1, -1
	depth := 1 // the array's
	key := ""  // the key a value at the entry's own level comes after
	for i < len(s) && depth > 0 {
		if qa, qb, next, ok := harString(s, i, esc); ok {
			j := harSpace(s, next)
			if j < len(s) && s[j] == ':' {
				if depth == 2 {
					key = s[qa:qb]
				}
				i = j + 1
				continue
			}
			if depth == 2 {
				switch key {
				case "name", "key":
					name = s[qa:qb]
				case "value":
					va, vb = qa, qb
				}
			}
			key = ""
			i = next
			continue
		}
		switch s[i] {
		case '{', '[':
			depth++
			if depth == 2 {
				name, va, vb, key = "", -1, -1, ""
			}
		case '}', ']':
			if depth == 2 && va >= 0 && harSecret(s[va:vb], name, judge) {
				found = append(found, span{va, vb, "SECRET", ByRule, 0, false, knownByUnknown, ""})
			}
			depth--
		case ',':
			key = ""
		}
		i++
	}
	if depth == 2 && va >= 0 && harSecret(s[va:vb], name, judge) {
		// an entry the text was cut inside of
		found = append(found, span{va, vb, "SECRET", ByRule, 0, false, knownByUnknown, ""})
	}
	return found
}

// harSecret says the entry called name holds a secret in v.
func harSecret(v, name string, judge func(string) bool) bool {
	if len(v) < 8 || variableLike(v) || placeholderRe.MatchString(v) {
		return false
	}
	return judge == nil || judge(name)
}

// harSpace skips what is between JSON's tokens: white space, and a line
// number an agent's Read tool puts before each line ("    12→", "12\t").
func harSpace(s string, i int) int {
	for i < len(s) {
		switch c := s[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '\\' && i+1 < len(s) && (s[i+1] == '\n' || s[i+1] == '\r' || s[i+1] == '\t'):
			i += 2 // an escaped line break, as unescapedView has it
		default:
			return i
		}
	}
	return i
}

// harString reads the JSON string at s[i], if one starts there: its
// content is s[a:b], and next is past its closing quote. Written inside
// a JSON string (esc), its quotes are \" and a quote in it \\\".
func harString(s string, i int, esc bool) (a, b, next int, ok bool) {
	if esc {
		if !strings.HasPrefix(s[i:], `\"`) {
			return 0, 0, 0, false
		}
		a = i + 2
	} else {
		if i >= len(s) || s[i] != '"' {
			return 0, 0, 0, false
		}
		a = i + 1
	}
	for j := a; j < len(s); j++ {
		if s[j] != '"' {
			if s[j] == '\n' {
				// a JSON string has no line break (inside one, an escaped
				// line break is one in unescapedView: a line of the file)
				return 0, 0, 0, false
			}
			continue
		}
		n := 0
		for k := j - 1; k >= a && s[k] == '\\'; k-- {
			n++
		}
		if esc && n%2 == 1 && (n-1)/2%2 == 0 {
			return a, j - 1, j + 1, true
		}
		if !esc && n%2 == 0 {
			return a, j, j + 1, true
		}
	}
	return 0, 0, 0, false
}
