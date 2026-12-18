package redact

import (
	"strings"
	"unicode/utf8"
)

// The local model reads a link with a key in it as a secret: Privacy
// Filter gave https://aaa.com/2dP9…vud/ whole as one at 0.82, and
// "2dP9…vud/" alone, after curl, at 0.77. modelFits lets a link go as
// written (most links it takes for secrets are the agent's own pages),
// and a piece cut at a '/' as a piece of base64, so the token went to
// the vendor with or without a rule of the user's for the domain
// (LisonFan, #8552; xMopf7RF on X). Privacy Filter called the same link
// with .cn after the domain private_url, and AstrLink Guard calls every
// link that. What such a span has of a link is looked at piece by piece
// instead: a path segment or a query value written as a key is (linkKey)
// is masked as a secret, the rest of the link goes as written.

// linkKeys are the pieces of the links in s that s[a:b], which the model
// took for a link or for a secret modelFits did not, covers or runs into,
// that are written as keys are.
func linkKeys(s string, a, b int, score float64) []span {
	var out []span
	for i := a; i < b; {
		if !linkByte(s[i]) {
			i++
			continue
		}
		// the run of link characters around i
		ts := i
		for ts > 0 && linkByte(s[ts-1]) {
			ts--
		}
		te := i + 1
		for te < len(s) && linkByte(s[te]) {
			te++
		}
		out = append(out, keysInLink(s, ts, te, a, b, score)...)
		i = te
	}
	return out
}

// keysInLink is linkKeys for the run s[ts:te], when it is a link.
func keysInLink(s string, ts, te, a, b int, score float64) []span {
	t := s[ts:te]
	m := linkRe.FindStringIndex(t)
	if m == nil {
		return nil
	}
	p := m[1]
	if strings.HasSuffix(t[:p], "://") {
		// past the host, to its path, query or fragment
		j := strings.IndexAny(t[p:], "/?#")
		if j < 0 {
			return nil
		}
		p += j
	}
	var out []span
	for p < len(t) {
		j := strings.IndexAny(t[p:], "/?&=#;")
		if j < 0 {
			j = len(t) - p
		}
		x, y := ts+p, ts+p+j
		if j > 0 && x < b && y > a && linkKey(s[x:y]) && !publicID(s, x, y) && modelTakes("SECRET", s[x:y]) {
			out = append(out, span{x, y, "SECRET", ByModel, score, false, knownByUnknown, ""})
		}
		p += j + 1
	}
	return out
}

// linkByte says c may be part of a link written in text: not a space, a
// quote or a bracket, nor a byte of a character past ASCII (打开 https://…
// 看看).
func linkByte(c byte) bool {
	return c < utf8.RuneSelf && c > ' ' && strings.IndexByte("\"'`<>()[]{}", c) < 0
}

// linkKey says v, a piece of a link, is written as a key: 20 characters or
// more of letters and digits (and base64url's - and _), with capitals,
// small letters and digits all in it, and not a name in code, an id a
// vendor made, a UUID or a hash. A path's words (sk-hynix-third-quarter),
// a commit (9f13…), a version and a file's name are none of that.
func linkKey(v string) bool {
	if len(v) < 20 {
		return false
	}
	var up, low, dig bool
	for i := 0; i < len(v); i++ {
		switch c := v[i]; {
		case c >= 'A' && c <= 'Z':
			up = true
		case c >= 'a' && c <= 'z':
			low = true
		case c >= '0' && c <= '9':
			dig = true
		case c == '-' || c == '_':
		default:
			return false
		}
	}
	return up && low && dig && !uuidIn.MatchString(v) && !madeID(v) && !codeName(v)
}
