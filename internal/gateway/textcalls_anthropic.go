package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
)

// anthropicTextCalls does what textCallTidy does in a Messages reply
// relayed as it came (passthrough): a Messages client on a provider that
// speaks Messages itself (MiniMax, Kimi, GLM, DeepSeek and the relays in
// front of Claude), whose model wrote its calls into its text
// (packinggoodsllc_07668 on Discord: Claude Code through a routing group
// was shown <invoke name="ToolSearch">… as text). Only a translated reply
// was read for them before. Text from where a call begins is held, with
// its block's start while nothing of it has gone and its stop; at the
// message_delta the held calls become tool_use blocks after it and the
// reply stops for tool_use. Held text that isn't calls goes on as it came.
// A reply that came whole (no stream) is read as wholeTextCalls reads a
// Chat one.
//
// A reply carrying auto mode's review (safeguard_results, automode.go)
// goes as it came: Anthropic judged the calls it made by their ids, and a
// call made here would have an id it never judged, which Claude Code
// can't match to a verdict (xybio on Discord). Its text goes as text.
type anthropicTextCalls struct {
	names map[string]bool
	sse   bool
	buf   stageBuf

	idx       int    // the open text block's index
	text      bool   // a text block is being read
	startHeld []byte // its start, while none of its text has gone on
	stopHeld  []byte // its stop, while text of it is held
	pending   string
	held      string
	holds     growing // where held is joined
	holding   bool
	native    bool            // the reply made a call itself
	called    map[string]bool // the tools it called
	top       int             // one past the highest block index seen
}

func (t *anthropicTextCalls) write(b []byte) []byte {
	t.buf.add(b)
	if !t.sse {
		return nil
	}
	out := tidyEvents(&t.buf, t.event)
	return out
}

func (t *anthropicTextCalls) flush() []byte {
	b := t.buf.take()
	if !t.sse {
		return t.whole(b)
	}
	var out []byte
	if len(b) > 0 {
		out = t.event(b)
	}
	return append(out, t.release()...)
}

// messagesEvent is a Messages stream event of v.
func messagesEvent(typ string, v any) []byte {
	b, _ := marshalPlain(v)
	out := make([]byte, 0, len("event: \ndata: \n\n")+len(typ)+len(b))
	out = append(append(append(out, "event: "...), typ...), "\ndata: "...)
	return append(append(out, b...), "\n\n"...)
}

func (t *anthropicTextCalls) textDelta(s string) []byte {
	return messagesEvent("content_block_delta", map[string]any{"type": "content_block_delta", "index": t.idx,
		"delta": map[string]any{"type": "text_delta", "text": s}})
}

// textOn is what goes on of ev, a delta of the text being read that says
// said. What is kept of it past the event is cloned: said may share ev's
// bytes.
func (t *anthropicTextCalls) textOn(ev []byte, said string) []byte {
	whole := t.pending == ""
	s := t.pending + said
	t.pending = ""
	if t.holding {
		t.held = t.holds.add(t.held, "", s) // held is never empty here, so a string of its own
		return nil
	}
	if at, tail := textCallAt(s); at >= 0 {
		t.holding, t.held, s = true, s[at:], s[:at]
	} else {
		t.pending, s = s[len(s)-tail:], s[:len(s)-tail]
	}
	t.pending, t.held, s = spaceBack(t.native, t.holding, t.pending, t.held, s)
	t.pending, t.held = strings.Clone(t.pending), strings.Clone(t.held)
	if s == "" {
		return nil
	}
	out := t.startHeld
	t.startHeld = nil
	if whole && s == said {
		// the delta goes on as it came, not decoded and encoded again:
		// most of a reply's deltas, each one of Claude Code's every
		// streamed word
		if out == nil {
			return ev
		}
		return append(out, ev...)
	}
	return append(out, t.textDelta(s)...)
}

