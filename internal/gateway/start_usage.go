package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/yetone/magpie/internal/provider"
)

// A Messages client may read the prompt's size from message_start alone.
// Grok Build does: its context meter and its usage's input are
// message_start's input_tokens, cache_read_input_tokens and
// cache_creation_input_tokens, and nothing message_delta says changes
// them, the same counts there included (uk.jent on Discord, Grok Build
// 2.0.14: a 42,037-token prompt, 40,000 of it read from the cache and
// 2,000 written, shown as "44 / 512k" when message_start said 37 and the
// cache came on message_delta). Anthropic's own message_start says all
// three. An upstream that counts the prompt by then (Anthropic, Gemini, a
// Chat stream that counts on its first chunk) is told as it counted.
//
// Most others count it only at the reply's end: a Chat stream's last
// chunk (every plugin that answers in Chat, Devin's among them), a
// Responses stream's response.completed, a relay or plugin whose own
// message_start is zero. Holding message_start until then would hold the
// whole reply, so such a message_start tells magpie's estimate of the
// request it answers instead (estimateWithImages: its text at four
// characters a token, an image at imageTokens), all of it as
// input_tokens, as no cache was counted yet: the prompt's size, which is
// what a meter reads, near enough. message_delta still tells the
// upstream's own count, the cache apart, and nothing is booked from the
// estimate (the ledger reads the upstream's events and bytes, never what
// the client is told).
//
// A client that reads both takes message_delta's: Claude Code keeps, of
// each input field, message_delta's value when it is above zero and
// message_start's otherwise; the SDKs' MessageStream and magpie's own
// gatherMessages replace each field message_delta names. So the estimate
// is never added to the count, only stands in until it comes. A magpie
// that reads such a stream from another magpie (a group routed to a
// second magpie, plugins#2699) takes message_delta's prompt in place of
// message_start's whenever it counts one, a 0 input too
// (deltaCountsPrompt), so its own client is told, and its ledger books,
// no estimate. A message_delta that counts nothing leaves message_start's,
// though, which is all an upstream's own could mean by it: Cursor's tool
// steps count nothing until the turn's end, and a second magpie booked
// each at the estimate, at the input's full price (Anotiaww on X). So a
// magpie is told no estimate, only what the upstream counted, and makes
// its own for its client. What is left: a reply whose final input_tokens
// is 0 (the whole prompt read from the cache) keeps the estimate as input
// in Claude Code's sum, and an upstream that counts nothing at all leaves
// the estimate as the only number a client sees.
//
// An upstream's message_start that named a prompt, however small, is
// left as it said: whether its count leaves the cache out for later or
// the prompt really is that size, only the upstream knows.

// startUsage is the usage message_start tells: u, the upstream's count by
// then, or, when it counted no prompt yet, req's estimate as its input,
// unless req came from another magpie.
func startUsage(u Usage, req *Request) aUsage {
	out := u.anthropic()
	out.ServerToolUse, out.Deferred = nil, nil
	if u.prompt() == 0 && req != nil && !req.toMagpie {
		out.InputTokens, _ = estimateWithImages(req)
	}
	return out
}

// startFill gives a Messages stream relayed as it came a message_start
// that tells the prompt (startUsage) when the upstream's counted none.
// Only the stream's first event is read: a line after it goes as it came,
// held no longer than its own end.
type startFill struct {
	// estimate is the request's estimated prompt, asked once, when a
	// message_start that counts none is found
	estimate func() int
	done     bool
	buf      []byte
}

// startFillFor is the startFill for a reply to a Messages request, r with
// body, relayed as it came; nil for any other, and for another magpie's.
func startFillFor(r *http.Request, proto provider.Protocol, sse bool, body []byte) *startFill {
	if proto != provider.Anthropic || !sse || magpieAsks(r) {
		return nil
	}
	return &startFill{estimate: func() int {
		req, err := parseIn(proto, body, false)
		if err != nil || req == nil {
			return 0
		}
		n, _ := estimateWithImages(req)
		return n
	}}
}

// write takes the next bytes of the stream and gives back what can go
// on: everything once the first event's data is past, the lines before
// it as each ends.
func (f *startFill) write(b []byte) []byte {
	if f.done && len(f.buf) == 0 {
		return b
	}
	f.buf = append(f.buf, b...)
	i := lineEnded(f.buf, len(b))
	if i < 0 {
		return nil
	}
	out := f.lines(f.buf[:i+1])
	f.buf = append(f.buf[:0], f.buf[i+1:]...)
	if f.done {
		out = append(out, f.buf...)
		f.buf = nil
	}
	return out
}

// flush is what write still holds: a line the stream ended inside.
func (f *startFill) flush() []byte {
	b := f.buf
	f.buf = nil
	return b
}

// lines is whole lines of the stream, the first event's data line given
// the prompt's estimate when it is a message_start that counted none.
func (f *startFill) lines(b []byte) []byte {
	if f.done {
		return b
	}
	var out []byte
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i+1], b[i+1:]
		} else {
			b = nil
		}
		body := bytes.TrimRight(line, "\r\n")
		data, ok := bytes.CutPrefix(body, []byte("data:"))
		if f.done || !ok {
			out = append(out, line...)
			continue
		}
		f.done = true
		nb, ok := f.filled(bytes.TrimSpace(data))
		if !ok {
			out = append(out, line...)
			continue
		}
		out = append(append(append(out, "data: "...), nb...), line[len(body):]...)
	}
	return out
}

// filled is a message_start event's data with the estimate as its input,
// and whether it was a message_start that counted no prompt.
func (f *startFill) filled(data []byte) ([]byte, bool) {
	if !bodyHas(data, "message_start") {
		return nil, false
	}
	var ev map[string]json.RawMessage
	if json.Unmarshal(data, &ev) != nil {
		return nil, false
	}
	var typ string
	if json.Unmarshal(ev["type"], &typ) != nil || typ != "message_start" {
		return nil, false
	}
	var msg map[string]json.RawMessage
	if json.Unmarshal(ev["message"], &msg) != nil || msg == nil {
		return nil, false
	}
	usage := map[string]json.RawMessage{}
	if raw := msg["usage"]; len(raw) > 0 && string(raw) != "null" {
		if json.Unmarshal(raw, &usage) != nil || usage == nil {
			return nil, false
		}
		var u aUsage
		if json.Unmarshal(raw, &u) != nil || u.InputTokens+u.CacheReadInputTokens+u.CacheCreationInputTokens != 0 {
			return nil, false
		}
	}
	n := f.estimate()
	if n <= 0 {
		return nil, false
	}
	usage["input_tokens"] = json.RawMessage(strconv.Itoa(n))
	for _, k := range []string{"cache_creation_input_tokens", "cache_read_input_tokens", "output_tokens"} {
		if _, ok := usage[k]; !ok {
			usage[k] = json.RawMessage("0")
		}
	}
	var err error
	if msg["usage"], err = marshalPlain(usage); err != nil {
		return nil, false
	}
	if ev["message"], err = marshalPlain(msg); err != nil {
		return nil, false
	}
	nb, err := marshalPlain(ev)
	return nb, err == nil
}
