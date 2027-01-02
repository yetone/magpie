package redact

import (
	"slices"
	"strings"
	"sync"
)

// An id a backend made (a UUID, 32 hex digits or more: a row's, a
// request's, a session's, a commit's) goes as written. The vendor's model
// reads it, matches it and writes it back into a tool call, and a backend
// looks it up by every one of its characters: one masked, or a piece of one,
// is a lookup that finds nothing or the wrong row. A piece of one is never
// a value of its own: the phone rule found 13800138000 at the end of
// …-a13800138000, the bank card rule 4111-1111-1111-9007 across a UUID's
// groups, and the id went half a placeholder. A whole one is masked only
// as a credential, in a field named for one (password=, api_key:,
// "refresh_token":), never in one named for an id (secret_id, token_id),
// a cursor (next_page_token), a request (Idempotency-Key, csrf_token), a
// digest (secret_hash) or a bare "key"; never as a serial number (sn:),
// and never as what the model takes it for (a name, an account), but for
// hex digits without hyphens it calls a secret (an API key in prose). What
// the user chose (their words, their rules) stays theirs.
//
// An element token cua-driver made for computer use is one too: s and the
// snapshot's counter in 8 hex digits, a colon and the element's index
// (s0000002a:14). The model clicks by it, and a masked one is a click on
// nothing (#3782). Its field is named for an element (element_token), not
// a credential. Without the index, s and 8 hex digits is one only as such
// a field's value: alone in a text it may be a student's number.

// noIDs is found without what is in an id of s, but for what the user
// or a rule pack chose explicitly and the credentials named for one.
func noIDs(s string, found []span) []span {
	var run hexRun
	return slices.DeleteFunc(found, func(f span) bool {
		if f.by == ByWord || f.yours() || f.plugin() {
			return false
		}
		l, r, ok := run.idAround(s, f.start, f.end)
		if !ok {
			return false
		}
		if f.start > l || f.end < r {
			return true // a piece of an id
		}
		switch f.by {
		case ByKnown:
			// masked before as what it is in full: a credential. Not an
			// element token: one the model labelled in prose a turn before
			// ("click s00000001") would be a click on nothing in every
			// element_token after it
			return elementToken(s, l, r)
		case ByModel:
			// a key the model found in prose: 32 hex digits it calls a
			// secret ("the api key is 9f8e…"); never a UUID or an element
			// token, nor a field's value whose name is not a credential's
			// ("key", cacheKey)
			return f.kind != "SECRET" || uuidRe.MatchString(s[l:r]) || elementToken(s, l, r) ||
				len(fieldWords(s, l)) > 0 && !credentialField(s, l) || nameOfField(s, l, r)
		case ByRule:
			switch f.kind {
			case "PASSWORD", "API_KEY", "TOKEN", "PRIVATE_KEY":
				return false
			case "WALLET_KEY":
				// taken only after a key's name (walletKeyAt): 64 hex
				// digits after --private-key are the key, not an id
				return false
			case "SECRET":
				// a short digest after a key's name in a sentence (密钥为
				// 5d41402abc4b2a76) is that key; in a field, as a long id
				if digestShaped(s[l:r]) && len(fieldWords(s, l)) == 0 {
					return false
				}
				return !credentialField(s, l)
			}
		}
		return true
	})
}

// idAround is the id that s[a:b] is in, or is: the run of hex digits and
// hyphens around it, when that run is a UUID or 32 hex digits or more, or
// s[a:b] when it is an element token. ok is false where s[a:b] reaches
// past such a run.
func idAround(s string, a, b int) (l, r int, ok bool) {
	return new(hexRun).idAround(s, a, b)
}

// hexRun is the run of hex digits and hyphens last looked at: a text of
// 12,000 phones with a hyphen between is one run, read once and not once for
// each of them, which took seconds.
type hexRun struct{ l, r int }

func (n *hexRun) idAround(s string, a, b int) (l, r int, ok bool) {
	if elementToken(s, a, b) {
		return a, b, true
	}
	for i := a; i < b; i++ {
		if !hexOrHyphen(s[i]) {
			return 0, 0, false
		}
	}
	if a < n.l || b > n.r || n.l == n.r {
		n.l, n.r = a, b
		for n.l > 0 && hexOrHyphen(s[n.l-1]) {
			n.l--
		}
		for n.r < len(s) && hexOrHyphen(s[n.r]) {
			n.r++
		}
	}
	l, r = n.l, n.r
	for l < r && s[l] == '-' {
		l++
	}
	for r > l && s[r-1] == '-' {
		r--
	}
	if a < l || b > r || !idShaped(s[l:r]) {
		return 0, 0, false
	}
	// a short digest is a word of its own, not the hex end of a longer
	// one (a key's sk_…deadbeef…)
	if digestShaped(s[l:r]) && (l > 0 && wordByte(s[l-1]) || r < len(s) && wordByte(s[r])) {
		return 0, 0, false
	}
	return l, r, true
}