// event is one whole event, given on, held or made into others.
func (t *anthropicTextCalls) event(ev []byte) []byte {
	data := eventData(ev)
	var h eventHead
	if h.read(data) && !h.more && h.is("content_block_delta") {
		if i, ok := h.number(h.index); ok {
			if !t.text || i != t.idx {
				return ev
			}
			if typ, said, ok := h.piece(); ok && typ == "text_delta" {
				return t.textOn(ev, said.String())
			}
		}
	}
	// the few members read, never kept, so they share ev's bytes; the
	// whole event is a map only where it is written again
	var head struct {
		Type         json.RawMessage `json:"type"`
		Index        json.RawMessage `json:"index"`
		Delta        json.RawMessage `json:"delta"`
		ContentBlock json.RawMessage `json:"content_block"`
	}
	if len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || decodeJSONView(data, &head) != nil {
		return ev
	}
	var typ string
	decodeJSONFacts(head.Type, &typ)
	var index int
	decodeJSON(head.Index, &index)
	switch typ {
	case "content_block_start":
		var cb struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Name string `json:"name"`
		}
		decodeJSON(head.ContentBlock, &cb)
		if cb.Type == "tool_use" || cb.Type == "server_tool_use" {
			// the calls written before it of the tool it calls go (#9967)
			calledName(&t.called, cb.Name)
			t.pending, t.held, t.holding = settled(t.native, t.holding, t.pending, t.held, t.names, t.called)
			t.native = true
		}
		pre := t.release()
		if t.startHeld != nil {
			// a text block of which nothing was said, still open as the
			// next one starts: its stop is to come and goes on as it came,
			// so its start goes first (#4874)
			pre = append(pre, t.startHeld...)
			t.startHeld = nil
		}
		t.top = max(t.top, index+1)
		if cb.Type == "text" && cb.Text == "" {
			t.idx, t.text, t.startHeld = index, true, append([]byte(nil), ev...)
			return pre
		}
		t.text = false
		return append(pre, ev...)
	case "content_block_delta":
		var d struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		decodeJSON(head.Delta, &d)
		if !t.text || index != t.idx {
			return ev
		}
		if d.Type != "text_delta" {
			// a line's citations (citations_delta), which come before its
			// text: after the block's start, which a client needs first
			out := t.startHeld
			t.startHeld = nil
			return append(out, ev...)
		}
		return t.textOn(ev, d.Text)
	case "content_block_stop":
		if !t.text || index != t.idx {
			return ev
		}
		if t.holding || t.pending != "" {
			t.stopHeld = append([]byte(nil), ev...)
			return nil
		}
		out := t.startHeld
		t.startHeld, t.text = nil, false
		return append(out, ev...)
	case "message_delta":
		var pre []byte
		if t.holding && !t.native && !hasReview(head.Delta) {
			if calls, rest, ok := parseTextCalls(t.held, t.names); ok {
				t.held, t.holding = "", false
				rest = t.pending + rest
				t.pending = ""
				if rest != "" {
					pre = append(pre, t.startHeld...)
					t.startHeld = nil
					pre = append(pre, t.textDelta(rest)...)
				}
				next := t.top
				if t.startHeld != nil {
					// nothing of the text block went: the calls take its place
					next, t.startHeld, t.stopHeld = t.idx, nil, nil
				} else {
					if t.stopHeld == nil {
						t.stopHeld = messagesEvent("content_block_stop", map[string]any{"type": "content_block_stop", "index": t.idx})
					}
					pre = append(pre, t.stopHeld...)
					t.stopHeld = nil
				}
				t.text = false
				for i, c := range calls {
					at := next + i
					pre = append(pre, messagesEvent("content_block_start", map[string]any{"type": "content_block_start", "index": at,
						"content_block": map[string]any{"type": "tool_use", "id": anthropicOutID(textCallID()), "name": c.Name, "input": map[string]any{}}})...)
					pre = append(pre, messagesEvent("content_block_delta", map[string]any{"type": "content_block_delta", "index": at,
						"delta": map[string]any{"type": "input_json_delta", "partial_json": string(c.Args)}})...)
					pre = append(pre, messagesEvent("content_block_stop", map[string]any{"type": "content_block_stop", "index": at})...)
				}
				t.top = next + len(calls)
				var m map[string]json.RawMessage
				if len(calls) > 0 && decodeJSON(data, &m) == nil && m != nil {
					var delta map[string]json.RawMessage
					if decodeJSON(m["delta"], &delta) == nil && delta != nil {
						delta["stop_reason"] = json.RawMessage(`"tool_use"`)
						m["delta"], _ = marshalPlain(delta)
						return append(append(pre, t.release()...), messagesEvent(typ, m)...)
					}
				}
			}
		} else {
			t.pending, t.held, t.holding = settled(t.native, t.holding, t.pending, t.held, t.names, t.called)
		}
		return append(append(pre, t.release()...), ev...)
	case "message_stop", "error":
		return append(t.release(), ev...)
	}
	return ev
}

