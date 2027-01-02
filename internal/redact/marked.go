package redact

import (
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A password can start with any character a keyboard has, and many are made
// with a sign first: $k9#mPq2v1, %Tr0ub4dor, *Lk2!pQ9, {k9#mPq2v1. Code, docs
// and configs start what stands in for one with the same signs: $HOME,
// ${DB_PASS}, %USERPROFILE%, %s, {{ x }}, <password>, ****. A value was
// told apart by its first character, so every password that starts with one of
// these went to the vendor as written after password: or token =, and one
// with a $ further on went from the $ (in a picture of an ssh card, all but
// the $ was covered).
//
// It is told apart by all of it instead. A value is left when the whole of
// it is a variable, a template, a format or a value already hidden
// (standsFor); anything else after a secret's name is the secret, its sign
// with it. $Word, letters, digits and _ and nothing more, could be either: it
// is left, as a variable is written far more often than such a password.
//
// The label rules' patterns stay as they are: they end a value at a $ and
// leave one that starts with a sign, and markedSpans reads those values
// and no others. So a text without one is masked as it was.

// markSigns are what a stand-in starts with, and a password can.
const markSigns = "$%*{<[("

// maxMarked is the longest value read here: a password or a crypt hash is a
// few hundred characters at most, and a longer run is data. It also bounds
// what a text of labels in one run (token=$a&token=$a&…) costs.
const maxMarked = 512

// valueByte is true of what a secret's value is written with: secretCh and $.
var valueByte = func() (t [256]bool) {
	for _, c := range []byte(alnum + `_-./+=~!@#%^&*$`) {
		t[c] = true
	}
	return
}()

// labelByte is true of what a field's name is written with.
var labelByte = func() (t [256]bool) {
	for _, c := range []byte(alnum + "_.-") {
		t[c] = true
	}
	return
}()

// markLabels are the names the label rules know in Chinese, Japanese and
// Korean, and the English ones before 为 and ：, each up to where its value
// starts. The ones before = and : are read by markedSpans itself.
var markLabels = []rule{
	{kind: "PASSWORD", re: cjkLabel(cjkPasswordNames), fold: lowerAll(cjkPasswordNames), back: 64, ahead: 40},
	{kind: "SECRET", re: cjkLabel(cjkKeyNames), fold: lowerAll(cjkKeyNames), back: 64, ahead: 40},
	{kind: "SECRET", re: lazyre.New(copulaLabel), fold: cjkCopulas, back: 24, ahead: 40, near: namedBefore},
}

// cjkLabel is cjkNamed up to where the value starts.
func cjkLabel(names []string) *lazyre.RE {
	return lazyre.New(`(?i)(?:` + strings.Join(names, "|") + `)[ \t]*(?:[:：=][ \t]*|[为為是][ \t]*[:：]?[ \t]*|は[ \t]*|는[ \t]*)?(?:\\?["'“「])?`)
}

// copulaLabel is the same for the rule of an English name before 为, 為, 是
// or ：.
var copulaLabel = `(?i)(?:` + secretNames.pattern() + `|pwd|api[ ]key|access[ ]key|secret[ ]key|key|\bpin(?:[ ]?code)?)` + quote +
	`[ \t]*(?:[为為是][ \t]*[:：]?|：)[ \t]*(?:\\?["'“「])?`

// assignFold are what any name markedSpans reads before = or : has in it, in
// lower case.
var assignFold = append(secretNames.fold(), "key")

// markedSpans are the values after a secret's name that start with one of
// markSigns or have a $ in them. lower is lowerASCII(s), or "" where no one
// has needed it yet.
func markedSpans(s string, words *textWords) []span {
	if !strings.ContainsAny(s, markSigns) {
		return nil
	}
	var found []span
	if hasAssign(s) && words.anyFold(assignFold) {
		found = assignedSpans(s)
	}
	for _, l := range markLabels {
		if !words.anyFold(l.fold) {
			continue
		}
		for _, m := range l.matches(s, words.lowered()) {
			a, b, ok := markedValue(s, m[1])
			if !ok || b-a < 4 || nextField(s, a, b) {
				continue
			}
			if v := s[a:b]; l.kind == "PASSWORD" {
				// a word alone after a sign is code's or a sentence's
				ok = strings.ContainsAny(v, digits) || strings.ContainsAny(v[1:], "!@#%^&*~+=$")
			} else {
				ok = letterAndDigit(v) && !pathValue(v) && !versionValue(v) && !timestampValue(v) && !mathValue(v)
			}
			if ok {
				found = append(found, span{a, b, l.kind, ByRule, 0, false, knownByUnknown, ""})
			}
		}
	}
	return found
}

// assignedSpans are markedSpans' after a name and : or =.
func assignedSpans(s string) []span {
	var found []span
	// the run of value characters last looked at: where it ends and its last
	// $, so that a long run with many = in it is read once
	runEnd, runDollar := 0, -1
	for i := 1; i < len(s); i++ {
		if s[i] != ':' && s[i] != '=' {
			continue
		}
		a := i + 1
		for a < len(s) && (s[a] == ' ' || s[a] == '\t') {
			a++
		}
		if a+1 < len(s) && s[a] == '\\' && (s[a+1] == '"' || s[a+1] == '\'') {
			a += 2
		} else if a < len(s) && (s[a] == '"' || s[a] == '\'') {
			a++
		}
		if a >= len(s) {
			break
		}
		if strings.IndexByte(markSigns, s[a]) < 0 {
			if !valueByte[s[a]] {
				continue
			}
			if a >= runEnd {
				for runEnd, runDollar = a, -1; runEnd < len(s) && valueByte[s[runEnd]]; runEnd++ {
					if s[runEnd] == '$' {
						runDollar = runEnd
					}
				}
			}
			if a > runDollar {
				continue // as most are: no sign, nothing to read
			}
		}
		least, at := assignLabel(s, i)
		if least == 0 {
			continue
		}
		from, to, ok := markedValue(s, a)
		if !ok || to-from < least || nextField(s, from, to) {
			continue
		}
		v := s[from:to]
		if letterAndDigit(v) && (least < 16 || scattered(v)) && at(s, from, to) {
			found = append(found, span{from, to, "SECRET", ByRule, 0, false, knownByUnknown, ""})
			i = to - 1
		}
	}
	return found
}

// assignLabel is what the name before the = or : at s[i] asks of its value:
// how long it is at least, and where it can be, as the label rules ask. 0 is
// a name of no secret.
func assignLabel(s string, i int) (least int, at func(s string, a, b int) bool) {
	for i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') {
		i--
	}
	if i > 0 && (s[i-1] == '"' || s[i-1] == '\'') {
		if i--; i > 0 && s[i-1] == '\\' {
			i--
		}
	}
	end := i
	for i > 0 && labelByte[s[i-1]] {
		i--
	}
	name := s[i:end]
	switch {
	case len(name) < 3:
	case len(name) == 3 && strings.EqualFold(name, "key"):
		return 16, fieldAt
	case namesSecret(name):
		return 8, fieldAt
	case strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_PASS"):
		return 8, namedSecretAt
	}
	return 0, nil
}