// nameOfField says s[l:r] is a field's name, not its value: a JSON
// object's key ({"5d41402abc4b2a76": {…}}), as data keyed by a hash has
// it. A name is never a secret.
func nameOfField(s string, l, r int) bool {
	if l == 0 || s[l-1] != '"' {
		return false
	}
	i := r
	if i < len(s) && s[i] == '\\' {
		i++
	}
	if i >= len(s) || s[i] != '"' {
		return false
	}
	i++
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i < len(s) && s[i] == ':'
}

// elementToken says s[a:b] is an element token, or its snapshot's part
// (s0000002a, where the secret rule's value stops, at the colon): s and 8
// lowercase hex digits, then a colon and the index, with no letter, digit
// or _ on either side. Without an index, only the value of an element_token
// field is one ("element_token": "s00000001").
func elementToken(s string, a, b int) bool {
	if b-a < 9 || s[a] != 's' || a > 0 && wordByte(s[a-1]) {
		return false
	}
	for _, c := range []byte(s[a+1 : a+9]) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	end := a + 9
	if end < len(s) && s[end] == ':' {
		i := end + 1
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == end+1 {
			return false // a colon and no index
		}
		end = i
	}
	if b != a+9 && b != end || end < len(s) && wordByte(s[end]) {
		return false
	}
	return end > a+9 || elementField(fieldWords(s, a))
}

// elementField says a field's name words are cua-driver's element_token
// (elementToken, element-token): only that name, not any other with
// "element" in it (element_api_key, element_password), which is a
// credential's as before.
func elementField(words []string) bool {
	return slices.Equal(words, []string{"element", "token"})
}

