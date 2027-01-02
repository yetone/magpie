package redact

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A cookie of a signed-in session signs in whoever has it. The header rules
// (redact.go) and har.go read it in a request and in a HAR file; a script and
// a browser's export have it as:
//
//	headers['Cookie'] = 'SESSDATA=…; uid=12'
//	curl -b 'SESSDATA=…' https://…
//	cookies = {'SESSDATA': '…'}
//	session.cookies.set('SESSDATA', '…')
//	[{"domain": ".example.com", "httpOnly": true, "name": "SESSDATA", "value": "…"}]
//	.example.com	TRUE	/	TRUE	1798761600	SESSDATA	…      a cookies.txt
//
// Written in code, a cookie is taken only where a value in it reads as made up:
// theme=dark; lang=en goes as written.

// cookieRules are the rules.
var cookieRules = []rule{
	{kind: "SECRET", re: lazyre.New("(?i)cookies?\\\\?[\"'`\\]]{0,3}[ \\t]*(?:=>|:=|[:=,])[ \\t]*\\\\?[\"'`]([^\"'`\\\\\\r\\n]{12,})"),
		fold: []string{"cookie"}, back: 80, ahead: 8300, ok: cookieText, at: notSetCookieField},
	// COOKIE=SESSDATA=…; uid=12 in a .env, with no quotes
	{kind: "SECRET", re: lazyre.New(`(?im)(?:^|")[ \t]*(?:export[ \t]+)?[a-z0-9_]*cookies?[ \t]*=[ \t]*([^"'\s][^"'\r\n]{11,})`), fold: []string{"cookie"}, back: 80, ahead: 8300, ok: cookieText},
	{kind: "SECRET", re: lazyre.New(`(?:[ \t]-b|--cookie)[ \t=]*["']([^"'\r\n]{12,})["']`), markers: []string{" -b", "--cookie"}, ok: cookieText},
	{kind: "TOKEN", re: lazyre.New(`(?i)cookies?\.(?:set|add)\([ \t]*["'][^"'\r\n]{1,80}["'][ \t]*,[ \t]*["']([^"'\r\n]{12,})["']`),
		fold: []string{"cookie"}, back: 80, ahead: 8400, ok: cookieMade},
	// a pair of a dict that is given as the cookies
	{kind: "TOKEN", re: lazyre.New(`\\?["'][A-Za-z0-9_.-]{1,80}\\?["'][ \t]*(?::|=>)[ \t]*\\?["']([^"'\\\s]{12,})\\?["']`), fold: []string{"cookie"}, ok: cookieMade, at: inCookies},
	// an entry of an extension's export
	{kind: "TOKEN", re: lazyre.New(`\\?"value\\?"[ \t]*:[ \t]*\\?"([^"\\\s]{8,})\\?"`), markers: []string{"httpOnly", "hostOnly", "sameSite", "expirationDate"}, ok: notVariableLike, at: inCookieEntry},
	// a line of a cookies.txt
	{kind: "TOKEN", re: lazyre.New(`(?m)(?:^|")[ \t]*(?:\d+(?:→|\t))?(?:#HttpOnly_)?[A-Za-z0-9.-]+\t(?:TRUE|FALSE)\t/[^\t\r\n]*\t(?:TRUE|FALSE)\t\d+(?:\.\d+)?\t[^\t\r\n]+\t([^\t\r\n]{8,})`),
		markers: []string{"\tTRUE\t", "\tFALSE\t"}, ok: notVariableLike},
}

// notSetCookieField turns away the value of a "Set-Cookie": field, which has a
// rule of its own that leaves the cookie's name, its path and its flags.
func notSetCookieField(s string, a, _ int) bool {
	before := lowerASCII(s[max(0, a-32):a])
	i := strings.LastIndex(before, "set-cookie")
	return i < 0 || !strings.Contains(before[i:], ":")
}

// cookieText says v is a cookie's name=value pairs with a made-up value.
func cookieText(v string) bool {
	made := false
	for _, kv := range strings.Split(v, ";") {
		name, val, ok := strings.Cut(strings.TrimSpace(kv), "=")
		if !ok {
			continue // Secure, HttpOnly, or nothing after the last ;
		}
		if strings.ContainsAny(name, " \t(){}$") {
			return false
		}
		made = made || cookieMade(val)
	}
	return made
}

// cookieMade says v is a cookie's value that reads as made up. What a lock file
// has for the package called cookies, sha512-…, is none.
func cookieMade(v string) bool {
	return len(v) >= 12 && secretValue(v) && notASlug(v) && !pathOfWords(v) && !strings.ContainsAny(v, "${} ") && !strings.HasPrefix(v, "sha")
}

// inCookies says the pair whose value is s[a:b] is in the braces that follow
// cookies = or cookies:.
func inCookies(s string, a, _ int) bool {
	from := max(0, a-8192)
	open := strings.LastIndexAny(s[from:a], "{}")
	if open < 0 || s[from+open] != '{' {
		return false
	}
	head := strings.TrimRight(s[from:from+open], " \t\r\n")
	head, ok := strings.CutSuffix(head, "=")
	if !ok {
		if head, ok = strings.CutSuffix(head, ":"); !ok {
			return false
		}
	}
	head = lowerASCII(strings.TrimRight(head[max(0, len(head)-32):], " \t:\\\"'"))
	return strings.HasSuffix(head, "cookies") || strings.HasSuffix(head, "cookie_dict") || strings.HasSuffix(head, "cookies_dict")
}

// inCookieEntry says the entry s[a:b] is in has what only a cookie's has.
func inCookieEntry(s string, a, b int) bool {
	from := max(0, a-4096)
	open := strings.LastIndexByte(s[from:a], '{')
	if open < 0 {
		return false
	}
	rest := s[b:min(len(s), b+4096)]
	if end := strings.IndexByte(rest, '}'); end >= 0 {
		rest = rest[:end]
	}
	for _, x := range [...]string{`"httpOnly`, `"hostOnly`, `"sameSite`, `"expirationDate`} {
		if strings.Contains(s[from+open:a], x) || strings.Contains(rest, x) {
			return true
		}
	}
	return false
}
