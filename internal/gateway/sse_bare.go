package gateway

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/yetone/magpie/internal/shelf"
)

// An upstream's event stream can end with its error written as a JSON
// object on a line of its own, no "data:" before it: Antigravity's Code
// Assist answered gemini-4-argon-high with a 200 stream, a few thinking
// events, then
//
//	{"error":{"code":400,"message":"Request contains an invalid argument.","status":"INVALID_ARGUMENT"}}
//
// and the end of the body (zRain on Discord). SSE has no such field, so
// every reader skipped the line, and the reply was told as one that
// "ended before it was complete" instead of the vendor's 400 (a request
// fault, not the account's). bareErrors hands such a line on as the data
// event it means, for every reader of the stream: the translated routes'
// decoders, a relayed stream's sniffer and held-stream scan, and the
// client a stream is relayed to as it came.

// bareLimit is how much of a bare JSON value is held while its lines come:
// past it, it is no error object, and goes on as it came.
const bareLimit = 1 << 20

// eventMost is the longest event of a stream, 48 MB of an image as base64.
// A provider's event without an end was held whole, by every stage of the
// relay, for as long as it went on.
var eventMost = 64 << 20

var errEventTooLong error = tooLongError("an event of the provider's stream is longer " + tooLongToHold)

// bareErrors is r with every line that is a JSON error object of its own
// (bareError) written as a data event. Lines that start anything else go
// on as they come, a line not yet ended included; only a line that may
// be such an object is held, until it ends (Google writes its errors
// pretty-printed elsewhere, so the lines after it too, until they parse).
func bareErrors(r io.Reader) io.Reader {
	return &bareErrorReader{r: r, blank: true}
}

type bareErrorReader struct {
	r io.Reader
	// waits, when not nil, is called before each read of r: what was read
	// is handed on, and the next may be long in coming (sseWriter.settled)
	waits func()
	in    []byte // read and not yet judged: a line not ended
	buf   []byte // in's buffer, what is read goes in after it
	out   []byte // judged, to hand on
	// view: out is lines of buf as they came, from viewAt on, not yet
	// handed on; what judge writes itself (a value held, an error event)
	// goes into own, with out copied there first
	view   bool
	viewAt int
	own    []byte
	// gone: how much of out was handed on; out's buffer is used again
	// once all of it was
	gone int
	err  error
	// mid: what went on last stopped inside a line, whose rest goes on
	// as it comes
	mid bool
	// all is how much was read of the stream
	all int64
	// long is how much of the event under way went on already
	long int
	// looked: how much of in, from its front, is known to hold no line's
	// end, and isn't looked through again when more is read after it
	looked int
	// bare is a JSON value's lines so far, held until they parse; the scan
	// fields track JSON string and nesting state incrementally so settle
	// calls json.Valid only when the outer { or [ closes.
	bare      []byte
	bareDepth int
	bareStr   bool
	bareEsc   bool
	bareDead  bool
	// begun is how the line under way starts, as much of it as tells a
	// data line, for a comment put inside one (strayComments)
	begun [5]byte
	began int
	// blank: the last line handed on was blank, or none was; an event
	// written in is set apart from a data line before it otherwise
	blank bool
}

// bareRead is how much bareErrorReader reads from its stream at a time.
const bareRead = 32 << 10

func (b *bareErrorReader) Read(p []byte) (int, error) {
	for b.gone == len(b.out) {
		if b.err != nil {
			if len(b.in) > 0 || len(b.bare) > 0 {
				b.judge(true)
				continue
			}
			b.free()
			return 0, b.err
		}
		// what is held of a line moves to the front of in's buffer, and
		// the stream is read into the room after it: a long reply's
		// every read was copied once more, into an in grown afresh as
		// judge took lines off its front, and judged into an out made
		// afresh each time (34 MB of a live magpie's 35 minutes)
		if len(b.buf)-len(b.in) < bareRead {
			was := b.buf
			if was == nil {
				// a reply's first buffer is the last one's, once that was
				// read to its end: ~32 KB a reply made afresh
				b.buf = bareBufs.Get()[:]
			} else {
				b.buf = make([]byte, max(2*len(b.buf), len(b.in)+bareRead))
			}
			b.in = b.buf[:copy(b.buf, b.in)]
			if cap(was) == bareRead {
				bareBufs.Put((*[bareRead]byte)(was))
			}
		} else {
			b.in = b.buf[:copy(b.buf, b.in)]
		}
		if b.waits != nil {
			b.waits()
		}
		n, err := b.r.Read(b.buf[len(b.in):])
		if k := b.strayComments(b.buf[len(b.in) : len(b.in)+n]); k > 0 {
			n -= k
			copy(b.buf[len(b.in):], b.buf[len(b.in)+k:len(b.in)+k+n])
		}
		b.in = b.in[:len(b.in)+n]
		b.err = err
		if b.all += int64(n); b.all > relayMost() && err == nil {
			// no half line is handed on to be told of instead
			b.in = b.in[:bytes.LastIndexByte(b.in, '\n')+1]
			b.err = errStreamTooLong()
		}
		if n > 0 {
			b.judge(false)
		}
	}
	n := copy(p, b.out[b.gone:])
	b.gone += n
	if b.gone == len(b.out) {
		b.out, b.gone, b.view = b.own[:0], 0, false
	}
	return n, nil
}

