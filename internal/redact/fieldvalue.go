package redact

import (
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/yetone/magpie/internal/lazyre"
)

// What follows a secret's name and a colon or = is not always the secret.
// The SECRET rules take a name with password, secret, token or api_key in
// it, then : or =, then the value; a prompt and a session's code have that
// shape where nothing is secret:
//
//   - a place in a file: internal/auth/token.go:L643-669. names lines
//     643 to 669 of token.go (AlpsNowX on X, 10-28). It went to the model
//     as {{SECRET_…}}, and as a value masked once, everywhere it came
//     again (L643-669. alone in the next prompt): the agent could no longer
//     read the lines it was pointed at. The name is a file's, not a field's.
//   - a file's or a folder's path: PRIVATE_KEY_PATH=~/.ssh/id_ed25519,
//     "credentials": "/Users/…/legacy_credentials/x7k2/adc.json" name where
//     a secret is kept, and the agent needs the path as written to read it
//     (AkinoNya on X, 10-28: folders and skills with a random string in
//     their name were replaced).
//   - code naming a secret: access_token = get_access_token_v2,
//     max_tokens=max_tokens_v3, secret: env.SECRET_V2 (binary4cat on X,
//     10-28: function names were masked). A key's characters are random;
//     a name made of words, one of them token, secret or password, is a
//     function's or a variable's.
//   - a package's version: a dependency whose name has token, secret or
//     password in it is pinned in a manifest the same way, "js-tokens":
//     "^4.0.0-beta.1", jsonwebtoken = "9.2.0-beta1", tokenizer =
//     "2.4.0-beta02" (dniray on Discord, v0.1.1917: package names and
//     their versions were replaced). A release's version is published for
//     anyone to read (versionValue).
//   - the next field, when the one named has no value: a command line
//     sets UI_PASSWORD to nothing in env -i UI_PASSWORD= UI_ADDR=127.0.0.1:39117
//     ./syncer serve, and the SECRET rule, which lets a space stand after
//     = (password = hunter2 in a config), took UI_ADDR=127.0.0.1 for
//     UI_PASSWORD's value (mx_albert on Discord). A value that starts as
//     an assignment of its own, after a space, is the next field
//     (nextField), and that field is read on its own: UI_ADDR's address
//     goes as written, and UI_PASSWORD= UI_TOKEN=t0k3nValue2 still masks
//     the token.
//   - a moment: "access_token_expires_at": "2026-08-30T11:44:31.312645+08:00"
//     says when a token expires, and no secret does (dchaofei, #5002). The
//     time's colons are no secret's characters, so what the rule took was
//     the head to the hour, 2026-08-30T11, the minutes after it as written
//     (timestampValue).
//
// A secret written down still masks: password=hunter2pass9,
// API_KEY=AbC123dEf456GhI789, token: t0k3nValue2, a password of one word
// and digits (Passw0rd123, password123).

// fieldAt is where a value the SECRET rules found can be a secret: not
// code (notCode), and not a place in a file, a path or a name in code.
func fieldAt(s string, a, b int) bool {
	if !notCode(s, a, b) {
		return false
	}
	v := s[a:b]
	if v[0] == '=' {
		return false // Go's := with no space after it: secretKey:=base64Encode(raw)
	}
	return !fileField(s, a) && !cursorTokenAt(s, a) && !lineRef(v) && !pathValue(v) && !namesASecret(v) && !skillName(s, a, b) && !versionValue(v) && !timestampValue(v) && !mathValue(v) && !charClassValue(v)
}

// sciNumberRe is a number written in scientific notation: 1.03773e-07,
// 1e-8, -2.5E+12, 1e18. Without a decimal point or explicit exponent sign,
// the mantissa is kept short (at most 4 digits, exponent at most 3) so a
// numeric-heavy password like 12345e67 stays masked.
// powerExprRe is a base-to-exponent expression such as 10^decimals, 10^18,
// or 2^256-1.
// scaledNumRe is a plain or SI-scaled quantity such as 435M, 10K, or 50%.
var (
	sciNumberRe = lazyre.New(`^(?:[+-]?(?:\d+\.\d*|\.\d+)[eE][+-]?\d{1,4}|[+-]?\d+[eE][+-]\d{1,4}|[+-]?\d{1,4}[eE]\d{1,3})$`)
	powerExprRe = lazyre.New(`^\d{1,4}\^(?:[a-z][a-z_]{0,23}|\d{1,4}(?:[+-]\d{1,4})?)$`)
	scaledNumRe = lazyre.New(`^[+-]?(?:\d+(?:\.\d+)?|\.\d+)[KkMmBbTt%]?$`)
)

