package gateway

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"strings"
	"sync/atomic"
	"unsafe"
)

// bodyHas is bytes.Contains(b, sep) for the request path's many "is this
// key in the body at all" checks. Most of their needles begin with a
// quote, the commonest byte in JSON: bytes.Index stops at every quote,
// soon gives up on that, and compares at every byte of the body, ~45
// times a request. A 2 MB body spent ~9 ms a request there, a third of
// the gateway's CPU (BenchmarkLargeRequest). bodyHas looks for the
// needle's rarest byte instead, which the CPU finds many bytes at a
// time, and compares the needle only where that byte is.
func bodyHas(b []byte, sep string) bool { return bodyIndex(b, sep) >= 0 }

// bodyIndex is bytes.Index(b, sep), found as bodyHas finds it.
func bodyIndex(b []byte, sep string) int {
	if len(sep) < 2 {
		return indexStr(b, sep)
	}
	if len(b) < 1024 {
		return indexSmall(b, sep)
	}
	if s, whole := seenOf(b); s != nil {
		return s.index(b, sep, whole)
	}
	n := needleIn(b, sep)
	return n.index(b)
}

// indexSmall is bodyIndex for a body under 1 KB, most often an event of
// a reply, which a dozen needles are looked for in. It stops where sep's
// rarest byte is, by the table; strings.Index stops at its first, which
// an event holds in many places (the r of "reasoning" in "object",
// "created" and "finish_reason"). Over the needles each event of a Chat
// stream is asked for, ~3.5 times faster. A needle that stops too often
// goes on by strings.Index.
func indexSmall(b []byte, sep string) int {
	k := rarestByte(sep)
	c := sep[k]
	for i, misses := k, 0; i < len(b); misses++ {
		j := bytes.IndexByte(b[i:], c)
		if j < 0 {
			return -1
		}
		at := i + j - k
		if at+len(sep) > len(b) {
			return -1
		}
		if string(b[at:at+len(sep)]) == sep {
			return at
		}
		i += j + 1
		if misses >= 8 {
			if n := indexStr(b[at+1:], sep); n >= 0 {
				return at + 1 + n
			}
			return -1
		}
	}
	return -1
}

// needle is a text looked for in one body, and what the search has learned
// of that body: kept from one place found to the next (bodyHasValue,
// bodyCount), it isn't learned again after each.
type needle struct {
	sep  string
	k    int  // sep's rarest byte in the body, where the search stops
	q    int  // sep's rarest byte that base64 never holds, or -1
	pair bool // stopping at k alone was too often: two bytes are looked for
	l    int  // with pair, the second
}

func needleIn(b []byte, sep string) needle {
	return needle{sep: sep, k: rarestIn(b, sep), q: notBase64Byte(sep)}
}

// nextRarest is the byte of sep that b holds least but for its byte k, as
// rarestIn has it.
func nextRarest(b []byte, sep string, k int) int {
	var n [256]uint16 // all 0 for a body too short to sample: byteRank says
	if len(b) >= sampledBody {
		n = sampleOf(b).count
	}
	l := -1
	for i := range len(sep) {
		if i != k && (l < 0 || n[sep[i]] < n[sep[l]] || n[sep[i]] == n[sep[l]] && byteRank[sep[i]] <= byteRank[sep[l]]) {
			l = i
		}
	}
	return l
}

// index is bodyIndex in b, the body the needle was made for or a part of
// it, stopping where sep's byte k is.
func (n *needle) index(b []byte) int {
	if len(b) < 1024 || len(n.sep) < 2 {
		return indexStr(b, n.sep)
	}
	if n.pair {
		return n.indexPair(b)
	}
	sep, k, c := n.sep, n.k, n.sep[n.k]
	pictures := n.q >= 0 && base64ish[c]
	misses, inPicture := 0, 0
	for i := k; i < len(b); {
		j := bytes.IndexByte(b[i:], c)
		if j < 0 {
			return -1
		}
		at := i + j - k
		if at+len(sep) > len(b) {
			return -1
		}
		if string(b[at:at+len(sep)]) == sep {
			return at
		}
		i += j + 1
		// base64 holds c every ~64 bytes and q never: a few stops in a
		// row inside it, and the next sep can start no sooner than q's
		// next place says, which the CPU finds past the whole picture
		if pictures {
			if inBase64(b, i-1) {
				inPicture++
			} else {
				inPicture = 0
			}
			if inPicture >= 4 {
				inPicture = 0
				from := at + 1
				p := bytes.IndexByte(b[from+n.q:], sep[n.q])
				if p < 0 {
					return -1
				}
				i = from + p + k
				continue
			}
		}
		// a needle of only common bytes stops too often, each stop as
		// long as ~128 bytes of the search for two of them at once: what
		// is left is searched so
		if misses++; misses > 64 && misses*128 > i {
			n.pair, n.l = true, nextRarest(b, sep, k)
			if p := n.indexPair(b[at+1:]); p >= 0 {
				return at + 1 + p
			}
			return -1
		}
	}
	return -1
}

