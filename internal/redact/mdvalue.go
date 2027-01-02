package redact

import (
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// Markdown has two more ways to write a name and its value than a colon
// between them: the value as code, password: `hunter2pass9`, and the two in a
// table's cells, | 密码 | hunter2pass9 |, or in a column under its name. The
// label rules know neither a backtick nor a bar, so the password went to the
// vendor as written.
//
// Each such value is judged as it is in quotes after the same label, in a text
// of just the two (judged), and is masked whole: where it ends is known. The
// backticks and the bars stay round the placeholder. But they are also where
// documentation names things, so a value that is a name there is left (docName),
// and one in a cell has to look like a secret by itself (cellSecret).

// mdValue is a value, s[a:b], and the label it belongs to with what is between
// the two.
type mdValue struct {
	name, sep string
	a, b      int
	kind      labelKind
}

// judgedAs is a password without what ends one for the rules, which look for
// the end by it: here the end is known.
var judgedAs = strings.NewReplacer(",", "!", ";", "!", "(", "!", ")", "!", "`", "!")

// judged are those of vs that the rules find after their label. Many are read
// at once: the rules are run on some 16 KB, and not on each value.
func judged(s string, vs []mdValue) []span {
	var found []span
	for len(vs) > 0 {
		var text strings.Builder
		var at []int
		for len(at) < len(vs) && text.Len() < 16<<10 {
			v := vs[len(at)]
			text.WriteString(v.name + v.sep + ` "`)
			at = append(at, text.Len())
			word := s[v.a:v.b]
			if v.kind == password {
				word = judgedAs.Replace(word)
			}
			text.WriteString(word + "\"\n")
		}
		got := make([]bool, len(at))
		for _, f := range asNamed(text.String()) {
			if i, ok := slices.BinarySearch(at, f.start); ok && !got[i] {
				got[i] = true
				f.start, f.end = vs[i].a, vs[i].b
				found = append(found, f)
			}
		}
		vs = vs[len(at):]
	}
	return found
}

// asNamed are what the rules find after a label in text (labelled). An id's
// digits that are a credential there (API key: `9f8e…`) get their label's kind:
// noIDs drops ids next, and reads the text itself, where a backtick or a bar
// hides the label from it.
func asNamed(text string) []span {
	found := labelled(text)
	for i, f := range found {
		if f.kind != "SECRET" {
			continue
		}
		if _, _, ok := idAround(text, f.start, f.end); !ok || !credentialField(text, f.start) {
			continue
		}
		found[i].kind = "API_KEY"
		if words := fieldWords(text, f.start); len(words) > 0 {
			switch labelKindOf(words[len(words)-1]) {
			case password:
				found[i].kind = "PASSWORD"
			case anyToken:
				found[i].kind = "TOKEN"
			}
		}
	}
	return found
}

// labelKind is what a label promises of its value.
type labelKind int

const (
	noLabel  labelKind = iota
	anyKey             // key, secret, 密钥: code calls a name so too
	anyToken           // token, 令牌: and a design's colours, and what a model reads
	oneKey             // API key, client secret, access token
	password           // password, 密码: any word can be one
)

// the labels in Chinese, Japanese and Korean, by kind
var (
	passLabelRe  = lazyre.New(`(?:` + strings.Join(lowerAll(cjkPasswordNames), "|") + `)s?$`)
	keyLabelRe   = lazyre.New(`(?:api[ ]?(?:密钥|密鑰|秘钥|秘鑰|金钥|金鑰|キー|키)|アクセスキー|访问令牌|存取權杖|アクセストークン)s?$`)
	tokenLabelRe = lazyre.New(`(?:令牌|权杖|權杖|トークン|토큰)s?$`)
	bareLabelRe  = lazyre.New(`(?:` + strings.Join(lowerAll(cjkKeyNames), "|") + `)s?$`)
)

// what a key, a secret or a token is one of when it follows: API key
var (
	keyOwners    = []string{"api", "access", "secret", "account", "master", "license", "auth", "signing", "encryption", "instrumentation", "subscription"}
	secretOwners = []string{"client", "app", "api", "shared", "webhook", "jwt", "auth", "consumer"}
	tokenOwners  = []string{"access", "api", "auth", "bearer", "bot", "refresh"}
)

// labelKindOf is the kind of the label that name ends in, in the singular or
// with an s. Its last letter says which label it can be.
func labelKindOf(name string) labelKind {
	cut := max(0, len(name)-48)
	for cut < len(name) && !utf8.RuneStart(name[cut]) {
		cut++
	}
	name = lowerASCII(name[cut:])
	one := strings.TrimSuffix(name, "s")
	if one == "" {
		return noLabel
	}
	owned := func(word string, by []string, alone labelKind) labelKind {
		of, ok := strings.CutSuffix(one, word)
		if !ok {
			return noLabel
		}
		if n := len(of); n > 0 && strings.IndexByte("-_ ", of[n-1]) >= 0 {
			of = of[:n-1]
		}
		if slices.ContainsFunc(by, func(x string) bool { return strings.HasSuffix(of, x) }) {
			return oneKey
		}
		return alone
	}
	switch c := one[len(one)-1]; {
	case c == 'd' && (strings.HasSuffix(one, "password") || strings.HasSuffix(one, "passwd") || strings.HasSuffix(one, "pwd")),
		c == 'e' && (strings.HasSuffix(one, "passphrase") || strings.HasSuffix(one, "passcode")),
		c == 's' && (endsInPass(name) || endsInPass(one)):
		return password
	case c == 'y':
		return owned("key", keyOwners, anyKey)
	case c == 't':
		return owned("secret", secretOwners, anyKey)
	case c == 'n':
		return owned("token", tokenOwners, anyToken)
	case c == 'l' && strings.HasSuffix(one, "credential"):
		return oneKey
	case c < utf8.RuneSelf:
		return noLabel
	case passLabelRe.MatchString(name):
		return password
	case keyLabelRe.MatchString(name):
		return oneKey
	case tokenLabelRe.MatchString(name):
		return anyToken
	case bareLabelRe.MatchString(name):
		return anyKey
	}
	return noLabel
}

// endsInPass is whether name, in lower case, ends in the word pass: not
// bypass.
func endsInPass(name string) bool {
	before, ok := strings.CutSuffix(name, "pass")
	return ok && (before == "" || before[len(before)-1] < 'a' || before[len(before)-1] > 'z')
}

// labelLast are the last letters of the labels that are not English.
var labelLast = sync.OnceValue(func() string {
	var last []rune
	for _, name := range cjkLabels() {
		if r, _ := utf8.DecodeLastRuneInString(name); !slices.Contains(last, r) {
			last = append(last, r)
		}
	}
	return string(last)
})

// endsInLabel says s can end in a label: labelKindOf and copulaRe find none
// at the end of any other. It is asked first, of every piece of code and every
// cell in a text, and most follow or are no label.
func endsInLabel(s string) bool {
	if s != "" && s[len(s)-1]|0x20 == 's' && endsInOne(s[:len(s)-1]) {
		return true
	}
	return endsInOne(s)
}

// endsInOne says s ends in an English label, in what stands between one and
// its value (copulaRe), or in the last letter of another label.
func endsInOne(s string) bool {
	if s == "" {
		return false
	}
	c := s[len(s)-1]
	if c >= 0x80 {
		r, _ := utf8.DecodeLastRuneInString(s)
		return strings.ContainsRune(labelLast(), r)
	}
	if len(s) < 3 {
		return false
	}
	ends := func(w string) bool { return len(s) >= len(w) && strings.EqualFold(s[len(s)-len(w):], w) }
	// by their last two letters, which most of a text's words haven't
	switch uint16(s[len(s)-2])<<8 | uint16(c) | 0x2020 {
	case 'e'<<8 | 'y':
		return ends("key")
	case 'e'<<8 | 'n':
		return ends("token")
	case 'r'<<8 | 'd':
		return ends("password")
	case 'e'<<8 | 't':
		return ends("secret")
	case 's'<<8 | 's':
		return ends("pass")
	case 'w'<<8 | 'd':
		return ends("passwd") || ends("pwd")
	case 's'<<8 | 'e':
		return ends("passphrase")
	case 'd'<<8 | 'e':
		return ends("passcode")
	case 'a'<<8 | 'l':
		return ends("credential")
	case 'i'<<8 | 's':
		return ends(" is")
	case 't'<<8 | 'o':
		return ends(" to")
	case 'a'<<8 | 's':
		return ends(" was") || ends(" as")
	case 'o'<<8 | 'f':
		return ends(" of")
	}
	return false
}

// docWord says w is what documentation has where a value would be: its type,
// whether it is needed, the field's own name.
func docWord(w string) bool {
	switch w {
	case "string", "text", "char", "varchar", "bytes", "byte", "number", "integer", "boolean", "bool", "object", "array", "file", "input", "float",
		"double", "required", "optional", "none", "null", "undefined", "true", "false", "empty", "hidden", "masked", "redacted", "encrypted", "plaintext",
		"password", "passwords", "passwd", "passphrase", "pass":
		return true
	}
	return false
}

// docKeyWord is docWord for more words, after a label that is no password's:
// 令牌 `bearer`, 密钥 `secret`.
func docKeyWord(w string) bool {
	switch w {
	case "token", "secret", "secrets", "credential", "credentials", "apikey", "username", "user", "bearer", "basic", "default", "random", "value",
		"bcrypt", "scrypt", "hash", "digest":
		return true
	}
	return false
}

var (
	// docTypeRe is a type, an algorithm or a protocol by its name and size:
	// varchar64, base64, aes-256-gcm, ed25519, oauth2; or keys to press:
	// Ctrl+F5.
	docTypeRe = lazyre.New(`(?i)^(?:u?int|float|double|decimal|n?(?:var)?char|bytes?|base|sha|md|utf|uuid|aes|rsa|ecdsa|ecdh|ed|hs|rs|es|ps|iso|rfc|http|` +
		`oauth|saml|totp|hotp|argon|blake|curve|secp|hmac|pbkdf|pkcs)[-_]?(?:\d{1,4}|25519)[a-z]{0,3}\d{0,2}(?:[-_/.][a-z0-9]{1,8})*$|` +
		`^(?:ctrl|cmd|command|alt|shift|meta|option|super|win)[-+]`)
	docCallRe = lazyre.New(`^[A-Za-z_$][A-Za-z0-9_$.:]*\((?:[^)]*|.*\)(?:[.\[].*)?)$`)
	docTmplRe = lazyre.New(`\$\{.*\}|\{\{|\}\}|\$\(.+\)|^<.*>$|^\[.*\]$`)
	docYourRe = lazyre.New(`(?i)^(?:your|the|my)[-_]?(?:own|new|api|db|secret|access|super|strong)?[-_]?(?:pass|pwd|key|token|secret|cred)[a-z]*$`)
	// docPathRe is names joined by / . :: @@ or --: a path, a package, a
	// setting (dubbo.config.mode).
	docPathRe = lazyre.New(`^[A-Za-z_@~.][A-Za-z0-9_@~-]*(?:(?:[./]|::|@@|--)[A-Za-z_][A-Za-z0-9_-]*)+$`)
	// docRouteRe is a route: /login, /auth/v1/token, /users/{id}/password.
	docRouteRe = lazyre.New(`^(?:/[:{]?[A-Za-z][A-Za-z0-9_-]*\}?)+/?$`)
	docNumRe   = lazyre.New(`(?i)^(?:key|token|secret|cred|credential)s?[-_]?\d{1,2}$`)
)

// keptIn says ext is the extension of a file a secret is kept in that
// sourceExt has not.
func keptIn(ext string) bool {
	switch ext {
	case "txt", "key", "pem", "crt", "cer", "csr", "der", "pfx", "jks", "env", "conf", "cfg", "ini", "log", "lock", "properties", "pub", "gpg", "asc",
		"csv", "bak", "tpl", "tmpl", "service", "plist", "bat", "exe":
		return true
	}
	return false
}

// docName says v, as code or in a cell after a label of this kind, is a name
// or a word documentation has there and no value.
func docName(kind labelKind, v string) bool {
	digit := strings.ContainsAny(v, digits)
	low := lowerASCII(v)
	if docWord(low) || kind != password && docKeyWord(low) {
		return true
	}
	if strings.ContainsAny(v, "$({<[") && (docCallRe.MatchString(v) || docTmplRe.MatchString(v)) ||
		digit && (lengthRe.MatchString(v) || !scattered(v) && docTypeRe.MatchString(v)) ||
		(low[0] == 'y' || low[0] == 't' || low[0] == 'm' && kind != password) && docYourRe.MatchString(v) {
		return true
	}
	if strings.ContainsAny(v, "/.") {
		if pathValue(v) || v[0] == '/' && (!digit || strings.Count(v, "/") > 1) && docRouteRe.MatchString(v) && !scattered(v) {
			return true
		}
		if i := strings.LastIndexByte(v, '.'); i > 0 && len(v)-i > 2 && (sourceExt()[v[i+1:]] || keptIn(v[i+1:])) {
			return true
		}
		if a, b, ok := strings.Cut(v, "/"); ok && a == b {
			return true // the user and the password are one (nacos/nacos), as in hiddenInURL
		}
	}
	if numberedName(v) || namesASecret(strings.TrimRight(v, digits)) {
		return true
	}
	if strings.ContainsAny(v, "-_.") {
		words := strings.FieldsFunc(low, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
		if n := len(words); n >= 3 && (secretWords[words[n-1]] || words[n-1] == "id" && secretWords[words[n-2]]) {
			return true // prod-db1-password, svc_password_id
		} else if n >= 3 && word(v) && envName(v) && !scattered(v) {
			return true
		}
	}
	if kind == password {
		return strings.Count(v, ".") > 1 && docPathRe.MatchString(v) && !scattered(v)
	}
	if !digit && !mixedCase(v) && !drawnLetters(v) || docNumRe.MatchString(v) {
		return true
	}
	if scattered(v) {
		return false
	}
	if n := digitsIn(v); n == 1 && v[len(v)-1] <= '9' {
		return true // gmailOAuth2
	}
	return docPathRe.MatchString(v) || digitsIn(v) < 4 && hostNameRe.MatchString(v) || modelName(v) ||
		(kind != oneKey || digitsIn(v) <= 2) && codeName(v) || kind != oneKey && snakeWord(v)
}

// mixedCase says v's capitals are a random run's and not its words' starts.
func mixedCase(v string) bool {
	up := 0
	for i := 0; i < len(v); i++ {
		if v[i] >= 'A' && v[i] <= 'Z' {
			up++
		}
	}
	return 4*up > len(v) && !envName(v)
}

func digitsIn(v string) (n int) {
	for i := 0; i < len(v); i++ {
		if v[i] >= '0' && v[i] <= '9' {
			n++
		}
	}
	return n
}

// oneWord says v can be a secret by its shape: one word, no longer than the
// rules look.
func oneWord(v string) bool {
	return len(v) >= 4 && len(v) <= maxMarked && strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r >= 0x7f }) < 0
}