// mathValue says v is a scientific-notation number or a simple arithmetic
// expression made of numbers, powers and scaled quantities (1.03773e-07,
// 10^decimals, 1e-8*435M), which no secret is (cxzlw on Discord: token
// math expressions were masked as SECRET and broke the agent's math).
func mathValue(v string) bool {
	if len(v) == 0 {
		return false
	}
	c := v[0]
	if (c < '0' || c > '9') && c != '+' && c != '-' && c != '.' {
		return false
	}
	if sciNumberRe.MatchString(v) || powerExprRe.MatchString(v) {
		return true
	}
	if !strings.ContainsAny(v, "*/×÷") {
		return false
	}
	parts := strings.FieldsFunc(v, func(r rune) bool {
		return r == '*' || r == '/' || r == '×' || r == '÷'
	})
	if len(parts) < 2 {
		return false
	}
	// Reject leading/trailing/consecutive operators (e.g. "1e-8*" or "1e-8**2").
	opCount := 0
	for _, r := range v {
		if r == '*' || r == '/' || r == '×' || r == '÷' {
			opCount++
		}
	}
	if opCount != len(parts)-1 {
		return false
	}
	for _, p := range parts {
		if !scaledNumRe.MatchString(p) && !sciNumberRe.MatchString(p) && !powerExprRe.MatchString(p) {
			return false
		}
	}
	return true
}

// charClassValue says v is a regular expression's character class, or
// the inside of one, a pattern built on one, or an encoding's alphabet
// written out. A JWT matcher's eyJ[A-Za-z0-9_-]{8,} went out as
// eyJ[{{SECRET_…}}]{8,} (EiffelKefka on X): the local model calls
// A-Za-z0-9_- a secret, and the SECRET rules take one after a secret's
// name (TOKEN_CHARS = 'A-Za-z0-9_-'). The same code has the patterns of
// the keys it looks for (sk-[A-Za-z0-9]{48}, \bAKIA[0-9A-Z]{16}\b) and
// the alphabets it decodes (ABC…xyz0123456789+/), and none is a secret.
//
// A class is ranges of letters or digits (A-Z, a-z, 0-9, a-f), \w, \d,
// \s, \p{L} or [:alnum:], and punctuation (_-.~+/=), with brackets, a
// negation and a quantifier ([^A-Za-z0-9_-]{8,}). Alone, it needs two
// classes at least, one of them of letters, and no letter or digit
// outside a class: a key or a token with a dash in it (sk-…, ghp_…, a
// base64url run) has letters and digits of its own, so it is masked
// still. A pattern may have letters of its own (a key's prefix, (?i),
// \b) when it has a bracketed class with a quantifier after it, which
// no key, token or encoding writes, and no space or line break, so a
// sentence that holds a key beside its pattern is judged as before.
func charClassValue(v string) bool {
	return classPattern(v) || alphabetValue(v)
}

func classPattern(v string) bool {
	classes, letters := 0, false
	literal, open, quantified := 0, -1, false
	ranged := false // the open bracket has a class in it
	space := false
	for i := 0; i < len(v); {
		c := v[i]
		switch {
		case i+2 < len(v) && v[i+1] == '-' && classRange(c, v[i+2]):
			classes++
			letters = letters || c > '9'
			ranged = ranged || open >= 0
			i += 3
		case c == '\\' && i+1 < len(v):
			n := v[i+1]
			switch {
			case strings.IndexByte("wWdDsS", n) >= 0:
				classes++
				letters = letters || n == 'w' || n == 'W'
				ranged = ranged || open >= 0
				i += 2
			case (n == 'p' || n == 'P') && i+2 < len(v) && v[i+2] == '{':
				k := strings.IndexByte(v[i+3:], '}')
				if k < 1 {
					return false
				}
				classes++
				letters = true
				ranged = ranged || open >= 0
				i += 3 + k + 1
			case n >= 0x80:
				return false
			case alnumByte(n):
				literal++ // \b, \x41: a pattern's, never a lone class's
				i += 2
			default:
				i += 2 // an escaped \-, \. or \/
			}
		case c == '[' && open >= 0 && strings.HasPrefix(v[i:], "[:"):
			// a POSIX class inside brackets: [[:alnum:]_-]
			k := strings.Index(v[i+2:], ":]")
			if k < 1 {
				return false
			}
			classes++
			letters = true
			ranged = true
			i += 2 + k + 2
		case c == '[' && open < 0:
			open, ranged = i, false
			i++
			if i < len(v) && v[i] == '^' {
				i++
			}
			if i < len(v) && v[i] == ']' {
				i++ // a ] first is the class's own: []a-z]
			}
		case c == ']' && open >= 0:
			open = -1
			i++
			if ranged && i < len(v) && strings.IndexByte("{+*", v[i]) >= 0 {
				quantified = true
			}
		case c == '{':
			// a quantifier: {8,}, {2,4}
			k := strings.IndexByte(v[i:], '}')
			if k < 2 || strings.Trim(v[i+1:i+k], "0123456789,") != "" {
				return false
			}
			i += k + 1
		case c >= 0x80 || c == '\n' || c == '\r':
			return false
		case alnumByte(c):
			literal++
			i++
		default:
			space = space || c == ' ' || c == '\t'
			i++
		}
	}
	if literal == 0 {
		return classes >= 2 && letters || quantified
	}
	return quantified && open < 0 && !space
}

