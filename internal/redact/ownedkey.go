package redact

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A field whose name ends in key is a secret's where the word before says what
// the key does: encryption_key, signingKey, MASTER-KEY. The SECRET rule knows
// api, access, private and shared keys, and the _KEY rule only names in the
// upper case, so "encryptionKey": "…" in a config went as written, while the
// table rule (mdvalue.go) masked the same value under Encryption Key.
//
// Names whose key names a thing are none: sort_key, cache_key, primaryKey,
// project_key, session_key, idempotency_key, public_key.

// keyWords are what a secret key's name has before key.
var keyWords = []string{
	"encryption", "encrypt", "encrypted", "decryption", "decrypt", "enc", "cipher", "crypto", "aes", "hmac", "jwt", "jwe", "cookie",
	"signing", "signature", "sign", "master", "admin", "root", "license", "licence", "deploy", "deployment", "auth", "webhook",
	"service", "role", "account", "storage", "subscription", "functions", "function", "instrumentation", "integration", "routing",
	"app", "application", "secure", "vault", "unseal", "recovery", "relay", "tunnel", "bot", "sdk", "sk",
}

var ownedKeyRules = []rule{
	{kind: "SECRET", re: lazyre.New(`(?i)[A-Za-z0-9_.-]*(?:` + strings.Join(keyWords, "|") + `)[_-]?key` + quote + `[ \t]*[:=][ \t]*` + quote + `(` + secretCh + `{16,})`),
		fold: []string{"key"}, spots: fieldSpots(16, ownedKeyNamed), ok: madeUpToken, at: ownedKeyAt, field: true},
	// a key's bytes as Laravel writes them: APP_KEY=base64:…
	{kind: "SECRET", re: lazyre.New(`(?i)key` + quote + `[ \t]*[:=][ \t]*` + quote + `base64:([A-Za-z0-9+/]{20,}={0,2})`), markers: []string{"base64:"}},
	// a literal a program makes bytes of: SECRET_KEY = b"…", jwtKey =
	// []byte("…"), Buffer.from("…")
	{kind: "TOKEN", re: lazyre.New("(?i)(?:key|secret|token|password|passwd|passphrase)[0-9]?" + quote + `\]?[ \t]*(?::=|[:=])[ \t]*` +
		"(?:r?br?|\\[\\]byte\\(|buffer\\.from\\(|secretstr\\()[ \\t]*[\"'`]([^\"'`\\s]{8,512})[\"'`]"),
		fold: []string{"=b'", "= b'", `=b"`, `= b"`, "=rb", "= rb", ": b'", `: b"`, "[]byte(", "buffer.from(", "secretstr("}, back: 24, ahead: 640, ok: literalSecret},
	// the two keys of a cloud account as a message in Chinese has them: AK:
	// … SK: …
	{kind: "SECRET", re: lazyre.New(`(?:^-{0,2}|\n--?|[^A-Za-z0-9_.-])(?:[AS]K|[as]k)` + quote + `[ \t]*[:=][ \t]*` + quote + `(` + secretCh + `{16,})`),
		markers: []string{"AK", "SK", "ak", "sk"}, spots: fieldSpots(16, akNamed), ok: madeUpToken, field: true},
	{kind: "SECRET", re: lazyre.New(`(?:^-{0,2}|\n--?|[^A-Za-z0-9_.-])(?:[AS]K|[as]k)：[ \t]*` + quote + `(` + secretCh + `{16,})`),
		markers: []string{"AK：", "SK：", "ak：", "sk："}, ok: madeUpToken},
}

// ownedKeyNamed says the pattern can match a field's name: it ends in key with
// one of keyWords before.
func ownedKeyNamed(name string) bool {
	return wordBeforeKey(name, func(string) bool { return true }) || beyondASCII(name)
}

// wordBeforeKey says name ends in key and one of keyWords before it, and ok
// takes what is before the two.
func wordBeforeKey(name string, ok func(before string) bool) bool {
	low := lowerASCII(name)
	of, is := strings.CutSuffix(low, "key")
	if !is {
		return false
	}
	of = strings.TrimRight(of, "_-")
	for _, w := range keyWords {
		if before, is := strings.CutSuffix(of, w); is && ok(name[:len(before)]) {
			return true
		}
	}
	return false
}

// ownedKey says a secret key's name by its end. The word before key is a whole
// one: bypass_enc_key and dbEncKey are, task_key isn't.
func ownedKey(name string) bool {
	return wordBeforeKey(name, func(before string) bool {
		return before == "" || !isLetter(before[len(before)-1]) || isUpper(name[len(before)])
	})
}

// ownedKeyAt is fieldAt after such a name.
func ownedKeyAt(s string, a, b int) bool {
	sep := strings.LastIndexAny(s[max(0, a-8):a], ":=")
	if sep < 0 {
		return false
	}
	return ownedKey(fieldNameAt(s, 0, max(0, a-8)+sep)) && fieldAt(s, a, b)
}

func akNamed(name string) bool {
	name = strings.TrimLeft(name, "-")
	return len(name) == 2 && (strings.EqualFold(name, "ak") || strings.EqualFold(name, "sk")) || beyondASCII(name)
}

// literalSecret is a literal that is a secret's bytes, as letters and digits
// that are no words or as escapes (\x8f\x12).
func literalSecret(v string) bool {
	return secretValue(v) && notASlug(v)
}
