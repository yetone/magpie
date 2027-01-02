package redact

import (
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// A proxy's share link carries its whole account: vless://<uuid>@host,
// trojan://<password>@host, and vmess:// and ss:// with everything in
// base64. Whoever reads one can use the node, and its user name alone is the
// credential, which the rule of a URL's user:password@ doesn't look for. The
// same account in a client's config is a UUID under uuid or id, and a
// provider's subscription URL has its token in the path.

// nodeScheme reports whether scheme is the link of one node whose user is its
// credential. A switch, as clientScheme is: a map would be made at every start.
func nodeScheme(scheme string) bool {
	switch scheme {
	case "vless", "vmess", "trojan", "trojan-go", "hysteria", "hysteria2", "hy2",
		"tuic", "anytls", "juicity", "snell", "mieru", "mierus", "wireguard", "wg",
		"warp":
		return true
	}
	return false
}

// clientScheme reports whether scheme is a link that gives a client a
// subscription, url=.
func clientScheme(scheme string) bool {
	switch scheme {
	case "clash", "clashmeta", "clash-verge", "mihomo", "sing-box", "surge",
		"stash", "loon", "hiddify", "shadowrocket", "quantumult-x", "karing",
		"flclash":
		return true
	}
	return false
}

// clientWords are what a subscription's query names the client by.
var clientWords = []string{"clash", "sub", "mu", "surge", "surfboard", "quantumult", "quantumultx", "shadowrocket", "singbox", "sing-box", "v2ray", "flag", "target"}

// proxyLinkSpans are the credentials in the proxy links of s and in the URLs
// of subscriptions.
func proxyLinkSpans(s string) (found []span) {
	take := func(a, b int, kind string) {
		found = append(found, span{a, b, kind, ByRule, 0, false, knownByUnknown, ""})
	}
	for from := 0; ; {
		i := strings.Index(s[from:], "://")
		if i < 0 {
			return found
		}
		i += from
		a := i
		for a > from && i-a < 16 && byteIn[s[a-1]]&inScheme != 0 {
			a--
		}
		at := i + len("://")
		// the link ends before the next one's ://, so a text of nothing but
		// links is read once
		end := at
		for end < len(s) && strings.IndexByte(" \t\r\n\f\"'<>`\\", s[end]) < 0 && !strings.HasPrefix(s[end:], "://") {
			end++
		}
		from = at
		scheme, link := strings.ToLower(s[a:i]), s[at:end]
		for !linkScheme(scheme) {
			// what is before the link with nothing between, as a diff's -
			// or grep's notes.txt-12-: a scheme has - . and + in it too
			k := strings.IndexAny(scheme, "+-.")
			if k < 0 {
				break
			}
			scheme = scheme[k+1:]
		}
		switch {
		case scheme == "http" || scheme == "https":
			if x, y := subscriptionToken(link); y > x {
				take(at+x, at+y, "TOKEN")
			}
		case scheme == "sub":
			if y := wholeInBase64(link); y > 0 {
				take(at, at+y, "TOKEN")
			}
		case clientScheme(scheme):
			if x, y := queryValue(link, "url"); y > x && nodeUser(link[x:y]) {
				if u, err := url.PathUnescape(link[x:y]); err == nil && len(strings.Trim(pathOf(u), "/")) >= 12 {
					take(at+x, at+y, "TOKEN")
				}
			}
		case nodeScheme(scheme) || scheme == "ss" || scheme == "ssr" || scheme == "socks" || scheme == "socks5":
			if x, y := nodeCredential(scheme, link); y > x {
				take(at+x, at+y, "PASSWORD")
			} else if y := wholeInBase64(link); y > 0 {
				take(at, at+y, "PASSWORD")
			}
			if nodeScheme(scheme) {
				for _, name := range []string{"auth", "auth_str", "password", "obfs-password", "obfsParam"} {
					if x, y := queryValue(link, name); y-x >= 4 && nodeUser(link[x:y]) {
						take(at+x, at+y, "PASSWORD")
					}
				}
			}
		}
	}
}

// linkScheme says proxyLinkSpans reads the links of scheme.
func linkScheme(scheme string) bool {
	switch scheme {
	case "http", "https", "sub", "ss", "ssr", "socks", "socks5":
		return true
	}
	return clientScheme(scheme) || nodeScheme(scheme)
}

// nodeCredential is where link, without its scheme, has the credential
// before its host.
func nodeCredential(scheme, link string) (int, int) {
	if scheme == "ss" {
		// the method as written and its key in base64, whose / needn't be
		// escaped
		if method, rest, _ := strings.Cut(link, ":"); strings.HasPrefix(method, "2022-blake3-") {
			key, _, ok := strings.Cut(rest, "@")
			if ok && len(key) >= 16 && strings.Trim(key, alnum+"+/=%:_-") == "" {
				return len(method) + 1, len(method) + 1 + len(key)
			}
		}
	}
	user, _, ok := strings.Cut(link, "@")
	if !ok {
		return 0, 0
	}
	if nodeScheme(scheme) {
		if len(user) < 6 || strings.ContainsAny(user, "/?#") || !nodeUser(user) {
			return 0, 0
		}
		return 0, len(user)
	}
	// Shadowsocks and SOCKS: the user and the password in base64
	if text, is := textInBase64(user); is && strings.Contains(text, ":") {
		return 0, len(user)
	}
	return 0, 0
}

// wholeInBase64 is how much of link, without its scheme, is a whole node in
// base64, or 0. A host's name decodes to no text.
func wholeInBase64(link string) int {
	n := 0
	for n < len(link) && strings.IndexByte(alnum+"+/_-=", link[n]) >= 0 {
		n++
	}
	if n < 16 {
		return 0
	}
	if text, ok := textInBase64(link[:n]); !ok || !strings.ContainsAny(text, ":{") {
		return 0
	}
	return n
}

// subscriptionToken is where link, a web address without its scheme, has a
// subscription's token: /sub/<token>, /<uuid>/clash, and /link/<token> and
// /s/<token> where the query names a client to write it for.
func subscriptionToken(link string) (int, int) {
	path := link
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	at := strings.IndexByte(path, '/')
	if at < 0 {
		return 0, 0
	}
	named := sync.OnceValue(func() bool { return namesClient(link) })
	before := ""
	for at < len(path) {
		at++
		seg, rest, _ := strings.Cut(path[at:], "/")
		end := at + len(strings.TrimRight(seg, ").,;]}"))
		switch strings.ToLower(before) {
		case "sub", "subs", "subscribe", "subscription":
			if end-at >= 16 && drawnToken(path[at:end]) {
				return at, end
			}
		case "link", "s", "api":
			if end-at >= 12 && drawnToken(path[at:end]) && named() {
				return at, end
			}
		}
		if uuidRe.MatchString(seg) {
			next, _, _ := strings.Cut(rest, "/")
			switch strings.ToLower(next) {
			case "sub", "sub64", "clash", "clash-meta", "clashmeta", "singbox", "sing-box", "all.txt":
				return at, at + len(seg)
			}
		}
		before = seg
		at += len(seg)
	}
	return 0, 0
}

// namesClient is whether link's query says which client it is for.
func namesClient(link string) bool {
	return slices.ContainsFunc(clientWords, func(w string) bool { a, b := queryValue(link, w); return b > a })
}

// queryValue is where link has the value of its query's name, 0 and 0 where
// it has none.
func queryValue(link, name string) (int, int) {
	at := strings.IndexByte(link, '?')
	if at < 0 {
		return 0, 0
	}
	for at++; ; {
		end := len(link)
		if i := strings.IndexAny(link[at:], "&#"); i >= 0 {
			end = at + i
		}
		if k, _, ok := strings.Cut(link[at:end], "="); ok && strings.EqualFold(k, name) {
			return at + len(k) + 1, end
		}
		if end == len(link) || link[end] == '#' {
			return 0, 0
		}
		at = end + 1
	}
}

// pathOf is what u has after its host.
func pathOf(u string) string {
	_, rest, _ := strings.Cut(u, "://")
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		return rest[i:]
	}
	return ""
}