// codeSpans are the values in backticks right after their label:
// password: `x`, **密码**：`x`, `api_key` = `x`, the password is `x`.
func codeSpans(s string) []span {
	if strings.IndexByte(s, '`') < 0 {
		return nil
	}
	var vs []mdValue
	for i := 0; i < len(s); {
		n := strings.IndexByte(s[i:], '`')
		if n < 0 {
			break
		}
		open, from, to, end := codeAt(s, i+n)
		if i = end; to < 0 {
			continue
		}
		v := mdValue{a: from, b: to}
		if v.kind, v.name, v.sep = labelBefore(s, open); v.kind == noLabel {
			continue
		}
		if userPassRe.MatchString(v.name) {
			// 账号密码：`admin` / `hunter2pass9`: the second is the password
			j := end
			for j < len(s) && strings.IndexByte(" /,&+", s[j]) >= 0 {
				j++
			}
			if j > end && j < len(s) && s[j] == '`' {
				if _, a, b, e := codeAt(s, j); b >= 0 {
					if s[a:b] == s[from:to] {
						i = e
						continue // admin / admin
					}
					v.a, v.b, i = a, b, e
				}
			}
		}
		if v.b-v.a > 2 && (s[v.a] == '"' || s[v.a] == '\'') && s[v.b-1] == s[v.a] {
			v.a, v.b = v.a+1, v.b-1
		}
		word := s[v.a:v.b]
		if !oneWord(word) || docName(v.kind, word) || v.sep == "" && v.kind != password && !scattered(word) || writtenBefore(s, open, word) {
			continue
		}
		if v.sep == "" {
			v.sep = ":"
		}
		vs = append(vs, v)
	}
	return judged(s, vs)
}