// strayComments is how much of x, just read, is comments the upstream put
// inside a data line of its own: a relay that keeps its client alive on a
// timer writes ": keepalive" between two pieces of its vendor's event, and
// every reader then has one line of both, JSON no client can parse (#7012:
// OpenCode ends the turn on it and doesn't ask again). They are dropped,
// for the line to go on with its own rest; magpie keeps its client alive
// itself.
func (b *bareErrorReader) strayComments(x []byte) int {
	k := 0
	if string(b.begun[:b.began]) == "data:" {
		for {
			n := strayComment(x[k:])
			if n == 0 {
				break
			}
			k += n
		}
	}
	line := x[k:]
	if i := bytes.LastIndexByte(line, '\n'); i >= 0 {
		b.began, line = 0, line[i+1:]
	}
	b.began += copy(b.begun[b.began:], line)
	return k
}

// strayComment is how long the comment is that x, going on inside a data
// line, starts with: 0 for the line's own rest. A line's JSON ends in a
// bracket, so what starts with a colon and reaches the line's end without
// one, or a quote, is none of it. The blank line after a comment goes with
// it, but not the two line ends that end the event itself.
func strayComment(x []byte) int {
	if len(x) == 0 || x[0] != ':' {
		return 0
	}
	n := bytes.IndexByte(x[:min(len(x), 128)], '\n') + 1
	if n == 0 || bytes.ContainsAny(x[:n], "\"{}[]") {
		return 0
	}
	ends, blank := 0, 0
	for at := n; ; ends++ {
		if bytes.HasPrefix(x[at:], []byte("\r\n")) {
			at += 2
		} else if bytes.HasPrefix(x[at:], []byte("\n")) {
			at++
		} else {
			break
		}
		if ends == 0 {
			blank = at - n
		}
	}
	if ends == 2 {
		return n
	}
	return n + blank
}

// bareBufs are bareErrorReader's first buffers, given back once a
// stream was read to its end and all of it handed on.
var bareBufs = shelf.Of[[bareRead]byte]{New: func() *[bareRead]byte { return new([bareRead]byte) }}

// free gives buf back at the stream's end: all of it was handed on, out
// is in own, and nothing reads buf again.
func (b *bareErrorReader) free() {
	if cap(b.buf) == bareRead {
		bareBufs.Put((*[bareRead]byte)(b.buf))
	}
	b.buf, b.in = nil, nil
}

// pass hands on x, lines of buf going on as they came: where they are,
// while they follow what out holds of buf. Every line was copied into
// out (~170 KB of a long reply, BenchmarkScratchLongStream). buf is read
// into again only once out is all handed on.
func (b *bareErrorReader) pass(x []byte) {
	if len(x) == 0 {
		return
	}
	at := cap(b.buf) - cap(x) // x's place in buf: in and its lines run to buf's end
	switch {
	case len(b.out) == 0:
		b.out, b.view, b.viewAt = x[:len(x):len(x)], true, at
	case b.view && b.viewAt+len(b.out) == at:
		b.out = b.buf[b.viewAt : at+len(x) : at+len(x)]
	default:
		b.write(x)
	}
}

// write hands on x, bytes of judge's own or not following what out
// holds: copied into own.
func (b *bareErrorReader) write(x []byte) {
	if b.view {
		b.own = append(b.own[:0], b.out...)
		b.out, b.view = b.own, false
	}
	b.out = append(b.out, x...)
	b.own = b.out
}

// judge moves what of in can be judged to out; at the body's end
// (eof) all of it.
func (b *bareErrorReader) judge(eof bool) {
	from := b.looked
	b.looked = 0
	for len(b.in) > 0 || eof && len(b.bare) > 0 {
		i := bytes.IndexByte(b.in[from:], '\n')
		if i >= 0 {
			i += from
		}
		from = 0
		if b.mid {
			// the rest of a line that went on already
			if i < 0 {
				b.under()
				return
			}
			b.pass(b.in[:i+1])
			b.long += i + 1
			b.in = b.in[i+1:]
			b.mid, b.blank = false, false
			continue
		}
		var line []byte
		switch {
		case i >= 0:
			line, b.in = b.in[:i+1], b.in[i+1:]
		case eof:
			line, b.in = b.in, b.in[:0]
		case b.bare == nil && !mayBeBare(b.in):
			// a line under way that can't be one: on now, as it came
			b.under()
			return
		case len(b.bare)+len(b.in) > bareLimit:
			// past the limit before it ended: no error object either
			if b.bare != nil {
				b.release()
			}
			b.under()
			return
		default:
			b.looked = len(b.in)
			return // held until it ends
		}
		t := bytes.TrimSpace(line)
		if b.bare != nil {
			if len(t) == 0 || sseField(t) {
				// an event's line: what was held was no JSON of its own
				b.release()
			} else {
				b.bare = append(b.bare, line...)
				if !b.bareDead {
					b.scanBare(line)
				}
				b.settle()
				continue
			}
		}
		if len(line) == 0 {
			continue
		}
		if len(t) > 0 && (t[0] == '{' || t[0] == '[') {
			b.bare = append([]byte{}, line...)
			b.bareDepth, b.bareStr, b.bareEsc, b.bareDead = 0, false, false, false
			b.scanBare(line)
			b.settle()
			continue
		}
		b.pass(line)
		b.blank = len(t) == 0
		switch {
		case b.blank:
			b.long = 0
		case sseField(t) && t[0] != ':':
			b.grown(len(line))
		}
	}
}