// nodeUser is whether v, a node's user, is a credential and not the word a
// guide has in its place.
func nodeUser(v string) bool {
	if variableLike(v) {
		return false
	}
	switch strings.ToLower(v) {
	case "password", "passwd", "your-password", "your_password", "yourpassword", "username", "your-uuid", "your_uuid", "private-key", "privatekey", "userinfo":
		return false
	}
	return true
}

// textInBase64 is the text v is in base64, of either alphabet, padded or
// not, where it is text.
func textInBase64(v string) (string, bool) {
	v = strings.NewReplacer("-", "+", "_", "/", "%3D", "", "%3d", "").Replace(v)
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil || len(b) == 0 {
		return "", false
	}
	// a node's name can be in any language, its account is in ASCII
	for _, c := range b[:min(len(b), 16)] {
		if c < ' ' && c != '\n' && c != '\r' && c != '\t' || c == 0x7f {
			return "", false
		}
	}
	return string(b), true
}

// drawnToken is a token as one is drawn, not the words of a page's address
// (getting-started-with-2024): a UUID, or what changes between small,
// capital and digit four times or more.
func drawnToken(v string) bool {
	if uuidRe.MatchString(v) {
		return true
	}
	turns, last := 0, byte(0)
	for _, c := range []byte(v) {
		kind := byte('a')
		switch {
		case c == '-' || c == '_' || c == '=':
			continue
		case c >= '0' && c <= '9':
			kind = '0'
		case c >= 'A' && c <= 'Z':
			kind = 'A'
		}
		if last != 0 && kind != last {
			turns++
		}
		last = kind
	}
	return turns >= 4
}