// codeAt is the code that starts at the backtick s[open]: s[from:to], and end
// after what closes it. to is -1 when nothing on the line does, and end is
// where to go on.
func codeAt(s string, open int) (at, from, to, end int) {
	from = open
	for from < len(s) && s[from] == '`' {
		from++
	}
	space, escaped := false, false
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '\n', '\r':
			return open, from, -1, i
		case ' ':
			space = true
		case '\\':
			// a line's end in JSON in the text; not C:\new
			escaped = escaped || i+1 < len(s) && s[i+1] == 'n'
		case '`':
			j := i
			for j < len(s) && s[j] == '`' {
				j++
			}
			if escaped && space {
				return open, from, -1, i // it opens one on another line
			}
			if j-i == from-open {
				return open, from, i, j
			}
			i = j - 1
		}
	}
	return open, from, -1, len(s)
}

// writtenBefore says the lower-case word v is also as code on the line before
// s[at]: the user and the password are one (用户名 `nacos`，密码 `nacos`), and
// hiding it hides nothing, while the word is masked wherever it is next
// (hiddenInURL).
func writtenBefore(s string, at int, v string) bool {
	if strings.IndexFunc(v, func(r rune) bool { return !(r >= 'a' && r <= 'z') }) >= 0 {
		return false
	}
	before := s[max(0, at-maxLabel):at]
	return strings.Contains(before[strings.LastIndexAny(before, "\r\n")+1:], "`"+v+"`")
}