// alphabetValue says v is an encoding's alphabet written out: runs of
// digits, capitals and small letters, each in order from its first
// (0, 1 or 2, A, a), with a skipped letter at most between two, and
// base64's punctuation: ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/,
// 0123456789abcdef, Crockford's 0123456789ABCDEFGHJKMNPQRSTVWXYZ, or
// base58's 123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz.
// It needs two runs or three, one of each kind at most, 16 letters and
// digits, and each run 6 at least and as far as an alphabet takes it:
// letters to f (hex) or past u, digits to 7 (base32) or 9. A key's
// characters are in no order, and a made-up code in order
// (邮箱授权码为 abcdefghijklmnop, abcdefgh12345678) stops where no
// alphabet does.
func alphabetValue(v string) bool {
	kind := func(c byte) int {
		switch {
		case '0' <= c && c <= '9':
			return 0
		case 'A' <= c && c <= 'Z':
			return 1
		case 'a' <= c && c <= 'z':
			return 2
		}
		return -1
	}
	n, runs := 0, 0
	var seen [3]bool
	for i := 0; i < len(v); {
		k := kind(v[i])
		if k < 0 {
			if strings.IndexByte("+/=-_.~", v[i]) < 0 {
				return false
			}
			i++
			continue
		}
		first := [3]string{"012", "A", "a"}[k]
		if seen[k] || strings.IndexByte(first, v[i]) < 0 {
			return false
		}
		seen[k] = true
		j := i + 1
		for j < len(v) && kind(v[j]) == k && v[j] > v[j-1] && v[j]-v[j-1] <= 2 {
			j++
		}
		last := v[j-1] | 0x20 // a letter's small form; a digit is as it was
		if j-i < 6 || k == 0 && last != '7' && last != '9' || k > 0 && last != 'f' && last <= 'u' {
			return false
		}
		n += j - i
		runs++
		i = j
	}
	return n >= 16 && runs >= 2
}

// classRange says a-b is a range in a character class: two letters of
// one case or two digits, the first before the second.
func classRange(a, b byte) bool {
	same := 'a' <= a && b <= 'z' || 'A' <= a && b <= 'Z' || '0' <= a && b <= '9'
	return same && a < b
}

func alnumByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// versionRangeRe is a release's version as a manifest or a lock file
// pins it: a range's operator (^, ~, >=, ==), numbers joined by dots,
// then a pre-release's or a build's parts, each a word releases are
// tagged with and its number (-beta.1, -rc1, -alpha03, .post2, b1,
// .RELEASE, +build.5) or a number alone. One letter on its own is a
// part only with a number after it (b1, M2), so 3.14159abc is no
// version.
var versionRangeRe = lazyre.New(`^(?:[~^]|[<>=!~]=?|==)?[vV]?\d+(?:\.\d+)+` +
	`(?:[-+._]?(?:(?i:alpha|beta|rc|pre|preview|post|dev|canary|next|nightly|snapshot|release|final|ga|stable|build|incubating)\d*|[abcmABCM]\d+|\d+))*$`)

// versionValue says v is a release's version, which no secret is: the
// SECRET rules found it after a package's name with token or secret in
// it, the local model in a manifest.
func versionValue(v string) bool { return versionRangeRe.MatchString(v) }

// stampRe is a moment as RFC 3339 writes one, whole or the head of one to
// the hour. Whole is what a tool call's argument carries
// (namedSecret, json.go); the head is all of it the SECRET rules'
// characters hold, the time's colons none of theirs, so
// access_token_expires_at: "2026-08-30T11:44:31.312645+08:00" was read to
// 2026-08-30T11 and the minutes went out as written (dchaofei, #5002). A
// date alone has no letter in it and secretValue keeps it already; the T
// and the hour are what read as a key's letters.
var stampRe = lazyre.New(`^\d{4}-\d{1,2}-\d{1,2}[Tt]\d{1,2}(?::\d{1,2}){0,2}(?:\.\d+)?(?:[Zz]|[+-]\d{2}:?\d{2})?$`)

