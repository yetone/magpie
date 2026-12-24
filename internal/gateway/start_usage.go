package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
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
// whole reply, so such a message_start tells a client that reads it alone
// (readsStartAlone) magpie's estimate of the request it answers instead
// (estimateWithImages: its text at four characters a token, an image at
// imageTokens), all of it as input_tokens, as no cache was counted yet:
// the prompt's size, which is what a meter reads, near enough.
// message_delta still tells the upstream's own count, the cache apart, and
// nothing is booked from the estimate (the ledger reads the upstream's
// events and bytes, never what the client is told).
//
// Any other client is told 0 there, as its upstream said, and the count on
// message_delta. One that reads both puts them together field by field,
// each in its own way, and an estimate all in input_tokens beside a count
// whose input_tokens is 0 (the whole prompt read from the cache) comes out
// right in some of them only. Claude Code keeps, of each input field,
// message_delta's value when it is above zero and message_start's
// otherwise, so it added the estimate to the cache: 108,722 and 136,095
// for a prompt of 136,095, and it compacted a conversation at half its
// window (#9429, AriesZhou on X). Cindy Desktop takes the larger of the
// two, so any turn read mostly from the cache was counted near twice
// (#9530). Pi, Goose, OpenCode, the AI SDK (from 2.0.58 and 3.0.10 on) and
// the SDKs' MessageStream, Hermes on it, take each field message_delta
// names, a 0 too: the estimate never reached their count. So a client
// magpie can't name is told none. One that reads both counts right; one
// that reads message_start alone (an older AI SDK) is told what its
// upstream said, a meter that shows too little, where the estimate would
// have the first lose half its window. Another found to read it alone goes
// into readsStartAlone.
//
// What that costs: a reply whose upstream counts no prompt at its end
// either tells them 0 throughout, as before the estimate was. Claude Code's
// meter then says 0% for that reply (2.1.356), and it compacts by its own
// estimate of the conversation (2.1.312 too; both tried against a
// stand-in). An estimate on message_delta would mend the meter and be
// booked for a count: Claude Code writes that usage into its session files.
// A count of 1 there is worse: Claude Code drops its own estimate for it
// and never compacts until the upstream refuses the prompt (#10550).
//
// Another magpie is told none either, only what the upstream counted, and
// decides for its own client: a message_delta that counts nothing leaves
// message_start's, which is all an upstream's own could mean by it
// (Cursor's tool steps count nothing until the turn's end), and it booked
// each such step at the estimate, at the input's full price (Anotiaww on
// X). One on an older version still tells its estimate; message_delta's
// prompt takes its place whenever it counts one, a 0 input too
// (deltaCountsPrompt, plugins#2699).
//
// An upstream's message_start that named a prompt, however small, is
// left as it said: whether its count leaves the cache out for later or
// the prompt really is that size, only the upstream knows.

// readsStartAlone is whether r's client reads the prompt's size from
// message_start and never from message_delta: Grok Build, its fork Kigi and
// Grok App, which runs it; and Cursor's local agent runtime, which is Cursor
// Private Inference and the agent host of Grok Build 2.0 (#8838). Its
// Anthropic provider sets the prompt and the cache's share on message_start
// and takes output_tokens alone from message_delta (Cursor 3.12.6's
// cursor-local-agent-runtime, read in its source, not tried). The program
// is told by its User-Agent and Grok Build's session headers, whatever key
// an app that runs it was given, then by the key magpie wrote it. Claude
// Code is itself on any key.
func readsStartAlone(r *http.Request) bool {
	if r == nil || magpieAsks(r) || fromClaudeCode(r.Header) {
		return false
	}
	ua := r.Header.Get("User-Agent")
	if cursorUA(ua) || r.Header.Get(grokSessionHeader) != "" || r.Header.Get("X-Grok-Conv-Id") != "" {
		return true
	}
	for _, a := range []string{usage.AgentOf(ua), agentOf(r)} {
		switch a {
		case "grok", "kigi", "grok-app", "cursor-local":
			return true
		}
	}
	return false
}

// startUsage is the usage message_start tells: u, the upstream's count by
// then, or, when it counted no prompt yet and req's client reads it there
// alone (toldTo), req's estimate as its input.
func startUsage(u Usage, req *Request) aUsage {
	out := u.anthropic()
	out.ServerToolUse, out.Deferred = nil, nil
	if u.prompt() == 0 && req != nil && req.startAlone {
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
// body, relayed as it came, when its client reads the prompt there alone;
// nil for any other.
func startFillFor(r *http.Request, proto provider.Protocol, sse bool, body []byte) *startFill {
	if proto != provider.Anthropic || !sse || !readsStartAlone(r) {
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
		// asked once: it holds the request's body, which the rest of the
		// reply would keep
		f.estimate = nil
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
