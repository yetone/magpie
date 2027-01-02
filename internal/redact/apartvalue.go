package redact

import (
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A password is also written with more, or less, between its name and itself
// than the colon or the equals sign the rules read, and it went to the vendor
// as written:
//
//	mysql --password hunter2pass9                    a flag and a space
//	["--api-key", "k9Zt4Qw8Lm2Xv7Rb"]                an argument of its own
//	mysql -phunter2pass9, sshpass -p, curl -u a:b    a command's short flag
//	the password is hunter2pass9                     words
//	ENV DB_PASSWORD hunter2pass9                     a space
//	<td>Password</td><td>hunter2pass9</td>           a page's tags
//	<password>hunter2pass9</password>                an element's text
//	{"name": "DB_PASSWORD", "value": "…"}            a pair, and in YAML
//	WithPassword("hunter2pass9")                     a call
//	IDENTIFIED BY 'hunter2pass9'                     SQL
//	DB_PASSWORD := hunter2pass9                      Make, with no quotes
//
// The value is judged as it is right after its name and an equals sign
// (judged), and is no name documentation has there (docName). One that isn't
// in quotes has to look like a secret by itself too (cellSecret): any word can
// follow a flag or a name in a text.

// apartFlag is a command's short flag that takes a password.
type apartFlag struct {
	letter byte
	apart  bool // it can be an argument after the flag
	after  byte // what is before the password in it: curl's user:password
	login  bool // only after its login: docker run -p is a port
}

var apartFlags = func() map[string]apartFlag {
	m := map[string]apartFlag{}
	for names, f := range map[string]apartFlag{
		"sshpass mongo mongosh mongodump mongorestore mongoexport mongoimport mycli":                                            {letter: 'p', apart: true},
		"mysql mysqldump mysqladmin mysqlimport mysqlcheck mysqlsh mariadb mariadb-dump mariadb-admin 7z 7za 7zz 7zr rar unrar": {letter: 'p'},
		"docker podman nerdctl helm oras skopeo crane buildah az":                                                               {letter: 'p', apart: true, login: true},
		"redis-cli valkey-cli keydb-cli":                        {letter: 'a', apart: true},
		"zip unzip sqlcmd osql bcp mosquitto_pub mosquitto_sub": {letter: 'P', apart: true},
		"ldapsearch ldapadd ldapmodify ldapdelete ldapwhoami":   {letter: 'w', apart: true},
		"curl":                {letter: 'u', apart: true, after: ':'},
		"smbclient rpcclient": {letter: 'U', apart: true, after: '%'},
	} {
		for _, n := range strings.Fields(names) {
			m[n] = f
			apartLens[n[0]&0x7f] |= 1 << len(n)
		}
	}
	return m
}()

// apartLens has a bit for each length of the names in apartFlags that start
// with a letter: what most words of a text are told from them by.
var apartLens [128]uint16

// apartWords are the words without which apartSpans has only names that end in
// a label to look at: its commands, and what is before a password in SQL and in
// PowerShell. A command counts at a name's end, wherever the name starts.
func apartWords() []bookWord {
	words := []bookWord{{text: "identified ", fold: true}, {text: "convertto-securestring", fold: true}}
	for _, name := range slices.Sorted(maps.Keys(apartFlags)) {
		words = append(words, bookWord{text: name, ends: true})
	}
	return words
}

// nameEnds tells nextEnd, in one look at each byte, where a name ends whose
// last two letters are those of a label or of a passFlag. By a byte, its bits
// 0-7 say it is no name's, 8-15 the endings it is the last letter of, and 16-23
// those it is the letter before in.
var nameEnds = func() (t [256]uint32) {
	for i, end := range []struct{ before, last string }{
		{"e", "y"},       // key
		{"ei", "n"},      // token, passin
		{"rw", "d"},      // password, pwd
		{"eu", "t"},      // secret, passout
		{"sd", "e"},      // passphrase, passcode
		{"yndtesl", "s"}, // their plurals, and pass
		{"at", "lh"},     // credential, masterauth
	} {
		for _, c := range []byte(end.last + strings.ToUpper(end.last)) {
			t[c] |= 1 << (8 + i)
		}
		for _, c := range []byte(end.before + strings.ToUpper(end.before)) {
			t[c] |= 1 << (16 + i)
		}
	}
	for c := range t {
		if c >= 0x80 { // a label that isn't English, and with an s
			t[c] |= 1<<(8+7) | 1<<(16+5)
		}
		t[c] |= 1 << (16 + 7)
		if !codeNames[c] {
			t[c] |= 0xff
		}
	}
	return
}()

// nextEnd is the end of the first name of s[from:to] that apartEnd could have
// something to say about and that ends before to; to for none.
func nextEnd(s string, from, to int) int {
	var before, last uint32
	for i := from; i < to; i++ {
		t := nameEnds[s[i]]
		if last&t != 0 { // and s[i] is no name's
			return i
		}
		last = before & (t >> 8)
		before = t >> 16
	}
	return to
}

// apartEnd says a run of a name's characters can end in a label or in a
// passFlag.
func apartEnd(run string) bool {
	if endsInLabel(run) {
		return true
	}
	if n := len(run); n > 5 {
		switch uint16(run[n-2])<<8 | uint16(run[n-1]) | 0x2020 {
		case 's'<<8 | 's', 't'<<8 | 'h', 'i'<<8 | 'n', 'u'<<8 | 't':
			return passFlag(run[strings.LastIndexByte(run, '-')+1:])
		}
	}
	return false
}

// passFlag says name is a flag or a setting for a password whose name labelKindOf
// has no kind for: keytool's -storepass, redis' requirepass.
func passFlag(name string) bool {
	switch lowerASCII(name) {
	case "storepass", "keypass", "srcstorepass", "deststorepass", "srckeypass", "destkeypass", "requirepass", "masterauth", "passin", "passout":
		return true
	}
	return false
}

// apartGap is any space between two tags, written as an escape in a string too.
const apartGap = `(?:\s|\\+[nrt])*`

const apartTags = `(?:b|strong|em|i|u|code|kbd|samp|tt|span|mark|small|font|label|td|th|dt|dd|name|key|value|string)`

var (
	// apartSaidRe is what words have between a label and its value:
	// is, was set to, for the staging db is now:
	apartSaidRe = lazyre.New("^[*\"'`]{0,3}" + `(?:[ \t]+(?:for|of|on|in|at|to)(?:[ \t]+[A-Za-z0-9_@.'/-]{1,40}){1,3}?)?[ \t]+(?i:` +
		`(?:is|was|will[ ]be|has[ ]been)(?:[ \t]+(?:now|still|currently|just|simply|set|reset|changed|updated|to|as)){0,3}|(?:set|reset|changed|updated)[ \t]+to|(to|as))` +
		`(?:[ \t]*[:：])?[ \t\r\n]{1,8}`)
	// apartTagsRe are the tags of a page between the two, with a colon among
	// them: those that close after the label, then those that open.
	apartTagsRe = lazyre.New(`^[ \t]*(?:[:：=][ \t]*)?(?:(?:</` + apartTags + `>` + apartGap + `){1,3}(?:(?:[:：=]|&nbsp;)` + apartGap + `){0,2}(?:<` + apartTags + `(?:[ ][^<>]{0,120})?>` + apartGap + `){0,3}|` +
		`(?:<` + apartTags + `(?:[ ][^<>]{0,120})?>` + apartGap + `){1,3}|</(?:div|p|li)>` + apartGap + `<(?:div|p|li)(?:[ ][^<>]{0,120})?>` + apartGap + `)`)
	// apartPairRe is what is between a name and its value where each has a
	// field: "name": "DB_PASSWORD", "value": "x"; name: DB_PASSWORD, a line, value: x.
	apartPairRe = lazyre.New(`^\\{0,7}["']?(?:[\s,]|\\{1,7}[nrt]){0,64}\\{0,7}["']?(?i:value|string_?value|secret_?value|default(?:_?value)?|val)\\{0,7}["']?[ \t]*[:=][ \t]*`)
	// apartAssignRe assigns, with neither a colon nor an equals sign alone.
	apartAssignRe = lazyre.New(`^[ \t]*(?::{1,3}=|[?+]=|<-)[ \t]*`)
	apartNameRe   = lazyre.New(`(?i:name|key|id|variable|field)\\{0,7}["']?[ \t]*[:=][ \t]*\\{0,7}["']?$`)
	// apartAttrRe is the same in a page's tag: type="password" value="x".
	apartAttrRe = lazyre.New(`^\\{0,7}["'](?:\s+[A-Za-z:-]{1,30}=\\{0,7}["'][^"'<>]{0,80}["']){0,4}\s+(?i:value)=`)
	// apartItemRe is what is between two arguments that are each their own: "-p", "x" and
	// YAML's - -p, a line, - x.
	apartItemRe = lazyre.New(`^(?:\\{0,7}["'][ \t]*,\s{0,80}|\\{0,7}["']?[ \t]*(?:\r?\n|\\+n)[ \t]*-[ \t]+)`)
	// apartSizeRe is a number and what it counts: 8-64 characters, 24h,
	// 2026-12-25, 10:30.
	apartSizeRe = lazyre.New(`(?i)^\d+(?:[-–~:/.,]\d+)*(?:-?(?:char(?:acter)?s?|bits?|bytes?|[kmg]?b|d(?:ays?)?|h(?:(?:ou)?rs?)?|m(?:in(?:ute)?s?)?|s(?:ec(?:ond)?s?)?|ms|x|k|th|st|nd|rd|%|words?|digits?|letters?|times|fa))?$`)
	apartMailRe = lazyre.New(`^[^@\s]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}$`)
)

// apartSpans are the values that are neither after a colon nor an equals sign.
// No word of apartWords is before s[first]: up to there only the names that can
// end in a label are looked at.
func apartSpans(s string, first int) []span {
	var vs []mdValue
	cmd, has := apartFlag{}, false // the command this line runs
	for i := 0; i < len(s); {
		from := i
		if i < first {
			if i = nextEnd(s, i, first); i == first {
				for first = 0; i > from && codeNames[s[i-1]]; { // to where its name starts
					i--
				}
				continue
			}
			for from < i && codeNames[s[i-1]] {
				i--
			}
		} else if !codeNames[s[i]] {
			switch s[i] {
			case '|', ';', '&':
				has = false
			case '\n':
				has = has && strings.HasSuffix(strings.TrimSuffix(s[max(0, i-2):i], "\r"), `\`)
			}
			i++
			continue
		}
		a := i
		for i < len(s) && codeNames[s[i]] {
			i++
		}
		if k := slashes(s, a); k > 0 && i-a > 1 && strings.IndexByte("nrt", s[a]) >= 0 {
			a++ // a line's end written as an escape
			has = has && k > 2
		}
		run := s[a:i]
		if len(run) <= 13 && (has || apartLens[run[0]&0x7f]>>len(run)&1 != 0) {
			if f, ok := apartFlags[run]; ok {
				cmd, has = f, true
				continue
			}
			if has && cmd.login && run == "login" {
				cmd.login = false
				continue
			}
		}
		var v mdValue
		var quoted, ok bool
		switch {
		case has && !cmd.login && run[0] == '-' && len(run) > 1 && run[1] == cmd.letter && argument(s, a):
			v, quoted, ok = shortFlag(s, a, i, cmd)
		case has && cmd.after == ':' && (run == "--user" || run == "--proxy-user") && argument(s, a):
			v, quoted, ok = shortFlag(s, a, i, cmd)
		case len(run) == 2 && strings.EqualFold(run, "by") && identifiedBy(s[max(0, a-160):a]) || strings.EqualFold(run, "ConvertTo-SecureString"):
			v.name, v.kind = "password", password
			v.a, v.b, quoted, ok = apartText(s, apartBlank(s, i))
			ok = ok && quoted
		case i == len(s) || !apartEnd(run):
			continue
		default:
			if run[0] == '-' && (a == 0 || s[a-1] == '\n') && apartAssignRe.MatchString(s[i:min(len(s), i+16)]) {
				a++ // a diff's line taken out: -DB_PASSWORD := …
			}
			v, quoted, ok = apartFrom(s, a, i)
		}
		if !ok {
			continue
		}
		word := s[v.a:v.b]
		if !oneWord(word) || docName(v.kind, word) || !quoted && !cellSecret(v.kind, word) || strings.Contains(word, "://") || hexLiteral.MatchString(word) {
			continue
		}
		v.sep = "="
		vs = append(vs, v)
		i = max(i, v.b)
	}
	return judged(s, vs)
}

// identifiedBy says the by after before is SQL's: CREATE USER a IDENTIFIED BY,
// ALTER USER a IDENTIFIED WITH caching_sha2_password BY.
func identifiedBy(before string) bool {
	n := strings.LastIndex(lowerASCII(before), "identified ")
	return n >= 0 && containsAny(lowerASCII(before[:n]), []string{"user ", "role ", "grant "})
}

// slashes is how many backslashes are before s[a].
func slashes(s string, a int) int {
	n := 0
	for n < 8 && n < a && s[a-n-1] == '\\' {
		n++
	}
	return n
}

// argument says a command's argument starts at s[a].
func argument(s string, a int) bool {
	return a == 0 || s[a-1] <= ' ' || strings.IndexByte("\"'`[(", s[a-1]) >= 0 || strings.IndexByte("nrt", s[a-1]) >= 0 && slashes(s, a-1) > 0
}

// shortFlag is the password of the short flag s[a:b], as cmd takes it, or of
// curl's --user.
func shortFlag(s string, a, b int, cmd apartFlag) (v mdValue, quoted, ok bool) {
	at := a + 2
	if b == at || s[a+1] == '-' {
		at = b
		if !cmd.apart || at < len(s) && s[at] == '=' {
			if at == len(s) || s[at] != '"' && s[at] != '\'' || a > 0 && s[a-1] == s[at] {
				return v, false, false // mysql -p asks for it; "-p" is an argument
			}
		} else if to := apartArgument(s, b); to > 0 {
			at = to
		} else if at == len(s) || s[at] <= ' ' {
			return v, false, false
		}
	}
	v.name, v.kind = "password", password
	if v.a, v.b, quoted, ok = apartText(s, at); !ok {
		return v, false, false
	}
	if cmd.after != 0 {
		n := strings.IndexByte(s[v.a:v.b], cmd.after)
		if n < 0 {
			return v, false, false
		}
		v.a += n + 1
		quoted = false // curl -u "$USER:token" and a -u that is something else
	}
	return v, quoted, v.b > v.a
}

// apartArgument is where the argument after the one that ends at s[b] starts, or
// 0: after a space, a line that goes on, or as the next of a list.
func apartArgument(s string, b int) int {
	if to := apartBlank(s, b); to > b {
		return to
	}
	if m := apartItemRe.FindStringIndex(s[b:min(len(s), b+100)]); m != nil {
		return b + m[1]
	}
	return 0
}

// apartBlank is where the spaces at s[i], and the line's end after a
// backslash, end.
func apartBlank(s string, i int) int {
	for from := i; i < len(s) && i-from < 100; {
		switch {
		case s[i] == ' ' || s[i] == '\t':
			i++
		case s[i] == '\\' && i > from:
			to := i
			for to < len(s) && s[to] == '\\' {
				to++
			}
			if rest := s[to:]; strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\r\n") || to-i > 2 && strings.HasPrefix(rest, "n") {
				if i = to + 1; rest[0] == '\r' {
					i++
				}
				continue
			}
			return i
		default:
			return i
		}
	}
	return i
}

// apartText is the text that starts at s[i]: what is in quotes there, or a
// word as a command line has one.
func apartText(s string, i int) (a, b int, quoted, ok bool) {
	q := i
	for q < len(s) && s[q] == '\\' {
		q++
	}
	if q < len(s) && (s[q] == '"' || s[q] == '\'') {
		end, ok := codeText(s, q, q-i)
		return q + 1, end, true, ok
	}
	end := i
	for end < len(s) && end-i <= maxMarked && s[end] > ' ' && strings.IndexByte("|;&<>()\"'`\\", s[end]) < 0 {
		end++
	}
	if end == i || strings.IndexByte("-$[{%", s[i]) >= 0 {
		return i, i, false, false
	}
	return i, i + len(strings.TrimRight(s[i:end], ",.:]}")), false, true
}

// apartFrom is the value of the name s[a:b], in any of the ways that need one.
func apartFrom(s string, a, b int) (v mdValue, quoted, ok bool) {
	run := s[a:b]
	v.name = strings.TrimLeft(run, "-")
	flag := len(v.name) < len(run) && argument(s, a)
	if v.kind = labelKindOf(v.name); v.kind == noLabel {
		if !passFlag(v.name) || !flag && s[b] != ' ' {
			return v, false, false
		}
		v.name, v.kind = "password", password
	} else if strings.EqualFold(v.name, "pass") {
		v.name = "password" // the rules leave a bare pass
	}
	next := s[b:min(len(s), b+1200)]
	if flag {
		if strings.HasPrefix(v.name, "no-") {
			return v, false, false
		}
		at := apartArgument(s, b)
		if at == 0 {
			return v, false, false
		}
		if v.a, v.b, quoted, ok = apartText(s, at); !ok {
			return v, false, false
		}
		if strings.HasPrefix(s[v.a:v.b], "pass:") { // openssl's, as env: and file: are
			v.a += len("pass:")
		}
		return v, quoted, true
	}
	// a word before it says more of what it is: API key, access token
	if v.kind != password && a > 1 && s[a-1] == ' ' {
		if w := bareName(s[max(0, a-40) : a-1]); w != "" && w[0] < 0x80 && labelKindOf(w+" "+run) == oneKey {
			v.name, v.kind = w+"_"+run, oneKey
		}
	}
	low := lowerASCII(run)
	if m := apartAssignRe.FindStringIndex(next[:min(len(next), 24)]); m != nil {
		v.a, v.b, quoted, ok = apartText(s, b+m[1])
		// not in quotes it is a variable's name, but where a name with a value is
		// written so: Make's API_KEY := x, a template's $password := x
		return v, quoted, ok && (quoted || envName(run) || a > 0 && s[a-1] == '$')
	}
	switch c := next[0]; {
	case c == '(':
		at := b + 1
		for at < len(s) && s[at] == ' ' {
			at++
		}
		if getter(low) || strings.Contains(low, "credential") { // a user's name is first
			return v, false, false
		}
		v.a, v.b, quoted, ok = apartText(s, at)
		return v, false, ok && quoted && len(s[v.a:v.b]) >= 6
	case c == '>' || a > 0 && s[a-1] == '=' || a > 1 && (s[a-1] == '"' || s[a-1] == '\'') && (s[a-2] == '=' || s[a-2] == '\\'):
		if m := apartAttrRe.FindStringIndex(next); m != nil {
			v.a, v.b, quoted, ok = apartText(s, b+m[1])
			return v, quoted, ok && quoted
		}
		if v.a, v.b, ok = elementText(s, b, next); ok {
			return v, false, true
		}
	case a > 0 && (s[a-1] == '<' || s[a-1] == ':') && c <= ' ':
		if v.a, v.b, ok = elementText(s, b, next); ok {
			return v, false, true
		}
	}
	if m := apartPairRe.FindStringIndex(next[:min(len(next), 200)]); m != nil && apartNameRe.MatchString(s[max(0, a-40):a]) {
		v.a, v.b, _, ok = apartText(s, b+m[1])
		return v, true, ok
	}
	// a page's tags; a colon before them is part of what is between the two
	if t := strings.TrimLeft(next, " \t:=：&"); strings.HasPrefix(t, "<") {
		m := apartTagsRe.FindStringIndex(next)
		if m == nil {
			return v, false, false
		}
		v.a = b + m[1]
		v.b, ok = tagText(s, v.a)
		return v, false, ok && v.b-v.a >= 6
	}
	if low == "pass" || low == "passes" || low == "keys" || low == "tokens" || low == "passwords" {
		return v, false, false // the second pass is
	}
	return apartSaid(s, a, b, next, v)
}

// getter says a call to name takes what it is to find and no secret:
// getPassword("db1primary").
func getter(name string) bool {
	name = name[strings.LastIndexByte(name, '.')+1:]
	for _, p := range []string{"get", "fetch", "read", "load", "find", "lookup", "delete", "remove", "has", "is", "list", "describe"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// elementText is the text of the element whose tag s[b:] is still in:
// <password>x</password>, <string name="api_key">x</string>.
func elementText(s string, b int, next string) (from, to int, ok bool) {
	n := strings.IndexAny(next[:min(len(next), 200)], "<>\n")
	if n < 0 || next[n] != '>' || n > 0 && next[n-1] == '/' {
		return 0, 0, false
	}
	from = b + n + 1
	to, ok = tagText(s, from)
	return from, to, ok && strings.HasPrefix(s[to:], "</") && to-from >= 6
}

// tagText is where the word at s[i] ends, in a page's text.
func tagText(s string, i int) (end int, ok bool) {
	for end = i; end < len(s) && end-i <= maxMarked && s[end] > ' ' && s[end] != '<' && s[end] != '"'; end++ {
		if s[end] == '\\' && end+1 < len(s) && strings.IndexByte(`nrt"\`, s[end+1]) >= 0 {
			break // of a string with the page in it
		}
	}
	return end, end > i && strings.IndexByte("{[$(", s[i]) < 0
}

// apartSaid is the value after a name in a text, with words between the two or
// nothing but a space.
func apartSaid(s string, a, b int, next string, v mdValue) (_ mdValue, quoted, ok bool) {
	strong := false // only what is no word with a number at its end
	said := true
	if m := apartSaidRe.FindStringSubmatchIndex(next[:min(len(next), 260)]); m != nil {
		v.a, strong = b+m[1], m[2] >= 0 // add a password to server01
	} else if v.a = apartBlank(s, b); v.a == b || v.a == len(s) {
		return userAndPass(s, a, b, next, v)
	} else if t := strings.TrimLeft(s[v.a:min(len(s), v.a+8)], `\`); t != "" && (t[0] == '"' || t[0] == '\'') {
		// PASSWORD 'x', setx DB_PASSWORD "x"
	} else {
		said = false
		line := s[max(0, a-maxLabel):a]
		line = lowerASCII(line[strings.LastIndexByte(line, '\n')+1:])
		if v.kind == anyKey || strings.Contains(line, "#define") {
			return v, false, false // unknown key 9f8e…, #define DB_PASS 1<<3
		}
		// what sets it: ENV DB_PASSWORD x, a .netrc's login a password x
		strong = !envName(v.name) && !strings.Contains(line, "login ") && !strings.Contains(line, "set ")
	}
	// the marks round it
	for said && v.a < len(s) && strings.IndexByte("*_", s[v.a]) >= 0 {
		v.a++
	}
	if v.a == len(s) || strings.IndexByte("-$[{(<%*", s[v.a]) >= 0 || v.kind == anyKey && strings.HasSuffix(lowerASCII(s[max(0, a-7):a]), "public ") {
		return v, false, false
	}
	q := v.a
	for q < len(s)-1 && s[q] == '\\' {
		q++
	}
	if c := s[q]; c == '"' || c == '\'' || c == '`' {
		end, ok := codeText(s, q, q-v.a)
		if !ok {
			return v, false, false
		}
		v.a, v.b = q+1, end
	} else {
		v.b = v.a
		for v.b < len(s) && v.b-v.a <= maxMarked && s[v.b] > ' ' && s[v.b] < 0x7f && strings.IndexByte("\"'`<\\", s[v.b]) < 0 {
			v.b++
		}
		v.b = v.a + len(strings.TrimRight(s[v.a:v.b], ".,;:?)]}*_"))
	}
	w := s[v.a:v.b]
	if len(w) < 6 || apartSizeRe.MatchString(w) || apartMailRe.MatchString(w) || strings.HasSuffix(lowerASCII(w), "password") {
		return v, false, false
	}
	if strong && !scatteredDigits(w) && !drawnLetters(w) && !strings.ContainsAny(w[1:len(w)-1], "!@#$%^&") {
		return v, false, false
	}
	return v, false, true
}

// userAndPass is the password in username/password: admin/hunter2pass9.
func userAndPass(s string, a, b int, next string, v mdValue) (_ mdValue, quoted, ok bool) {
	if v.kind != password || !userPassRe.MatchString(s[max(0, a-24):b]) {
		return v, false, false
	}
	t := strings.TrimLeft(next, " \t")
	c := strings.TrimPrefix(strings.TrimPrefix(t, ":"), "：")
	if len(c) == len(t) {
		return v, false, false
	}
	c = strings.TrimLeft(c, " \t")
	at := b + len(next) - len(c)
	user := at
	for at < len(s) && at-user < 80 && (alnumByte(s[at]) || strings.IndexByte("_.@+-", s[at]) >= 0) {
		at++
	}
	from := at
	for from < len(s) && from-at < 8 && strings.IndexByte(" /:|", s[from]) >= 0 {
		from++
	}
	if at == user || !strings.ContainsAny(s[at:from], "/:|") {
		return v, false, false
	}
	v.a, v.b, _, ok = apartText(s, from)
	return v, false, ok && v.b-v.a >= 6
}