// nodeNames are the protocols whose users are UUIDs.
var nodeNames = []string{"vless", "vmess", "tuic"}

// nodeNear is how far from its account's UUID a config names the protocol.
const nodeNear = 400

// nodeIDSpans are the UUIDs that are a node's account in a client's or a
// server's config: under uuid near the protocol (Clash, sing-box), and under
// id in a text about one beside what only such a user has (Xray, V2Ray).
func nodeIDSpans(s string) (found []span) {
	var named []int // where s names a protocol, in order
	for _, p := range nodeNames {
		for from := 0; ; {
			i := indexFoldASCII(s[from:], []byte(p))
			if i < 0 {
				break
			}
			named = append(named, from+i)
			from += i + len(p)
		}
	}
	if len(named) == 0 {
		return nil
	}
	slices.Sort(named)
	near := func(a, b int) bool {
		i, _ := slices.BinarySearch(named, a-nodeNear)
		return i < len(named) && named[i] < b+nodeNear
	}
	server := sync.OnceValue(func() bool { return strings.Contains(s, `"clients"`) })
	for from := 0; ; {
		i := strings.IndexByte(s[from:], '-')
		if i < 0 {
			return found
		}
		a := from + i - 8
		b := a + uuidLen
		from += i + 1
		if a < 0 || b > len(s) || !uuidRe.MatchString(s[a:b]) || b < len(s) && wordByte(s[b]) {
			continue
		}
		from = b
		var is bool
		switch fieldOfUUID(s, a) {
		case "uuid":
			is = near(a, b)
		case "id":
			beside := s[max(0, a-nodeNear/2):min(len(s), b+nodeNear/2)]
			is = strings.Contains(beside, `"alterId"`) || strings.Contains(beside, `"flow"`) || strings.Contains(beside, `"encryption"`) ||
				strings.Contains(beside, `"clients"`) && near(a, b) || strings.Contains(beside, `"email"`) && server()
		}
		if is {
			found = append(found, span{a, b, "PASSWORD", ByRule, 0, false, knownByUnknown, ""})
		}
	}
}

// uuidLen is how long a UUID is as written.
const uuidLen = 36

// fieldOfUUID is uuid or id where the value at s[a:] is that field's, as a
// config has one ("id": "…", uuid: …, uuid=…), and nothing where it isn't.
func fieldOfUUID(s string, a int) string {
	key := strings.TrimRight(s[max(0, a-24):a], " \t\"'")
	if key == "" || strings.IndexByte(":=", key[len(key)-1]) < 0 {
		return ""
	}
	key = strings.TrimRight(key[:len(key)-1], " \t\"'")
	n := len(key)
	for n > 0 && (wordByte(key[n-1]) || key[n-1] == '-') {
		n--
	}
	if name := strings.ToLower(key[n:]); name == "uuid" || name == "id" {
		return name
	}
	return ""
}