// under hands on what was read of a line that hasn't ended, as it came.
// An event grown past eventMost ends the stream: what reads it after this
// holds a line until it ends.
func (b *bareErrorReader) under() {
	n := len(b.in)
	b.pass(b.in)
	b.in = b.in[:0]
	b.mid = true
	b.grown(n)
}

// grown counts n more bytes of the event under way, and ends the stream
// once it is past what magpie holds of one.
func (b *bareErrorReader) grown(n int) {
	b.long += n
	if b.long > eventMost && (b.err == nil || b.err == io.EOF) {
		b.err = errEventTooLong
	}
}

// scanBare advances bare's JSON string and brace/bracket depth state over a
// newly appended line.
func (b *bareErrorReader) scanBare(line []byte) {
	for _, c := range line {
		if b.bareStr {
			if b.bareEsc {
				b.bareEsc = false
				continue
			}
			switch c {
			case '\\':
				b.bareEsc = true
			case '"':
				b.bareStr = false
			}
			continue
		}
		switch c {
		case '"':
			b.bareStr = true
		case '{', '[':
			b.bareDepth++
		case '}', ']':
			b.bareDepth--
			if b.bareDepth < 0 {
				b.bareDead = true
				return
			}
		}
	}
}

// settle hands on the bare value held once it parses: as a data event
// when it is an error, as it came when it isn't. One grown past
// bareLimit goes as it came.
func (b *bareErrorReader) settle() {
	if len(b.bare) > bareLimit {
		b.release()
		return
	}
	if b.bareDead || b.bareStr || b.bareDepth != 0 {
		return
	}
	t := bytes.TrimSpace(b.bare)
	if !json.Valid(t) {
		b.bareDead = true
		return
	}
	data, ok := bareError(t)
	if !ok {
		b.release()
		return
	}
	if !b.blank {
		b.write([]byte{'\n'})
	}
	b.write([]byte("data: "))
	b.write(data)
	b.write([]byte("\n\n"))
	b.bare, b.blank = nil, true
	b.bareDepth, b.bareStr, b.bareEsc, b.bareDead = 0, false, false, false
}

func (b *bareErrorReader) release() {
	b.write(b.bare)
	b.blank = len(bytes.TrimSpace(b.bare)) == 0
	b.bare = nil
	b.bareDepth, b.bareStr, b.bareEsc, b.bareDead = 0, false, false, false
}

// mayBeBare says whether a line begun with start may be a bare JSON
// value: nothing yet but spaces, or a { or [ first.
func mayBeBare(start []byte) bool {
	t := bytes.TrimLeft(start, " \t\r")
	return len(t) == 0 || t[0] == '{' || t[0] == '['
}

// sseField says whether a line is one of SSE's own: a field or a comment.
func sseField(t []byte) bool {
	for _, f := range [][]byte{[]byte("data:"), []byte("event:"), []byte("id:"), []byte("retry:"), []byte(":")} {
		if bytes.HasPrefix(t, f) {
			return true
		}
	}
	return false
}

// bareError is the data event a JSON value written on its own in an
// event stream stands for, when it is an error: Google's
// {"error":{"code","message","status"}}, OpenAI's {"error":{"message",
// "type","code"}}, Anthropic's {"type":"error","error":{…}}, or a list
// of one of them (Google's JSON array stream). On one line, its member
// order kept. Anything else is no event: SSE ignores it, as before.
func bareError(t []byte) ([]byte, bool) {
	if len(t) > 0 && t[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(t, &list) != nil || len(list) != 1 {
			return nil, false
		}
		t = bytes.TrimSpace(list[0])
	}
	if len(t) == 0 || t[0] != '{' {
		return nil, false
	}
	var v struct {
		Type  json.RawMessage `json:"type"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(t, &v) != nil {
		return nil, false
	}
	var typ string
	json.Unmarshal(v.Type, &typ)
	if !carries(v.Error) && typ != "error" {
		return nil, false
	}
	var one bytes.Buffer
	if json.Compact(&one, t) != nil {
		return nil, false
	}
	return one.Bytes(), true
}