// eightOf times a byte is that byte eight times over.
const eightOf = 0x0101010101010101

// bothBytes sets the top bit of each byte where p holds c's and q holds
// d's. The lowest bit set is always such a byte's; one over it may be a
// byte off by one, which the search reads the needle at to tell.
func bothBytes(p, q, c, d uint64) uint64 {
	x := (p ^ c) | (q ^ d) // a byte of it is 0 where both are
	return (x - eightOf) &^ x & (eightOf << 7)
}

// indexPair is index stopping where b holds two of sep's bytes, its
// rarest, as far apart as sep has them. A needle whose every byte is
// common ("tools", "name", "input") stops the CPU's search for one byte
// every few dozen bytes, and strings.Index, which such a needle went to,
// reads 4 GB a second; this reads 32 bytes a turn, in four words, ~18 GB a
// second, and stops where both are, once in a few KB of a conversation. A
// picture is passed as in index.
func (n *needle) indexPair(b []byte) int {
	sep, k, l := n.sep, n.k, n.l
	c, d := eightOf*uint64(sep[k]), eightOf*uint64(sep[l])
	most := len(b) - max(k, l) - 32 // the last place a turn can start at
	i := 0
	for i <= most {
		if n.q >= 0 && inBase64(b, i+8) {
			p := bytes.IndexByte(b[i+n.q:], sep[n.q])
			if p < 0 {
				return -1
			}
			i += p
		}
		for stop := min(i+4096, most+1); i < stop; i += 32 {
			p, q := (*[32]byte)(b[i+k:]), (*[32]byte)(b[i+l:])
			z0 := bothBytes(binary.LittleEndian.Uint64(p[0:8]), binary.LittleEndian.Uint64(q[0:8]), c, d)
			z1 := bothBytes(binary.LittleEndian.Uint64(p[8:16]), binary.LittleEndian.Uint64(q[8:16]), c, d)
			z2 := bothBytes(binary.LittleEndian.Uint64(p[16:24]), binary.LittleEndian.Uint64(q[16:24]), c, d)
			z3 := bothBytes(binary.LittleEndian.Uint64(p[24:32]), binary.LittleEndian.Uint64(q[24:32]), c, d)
			if z0|z1|z2|z3 == 0 {
				continue
			}
			for w, z := range [4]uint64{z0, z1, z2, z3} {
				for ; z != 0; z &= z - 1 {
					at := i + w*8 + bits.TrailingZeros64(z)/8
					if at+len(sep) > len(b) {
						return -1
					}
					if string(b[at:at+len(sep)]) == sep {
						return at
					}
				}
			}
		}
	}
	if p := indexStr(b[i:], sep); p >= 0 {
		return i + p
	}
	return -1
}

// bodyCount is bytes.Count(b, sep), counted no further than most.
func bodyCount(b []byte, sep string, most int) int {
	n := needleIn(b, sep)
	if s, _ := seenOf(b); s != nil {
		if s.words.lack(sep) {
			return 0
		}
		if at, past := s.pastIn(b); past != nil && past.index(b[at:at+past.n], n) < 0 {
			over := len(sep) - 1
			head, rest := b[:min(len(b), at+over)], b[max(0, at+past.n-over):]
			c := n.count(head, most)
			return c + n.count(rest, most-c)
		}
	}
	return n.count(b, most)
}