// namesSecret says a field's name has one of secretNames in it, in any case.
func namesSecret(name string) bool {
	n := lowerASCII(name)
	return strings.Contains(n, "password") || strings.Contains(n, "passwd") || strings.Contains(n, "passphrase") ||
		strings.Contains(n, "secret") || strings.Contains(n, "token") || strings.Contains(n, "credential") || hasPrefixedKey(n)
}

// letterAndDigit is what the rules ask of a value after = or :, so that a
// word or a number is left.
func letterAndDigit(v string) bool {
	return strings.ContainsAny(v, digits) && strings.IndexFunc(v, func(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' }) >= 0
}

// markedValue is the value that starts at s[a], when it is one to mask: it
// starts with one of markSigns or has a $ in it, and doesn't stand for
// something else.
func markedValue(s string, a int) (from, to int, ok bool) {
	if a >= len(s) {
		return 0, 0, false
	}
	b := a
	open := strings.IndexByte("{<[(", s[a]) >= 0
	if open {
		b++
	}
	for b < len(s) && valueByte[s[b]] {
		if b++; b-a > maxMarked {
			return 0, 0, false
		}
	}
	if b == a {
		return 0, 0, false
	}
	whole := false // the value is all that its quotes hold
	switch q := quoted(s, a); {
	case q > 0:
		b, whole = q, true
	case s[a] == '$' && cryptRe.MatchString(s[a:b]):
		// argon2's and scrypt's parameters have commas: m=65536,t=3,p=4
		for b < len(s) && b-a <= maxMarked && (valueByte[s[b]] || s[b] == ',' && b+1 < len(s) && valueByte[s[b+1]]) {
			b++
		}
	case open && b < len(s) && s[b] == closer(s[a]):
		b++ // {k9#mPq2v1}
	}
	if s[a] == '%' && b+1 < len(s) && s[b] == ':' && (s[b+1] == '~' || strings.IndexByte(s[b:b+lineEnd(s[b:])], '%') > 0) {
		return 0, 0, false // %TOKEN2:~0,8% in a batch file
	}
	if i := strings.IndexByte(s[a:b], '&'); i > 0 && inQuery(s, a) {
		b, whole = a+i, false // the next field's: ?access_token=…&$top=10
	}
	if !whole && s[b-1] == '.' {
		b-- // the sentence's
	}
	a, b = unemphasized(s, a, b)
	if b-a < 4 {
		return 0, 0, false
	}
	v := s[a:b]
	if strings.IndexByte(markSigns, v[0]) < 0 && strings.IndexByte(v, '$') < 0 {
		return a, b, secretValue(v) // **hunter2pass9**
	}
	if cryptHash(v) {
		return a, b, true
	}
	if strings.HasSuffix(v, "#{") || strings.HasSuffix(v, "${") {
		return 0, 0, false // "$2a$4$#{"x" * 22}": a string code goes on in
	}
	if standsFor(v) || regexValue(v) || charClassValue(v) || alphabetValue(lettersOf(v)) {
		return 0, 0, false
	}
	if whole {
		return a, b, true
	}
	rest := s[b:]
	if open && s[b-1] != closer(v[0]) {
		// a { with its } further on is code's, a list's or a tag's, and so
		// is one before a plain word: {user1,
		if strings.IndexByte(rest[:lineEnd(rest)], closer(v[0])) >= 0 || !scattered(v) && !strings.ContainsAny(v, "!@#%^&*~$") {
			return 0, 0, false
		}
	}
	if rest == "" {
		return a, b, true
	}
	switch c := rest[0]; c {
	case '(', '[', '{', '<':
		// a call, an index, a ${…} the value goes on with
		return a, b, strings.IndexByte("$#@", v[len(v)-1]) < 0 && strings.ContainsAny(v, "#!@^~")
	case '>':
		return a, b, v[len(v)-1] != '-' && v[len(v)-1] != '=' // $row->id, $x =>
	case ':':
		return a, b, !strings.HasPrefix(rest, "::")
	}
	return a, b, true
}

// inQuery says the value at s[a] is a field's in a URL's query or a form's body:
// ?token=…, &$skiptoken=….
func inQuery(s string, a int) bool {
	if a == 0 || s[a-1] != '=' {
		return false
	}
	i := a - 1
	for i > 0 && a-i < 64 && (labelByte[s[i-1]] || s[i-1] == '$') {
		i--
	}
	return i > 0 && (s[i-1] == '?' || s[i-1] == '&' || s[i-1] == '#')
}

// quoted is where the quoted value that starts at s[a] ends, when s[a-1] is
// its quote and it has no space, line break or escape in it, or 0.
func quoted(s string, a int) int {
	if a == 0 || s[a-1] != '"' && s[a-1] != '\'' {
		return 0
	}
	for b := a; b < len(s) && b-a <= maxMarked; b++ {
		switch c := s[b]; {
		case c == s[a-1]:
			return b
		case c == '\\' && b+1 < len(s) && s[b+1] == s[a-1]:
			return b // a string in JSON text: \"…\"
		case c <= ' ' || c == '\\' || c >= 0x80:
			return 0
		}
	}
	return 0
}

// unemphasized is s[a:b] without the stars Markdown puts around it, or around
// the name before it (**Token:**…, **Token: …**), which are not the value's.
func unemphasized(s string, a, b int) (int, int) {
	n := 0
	for n < 3 && a+n < b && s[a+n] == '*' {
		n++
	}
	if n > 0 && b-a > 2*n && strings.HasSuffix(s[a:b], "***"[:n]) {
		return a + n, b - n
	}
	first, last := strings.HasPrefix(s[a:b], "**"), strings.HasSuffix(s[a:b], "**")
	if !first && !last {
		return a, b
	}
	line := s[max(0, a-maxMarked):a]
	line = line[strings.LastIndexByte(line, '\n')+1:]
	switch {
	case strings.Count(line, "**")%2 == 0:
		return a, b
	case first:
		return a + 2, b
	}
	return a, b - 2
}

// lineEnd is where the line s starts with ends, maxMarked on at most.
func lineEnd(s string) int {
	s = s[:min(len(s), maxMarked)]
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return i
	}
	return len(s)
}

func closer(c byte) byte {
	switch c {
	case '{':
		return '}'
	case '<':
		return '>'
	case '[':
		return ']'
	}
	return ')'
}

// cryptRe is what a password's hash starts with as crypt(3) and what follows
// it write one: $2b$10$…, $6$salt$…, $argon2id$v=19$…, $apr1$…, WordPress's
// $P$B…. It is as good as the password to who can guess at it, so it is a
// secret.
var cryptRe = lazyre.New(`^\$(?:[1-9][a-z]?|y|gy|P|H|S|apr1|md5|sha1|argon2(?:id|i|d)?|scrypt|pbkdf2[a-z0-9-]*|bcrypt[a-z0-9-]*)\$`)

func cryptHash(v string) bool {
	return len(v) >= 24 && v[0] == '$' && cryptRe.MatchString(v) && letterAndDigit(v) && !strings.ContainsAny(v, " \t(){}[]'\"#@!%^&*~")
}

// How surely a piece of a value is a variable, a template or a format.
const (
	noPiece = iota
	soft    // $name beside a separator: a word of a password's after its $ reads the same
	plain   // $DB_HOST, $name/, $row.id, %s, <token>
	sure    // ${…}, $(…), $env:NAME, {{…}}: no one writes a password so
)

// standsFor says v, a whole value, stands for one that isn't in the text:
// a variable, a template, a format, a price, or stars where one was hidden.
//
//	$HOME ${DB_PASS} $(cat f) $1 $env:NAME $HOME/.ssh/id2 $.data.token2 $$NAME
//	%USERPROFILE% %s %02x-%d %(name)s
//	{{ x }} {password} <password> [redacted] **** ****ab12
//	*.example2.com *v1.Secret
//
// Text between such pieces is a template's where it reads as words
// ($HOME/.ssh/id2, %s_token_v2) and a password's where it has a sign no name
// has or letters and digits in no order ($k9#mPq2v1). A $name that isn't
// written as a variable of the environment is no piece beside such text:
// $uper-Man99. In a URL it can be percent-encoded: token=%5BREDACTED%5D.
func standsFor(v string) bool {
	if asWritten(v) {
		return true
	}
	if !encodedRe.MatchString(v) {
		return false
	}
	d, err := url.PathUnescape(v)
	return err == nil && asWritten(d)
}

// asWritten is standsFor for v as it is, not encoded.
func asWritten(v string) bool {
	if v == "" || strings.Trim(v, "*xX.") == "" {
		return true
	}
	if strings.IndexByte(markSigns, v[0]) < 0 && strings.IndexByte(v, '$') < 0 {
		return false
	}
	if v[0] == '$' && word(v[1:]) || v[0] == '*' && starred(v) || price(v) {
		return true
	}
	best := noPiece
	left := make([]byte, 0, 64)
	for i := 0; i < len(v); {
		n, how := piece(v, i)
		if n == 0 {
			left = append(left, v[i])
			i++
			continue
		}
		best = max(best, how)
		left = append(left, ' ')
		i += n
	}
	if best == noPiece || scattered(string(left)) {
		return false
	}
	switch best {
	case sure:
		return true
	case plain:
		return strings.IndexByte(string(left), '$') < 0 && !strings.ContainsAny(string(left), "#!^~*%")
	}
	return strings.Trim(string(left), " -_./:=,&?@+|") == ""
}

// variableLike is standsFor for the value of a field, a header or a URL that is
// masked whatever it looks like: a JSON field called password, a cookie. One
// that starts with a sign was left before; what is data, code or a sentence
// is left still, as {"a": 1}, <b>text</b> and $ npm install are.
func variableLike(v string) bool {
	if v == "" || strings.IndexByte("$%{<[*", v[0]) < 0 {
		return strings.Trim(v, "*xX.") == ""
	}
	if strings.IndexByte("{<[", v[0]) >= 0 && (len(v) > maxMarked || strings.ContainsAny(v, " \t\r\n\"'`:,;=()")) {
		return true
	}
	if len(v) > 4*maxMarked || standsFor(v) {
		return true
	}
	v = strings.TrimSpace(v)
	if i := strings.IndexAny(v, " \t\r\n"); i > 0 {
		// "%.2[1]f miles traveled", "$5 off": a sentence, unless it starts
		// with letters and digits no word or format has
		return !scattered(v[:i]) || standsFor(v[:i])
	}
	return !letterAndDigit(v) && !strings.ContainsAny(v[1:], "!@#^~&")
}

// keyOfCode says v, in a field called key and nothing more, is no secret: code
// calls a pattern, a path and a message's text a key too, so one that starts
// with a sign is asked what the text's rule asks of key: "…".
func keyOfCode(key, v string) bool {
	return len(key) == 3 && strings.IndexByte("$%{<[*", v[0]) >= 0 && (len(v) < 16 || !scattered(v))
}

// headerVariable is variableLike for the rest of a header's line, where a command
// or a program goes on after the value: Bearer $TOKEN", $name=$value; path=/.
func headerVariable(v string) bool {
	if variableLike(v) {
		return true
	}
	if i := strings.IndexAny(v, ";\"'`\\,"); i > 0 {
		v = v[:i]
	}
	v = strings.TrimRight(v, "[()")
	return v != "" && strings.IndexByte("$%{<[*", v[0]) >= 0 && variableLike(v)
}

// notVariableLike is variableLike's opposite, as the rules' ok.
func notVariableLike(v string) bool { return !variableLike(v) }

// word is what a variable's name is written with, and nothing more.
func word(v string) bool {
	for i := 0; i < len(v); i++ {
		if !wordByte(v[i]) {
			return false
		}
	}
	return v != ""
}

// starred is what starts with a star and is no password: one with most of
// it hidden (****ab12), a glob (*.example2.com, **/*.key2), and in code what
// a pointer points to and in YAML what an alias names (*v1.Secret,
// *db_pass_2). One word after the star, *hunter2pass, is a password.
func starred(v string) bool {
	rest := strings.TrimLeft(v, "*")
	stars := len(v) - len(rest)
	if stars >= 3 && len(rest) <= 8 && strings.Trim(rest, tokenCh) == "" {
		return true
	}
	if rest[0] == '.' || rest[0] == '/' || strings.HasPrefix(rest, "://") {
		return !scattered(rest) && !strings.ContainsAny(rest, "#!^~%$")
	}
	return identRe.MatchString(rest) && !scattered(rest) && (strings.ContainsAny(rest, "._") || !strings.ContainsAny(rest, digits))
}

// piece is how long the variable, template or format that starts at v[i] is
// and how surely it is one, or 0.
func piece(v string, i int) (n, how int) {
	rest := v[i:]
	if len(rest) < 2 {
		return 0, noPiece
	}
	switch rest[0] {
	case '$':
		switch c := rest[1]; {
		case c == '{' || c == '(':
			if n := enclosed(rest, 1); n > 0 {
				return n, sure
			}
			if name := rest[2:]; commandRe.MatchString(name) && !scattered(name) {
				return len(rest), plain // $(openssl rand -hex 32), cut at its space
			}
			return 0, noPiece
		case c == '.' || c == '[':
			if m := jsonPathRe.FindString(rest); m != "" && !scattered(m) {
				return len(m), plain
			}
		case c == '$':
			// $$NAME, $$(cmd): a Makefile's and a compose file's
			if len(rest) > 2 && rest[2] != '$' {
				if n, how := piece(v, i+1); n > 0 {
					return n + 1, how
				}
			}
			return 0, noPiece
		case c >= '0' && c <= '9':
			// $1, not $1a
			if len(rest) == 2 || !wordByte(rest[2]) {
				return 2, plain
			}
		}
		if m := scopedVarRe.FindString(rest); m != "" {
			return len(m), sure
		}
		return variable(v, i)
	case '%':
		if m := percentCallRe.FindString(rest); m != "" && (m[len(m)-1] == '%' || !scattered(m)) {
			return len(m), sure
		}
		if m := percentVarRe.FindString(rest); m != "" && !scattered(m) {
			return len(m), plain
		}
		if m := formatRe.FindString(rest); m != "" &&
			(len(rest) == len(m) || rest[len(m)] == '_' || !wordByte(rest[len(m)]) || strings.ContainsAny(m, "*[(}")) {
			return len(m), plain
		}
	case '{':
		if rest[1] == '{' || rest[1] == '%' {
			if n := enclosed(rest, 0); n > 0 {
				return n, sure
			}
			if name := rest[2:]; commandRe.MatchString(name) && !scattered(name) {
				return len(rest), plain // {{SECRET_, cut at a quote
			}
			return 0, noPiece
		}
		return namedIn(rest, "#!@$^~"), plain
	case '<', '[', '(':
		return namedIn(rest, "#!@$^~%&*+"), plain
	}
	return 0, noPiece
}

// variable is piece for a $name at v[i].
func variable(v string, i int) (n, how int) {
	rest := v[i:]
	m := varRe.FindString(rest)
	if m == "" || scattered(m) {
		return 0, noPiece
	}
	if f := accessRe.FindString(rest[len(m):]); f != "" && !scattered(f) {
		return len(m) + len(f), plain
	}
	after := byte(0)
	if len(rest) > len(m) {
		after = rest[len(m)]
	}
	switch {
	case envName(m[1:]), after == '/', i > 0 && v[i-1] == '/':
		return len(m), plain
	case after == '.':
		// $response.token2: a field of a variable. $uper.Man99 is none
		if f := fieldsRe.FindString(rest[len(m):]); f != "" && !scattered(f) && (!strings.ContainsAny(f, digits) || f[1] >= 'a') {
			return len(m) + len(f), plain
		}
	case after == 0 || strings.IndexByte("-_:=,&?@+|", after) >= 0:
		if i == 0 || !alnumByte(v[i-1]) {
			return len(m), soft
		}
	}
	return 0, noPiece
}

var (
	// varRe is a variable's name after its $.
	varRe = lazyre.New(`^\$[A-Za-z_][A-Za-z0-9_]*`)
	// scopedVarRe is PowerShell's: $env:NAME, $script:token.
	scopedVarRe = lazyre.New(`^(?i:\$(?:env|global|script|local|private|using|variable):)[A-Za-z_][A-Za-z0-9_]*`)
	// jsonPathRe is a path into JSON: $.data[0].token2.
	jsonPathRe = lazyre.New(`^\$(?:\.{1,2}[A-Za-z_*][A-Za-z0-9_-]*|\[[^\]\s]*\])+`)
	// fieldsRe are the fields read of a variable: .auth.token2.
	fieldsRe = lazyre.New(`^(?:\.[A-Za-z_][A-Za-z0-9_]*)+`)
	// accessRe is what PHP, Perl, a shell and a template read of a variable
	// or call by it: $row['token2'], $this->token2, $ENV{DB_PASS2},
	// $__file{/run/secrets/db2}, $t(common.password2), $input.params(x2).
	accessRe = lazyre.New(`^(?:(?:\.[A-Za-z_][A-Za-z0-9_]*)*(?:->[A-Za-z_{$][A-Za-z0-9_}$]*|\[(?:'[^'\]]*'|"[^"\]]*"|\$?[A-Za-z0-9_-]+)\]|\([^()\s]*\)|\{[^{}\s]*\}))+`)
	// commandRe is a command's name, or a variable's.
	commandRe = lazyre.New(`^[A-Za-z_./-]+[0-9]*$`)
	// codeRe is a name as code writes it between brackets, with what
	// TypeScript, C and Python put around one: {user2!.token}, [&key2],
	// (uint8_t*).
	codeRe = lazyre.New(`^(?:!{1,2}|[&*])?[A-Za-z_][A-Za-z0-9_]*(?:!?\??\.#?[A-Za-z_][A-Za-z0-9_]*)*(?:!|[*&]{1,2})?$`)
	// encodedRe is a character as a URL encodes it.
	encodedRe = lazyre.New(`%[0-9A-Fa-f]{2}`)
	// percentVarRe is Windows' %NAME% and %NAME:~0,8%, Symfony's
	// %app.token2% and %env(resolve:DB_PASS2)%, three characters at least so
	// that %E5% of a URL's encoding is none, and a batch file's %~dp0.
	percentVarRe = lazyre.New(`^(?:%{1,2}[A-Za-z_][A-Za-z0-9_().:-]{2,}(?::~[0-9,-]*|:[^%\s:=]*=[^%\s]*)?%{1,2}|%~[a-z]*[0-9])`)
	// percentCallRe is what a template makes of what its brackets hold:
	// %b64[user:pass]b64%, or as much of it as is before a space.
	percentCallRe = lazyre.New(`^%[a-z][a-z0-9]*\[(?:[^\]\r\n]*\][a-z0-9]*%|[^\]\s]*$)`)
	// formatRe is one of printf's verbs, strftime's or a template's: %s,
	// %-10s, %02x, %1$s, %[1]s, %.2[1]f, %(name)s, %{name}.
	formatRe = lazyre.New(`^%(?:\{[A-Za-z0-9_.-]+\}|(?:[0-9]+\$|\[[0-9]+\]|\([A-Za-z0-9_.-]+\)|<[A-Za-z0-9_.-]+>)?[-+ #0]*(?:[0-9]+|\*)?(?:\.(?:[0-9]+|(?:\[[0-9]+\])?\*)?)?(?:\[[0-9]+\])?(?:hh?|ll?|[jztLq])?[A-Za-z@%])`)
)

// envName is a variable's name as the environment's are written: DB_HOST,
// HOME, S3_BUCKET; two letters at least, all of them capitals.
func envName(n string) bool {
	letters := 0
	for i := 0; i < len(n); i++ {
		switch c := n[i]; {
		case c >= 'a' && c <= 'z':
			return false
		case c >= 'A' && c <= 'Z':
			letters++
		}
	}
	return letters >= 3 || letters == 2 && len(n) == 2
}

// maxNested is how deep the brackets of a template go: ${A:-${B:-$(c)}}. A
// deeper run of them is data, and reading each from its start would cost its
// length squared.
const maxNested = 8

// enclosed is how long s is from its start to where the bracket at s[i]
// closes, or 0 when it doesn't.
func enclosed(s string, i int) int {
	open, shut := s[i], closer(s[i])
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case open:
			if depth++; depth > maxNested {
				return 0
			}
		case shut:
			if depth--; depth == 0 {
				return j + 1
			}
		}
	}
	return 0
}