func hexOrHyphen(c byte) bool {
	return c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// idShaped says v, hex digits and hyphens, is a UUID or 32 hex digits or
// more without a hyphen, or a shorter digest (digestShaped).
func idShaped(v string) bool {
	return uuidRe.MatchString(v) || len(v) >= 32 && !strings.Contains(v, "-") || digestShaped(v)
}

// digestShaped says v is a hash's hex digits short of 32: 16 to 31 of
// them in one case, letters and digits both, as a short commit, a 64-bit
// hash (xxhash, a cache's key) or a truncated sha256 is written
// (5d41402abc4b2a76). Data keyed by one went to the vendor as
// {{SECRET_…}} under "key", cacheKey or "token_hash", and a phone's form
// in the middle of one (9f13800138000abc) as half a placeholder (_kaichen
// on X, 10-28). Digits alone are a number's, a card's or a phone's.
func digestShaped(v string) bool {
	if len(v) < 16 || len(v) >= 32 {
		return false
	}
	var lower, upper, digits int
	for i := 0; i < len(v); i++ {
		switch c := v[i]; {
		case c >= '0' && c <= '9':
			digits++
		case c >= 'a' && c <= 'f':
			lower++
		case c >= 'A' && c <= 'F':
			upper++
		default:
			return false
		}
	}
	// a hash's digits are random: of 16, about 6 are letters and 10
	// digits. Two letters among digits are an IBAN's (DE89370400…) or a
	// code's, not a hash's.
	letters := lower + upper
	return (lower == 0 || upper == 0) && letters >= max(3, len(v)/8) && digits >= max(3, len(v)/8)
}

// credentialField says the field whose value starts at s[at] is named for
// a credential: refresh_token, DB_PASSWORD, x-api-key; not one named for
// an id, a cursor, a request or cua-driver's element_token, and not a
// bare "key".
func credentialField(s string, at int) bool {
	words := fieldWords(s, at)
	if len(words) == 0 {
		return saidCredential(s, at)
	}
	return credentialWords(words) || len(words) == 1 && words[0] == "key" && keyPhrase(s, at) // api key: …, Secret Key = …
}

// credentialWords says a name of these words (nameWords) is a credential's.
func credentialWords(words []string) bool {
	if len(words) < 2 && (len(words) == 0 || words[0] == "key") || elementField(words) {
		return false
	}
	switch words[len(words)-1] {
	case "id", "ids", "uuid", "guid":
		return false
	}
	for _, w := range words {
		switch w {
		case "page", "next", "cursor", "continuation", "csrf", "xsrf", "trace", "request", "idempotency", "sync", "nonce",
			"hash", "digest", "checksum", "sha", "fingerprint", "etag",
			// a key for finding data, not for getting in: cache_key,
			// cacheKey, object_key, dedupe_key
			"cache", "commit", "object", "blob", "file", "content", "revision", "rev", "partition", "shard", "bucket", "dedup", "dedupe", "lookup", "row", "sort":
			return false
		}
	}
	return true
}

// saidCredential is credentialField for a value named as a Chinese, Japanese
// or Korean text does it: 密钥：…, API Key：…, token 是 …, 密钥为：….
func saidCredential(s string, at int) bool {
	head := s[max(0, at-maxLabel):at]
	name := strings.TrimRight(head, labelJoints)
	if !strings.ContainsAny(head[len(name):], labelSeps) {
		return false
	}
	low := lowerASCII(name)
	for _, n := range foldKeyNames() {
		if of, ok := strings.CutSuffix(low, n); ok {
			for _, w := range []string{"分页", "分頁", "翻页", "翻頁", "下一页", "下一頁", "缓存", "緩存", "快取", "幂等", "请求", "請求"} {
				if strings.HasSuffix(of, w) {
					return false
				}
			}
			return true
		}
	}
	i := len(name)
	for i > 0 && strings.IndexByte(alnum+"_.-", name[i-1]) >= 0 {
		i--
	}
	words := nameWords(name[i:])
	return credentialWords(words) || len(words) == 1 && words[0] == "key" && keyPhrase(name, len(name))
}

// foldKeyNames are cjkKeyNames as lowerASCII has them.
var foldKeyNames = sync.OnceValue(func() []string { return lowerAll(cjkKeyNames) })

// cursorTokenWords says words (from nameWords) name a non-credential
// pagination or continuation cursor token (continuationToken, nextPageToken,
// NextContinuationToken, page_token, cursor_token, syncToken, resumeToken,
// nextToken, prevPageToken) — never a credential token such as
// page_access_token, session_resume_token, auth_next_token, or csrf_token (#10912).
func cursorTokenWords(words []string) bool {
	if len(words) < 2 || words[len(words)-1] != "token" {
		return false
	}
	switch words[len(words)-2] {
	case "page", "pagination", "next", "prev", "previous", "cursor", "continuation", "sync", "resume":
	default:
		return false
	}
	for _, w := range words[:len(words)-1] {
		switch w {
		case "access", "refresh", "auth", "authentication", "authorization", "authorisation",
			"api", "apikey", "session", "bearer", "secret", "private", "priv",
			"oauth", "jwt", "csrf", "xsrf", "login", "signin", "signing",
			"verify", "verification", "reset", "recovery", "invite",
			"password", "passwd", "pass", "passphrase", "key", "cookie",
			"credential", "credentials", "id":
			return false
		}
		if strings.Contains(w, "secret") || strings.Contains(w, "pass") ||
			strings.Contains(w, "auth") || strings.Contains(w, "cookie") ||
			strings.Contains(w, "cred") || strings.Contains(w, "key") {
			return false
		}
	}
	return true
}

// cursorTokenField says a field name holds a pagination/continuation cursor
// rather than a credential token (#10912).
func cursorTokenField(name string) bool {
	return cursorTokenWords(nameWords(name))
}

// cursorTokenAt says the field whose value starts at s[at] is named for a
// pagination/continuation cursor token (#10912).
func cursorTokenAt(s string, at int) bool {
	return cursorTokenWords(fieldWords(s, at))
}

// keyPhrase says the bare key whose value starts at s[at] is the second
// word of a credential's name in words: api key, access key, secret key,
// private key.
func keyPhrase(s string, at int) bool {
	before := strings.ToLower(s[max(0, at-24):at])
	i := strings.LastIndex(before, "key")
	if i < 0 {
		return false
	}
	before = strings.TrimRight(before[:i], " ")
	for _, w := range []string{"api", "access", "secret", "private", "signing", "license", "licence"} {
		if t, ok := strings.CutSuffix(before, w); ok && (t == "" || t[len(t)-1] == '_' || !wordByte(t[len(t)-1])) { // __API Key__
			return true
		}
	}
	return false
}

// fieldWords are the words of the name of the field whose value starts at
// s[at] (nameWords), none where no field's name is before it.
func fieldWords(s string, at int) []string {
	i := at
	for i > 0 && strings.IndexByte(" \t\"'\\", s[i-1]) >= 0 {
		i--
	}
	if i == 0 || s[i-1] != ':' && s[i-1] != '=' {
		return nil
	}
	i--
	for i > 0 && strings.IndexByte(" \t\"'\\", s[i-1]) >= 0 {
		i--
	}
	j := i
	for j > 0 && strings.IndexByte(alnum+"_.-", s[j-1]) >= 0 {
		j--
	}
	return nameWords(s[j:i])
}

// nameWords are a field's name's words in lower case: next_page_token,
// nextPageToken and X-Next-Page-Token are next, page, token.
func nameWords(name string) []string {
	var out []string
	w := []byte{}
	flush := func() {
		if len(w) > 0 {
			out = append(out, string(w))
			w = w[:0]
		}
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '_' || c == '-' || c == '.':
			flush()
		case c >= 'A' && c <= 'Z':
			if i > 0 && name[i-1] >= 'a' && name[i-1] <= 'z' {
				flush()
			}
			w = append(w, c+'a'-'A')
		default:
			w = append(w, c)
		}
	}
	flush()
	return out
}