var (
	// copulaRe is an English label with what stands between it and its value:
	// the password is `x`, set the **password** to `x`, with password `x`.
	copulaRe = lazyre.New(`(?i)(?:password|passwd|passphrase|passcode|pwd|api[ _-]?key|(?:access|secret|account)[ _-]?key|token)(?:[*_]{0,3}[ ](?:is|was|to|as|of|set[ ]to|is[ ]set[ ]to))?$`)
	// userPassRe is a label for the user and the password both.
	userPassRe = lazyre.New(`(?i)(?:账号|帐号|账户|帐户|帳號|帳戶|用户名?|用戶名?|使用者|アカウント|ユーザー名?|ID|user(?:[ _-]?name)?|login|account)[ \t]*(?:/|&|\+|、|和|与|與|及|と|and)?[ \t]*(?:` +
		`password|passwd|pwd|` + strings.Join(cjkPasswordNames, "|") + `)$`)
)

// labelBefore is the label that ends right before s[a], its kind and what is
// between it and the value, with the marks and backticks round it left out.
// sep is empty when nothing but a word is there (the token is `x`).
func labelBefore(s string, a int) (kind labelKind, name, sep string) {
	from := max(0, a-maxLabel)
	for from < a && !utf8.RuneStart(s[from]) {
		from++
	}
	head := s[from:a]
	if !endsInLabel(strings.TrimRight(head, labelJoints+"`")) {
		return noLabel, "", ""
	}
	head = head[strings.LastIndexAny(head, "\r\n")+1:]
	name = strings.TrimRight(head, labelJoints+"`")
	joint := head[len(name):]
	name = name[strings.LastIndexByte(name, '`')+1:]
	if !containsAny(lowerASCII(name), labelWords()) {
		return noLabel, "", ""
	}
	if m := copulaRe.FindString(name); m != "" {
		i := strings.IndexByte(m, ' ')
		for i >= 0 && strings.HasPrefix(lowerASCII(m[i:]), " key") { // api key is
			n := strings.IndexByte(m[i+1:], ' ')
			if n < 0 {
				i = -1
				break
			}
			i += 1 + n
		}
		if i >= 0 {
			name = strings.TrimRight(name[:len(name)-len(m)+i], "*_")
		}
	}
	if kind = labelKindOf(name); kind == noLabel {
		// a label the rules know and this file has no kind for: pin 是 `x`
		return noLabel, "", ""
	}
	sep = strings.Map(func(r rune) rune {
		if strings.ContainsRune(labelSeps, r) {
			return r
		}
		return -1
	}, joint)
	if sep == "" && endsWithAny(name, cjkLabels()) {
		sep = "："
	}
	if sep == "" && !copulaRe.MatchString(name) || !strings.ContainsAny(joint, labelSeps) && strings.IndexByte(joint, '`') >= 0 {
		return noLabel, "", "" // the `password` `new` fields
	}
	return kind, name, sep
}