// namedIn is how long the <…>, […] or {…} s starts with is, when what it
// holds names or describes a value: a word, words, code. One that holds what
// only a password does, letters, digits and one of signs with no space, is
// none.
func namedIn(s, signs string) int {
	n := enclosed(s, 0)
	if n < 3 {
		return 0
	}
	in := s[1 : n-1]
	if codeRe.MatchString(in) && !scattered(in) || in[0] == '$' && standsFor(in) {
		return n // {token2!}, [&token2], [$token2], {$user2.token}
	}
	if strings.ContainsAny(in, signs) && letterAndDigit(in) && !strings.ContainsAny(in, " \t\r\n\"'`()[]{}<>:,;|=/\\") &&
		!strings.HasSuffix(in, "!r") && !strings.HasSuffix(in, "!s") && !strings.HasSuffix(in, "!a") && !charClassValue(s[:n]) {
		return 0
	}
	return n
}

// scattered says a run of letters and digits in v is random and no word: it
// goes from letters to digits and back, as mPq2v1 and 9f8e7d do, and what is
// between the numbers is no word (v1beta1, oauth2token2), or its letters were
// drawn (drawn.go).
func scattered(v string) bool {
	for i := 0; i < len(v); {
		if !alnumByte(v[i]) {
			i++
			continue
		}
		turns, odd, start := 0, false, i
		for i < len(v) && alnumByte(v[i]) {
			j := i
			digit := v[i] <= '9'
			for j < len(v) && alnumByte(v[j]) && (v[j] <= '9') == digit {
				j++
			}
			if w := v[i:j]; !digit && w != "v" && w != "x" && (len(w) < 3 || !strings.ContainsAny(w, "aeiouyAEIOUY")) {
				odd = true
			}
			turns++
			i = j
		}
		if turns >= 4 && odd || drawnLetters(v[start:i]) {
			return true
		}
	}
	return false
}