// timestampValue says v is a moment's writing, which no secret is: an
// expiry, a renewal, an update (fieldAt, keyAt, namedSecret).
func timestampValue(v string) bool { return stampRe.MatchString(v) }

// skillName says s[a:b] is the second half of plugin:skill, as Claude
// Code names a plugin's skill and command (design-tokens:generate-v2,
// secret-scan:audit-x7k2p9q1): words in lower case joined by hyphens on
// both sides of a colon with no space around it. A key has a capital or
// a long random run (notASlug).
func skillName(s string, a, b int) bool {
	if a < 2 || s[a-1] != ':' || !skillSlugRe.MatchString(s[a:b]) || notASlug(s[a:b]) {
		return false
	}
	i := a - 1
	for i > 0 && strings.IndexByte("abcdefghijklmnopqrstuvwxyz0123456789-", s[i-1]) >= 0 {
		i--
	}
	return i < a-1 && (i == 0 || strings.IndexByte(alnum+"_.", s[i-1]) < 0) && skillSlugRe.MatchString(s[i:a-1])
}

// skillSlugRe is words in lower case joined by hyphens: a plugin's, a skill's
// or a command's name.
var skillSlugRe = lazyre.New(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)

// lineRefRe is a line or a range of lines, as an editor or a review names
// them: L643, L643-669, L12-L40, 643-669, 643:12, with a sentence's
// stop after it.
var lineRefRe = lazyre.New(`^L?\d+(?:[-–:]L?\d+)*[.,;:]?$`)

// lineRef says v is a line or a range of lines, never a secret.
func lineRef(v string) bool { return lineRefRe.MatchString(v) }

// fileField says the name before the value at s[a] is a file's, or a
// path's last part, not a field's: token.go:L643-669, src/secret_store.ts:…,
// skills/secret-scanner:…. It reads back over the separator (: or =, and
// the quotes and spaces around it) to the name.
func fileField(s string, a int) bool {
	i := a
	for i > 0 && strings.IndexByte(" \t\"'\\", s[i-1]) >= 0 {
		i--
	}
	if i == 0 || s[i-1] != ':' && s[i-1] != '=' {
		return false
	}
	i--
	for i > 0 && strings.IndexByte(" \t\"'\\", s[i-1]) >= 0 {
		i--
	}
	end := i
	for i > 0 && strings.IndexByte(alnum+"_.-", s[i-1]) >= 0 {
		i--
	}
	name := s[i:end]
	if name == "" {
		return false
	}
	if i > 0 && (s[i-1] == '/' || s[i-1] == '\\') {
		return true // a path's last part
	}
	dot := strings.LastIndexByte(name, '.')
	return dot > 0 && sourceExt()[strings.ToLower(name[dot+1:])]
}

// sourceExt are the extensions of files an agent reads and names with a
// line after them: code, docs and configs. Not .env, .txt, .key or .pem,
// whose content is what a secret is kept in.
var sourceExt = sync.OnceValue(func() map[string]bool {
	return map[string]bool{
		"go": true, "ts": true, "tsx": true, "mts": true, "cts": true, "js": true, "jsx": true, "mjs": true, "cjs": true,
		"py": true, "pyi": true, "rb": true, "rs": true, "java": true, "kt": true, "kts": true, "swift": true,
		"c": true, "h": true, "cc": true, "cpp": true, "cxx": true, "hpp": true, "hh": true, "m": true, "mm": true,
		"cs": true, "fs": true, "php": true, "scala": true, "dart": true, "lua": true, "zig": true, "nim": true,
		"ex": true, "exs": true, "erl": true, "hs": true, "ml": true, "clj": true, "r": true, "jl": true,
		"sh": true, "bash": true, "zsh": true, "fish": true, "ps1": true, "vue": true, "svelte": true, "astro": true,
		"md": true, "mdx": true, "rst": true, "sql": true, "proto": true, "graphql": true, "gradle": true,
		"html": true, "css": true, "scss": true, "less": true, "json": true, "jsonc": true, "yaml": true, "yml": true,
		"toml": true, "xml": true, "tf": true, "ipynb": true,
	}
})

// pathRoots are the folders an absolute path starts at.
var pathRoots = []string{
	"Users", "home", "tmp", "private", "var", "etc", "run", "opt", "usr", "mnt", "Volumes", "root", "srv",
	"data", "workspace", "workspaces", "app", "Applications", "Library", "System", "proc", "dev", "sys", "nix",
}