func endsWithAny(s string, subs []string) bool {
	low := lowerASCII(s)
	return slices.ContainsFunc(subs, func(x string) bool { return strings.HasSuffix(low, x) })
}

// cell is a table's cell, s[a:b], with no spaces round it.
type cell struct{ a, b int }

// trimmed is s[a:b] without the spaces round it.
func trimmed(s string, a, b int) cell {
	for a < b && (s[a] == ' ' || s[a] == '\t') {
		a++
	}
	for b > a && (s[b-1] == ' ' || s[b-1] == '\t') {
		b--
	}
	return cell{a, b}
}

// tableRow adds the cells of the line s[a:b] to out, and says whether a bar
// starts and ends the line, as Markdown's tables are mostly written.
func tableRow(s string, a, b int, out []cell) (_ []cell, barred bool) {
	l := trimmed(s, a, b)
	for l.a < l.b && s[l.a] == '>' { // in a quote
		l = trimmed(s, l.a+1, l.b)
	}
	// a table in a string of JSON has the string's quotes round it
	if i := strings.IndexByte(s[l.a:l.b], '|'); i > 0 && s[l.a+i-1] == '"' {
		l.a += i
	}
	if i := strings.LastIndexByte(s[l.a:l.b], '|'); i >= 0 && strings.HasPrefix(strings.TrimLeft(s[l.a+i+1:l.b], `\`), `"`) {
		l.b = l.a + i + 1
	}
	from, bars := l.a, 0
	for i := l.a; i < l.b; i++ {
		switch s[i] {
		case '\\':
			i++
		case '|':
			if bars++; i > l.a {
				out = append(out, trimmed(s, from, i))
			}
			from = i + 1
		}
	}
	if from < l.b {
		out = append(out, trimmed(s, from, l.b))
	}
	return out, bars >= 3 && s[l.a] == '|' && from == l.b
}

// tableRule says line is what stands between a table's header and its rows:
// |---|:-:|, ---|---, and a terminal's +-----+-----+.
func tableRule(line string) bool {
	return strings.TrimLeft(line, " \t|:+->") == "" && strings.IndexByte(line, '-') >= 0 && strings.ContainsAny(line, "|+")
}

// tableInJSON says a line has a table with its line ends written out, as one
// in a string of JSON has: \n beside a bar, or before a header's rule.
var tableInJSON = lazyre.New(`\\n[ \t>]*(?:\||[:+]*--)|\|[ \t]*\\+(?:r\\+)?n`)

// tableLines calls each with the lines of s, s[a:b]. One that has a table in
// JSON is as many as it has there.
func tableLines(s string, each func(a, b int)) {
	for a := 0; a < len(s); {
		end, next := len(s), len(s)
		if n := strings.IndexByte(s[a:], '\n'); n >= 0 {
			end, next = a+n, a+n+1
		}
		line := s[a:end]
		if strings.IndexByte(line, '|') >= 0 && strings.Contains(line, `\n`) && tableInJSON.MatchString(line) {
			for {
				n := strings.Index(line, `\n`)
				if n < 0 {
					break
				}
				to := strings.TrimRight(line[:n], `\`)
				to = strings.TrimRight(strings.TrimSuffix(to, `\r`), `\`)
				each(a, a+len(to))
				a += n + 2
				line = line[n+2:]
			}
		}
		each(a, a+len(strings.TrimRight(line, "\r")))
		a = next
	}
}

// cellSpans are the values in the cell after their label's in a table's row,
// and in the column under it.
func cellSpans(s string) []span {
	if strings.IndexByte(s, '|') < 0 {
		return nil
	}
	var vs []mdValue
	take := func(kind labelKind, name string, both bool, c cell) {
		a, b := cellValue(s, c, both)
		if v := s[a:b]; oneWord(v) && cellSecret(kind, v) && !docName(kind, v) {
			vs = append(vs, mdValue{name, ":", a, b, kind})
		}
	}
	type label struct {
		col  int
		kind labelKind
		name string
		both bool // the user's name and the password
	}
	labels := func(row []cell) (out []label) {
		for i, c := range row {
			if kind, name, both := cellLabel(s[c.a:c.b], i == 0); kind != noLabel {
				out = append(out, label{i, kind, name, both})
			}
		}
		return out
	}
	rows := func(row []cell) {
		for _, l := range labels(row) {
			if l.col+1 < len(row) {
				take(l.kind, l.name, l.both, row[l.col+1])
			}
		}
	}
	var row, before []cell // before: the row that may be a table's header
	var under []label      // the header's
	inTable, had := false, false
	tableLines(s, func(a, b int) {
		line := s[a:b]
		if tableRule(line) {
			if had && !inTable {
				inTable, under = true, labels(before)
				rows(before)
			}
			had = false
			return
		}
		if strings.IndexByte(line, '|') < 0 {
			inTable, had, under = false, false, nil
			return
		}
		var barred bool
		row, barred = tableRow(s, a, b, row[:0])
		if !inTable {
			if barred {
				rows(row)
			}
			had = true
			row, before = before, row
			return
		}
		rows(row)
		for _, l := range under {
			if l.col >= len(row) {
				break // nor has the row the columns after: a header of 100,000 isn't gone through for each row of one
			}
			if !strings.EqualFold(l.name, "key") && !strings.EqualFold(l.name, "keys") {
				take(l.kind, l.name, l.both, row[l.col])
			}
		}
	})
	return judged(s, vs)
}

// cellValue is the value in a cell: what is in backticks at its start, or all
// of it without the marks round it and a note after it (hunter2pass9（请修改）).
func cellValue(s string, c cell, both bool) (a, b int) {
	a, b = c.a, c.b
	for b-a > 2 && strings.IndexByte("*_", s[a]) >= 0 && s[b-1] == s[a] {
		a, b = a+1, b-1
	}
	if both { // admin / hunter2pass9
		if i := strings.LastIndex(s[a:b], " / "); i >= 0 {
			a += i + 3
		}
	}
	v := s[a:b]
	if n := len(v) - len(strings.TrimLeft(v, "`")); n > 0 {
		if m := strings.Index(v[n:], v[:n]); m >= 0 {
			return a + n, a + n + m
		}
		return a, a
	}
	for _, note := range []string{"（", " (", "<br"} {
		if i := strings.Index(v, note); i > 0 {
			v = strings.TrimRight(v[:i], " ")
		}
	}
	return a, a + len(v)
}

// cellSecret says v looks like a secret by itself, as it has to in a cell,
// where any word may stand.
func cellSecret(kind labelKind, v string) bool {
	n := digitsIn(v)
	switch {
	case kind == password:
		if n == len(v) {
			return n >= 6
		}
		i := strings.IndexAny(v, "!@#$%^&")
		return n > 0 || drawnLetters(v) || len(v) >= 6 && i > 0 && i < len(v)-1 && alnumByte(v[i-1]) && alnumByte(v[i+1])
	case n == 0:
		return drawnLetters(v)
	case n == len(v):
		return false
	case kind == oneKey:
		return len(v) >= 8
	case kind == anyToken:
		return len(v) >= 10 && (n >= 4 || scattered(v))
	}
	return len(v) >= 12 && scattered(v)
}

// cellLabel is the label a cell is: a few words that end in one. A name with
// hyphens is one in a row's first cell only: gmail-app-password is an
// article's in a list of them.
func cellLabel(v string, first bool) (kind labelKind, name string, both bool) {
	const marks = "*_`~ \t:："
	if len(v) < 3 || len(v) > 80 {
		return noLabel, "", false
	}
	if t := strings.TrimRight(v, marks); !endsInLabel(t) && !strings.HasSuffix(t, ")") && !strings.HasSuffix(t, "）") || !containsAny(lowerASCII(v), labelWords()) {
		return noLabel, "", false
	}
	v = strings.Trim(v, marks)
	if i := strings.LastIndexAny(v, "(（"); i > 0 && (strings.HasSuffix(v, ")") || strings.HasSuffix(v, "）")) {
		v = strings.TrimRight(v[:i], marks) // 密码（默认）
	}
	// four words at most: Read SignalR Service Access Keys is what a role does
	if strings.ContainsAny(v, ",;!?=\"'<>()") || strings.Count(v, " ") > 3 || !first && strings.IndexByte(v, '-') >= 0 && strings.IndexByte(v, ' ') < 0 {
		return noLabel, "", false
	}
	kind = labelKindOf(v)
	// as a field's name, whose words say what its value is: next_page_token
	return kind, strings.ReplaceAll(v, " ", "_"), kind == password && userPassRe.MatchString(v)
}