// count is how many times b holds the needle, counted no further than most.
func (n *needle) count(b []byte, most int) int {
	for i, c := 0, 0; ; c++ {
		if c == most {
			return c
		}
		p := n.index(b[i:])
		if p < 0 {
			return c
		}
		i += p + len(n.sep)
	}
}

// base64ish is base64's alphabet, its padding and the backslash of an
// escaped "\/": what a picture's data holds.
var base64ish = func() (t [256]bool) {
	for _, c := range []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=\\") {
		t[c] = true
	}
	return t
}()

// notBase64Byte is the index of sep's rarest byte that base64 never
// holds, or -1 when it has none.
func notBase64Byte(sep string) int {
	q := -1
	for i := range len(sep) {
		if !base64ish[sep[i]] && (q < 0 || byteRank[sep[i]] <= byteRank[sep[q]]) {
			q = i
		}
	}
	return q
}

// inBase64 says whether the 16 bytes around b[x] are all base64's.
func inBase64(b []byte, x int) bool {
	for _, c := range b[max(0, x-8):min(len(b), x+8)] {
		if !base64ish[c] {
			return false
		}
	}
	return true
}

// indexStr is strings.Index over b, which a []byte(sep) of a long
// needle would have copied to the heap on each call.
func indexStr(b []byte, sep string) int {
	return strings.Index(unsafe.String(unsafe.SliceData(b), len(b)), sep)
}

// commonBytes are the bytes JSON, English and code use most, commonest
// first; a byte not here is rarer than all of them.
const commonBytes = " \"etaoinsrhldcu:,mpf{}gy_wb.\nv/k-x0123456789TISACE\\"

// byteRank is a byte's place in commonBytes counted from the end: higher
// is commoner, 0 is rare.
var byteRank = func() (r [256]uint8) {
	for i := range len(commonBytes) {
		r[commonBytes[i]] = uint8(len(commonBytes) - i)
	}
	return r
}()

// rarestByte is the index of sep's rarest byte, the last of equals.
func rarestByte(sep string) int {
	k := 0
	for i := 1; i < len(sep); i++ {
		if byteRank[sep[i]] <= byteRank[sep[k]] {
			k = i
		}
	}
	return k
}

// rarestIn is the index of the byte of sep that b holds least, by a
// sample of b; a small body, which a stop too many costs little, goes by
// rarestByte. The table guessed wrong for an anonymised 424 KB Claude Code
// request: its 'v' (5709 places) for "advisor_ where '_' has 2705, its
// '\\' (23753) for image\/hei where '/' has 2418.
func rarestIn(b []byte, sep string) int {
	if len(b) < sampledBody {
		return rarestByte(sep)
	}
	n := &sampleOf(b).count
	k := 0
	for i := 1; i < len(sep); i++ {
		c, r := sep[i], sep[k]
		if n[c] < n[r] || n[c] == n[r] && byteRank[c] <= byteRank[r] {
			k = i
		}
	}
	return k
}

const (
	sampledBody = 64 << 10 // the size from which a body is sampled
	sampleParts = 32       // parts of it sampled, spread evenly
	samplePart  = 512      // bytes in each
)

// bodySample counts each byte in a sample of a body: 16 KB from 32
// places, made once for a body that a request asks for ~20 needles.
type bodySample struct {
	at    uintptr // the body's first byte; a number, so the body isn't kept
	n     int
	count [256]uint16
}

// samples are the bodies last sampled, a few for requests served at
// once. A body later given the place of one before reads that one's
// sample: a slower search at worst, never a wrong one, as any byte of the
// needle finds it.
var (
	samples    [4]atomic.Pointer[bodySample]
	sampleNext atomic.Uint32
)

func sampleOf(b []byte) *bodySample {
	at := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	// a part of a sampled body goes by its sample: bodyHasValue and
	// others look again from past each place found, and a new sample each
	// time cost more than the stops it saved
	for i := range samples {
		if s := samples[i].Load(); s != nil && s.at <= at && at+uintptr(len(b)) <= s.at+uintptr(s.n) {
			return s
		}
	}
	s := &bodySample{at: at, n: len(b)}
	step := len(b) / sampleParts
	for p := 0; p+samplePart <= len(b); p += step {
		for _, c := range b[p : p+samplePart] {
			s.count[c]++
		}
	}
	samples[sampleNext.Add(1)%uint32(len(samples))].Store(s)
	return s
}