// pathValue says v is a file's or a folder's path: one from home (~/),
// from here (./, ../), or from a root folder (/Users/…, /tmp/…), with no
// + or = in it as base64 has.
func pathValue(v string) bool {
	if strings.ContainsAny(v, "+=") {
		return false
	}
	for _, p := range []string{"~/", "./", "../"} {
		if strings.HasPrefix(v, p) && len(v) > len(p) {
			return true
		}
	}
	if !strings.HasPrefix(v, "/") {
		return false
	}
	first, rest, ok := strings.Cut(v[1:], "/")
	if !ok || rest == "" {
		return false
	}
	for _, r := range pathRoots {
		if first == r {
			return true
		}
	}
	return false
}

// secretWords are the words of a name in code that say it holds a secret.
var secretWords = map[string]bool{
	"token": true, "tokens": true, "secret": true, "secrets": true, "password": true, "passwords": true,
	"passwd": true, "pwd": true, "key": true, "keys": true, "apikey": true, "credential": true, "credentials": true,
}

// identRe is a name in code, read through others or not: camelCase,
// snake_case, SCREAMING_CASE, env.SECRET_V2.
var identRe = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// namesASecret says v is a name in code for a secret, not one: two words
// or more, one of them token, secret, password or key, written as code
// writes a name: starting in lower case, or with _ or . between its
// words. refreshToken2, generate_token_v2, env.SECRET_V2 and
// countTokens4o are names; Passw0rd123 and password123 are one word, and
// SuperSecret2024 is a password, not how code names a value.
func namesASecret(v string) bool {
	if !identRe.MatchString(v) {
		return false
	}
	if !unicode.IsLower(rune(v[0])) && !strings.ContainsAny(v, "_.") {
		return false
	}
	words, named := 0, false
	for _, w := range identWords(v) {
		if strings.IndexFunc(w, unicode.IsLetter) < 0 {
			continue
		}
		words++
		if i := strings.IndexAny(w, digits); i >= 0 {
			w = w[:i] // countTokens4o: Tokens
		}
		if secretWords[strings.ToLower(w)] {
			named = true
		}
	}
	return words >= 2 && named
}

// identWords are v's words: split at _ and ., and where a capital starts
// a word in camelCase (refreshToken2 is refresh and Token2).
func identWords(v string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == '_' || r == '.' }) {
		start := 0
		for i := 1; i < len(part); i++ {
			if part[i] >= 'A' && part[i] <= 'Z' && part[i-1] >= 'a' && part[i-1] <= 'z' {
				out = append(out, part[start:i])
				start = i
			}
		}
		out = append(out, part[start:])
	}
	return out
}

// nextFieldRe is a field being set at a value's start, as a command
// line, a logfmt line or a flag sets one: an env var's name in capitals
// (UI_ADDR=), one in lower case (addr=, data-dir=), or a flag
// (--listen=); then =, and something other than another =, so a base64
// value's padding (dGVzdA==) is never taken for one.
var nextFieldRe = lazyre.New(`^(?:[A-Z_][A-Z0-9_]*|[a-z_][a-z0-9_-]*|--?[A-Za-z][A-Za-z0-9_-]*)=[^=]`)

// nextField says the value at s[a:b] is not the value of the field before
// it but the next field: the name before it was set to nothing (UI_PASSWORD=
// UI_ADDR=127.0.0.1:39117), as a space stands between the separator and
// a value that is itself an assignment.
func nextField(s string, a, b int) bool {
	return a > 0 && (s[a-1] == ' ' || s[a-1] == '\t') && nextFieldRe.MatchString(s[a:b])
}

// fieldMatches are re's matches in s as FindAllStringSubmatchIndex has
// them, but where a match's value (group 1) is the next field (nextField)
// the match is dropped and the search goes on from that value, so the
// next field is read with its own name: UI_PASSWORD= UI_TOKEN=t0k3nValue2
// masks the token as UI_TOKEN's, and UI_PASSWORD= UI_ADDR=127.0.0.1 masks
// nothing. The search from the value starts where a space is before it,
// so a pattern's ^ there is the start of a word, as it is after a space.
func fieldMatches(re *regexp.Regexp, s string) [][]int {
	var out [][]int
	for at := 0; ; {
		again := -1
		for _, m := range re.FindAllStringSubmatchIndex(s[at:], -1) {
			for x := range m {
				if m[x] >= 0 {
					m[x] += at
				}
			}
			if len(m) > 3 && m[2] > at && nextField(s, m[2], m[3]) {
				again = m[2]
				break
			}
			out = append(out, m)
		}
		if again < 0 {
			return out
		}
		at = again
	}
}