// release hands on as text what is held, in the block it was held from,
// with that block's start and stop when they were held.
func (t *anthropicTextCalls) release() []byte {
	s := t.pending + t.held
	t.pending, t.held, t.holding = "", "", false
	var out []byte
	if s != "" || t.stopHeld != nil {
		out = append(out, t.startHeld...)
		t.startHeld = nil
	}
	if s != "" {
		out = append(out, t.textDelta(s)...)
	}
	if t.stopHeld != nil {
		out = append(out, t.stopHeld...)
		t.stopHeld, t.text = nil, false
	}
	return out
}

// whole reads the calls written into the last text block of a Messages
// reply that came whole: they become tool_use blocks after it and the
// reply stops for tool_use. A reply that made a call itself has only
// tags and the calls it wrote of the tools it called taken out of its
// text blocks (wholeNative); one whose written blocks aren't all calls of
// names goes as it came.
func (t *anthropicTextCalls) whole(b []byte) []byte {
	if !mayWriteCalls(b, t.names) {
		return b
	}
	var reply map[string]json.RawMessage
	if decodeJSON(b, &reply) != nil || reply == nil {
		return b
	}
	if _, ok := reply["safeguard_results"]; ok {
		return b
	}
	var content []map[string]json.RawMessage
	if decodeJSON(reply["content"], &content) != nil || len(content) == 0 {
		return b
	}
	var called map[string]bool
	for _, c := range content {
		var typ, name string
		decodeJSON(c["type"], &typ)
		if typ == "tool_use" || typ == "server_tool_use" {
			decodeJSON(c["name"], &name)
			calledName(&called, name)
		}
	}
	if called != nil {
		return t.wholeNative(reply, content, called, b)
	}
	last := content[len(content)-1]
	var typ, s string
	if decodeJSON(last["type"], &typ) != nil || typ != "text" || decodeJSON(last["text"], &s) != nil {
		return b
	}
	at, _ := textCallAt(s)
	if at < 0 {
		return b
	}
	calls, rest, ok := parseTextCalls(s[at:], t.names)
	if !ok {
		return b
	}
	content = content[:len(content)-1]
	if text := strings.TrimRight(s[:at]+rest, " \t\r\n"); text != "" {
		last["text"], _ = marshalPlain(text)
		content = append(content, last)
	}
	for _, c := range calls {
		content = append(content, map[string]json.RawMessage{
			"type": json.RawMessage(`"tool_use"`), "id": mustPlain(anthropicOutID(textCallID())),
			"name": mustPlain(c.Name), "input": c.Args,
		})
	}
	reply["content"], _ = marshalPlain(content)
	if len(calls) > 0 {
		reply["stop_reason"] = json.RawMessage(`"tool_use"`)
	}
	nb, err := marshalPlain(reply)
	if err != nil {
		return b
	}
	return nb
}

// wholeNative takes out of the text blocks of a whole reply that made
// calls itself (called) the tags and the calls it wrote of those tools
// (echoed, #9967), as the stream's are; a block left empty goes. b is
// the reply as it came, given back when nothing changed.
func (t *anthropicTextCalls) wholeNative(reply map[string]json.RawMessage, content []map[string]json.RawMessage, called map[string]bool, b []byte) []byte {
	kept := content[:0:0]
	changed := false
	for _, c := range content {
		var typ, s string
		if decodeJSON(c["type"], &typ) != nil || typ != "text" || decodeJSON(c["text"], &s) != nil {
			kept = append(kept, c)
			continue
		}
		at, _ := textCallAt(s)
		rest, ok := "", at >= 0
		if ok {
			rest, ok = echoed(s[at:], t.names, called)
		}
		if !ok {
			kept = append(kept, c)
			continue
		}
		changed = true
		if text := strings.TrimRight(s[:at]+rest, " \t\r\n"); text != "" {
			c["text"], _ = marshalPlain(text)
			kept = append(kept, c)
		}
	}
	if !changed {
		return b
	}
	reply["content"], _ = marshalPlain(kept)
	nb, err := marshalPlain(reply)
	if err != nil {
		return b
	}
	return nb
}

// hasReview reports whether a stream's message_delta delta carries auto
// mode's review results.
func hasReview(delta json.RawMessage) bool {
	var d map[string]json.RawMessage
	if decodeJSON(delta, &d) != nil {
		return false
	}
	_, ok := d["safeguard_results"]
	return ok
}

func mustPlain(v any) json.RawMessage {
	b, _ := marshalPlain(v)
	return b
}