// bodyHasBytes is bodyHas for a needle kept as bytes.
func bodyHasBytes(b, sep []byte) bool { return bodyIndex(b, bytesStr(sep)) >= 0 }

// bodyIndexBytes is bodyIndex for a needle kept as bytes.
func bodyIndexBytes(b, sep []byte) int { return bodyIndex(b, bytesStr(sep)) }

// bytesStr reads b as a string without copying it; b must not change
// while the string is in use.
func bytesStr(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) }

// bodyHasValue says whether b holds key, then spaces, a colon, spaces
// and one of vals: the regexp key\s*:\s*(vals...), \s being regexp's
// [\t\n\f\r ]. Such a regexp ran its machine from every "name" or "type"
// of a body, ~4% of a 2 MB request's CPU (BenchmarkLargeRequest);
// bodyHasValue finds the key as bodyHas does and looks only after it.
func bodyHasValue(b []byte, key string, vals ...string) bool {
	if s, _ := seenOf(b); s != nil {
		if s.words.lack(key) {
			return false
		}
		var room [8]string
		if vals = s.words.valuesLeft(vals, room[:]); len(vals) == 0 {
			return false
		}
		if at, past := s.pastIn(b); past != nil {
			end := at + past.n
			return past.hasValue(b[at:end], key, vals) || valueIn(b, 0, at, key, vals) >= 0 ||
				valueIn(b, end, len(b), key, vals) >= 0
		}
	}
	return valueIn(b, 0, len(b), key, vals) >= 0
}

// valueIn is where in b, of the places from from up to to, key is first
// with one of vals after it (bodyHasValue), or -1.
func valueIn(b []byte, from, to int, key string, vals []string) int {
	find := needleIn(b, key) // once: it looks again past each key found
	most := min(len(b), to+len(key)-1)
	for i := from; i < most; {
		n := find.index(b[i:most])
		if n < 0 {
			return -1
		}
		if j := skipRESpace(b, i+n+len(key)); j < len(b) && b[j] == ':' {
			j = skipRESpace(b, j+1)
			for _, v := range vals {
				if len(b)-j >= len(v) && string(b[j:j+len(v)]) == v {
					return i + n
				}
			}
		}
		i += n + 1
	}
	return -1
}

// skipRESpace is the index of b's first byte from i on that regexp's \s
// doesn't match.
func skipRESpace(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\n', '\f', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

// mayEscapeASCII says b holds a \u escape that may write a printable ASCII
// character, the only kind a key or a type word (image, tool_use,
// agent_message…) is spelled with. Without one, such a word is in b as it
// is or not at all, so a check for it as written is exact. Any \u was
// taken for one before: a conversation in Chinese, Japanese or Korean
// that its agent sends as \uXXXX escapes (Python's json.dumps does, and
// so do many relays) had every "has it an image" and "which tool calls did it
// make" check walk the whole conversation, several times a request.
// It errs toward yes: an escaped backslash before u00 counts too.
func mayEscapeASCII(b []byte) bool {
	s, whole := seenOf(b)
	if s == nil {
		return escapesASCII(b)
	}
	s.Lock()
	known := s.escape
	s.Unlock()
	if known < 0 || known > 0 && whole {
		return known > 0
	}
	may := s.escapes(b)
	if whole {
		s.Lock()
		defer s.Unlock()
		s.escape = -1
		if may {
			s.escape = 1
		}
	}
	return may
}

// escapesASCII is mayEscapeASCII, looked for in b.

func escapesASCII(b []byte) bool {
	lead := needleIn(b, asciiEscapeLead)
	for i := 0; ; {
		j := lead.index(b[i:])
		if j < 0 {
			return false
		}
		i += j + len(asciiEscapeLead)
		if i+1 >= len(b) {
			return true // a cut escape: can't tell
		}
		if hi, lo := b[i], b[i+1]; hi >= '2' && hi <= '7' && isHexDigit(lo) {
			return true
		}
	}
}

const asciiEscapeLead = `\u00`

func isHexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}
