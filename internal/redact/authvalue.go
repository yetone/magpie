package redact

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// The header rules in redact.go read an Authorization header where a dump of a
// request or a curl has it: at a line's start, or as a quoted name with a
// colon. A program writes it in more ways, and there a token with no head of
// its own went to the vendor as written:
//
//	headers: { Authorization: "Bearer …" }
//	req.Header.Set("Authorization", "Bearer …")
//	metadata: authorization=bearer …
//	requests.get(url, auth=("bob", "…"))
//	git clone https://…@git.example.com/a/b
//	echo '…' | sudo -S systemctl restart x
//
// What is asked of a value here is that it is made up, where the words beside
// it alone don't say what it is: prose about a bearer token, and code that
// names one, go as written.

// authRules are the rules.
var authRules = []rule{
	// the scheme says what follows it, whatever is before it
	{kind: "TOKEN", re: lazyre.New(`(?i)bearer[ \t]+([A-Za-z0-9._~+/-]{16,}=*)`), fold: []string{"bearer"}, ahead: 4096, bound: tokenCh, ok: madeUpToken, at: notCode},
	// user:password in base64 reads as nothing else does
	{kind: "SECRET", re: lazyre.New(`(?i)basic[ \t]+([A-Za-z0-9+/]{8,}={0,2})`), fold: []string{"basic"}, ahead: 1024, bound: alnum + "+/=", ok: basicSignIn},
	// the header's name, then a value with another scheme or with none
	{kind: "TOKEN", re: lazyre.New("(?i)authorization\\\\?[\"'`\\]]{0,3}[ \\t]*(?:=>|:=|[:=,])[ \\t]*\\\\?[\"'`]?(?:[a-z][a-z0-9-]{1,19}[ \\t]+)?([A-Za-z0-9._~+/-]{16,}=*)"),
		fold: []string{"authorization"}, ahead: 4096, ok: madeUpToken, at: notCode},
	// the two of a Basic sign-in, as Python and Go write them
	{kind: "PASSWORD", re: lazyre.New(`(?i)(?:[^a-z0-9]auth[ \t]*=[ \t]*|basic_?auth|digest_?auth)\([ \t]*["'][^"'\r\n]{1,64}["'][ \t]*,[ \t]*["']([^"'\r\n]{6,128})["']`),
		fold: []string{"auth"}, back: 48, ahead: 256, ok: givenPassword},
	// a password piped to what reads one
	{kind: "PASSWORD", re: lazyre.New(`(?i)(?:echo|printf)[ \t]+(?:-[a-z]+[ \t]+)*(?:"([^"\r\n]{4,128})"|'([^'\r\n]{4,128})'|([^\s"'|;&<>()]{4,128}))[ \t]*\|[ \t]*(?:sudo[^|\r\n]{0,80}?[ \t]-(?-i:[a-zA-Z]*S)\b|[^|\r\n]{0,120}?(?:--password-stdin|--passphrase-fd|passwd\b[^|\r\n]{0,60}--stdin\b|chpasswd\b))`),
		fold: []string{"sudo", "--password-stdin", "--passphrase-fd", "passwd"}, back: 400, ahead: 100, anyGroup: true, ok: givenPassword},
	// a token alone before a URL's host, as git takes one
	{kind: "TOKEN", re: lazyre.New(`(?i:https?)://([A-Za-z0-9_.~%+=-]{16,})@`), fold: []string{"http"}, spots: urlUserSpots, ok: madeUp(16)},
}

// madeUpToken is a token that reads as made up, with its padding or without.
// A signature's scheme is none: AWS4-HMAC-SHA256.
func madeUpToken(v string) bool {
	v = strings.TrimRight(v, "=")
	return secretValue(v) && madeUp(16)(v) && !pathOfWords(v) && !strings.Contains(v, "-HMAC-")
}

// pathOfWords says v is a path or a field read through a name, whose parts are
// words, versions and dates: roleAssignments/2022-04-01, config.auth.token2.
func pathOfWords(v string) bool {
	return !scattered(v) && strings.ContainsAny(v, "./")
}

// givenPassword is a password where the place alone says that it is one: not a
// variable, a command's output or a word that stands for one.
func givenPassword(v string) bool {
	if !notAVariable(v) || strings.ContainsAny(v, "$`") || strings.Contains(v, "{{") {
		return false
	}
	low := lowerASCII(v)
	return !strings.Contains(low, "password") && !strings.Contains(low, "passwd") && !strings.HasPrefix(low, "your")
}

// urlUserSpots are the http URLs with one word of sixteen characters or more
// before the @ of their host.
func urlUserSpots(s string, from int) (int, int) {
	for {
		i := strings.Index(s[from:], "://")
		if i < 0 {
			return -1, -1
		}
		i += from
		a := i - len("http")
		if i > from && s[i-1]|0x20 == 's' {
			a--
		}
		i += len("://")
		b := i
		for b < len(s) && (alnumByte(s[b]) || strings.IndexByte("_.~%+=-", s[b]) >= 0) {
			b++
		}
		if b < len(s) && s[b] == '@' && b-i >= 16 && a >= from && strings.EqualFold(s[a:a+len("http")], "http") {
			return a, b + 1
		}
		from = i
	}
}
