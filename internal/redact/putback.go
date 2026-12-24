package redact

import (
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// What magpie put back in a vendor's answer, and where.
//
// A vendor that signs a turn (Anthropic's thinking signature, Gemini's
// thoughtSignature, a bridge that serves Gemini through Anthropic's API)
// takes the turn back only as it wrote it. What it wrote where it was sent
// a placeholder is that placeholder; magpie put the value back on the way
// to the agent, and the agent sends the turn back with the value. There,
// and only there, the value goes back as its placeholder. Everywhere else
// the turn's text is the vendor's own: a word it wrote that a rule took
// as a password elsewhere ("pass", from postgres://demo:pass@…) is the
// vendor's word, and swapped for the placeholder it broke the turn's
// signature, and every later request of the conversation was turned away
// (500 "Signed GenAI history contains content outside its Part layout",
// _iryssss on X, v0.1.6896). So were turns from before the value was ever
// masked.
//
// What is remembered of a value put back is a keyed hash of the value and
// the restoredWindow bytes of its text before it, as the agent has the
// text: decoded, for a tool call's arguments streamed as JSON text, and
// across a stream's events (Writer). Where fewer bytes come before it,
// what comes before it from the text's start; and a value near the start
// of one event's piece of a text is remembered from that piece's start
// too, for an agent that keeps each piece a part of its own. Nothing of
// the value itself is kept. The hashes are kept as sentSpans keeps a
// text's places, in the same two generations and on disk (sent_file.go),
// so a restart, or another session, takes a turn back as it went.
const restoredWindow = 16

// putBack is a value put back, and where it starts in the text put back.
type putBack struct {
	v  string
	at int
}

// trail follows a text as it is put back: the last restoredWindow bytes
// of it the agent has, decoded when the text is JSON (a tool call's
// arguments), and whether they are the text from its start (for JSON
// text, the start of the string they are in).
type trail struct {
	json  bool
	whole bool
	turn  int // the event it last had a piece in, by Writer.turn
	tail  []byte
	// JSON text: in a string, after a backslash (1) or in a \uXXXX's
	// digits (2 to 5), the digits so far, and a high surrogate waiting
	// for the low one
	inStr bool
	esc   int8
	hex   rune
	high  rune
}

// feed follows s, the next of the text put back.
func (t *trail) feed(s string) {
	if !t.json {
		t.push(s)
		return
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case !t.inStr:
			if c == '"' {
				t.inStr, t.whole, t.tail, t.high = true, true, t.tail[:0], 0
			}
		case t.esc == 1:
			t.esc = 0
			switch c {
			case 'u':
				t.esc, t.hex = 2, 0
			case 'n':
				t.pushByte('\n')
			case 't':
				t.pushByte('\t')
			case 'r':
				t.pushByte('\r')
			case 'b':
				t.pushByte('\b')
			case 'f':
				t.pushByte('\f')
			default:
				t.pushByte(c)
			}
		case t.esc >= 2:
			d := hexDigit(c)
			if d < 0 {
				t.esc = 0
				continue
			}
			t.hex = t.hex<<4 | rune(d)
			if t.esc++; t.esc == 6 {
				t.esc = 0
				t.pushRune(t.hex)
			}
		case c == '\\':
			t.esc = 1
		case c == '"':
			t.inStr = false
		default:
			t.pushByte(c)
		}
	}
}

func hexDigit(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func (t *trail) pushRune(r rune) {
	if utf16.IsSurrogate(r) {
		if r < 0xdc00 {
			t.high = r
			return
		}
		if t.high != 0 {
			r = utf16.DecodeRune(t.high, r)
		}
	}
	t.high = 0
	var b [utf8.UTFMax]byte
	t.push(string(b[:utf8.EncodeRune(b[:], r)]))
}

func (t *trail) pushByte(c byte) {
	t.high = 0
	t.tail = append(t.tail, c)
	t.trim()
}

func (t *trail) push(s string) {
	if len(s) >= restoredWindow {
		t.tail, t.whole = append(t.tail[:0], s[len(s)-restoredWindow:]...), false
		return
	}
	t.tail = append(t.tail, s...)
	t.trim()
}

func (t *trail) trim() {
	if n := len(t.tail); n > restoredWindow {
		t.tail, t.whole = append(t.tail[:0], t.tail[n-restoredWindow:]...), false
	}
}

// context is what a value put back here is remembered by: the window
// before it, or the text before it from the start; "" when neither is
// known (outside a JSON string).
func (t *trail) context() string {
	switch {
	case t.json && !t.inStr:
		return ""
	case len(t.tail) >= restoredWindow:
		return "~" + string(t.tail[len(t.tail)-restoredWindow:])
	case t.whole:
		return "^" + string(t.tail)
	}
	return ""
}

// contexts follows out, a text put back with backs, and adds to keys what
// each value of backs is remembered by.
func (t *trail) contexts(out string, backs []putBack, keys []string) []string {
	last := 0
	for _, pb := range backs {
		if pb.at < last || pb.at > len(out) {
			continue
		}
		t.feed(out[last:pb.at])
		last = pb.at
		if c := t.context(); c != "" {
			keys = append(keys, putBackKey(c, pb.v))
		}
	}
	t.feed(out[last:])
	return keys
}

func putBackKey(context, v string) string { return context + "\x00" + v }

// shapeBacks is where each made-up key's value put back in s (as got
// counts them) is in it. restoreShapes puts them back all at once, so
// this is every place of the value in s: one the vendor wrote itself in
// the same piece of text is taken for one put back. Called with mu held.
func shapeBacks(s string, got map[string]int) []putBack {
	var out []putBack
	for f, n := range got {
		v := values[f]
		if n == 0 || v == "" {
			continue
		}
		for i := 0; ; {
			j := strings.Index(s[i:], v)
			if j < 0 {
				break
			}
			out = append(out, putBack{v: v, at: i + j})
			i += j + len(v)
		}
	}
	slices.SortFunc(out, func(a, b putBack) int { return a.at - b.at })
	return out
}

// rememberPutBack keeps keys (putBackKey), each a value put back where it
// was.
func rememberPutBack(keys []string) {
	if len(keys) == 0 {
		return
	}
	curKey := key()
	sks := make([]sentKey, 0, len(keys))
	for _, k := range keys {
		sks = append(sks, sentKeyFor(curKey, k, sentRestored, Options{}, false))
	}
	sentMemo.Lock()
	defer sentMemo.Unlock()
	loadSent()
	for _, sk := range sks {
		if _, ok := sentMemo.cur.get(sk); ok {
			continue
		}
		if sentAdd(sk, nil) {
			sentChanged(sk)
		}
	}
}

// putBackAt says magpie put s[a:b] back where it stands in s, a text of a
// turn the vendor signed, as the agent sends it back.
func putBackAt(curKey []byte, s string, a, b int) bool {
	c := "^" + s[:a]
	if a >= restoredWindow {
		c = "~" + s[a-restoredWindow:a]
	}
	sk := sentKeyFor(curKey, putBackKey(c, s[a:b]), sentRestored, Options{}, false)
	sentMemo.Lock()
	defer sentMemo.Unlock()
	loadSent()
	if _, ok := sentMemo.cur.get(sk); ok {
		return true
	}
	if _, ok := sentMemo.old.get(sk); ok {
		sentAdd(sk, nil) // still in use: kept past the next turnover
		return true
	}
	return false
}
