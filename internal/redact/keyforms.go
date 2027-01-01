package redact

import (
	"encoding/base64"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// Keys that have no head of their own (vendorkeys.go) and often no name
// beside them either: a program prints one alone, or in a column. They are
// told by their form and by where they stand. A WireGuard key is 32 bytes in
// base64 and no more, and the private key in the first column of
// wg show wg0 dump went as written (#12133).

// keyBlockNames are what stands after BEGIN and END in a file that holds a
// private key and isn't the PRIVATE KEY block the first of rules has.
const keyBlockNames = `(?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?|OpenVPN (?:Static key V1|tls-crypt-v2 (?:client|server) key)`

var (
	keyBlockHead = lazyre.New(`-{4,5} ?BEGIN (?:` + keyBlockNames + `) ?-{4,5}`)
	keyBlockTail = lazyre.New(`-{4,5} ?END (?:` + keyBlockNames + `) ?-{4,5}`)
)

// keyFormRules are the ones a pattern tells.
var keyFormRules = []rule{
	// OpenVPN's static key and tls-crypt-v2 keys, and the SSH2 file of an
	// encrypted private key, which has four dashes and not five
	{kind: "PRIVATE_KEY", re: lazyre.New(`-----BEGIN OpenVPN (?:Static key V1|tls-crypt-v2 (?:client|server) key)-----[\s\S]+?-----END OpenVPN [A-Za-z0-9 -]+?-----`), markers: []string{"BEGIN OpenVPN "}},
	{kind: "PRIVATE_KEY", re: lazyre.New(`---- BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY ----[\s\S]+?---- END (?:[A-Z0-9]+ )*PRIVATE KEY ----`), markers: []string{"PRIVATE KEY ----"}},
	// minisign's and signify's secret key, which begins with its algorithm,
	// EdScB2, Ed\0\0B2 or EdBK; a public key is 56 characters
	{kind: "PRIVATE_KEY", re: lazyre.New(`RW(?:RTY0Iy|QAAEIy|RCSw)[A-Za-z0-9+/]{100,}={0,2}`), markers: []string{"RWRTY0Iy", "RWQAAEIy", "RWRCSw"}, bound: alnum + "+/"},
	// the same file in base64 once more, as Tauri's updater has its key
	{kind: "PRIVATE_KEY", re: lazyre.New(`dW50cnVzdGVkIGNvbW1lbnQ6I[A-Za-z0-9+/]{100,}={0,2}`), markers: []string{"dW50cnVzdGVkIGNvbW1lbnQ6I"}, bound: alnum + "+/", ok: signingSecret},
	// ZeroTier's identity.secret: the address, 0, the public key and the
	// private one
	{kind: "PRIVATE_KEY", re: lazyre.New(`(?:^|[^0-9A-Za-z])[0-9a-f]{10}:0:[0-9a-f]{128}:([0-9a-f]{128})`), markers: []string{":0:"}, bound: alnum},
	// an onion service's key, as Tor's ADD_ONION takes and gives it
	{kind: "PRIVATE_KEY", re: lazyre.New(`ED25519-V3:([A-Za-z0-9+/]{86}==)`), markers: []string{"ED25519-V3:"}},
	// a pre-shared key by its short name: psk= in wpa_supplicant.conf and
	// NetworkManager, "psk": in a config, wifiPsk. In quotes it is the
	// network's password, spaces and all. upskill: names none.
	{kind: "SECRET", re: lazyre.New(`(?:(?:^|[^A-Za-z0-9])(?i:psk)|[a-z0-9]Psk)[ \t]*=[ \t]*"([^"\r\n\\]{8,63})"`), fold: []string{"psk"}, ok: notVariableLike},
	{kind: "SECRET", re: lazyre.New(`(?:(?:^|[^A-Za-z0-9])(?i:psk)|[a-z0-9]Psk)` + quote + `[ \t]*[:=][ \t]*` + quote + `(` + secretCh + `{8,})`), fold: []string{"psk"}, spots: fieldSpots(8, pskNamed), ok: secretValue, field: true},
	// ipsec.secrets: 203.0.113.1 : PSK "…", or the key in base64 or hex
	{kind: "SECRET", re: lazyre.New(`:[ \t]*(?:PSK|XAUTH|EAP|NTLM)[ \t]+"([^"\r\n\\]{4,})"`), markers: []string{"PSK", "XAUTH", "EAP", "NTLM"}, ok: notVariableLike},
	{kind: "SECRET", re: lazyre.New(`:[ \t]*(?:PSK|XAUTH|EAP|NTLM)[ \t]+(0[sx][A-Za-z0-9+/=]{8,})`), markers: []string{"PSK", "XAUTH", "EAP", "NTLM"}},
	// .pgpass: host:port:database:user:password, a line of its own
	{kind: "PASSWORD", re: lazyre.New(`(?m)(?:^|")(?:[ \t]*\d+(?:→|\t))?[A-Za-z0-9_.*-]+:(?:54\d\d|6432|6543|\*):[^\s:"]+:[^\s:"]+:([^\s:"\\]{4,})[ \t]*(?:\r?$|[\\"])`),
		markers: []string{":54", ":6432:", ":6543:", ":*:"}, ok: notVariableLike},
	// /etc/shadow and .htpasswd: what a password can be guessed from
	{kind: "PASSWORD", re: lazyre.New(`(?m)(?:^|")(?:[ \t]*\d+(?:→|\t))?[A-Za-z0-9_.@-]+:!?(\$(?:1|5|6|7|y|gy|apr1|2[abxy])\$[^:\s"\\]{20,})(?::\d*:|[ \t]*(?:\r?$|[\\"]))`),
		markers: []string{":$", ":!$"}},
}

// signingSecret is whether v is a minisign secret key's file in base64, not
// a public key's.
func signingSecret(v string) bool {
	text, _ := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	line, _, _ := strings.Cut(string(text), "\n")
	return strings.Contains(line, "secret key")
}

// keyFormSpans are the keys no single pattern tells: the rest of a private
// key's file that was cut, and the keys of 32 bytes nothing names.
func keyFormSpans(s string) []span {
	return append(cutKeySpans(s), key32Spans(s)...)
}

// fieldKeySpans is found, what the rules find in s, as the field s is in has
// it: without a key of 32 bytes that is all of s where the field is none of
// a secret's, and with each that is all of a tool's argument. The rules are
// asked of a text wherever it is (memoRules), so it can't be told there.
func fieldKeySpans(s string, found []span, o Options) []span {
	if !o.Secrets || !o.inField {
		return found
	}
	if t := strings.TrimSpace(s); len(t) == key32Len && key32At(t, 0, key32Len) {
		if !key32Field(o.field, o.args) {
			found = slices.DeleteFunc(slices.Clone(found), func(f span) bool { return f.kind == "SECRET" && f.end-f.start == key32Len })
		}
		return found
	}
	if !o.args || o.field != "arguments" {
		return found
	}
	found = slices.Clone(found) // the memo's own
	for a, b := nextKey32(s, 0); b > 0; a, b = nextKey32(s, b) {
		if name, ok := fieldBefore(s, a); ok && b < len(s) && s[b] == '"' && key32Field(name, true) {
			found = append(found, span{a, b, "SECRET", ByRule, 0, false, knownByUnknown, ""})
		}
	}
	return found
}

// key32Field says 32 bytes in base64 that are all of the field called key
// are a secret. In a tool call's arguments and its result they are, but for
// a field named for something else, a checksum or a nonce. Elsewhere the
// field is the protocol's: what is said in it can be a key a command
// printed, and a user's id (user, safety_identifier) is the vendor's to
// read.
func key32Field(key string, args bool) bool {
	lower := lowerASCII(key)
	switch {
	case containsAny(lower, key32Secret):
		return true
	case containsAny(lower, key32Public):
		return false
	case args:
		return !isID(lower) && !containsAny(lower, []string{"nonce", "salt", "cursor", "etag", "cache", "commit", "trace"})
	}
	switch key {
	case "text", "content", "input", "output", "result", "thinking", "system", "instructions", "prompt", "stdout", "stderr":
		return true
	}
	return false
}

// cutKeySpans are the lines of a private key whose file was cut: head -5 of
// one has no END line, and tail -5 no BEGIN, so the rule for the whole block
// finds neither.
func cutKeySpans(s string) (found []span) {
	if !strings.Contains(s, "PRIVATE KEY") && !strings.Contains(s, "OpenVPN ") {
		return nil
	}
	heads, tails := keyBlockHead.FindAllStringIndex(s, -1), keyBlockTail.FindAllStringIndex(s, -1)
	if n := len(heads); n > 0 {
		// any but the last ends, for the rule of a whole block, at a later
		// one's END
		if h := heads[n-1]; len(tails) == 0 || tails[len(tails)-1][0] < h[1] {
			if a, b := keyLinesAfter(s, h[1]); b > a {
				found = append(found, span{a, b, "PRIVATE_KEY", ByRule, 0, false, knownByUnknown, ""})
			}
		}
	}
	if len(tails) > 0 && (len(heads) == 0 || heads[0][0] > tails[0][0]) {
		if a, b := keyLinesBefore(s, tails[0][0]); b > a {
			found = append(found, span{a, b, "PRIVATE_KEY", ByRule, 0, false, knownByUnknown, ""})
		}
	}
	return found
}

// keyLinesAfter is from the first to the last of the lines of base64 that
// begin at s[i], past the headers an encrypted or a PGP key has
// (DEK-Info: …) and the number a tool writes before each line. The last may
// be a short one.
func keyLinesAfter(s string, i int) (from, to int) {
	from = -1
	for {
		i = pastBreaks(s, i)
		i += len(linePrefix(s[i:]))
		if n := blockHeader(s[i:]); from < 0 && n > 0 {
			i += n
			continue
		}
		end := i
		for end < len(s) && keyByte(s[end]) {
			end++
		}
		short := end-i < 16
		if short && (from < 0 || end == i || lowerASCII(s[i+1:end]) == s[i+1:end] && !strings.ContainsAny(s[i:end], digits+"+/=")) {
			break // no key, or a word of the text after it
		}
		if end < len(s) && strings.IndexByte(" \t\r\n\\\"'`<.", s[end]) < 0 && s[end] < 0x80 {
			break // no whole word: func main()
		}
		if from < 0 {
			from = i
		}
		to, i = end, pastGap(s, end)
		if short || i == len(s) || strings.IndexByte("\r\n\\", s[i]) < 0 {
			break
		}
	}
	return max(from, 0), to
}

// blockHeader is how long the header s begins with is, Name: value up to
// its line's end, and 0 where it begins with none.
func blockHeader(s string) int {
	i := 0
	for i < len(s) && (alnumByte(s[i]) || s[i] == '-') {
		i++
	}
	if i == 0 || !strings.HasPrefix(s[i:], ": ") {
		return 0
	}
	n := strings.IndexByte(s, '\n')
	if esc := strings.Index(s, `\n`); esc >= 0 && (n < 0 || esc < n) {
		n = esc
	}
	return max(n, 0)
}

// keyLinesBefore is the same of the lines that end before s[i].
func keyLinesBefore(s string, i int) (from, to int) {
	from = -1
	for first := true; ; first = false {
		end := i - len(linePrefixBefore(s[:i]))
		end = len(strings.TrimRight(s[:end], "\r\n\\ \t"))
		start := strings.LastIndexAny(s[:end], "\n\"") + 1
		start += len(linePrefix(s[start:end]))
		line := s[start:end]
		if line == "" || len(line) < 16 && !first || !allBase64(line) {
			break
		}
		if from < 0 {
			to = end
		}
		from, i = start, strings.LastIndexAny(s[:start], "\n\"")+1
		if i == 0 || s[i-1] == '"' {
			break // the text's first line, or a JSON string's
		}
	}
	if from < 0 || to-from < 16 {
		return 0, 0
	}
	return from, to
}

// pastBreaks is i past the white space at s[i:], an escaped line break (\n)
// as one.
func pastBreaks(s string, i int) int {
	for i < len(s) {
		switch {
		case strings.IndexByte(" \t\r\n", s[i]) >= 0:
			i++
		case s[i] == '\\' && i+1 < len(s) && strings.IndexByte("nrt\n\r\t", s[i+1]) >= 0:
			i += 2
		default:
			return i
		}
	}
	return i
}

// linePrefix is what a tool writes before a line it shows, the line's number
// and an arrow or a tab, a quote's > or a diff's -, with the spaces there.
func linePrefix(s string) string {
	i := 0
	blanks := func() {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
	}
	blanks()
	n := i
	for n < len(s) && '0' <= s[n] && s[n] <= '9' {
		n++
	}
	if n > i && n-i < 7 {
		for _, mark := range []string{"→", "\t", ":", "|", " |", "\\\t"} {
			if strings.HasPrefix(s[n:], mark) {
				i = n + len(mark)
				break
			}
		}
	} else if i < len(s) && (s[i] == '>' || s[i] == '|' || s[i] == '-') {
		i++
	}
	blanks()
	return s[:i]
}

// linePrefixBefore is the linePrefix s ends with, after its last line break.
func linePrefixBefore(s string) string {
	line := s[strings.LastIndexByte(s, '\n')+1:]
	if linePrefix(line) == line {
		return line
	}
	return ""
}

// keyByte is a character of base64 in its standard alphabet.
func keyByte(c byte) bool { return alnumByte(c) || c == '+' || c == '/' || c == '=' }

func allBase64(s string) bool {
	for i := range len(s) {
		if !keyByte(s[i]) {
			return false
		}
	}
	return true
}

// key32Len is how long 32 bytes are in base64: 43 characters and an =.
const key32Len = 44

// key32At says s[a:b] is 32 bytes in base64, made up by a program, that are
// no part of something longer.
func key32At(s string, a, b int) bool {
	// the 43rd character has the last four bits and two zeros
	if a < 0 || b < len(s) && keyByte(s[b]) || strings.IndexByte("AEIMQUYcgkosw048", s[b-2]) < 0 {
		return false
	}
	if a > 0 && (keyByte(s[a-1]) && s[a-1] != '=' || s[a-1] == '_') &&
		!(a > 1 && s[a-2] == '\\' && strings.IndexByte("ntr", s[a-1]) >= 0) {
		return false
	}
	var seen [256]bool
	kinds := 0
	for _, c := range []byte(s[a : b-1]) {
		if !keyByte(c) || c == '=' {
			return false
		}
		if !seen[c] {
			seen[c] = true
			kinds++
		}
	}
	// of 64 characters, 43 by chance are about 31 different ones; AAAA…=
	// is one
	return kinds >= 16 && s[a:b] != emptySHA256
}

// nextKey32 is the first key of 32 bytes at or after s[from], b 0 where
// there is none.
func nextKey32(s string, from int) (a, b int) {
	for {
		i := strings.IndexByte(s[from:], '=')
		if i < 0 {
			return 0, 0
		}
		from += i + 1
		if key32At(s, from-key32Len, from) {
			return from - key32Len, from
		}
	}
}

// emptySHA256 is the digest of nothing, which code has as a constant.
const emptySHA256 = "47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="

// key32Spans are the keys of 32 bytes in base64 that stand where a secret
// does: a WireGuard private or pre-shared key, and what
// openssl rand -base64 32 prints. So many bytes are a SHA-256 digest and a
// public key too, which go as written where anything says they are one:
//
//   - one after a name is what the name says (key32Named);
//   - two beside each other are a line of wg show … dump or
//     … preshared-keys (key32Pair);
//   - one alone on its line is a key a command printed or a file holds;
//   - any other is one where the text is about WireGuard.
func key32Spans(s string) (found []span) {
	take := func(a, b int) {
		found = append(found, span{a, b, "SECRET", ByRule, 0, false, knownByUnknown, ""})
	}
	about, looked, from := false, false, 0
	for {
		a, b := nextKey32(s, from)
		if b == 0 {
			return found
		}
		from = b
		if c := pastGap(s, b); c > b && c+key32Len <= len(s) && s[c+key32Len-1] == '=' && key32At(s, c, c+key32Len) {
			d := c + key32Len
			first, second := key32Pair(s[d:])
			if first {
				take(a, b)
			}
			if second {
				take(c, d)
			}
			from = d
			continue
		}
		secret, public := key32Named(s, a)
		if !secret && !public {
			secret, public = aloneOnLine(s, a, b)
		}
		switch {
		case public:
		case secret:
			take(a, b)
		default:
			if !looked {
				about, looked = aboutWireGuard.MatchString(s), true
			}
			// before an address, a time or a count is a peer, by its
			// public key: wg show wg0 allowed-ips
			if about && !peerColumn(s, a, b) {
				take(a, b)
			}
		}
	}
}

var aboutWireGuard = lazyre.New(`(?i)wireguard|\bwg[ \t]+(?:show|showconf|genkey|genpsk|pubkey|set|setconf|addconf|syncconf)\b|\bwg-quick\b|\[Interface\]|\bAllowed ?IPs\b|\[wireguard_`)

// pastGap is i past the spaces and tabs at s[i:], an escaped tab as one.
func pastGap(s string, i int) int {
	for i < len(s) {
		switch {
		case s[i] == ' ' || s[i] == '\t':
			i++
		case s[i] == '\\' && i+1 < len(s) && (s[i+1] == 't' || s[i+1] == '\t'):
			i += 2
		default:
			return i
		}
	}
	return i
}

// key32Pair says which of two keys side by side is a secret, by rest, what
// is after them: an interface's line has its private key, its public key,
// the port and the mark; a peer's its public key, the pre-shared key and the
// endpoint. With nothing after them they can be either (wg show wg0
// preshared-keys; a private key and its public one), and both are.
func key32Pair(rest string) (first, second bool) {
	next := rest[pastGap(rest, 0):]
	if next == "" || next == rest || strings.IndexByte("\r\n\\", next[0]) >= 0 {
		return true, true
	}
	n := 0
	for n < len(next) && '0' <= next[n] && next[n] <= '9' {
		n++
	}
	port := n > 0 && n <= 5 && (n == len(next) || strings.IndexByte(" \t\r\n\\", next[n]) >= 0)
	return port, !port
}

// peerColumn says s[a:b] begins its line and is followed by another column,
// as a peer's public key is in what wg show prints of each peer.
func peerColumn(s string, a, b int) bool {
	c := pastGap(s, b)
	return c > b && c < len(s) && (s[c] == '(' || s[c] == '[' || '0' <= s[c] && s[c] <= '9')
}

// The words in the name of a key that say it is a secret, and the ones that
// say it is none: a public key, a peer (wg names one by its public key), a
// digest. A file's .key is a secret's unless it is a public.key.
var (
	key32Secret = []string{"priv", "secret", "shared", "psk", "私钥", "私鑰", "密钥", "密鑰"}
	key32Public = []string{"pub", "peer", "hash", "sha", "digest", "sum", "fingerprint", "integrity", "cert", "etag", "公钥", "公鑰"}
)

// pskNamed says a name ends as a pre-shared key's short one does.
func pskNamed(name string) bool {
	return strings.HasSuffix(lowerASCII(name), "psk") || beyondASCII(name)
}

// bareKeyAt is fieldAt for a field called key and no more, which in
// public key: … isn't all of its name.
func bareKeyAt(s string, a, b int) bool {
	before := lowerASCII(s[max(0, a-24):a])
	i := strings.LastIndex(before, "key")
	return !(i > 0 && strings.HasSuffix(strings.TrimRight(before[:i], " \t"), "public")) && fieldAt(s, a, b)
}

// key32Named is what the name right before s[a] says of the key there:
// private key: …, PublicKey = …, "psk": "…", sha256-…, and a file's name
// from grep, privatekey:…. Before a : or a - with no space, a name that
// doesn't say secret is one of something else: h1:… in a go.sum,
// cache.nixos.org-1:….
func key32Named(s string, a int) (secret, public bool) {
	start := max(0, a-64)
	t := s[start:a]
	t = t[strings.LastIndexByte(t, '\n')+1:]
	name := strings.TrimRight(t, " \t\"'`\\=:-")
	tight := name != "" && len(t)-len(name) == 1 && strings.IndexByte(":-", t[len(t)-1]) >= 0
	name = lowerASCII(name)
	word := func(s string) string {
		i := len(s)
		for i > 0 && (tokenByte(s[i-1]) || s[i-1] == '.' || s[i-1] == '/' || s[i-1] >= 0x80) {
			i--
		}
		return s[i:]
	}
	last := word(name)
	if last == "key" || last == "keys" {
		last = word(strings.TrimRight(strings.TrimSuffix(name, last), " \t")) + " " + last
	}
	if containsAny(last, key32Secret) {
		return true, false
	}
	if containsAny(last, key32Public) {
		return false, true
	}
	if strings.HasSuffix(last, ".key") {
		return true, false
	}
	return false, tight
}

// aloneOnLine says whether nothing but s[a:b] is on its line, apart from the
// line's number or an interface's name (wg show all private-key), which is
// how a secret is printed; and whether what is above it says it is none: it
// is the last line of a longer value in base64, or what a command that
// digests or that gives a public key printed. A string of a JSON text begins
// a line too, and one that is the key and no more is what its field says.
func aloneOnLine(s string, a, b int) (secret, public bool) {
	field, quoted := fieldBefore(s, a)
	if quoted && s[b:] != "" && s[b] == '"' {
		return key32Field(field, false), false
	}
	rest := s[pastGap(s, b):]
	if rest != "" && strings.IndexByte("\r\n", rest[0]) < 0 && !(len(rest) > 1 && rest[0] == '\\' && strings.IndexByte("nr\r\n", rest[1]) >= 0) {
		return false, false
	}
	start := strings.LastIndexByte(s[:a], '\n') + 1
	if strings.HasSuffix(s[start:a], `\n`) {
		start = a // after a line break, escaped
	}
	if quoted {
		return true, false
	}
	if q := strings.LastIndexByte(s[start:a], '"') + 1; q > 0 {
		if _, ok := fieldBefore(s, start+q); ok {
			start += q
		}
	}
	if lead := s[start:a]; lead != "" && linePrefix(s[start:b]) != lead && !interfaceColumn(lead) {
		return false, false
	}
	before := lineBefore(s[:start])
	before = before[len(linePrefix(before)):]
	if len(before) >= 40 && allBase64(before) && before[len(before)-1] != '=' ||
		len(before) <= 400 && containsAny(lowerASCII(before), key32Said) {
		return false, true
	}
	return true, false
}

// lineBefore is the last line of s, with a \u escape in it, which
// unescapedView has five line breaks for (pubkey \u003c key), no end of it.
func lineBefore(s string) string {
	s = strings.TrimRight(s, "\r\n\\ \t")
	i := len(s)
	for {
		i = strings.LastIndexByte(s[:i], '\n')
		if i < 0 || !strings.HasSuffix(s[:i+1], "\\\n\n\n\n\n") {
			return s[i+1:]
		}
		i -= 5
	}
}

// fieldBefore is the name of the JSON field whose string begins at s[at].
func fieldBefore(s string, at int) (name string, ok bool) {
	t := s[max(0, at-64):at]
	t, ok = strings.CutSuffix(t, `"`)
	if !ok {
		return "", false
	}
	t, ok = strings.CutSuffix(strings.TrimRight(t, " \t"), ":")
	if !ok {
		return "", false
	}
	t, ok = strings.CutSuffix(strings.TrimRight(t, " \t"), `"`)
	return t[strings.LastIndexByte(t, '"')+1:], ok
}

// interfaceColumn says lead is a network interface's name, 15 characters at
// most, and a tab.
func interfaceColumn(lead string) bool {
	name := strings.TrimRight(lead, "\t\\")
	if name == "" || len(name) == len(lead) || len(name) > 15 || !strings.Contains(lead, "\t") {
		return false
	}
	for i := range len(name) {
		if !tokenByte(name[i]) && strings.IndexByte("=+.", name[i]) < 0 {
			return false
		}
	}
	return true
}

// key32Said are the words of a command, or of a line above, that say what is
// under it is no secret: openssl dgst -sha256, wg pubkey.
var key32Said = []string{"pubkey", "public", "sha256", "sha-256", "sha2", "dgst", "digest", "hash", "checksum", "fingerprint", "integrity"}
