package redact

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// The SECRET rule for password = … asks a value of eight characters, letters
// and digits both, since it reads tokens and keys by the same pattern, where a
// number is a count and a word is code. A password is often neither: 123456,
// 1234!@#$, hunter2, Summer-Rain!. And it is called pwd or passcode as often:
// Server=db;Uid=sa;Pwd=… in a connection string, db_pass in lower case. All of
// these went to the vendor as written, next to a name that says what they are.
//
// This rule reads a field whose name ends in a word for a password and for
// nothing else. What is there and is none is left: a path (PWD=/srv/app), a
// date, a count (password: 300000 ms), a variable, a name in code, a label
// ("password": "Passwort*"). A word of letters alone is left to the local
// model, as password = Moonlight always was.

// passwordField is the rule.
var passwordField = rule{kind: "SECRET", re: lazyre.New(`(?i)[A-Za-z0-9_.-]*(?:password|passwd|passphrase|passcode|pwd|pass)[0-9]?` + quote + `[ \t]*[:=][ \t]*` + quote +
	`(` + secretCh + `{5,}[A-Za-z0-9_\-/+=~!@#%^&*])`),
	fold: []string{"pass", "pwd"}, spots: fieldSpots(6, passwordNamed), ok: notAVariable, at: passwordFieldAt, field: true}

// passName is what a field's name says of its value.
type passName int

const (
	noPassword passName = iota
	barePass            // pass: a test's result and a renderer's step are called so too
	anyPassword
)

// passOwners are what pass follows in a password's name: db_pass, smtpPass. A
// render_pass and a firstPass are none.
var passOwners = []string{"db", "user", "usr", "smtp", "mail", "email", "imap", "root", "admin", "sql", "mysql", "pg", "postgres", "redis", "mongo",
	"ftp", "sftp", "ssh", "sudo", "proxy", "login", "auth", "wifi", "mqtt", "amqp", "rabbitmq", "ldap", "vpn", "http", "database", "keystore", "account"}

// passwordName reads a field's name by its end: DB_PASSWORD, userPwd,
// password2. password_ttl and passwordHint hold no password.
func passwordName(name string) passName {
	low := lowerASCII(name)
	if n := len(low); n > 0 && low[n-1] >= '0' && low[n-1] <= '9' {
		low = low[:n-1]
	}
	for _, w := range []string{"password", "passwd", "passphrase", "passcode", "pwd"} {
		if strings.HasSuffix(low, w) {
			return anyPassword
		}
	}
	owner, ok := strings.CutSuffix(low, "pass")
	if !ok {
		return noPassword
	}
	if owner == "" {
		return barePass
	}
	if strings.HasSuffix(name, "_PASS") {
		return anyPassword
	}
	owner = strings.TrimRight(owner, "_-.")
	for _, w := range passOwners {
		if before, ok := strings.CutSuffix(owner, w); ok && (before == "" || !isLetter(before[len(before)-1]) || isUpper(name[len(before)])) {
			return anyPassword
		}
	}
	return noPassword
}

// passwordNamed says a name can be passwordField's, which passwordFieldAt reads
// closer.
func passwordNamed(name string) bool {
	low := lowerASCII(name)
	if n := len(low); n > 0 && low[n-1] >= '0' && low[n-1] <= '9' {
		low = low[:n-1]
	}
	return slices.ContainsFunc([]string{"pass", "password", "passwd", "passphrase", "passcode", "pwd"}, func(w string) bool { return strings.HasSuffix(low, w) }) || beyondASCII(name)
}

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }

// passwordFieldAt says s[a:b], after a password's name and = or :, is one.
func passwordFieldAt(s string, a, b int) bool {
	v := s[a:b]
	i, inQuotes := a, false
	if i > 0 && (s[i-1] == '"' || s[i-1] == '\'') {
		if i, inQuotes = i-1, true; i > 0 && s[i-1] == '\\' {
			i--
		}
	}
	sep := len(strings.TrimRight(s[:i], " \t")) - 1
	if sep < 0 || v[0] == '=' {
		return false
	}
	name := fieldNameAt(s, 0, sep)
	kind := passwordName(name)
	spaced := sep+1 < i
	// pass is a word of tests and renderers too, where no user is named
	loose := kind == barePass && !inQuotes && !besideUser(s, sep-len(name))
	switch {
	case kind == noPassword:
		return false
	case loose && (s[sep] == ':' || spaced):
		return false // --- PASS: TestMask2, pass = first2
	case kind == barePass && inQuotes && spaced && s[sep] == '=' && s[sep-1] != ' ':
		return false // t.Run("pass", "case1234x"), as judged writes the two
	case strings.HasSuffix(s[:sep-len(name)], "${"):
		return false // ${DB_PASS:-other}
	case inQuotes && b < len(s) && s[b] == ' ':
		return false // "password": "123456 is too easy"
	}
	return passwordValue(s, a, b, inQuotes, spaced && s[sep] == '=', loose)
}

// typeNamed says v is a type's, a hash's or an encoding's name with its size:
// float64, sha256, varchar255.
func typeNamed(v string) bool {
	word := strings.TrimRight(lowerASCII(v), "0123456789")
	return len(v)-len(word) <= 3 && slices.Contains([]string{"int", "uint", "float", "complex", "decimal", "char", "varchar", "nvarchar", "string", "bytes", "binary",
		"sha", "sha-", "sha3-", "md", "aes", "aes-", "base", "utf", "utf-", "bcrypt", "argon", "pbkdf"}, word)
}

// besideUser says a user's name is given just before s[i]: user: a pass: b.
func besideUser(s string, i int) bool {
	before := lowerASCII(s[max(0, i-96):max(0, i)])
	for _, w := range []string{"user", "username", "login", "account", "email", "uid"} {
		if n := strings.LastIndex(before, w); n >= 0 {
			if rest := strings.TrimLeft(before[n+len(w):], "\\\"' \t"); rest != "" && (rest[0] == ':' || rest[0] == '=') {
				return true
			}
		}
	}
	return false
}

// passwordValue judges s[a:b] by what it is made of.
func passwordValue(s string, a, b int, inQuotes, assigned, loose bool) bool {
	v := s[a:b]
	letters, numbers := 0, 0
	for _, c := range []byte(v) {
		switch {
		case isLetter(c):
			letters++
		case c >= '0' && c <= '9':
			numbers++
		}
	}
	switch {
	case letters > 0 && numbers > 0:
		if !secretValue(v) || !fieldAt(s, a, b) || typeNamed(v) || strings.Contains(v, "/") && !scattered(v) {
			return false
		}
		// password = input1 is code, as far as anyone can tell
		return inQuotes || !assigned || len(v) >= 8 || numbers > 1 || letters+numbers < len(v)
	case numbers > 0:
		if numbers < 4 || loose || fileField(s, a) || passwordDate(s, a, b) || numbers < len(v) && (versionValue(v) || mathValue(v) || timestampValue(v) || strings.Trim(v, "-+.0123456789") == "" && strings.Count(v, ".") == 1) {
			return false
		}
		after := strings.TrimLeft(s[b:], " \t")
		for _, u := range quantityUnits {
			if strings.HasPrefix(after, u) {
				return false // password: 300000 ms
			}
		}
		return !strings.HasPrefix(after, "char") // password: 100000 characters
	}
	return (drawnLetters(v) || !loose && signedWord(v, inQuotes)) && fieldAt(s, a, b)
}

// signedWord says v, letters with no digit, has a sign a password has where no
// name or word of a text has one: inside it (Moon@light), or at the end of
// what is in quotes ("Summer-Rain!").
func signedWord(v string, inQuotes bool) bool {
	if len(v) < 8 || strings.Contains(lowerASCII(v), "pass") || variableLike(v) {
		return false
	}
	if inQuotes && v[len(v)-1] == '!' && isLetter(v[len(v)-2]) {
		return true
	}
	i := strings.IndexAny(v, "!@#$%^&")
	if i <= 0 || i == len(v)-1 || !isLetter(v[i-1]) || !isLetter(v[i+1]) {
		return false
	}
	switch v[i] {
	case '$':
		return false // "pre$suffix" in a shell
	case '%':
		return strings.IndexByte("sdvqx", v[i+1]) < 0 // "pre%s"
	case '&':
		return !strings.Contains(v[i:], "=") // password=Moon&user=a in a query
	}
	return true
}