// priceRe is a price, or prices: $20, $1,299.00, US$3.00, $0.25/1M, $3-$15,
// $1.50/MTok, $200K.
var priceRe = lazyre.New(`^(?:[-+~<>=]*[A-Z]{0,3}\$[0-9][0-9,.]*(?:[KMBTkmbt]|bn|mm|USD|usd)?\+?(?:/[0-9]*[A-Za-z]{0,12})*[-/~|:+]*)+[.,;:!?)*%]*$`)

func price(v string) bool {
	return strings.IndexByte(v, '$') >= 0 && priceRe.MatchString(v)
}

// regexValue says v is a piece of a regular expression, whose $ is its end:
// .*$/token=x1/, ^sk-.+$.
func regexValue(v string) bool {
	return strings.Contains(v, "$/") || strings.Contains(v, ".*") || strings.Contains(v, ".+") || v[0] == '^' && v[len(v)-1] == '$'
}

// lettersOf is v without what is no letter or digit, for alphabetValue: a
// generator's ABC…xyz0123456789!@#$%.
func lettersOf(v string) string {
	if len(v) < 26 {
		return v
	}
	b := make([]byte, 0, len(v))
	for i := 0; i < len(v); i++ {
		if alnumByte(v[i]) {
			b = append(b, v[i])
		}
	}
	return string(b)
}
