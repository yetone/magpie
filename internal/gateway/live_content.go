package gateway

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// The tokens of a reply in flight can only be estimated: the vendor's
// usage comes with the last event. What is counted is its content, the
// text, reasoning and tool names and arguments, not every byte written:
// the framing grows with the number of events, and differs by protocol,
// so it would read more events as more written. Content is counted in the
// agent's protocol, translated replies too, as what the agent received.
//
// Only a stream is counted: a whole JSON reply arrives at once and has
// nothing to show while it is out, and counting it would hold a copy of
// it. An event is decoded and dropped; only its content's length stays,
// so it is decoded by decodeJSONFacts, which reads a plain string in
// place: every event of every stream is read here, and json.Unmarshal
// cost a Chat chunk ~16 allocations. What isn't known counts 0.

// liveLineMost is the longest SSE line kept across writes: one longer is
// not counted rather than held.
const liveLineMost = 1 << 20

// liveContentCounter counts a reply's content bytes, event by event.
type liveContentCounter struct {
	proto provider.Protocol
	// known: the first write said whether this is a stream (sse)
	known, sse bool
	// part: a line cut by the end of a write, until its end comes
	part []byte
	// data: the data lines of the event being read
	data []byte
	// skip: the line being read is too long, and is passed over to its end
	skip  bool
	total int64
}

// add reads one write, line by line. A whole write's lines are read in
// place; only a line a write cuts is copied, to be joined with the next.
func (c *liveContentCounter) add(p []byte) {
	if !c.known {
		i := 0
		for i < len(p) && (p[i] == ' ' || p[i] == '\r' || p[i] == '\n' || p[i] == '\t') {
			i++
		}
		if i == len(p) {
			return
		}
		c.known = true
		c.sse = p[i] != '{' && p[i] != '['
	}
	if !c.sse {
		return
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if !c.skip && len(c.part)+len(p) <= liveLineMost {
				c.part = append(c.part, p...)
			} else {
				c.part, c.skip = c.part[:0], true
			}
			return
		}
		line := p[:i]
		p = p[i+1:]
		if c.skip {
			c.skip = false
			continue
		}
		if len(c.part) > 0 {
			if len(c.part)+len(line) > liveLineMost {
				c.part = c.part[:0]
				continue
			}
			c.part = append(c.part, line...)
			line = c.part
		}
		c.line(bytes.TrimSuffix(line, []byte{'\r'}))
		c.part = c.part[:0]
	}
}

// line reads one SSE line: a blank one ends the event.
func (c *liveContentCounter) line(line []byte) {
	if len(line) == 0 {
		c.event()
		return
	}
	rest, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return
	}
	rest = bytes.TrimPrefix(rest, []byte{' '})
	if len(c.data)+len(rest)+1 > liveLineMost {
		c.data = c.data[:0]
		return
	}
	if len(c.data) > 0 {
		c.data = append(c.data, '\n')
	}
	c.data = append(c.data, rest...)
}

// event counts the event read, and forgets it.
func (c *liveContentCounter) event() {
	if len(c.data) > 0 {
		c.total += int64(liveContentOf(c.proto, bytes.TrimSpace(c.data)))
		c.data = c.data[:0]
	}
}

// flush counts what the stream ended without a blank line after.
func (c *liveContentCounter) flush() {
	if !c.sse {
		return
	}
	if len(c.part) > 0 && !c.skip {
		c.line(bytes.TrimSuffix(c.part, []byte{'\r'}))
	}
	c.part = nil
	c.event()
	c.data = nil
}

// liveContentOf is the content bytes of one event, read by its protocol.
func liveContentOf(proto provider.Protocol, b []byte) int {
	if len(b) == 0 || b[0] != '{' {
		return 0
	}
	switch proto {
	case provider.Chat:
		return liveChatContent(b)
	case provider.Responses:
		return liveResponsesContent(b)
	case provider.Gemini:
		return liveGeminiContent(b)
	default:
		return liveAnthropicContent(b)
	}
}

// liveChatDelta is a Chat delta: its text, reasoning and tool calls.
type liveChatDelta struct {
	Content          json.RawMessage    `json:"content"`
	ReasoningContent string             `json:"reasoning_content"`
	Reasoning        string             `json:"reasoning"`
	ReasoningText    string             `json:"reasoning_text"`
	ToolCalls        []liveChatToolCall `json:"tool_calls"`
}

type liveChatToolCall struct {
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func liveChatContent(b []byte) int {
	if !jsonCheck(b) {
		return 0
	}
	if n, ok := liveChatInPlace(b); ok {
		return n
	}
	return liveChatDecoded(b)
}

// liveChatInPlace counts a Chat chunk read in place, as liveChatDecoded
// would, when every key it reads is its field's own name, written once
// in its object, with a value of its field's kind: a chunk as vendors
// write it. ok is false for anything else (a key in other case or
// escaped, one given twice, a value of another kind), which the decode
// settles as encoding/json does. b is valid JSON. Decoded, a chunk was
// a reflect walk and a slice an event of every Chat reply.
func liveChatInPlace(b []byte) (n int, ok bool) {
	ok = true
	var seen uint8
	eachMember(b, func(k, v []byte) bool {
		if string(k) != `"choices"` {
			ok = liveOtherKey(k)
			return ok
		}
		if ok = seen == 0 && (v[0] == '[' || v[0] == 'n'); !ok {
			return false
		}
		seen = 1
		if v[0] == '[' {
			eachElement(v, func(el []byte) bool {
				ok = liveChatChoice(el, &n)
				return ok
			})
		}
		return ok
	})
	return n, ok
}

// liveOtherKey is whether a key no field is named by is sure to name
// none: plain ASCII with no capital and no escape, so no field's name
// folds to it.
func liveOtherKey(k []byte) bool {
	for _, c := range k[1 : len(k)-1] {
		if c >= 0x80 || c == '\\' || 'A' <= c && c <= 'Z' {
			return false
		}
	}
	return true
}

// liveChatChoice adds a choice's delta to *n, in place: null is nothing.
func liveChatChoice(el []byte, n *int) bool {
	switch el[0] {
	case 'n':
		return true
	case '{':
	default:
		return false
	}
	ok, seen := true, false
	eachMember(el, func(k, v []byte) bool {
		if string(k) != `"delta"` {
			ok = liveOtherKey(k)
			return ok
		}
		if ok = !seen && (v[0] == '{' || v[0] == 'n'); !ok || v[0] == 'n' {
			seen = true
			return ok
		}
		seen = true
		var seenDelta uint8
		eachMember(v, func(k, v []byte) bool {
			var bit uint8
			switch string(k) {
			case `"content"`:
				bit = 1
			case `"reasoning_content"`:
				bit = 2
			case `"reasoning"`:
				bit = 4
			case `"reasoning_text"`:
				bit = 8
			case `"tool_calls"`:
				bit = 16
			default:
				ok = liveOtherKey(k)
				return ok
			}
			if ok = seenDelta&bit == 0; !ok {
				return false
			}
			seenDelta |= bit
			switch bit {
			case 1:
				*n += liveContentLen(v)
			case 16:
				ok = liveChatToolCalls(v, n)
			default:
				var l int
				if ok = jsonStringLen(v, &l); ok {
					*n += l
				}
			}
			return ok
		})
		return ok
	})
	return ok
}

// liveChatToolCalls adds the names and arguments of a delta's tool calls
// to *n, in place.
func liveChatToolCalls(v []byte, n *int) bool {
	switch v[0] {
	case 'n':
		return true
	case '[':
	default:
		return false
	}
	ok := true
	eachElement(v, func(el []byte) bool {
		switch el[0] {
		case 'n':
			return true
		case '{':
		default:
			ok = false
			return false
		}
		seen := false
		eachMember(el, func(k, v []byte) bool {
			if string(k) != `"function"` {
				ok = liveOtherKey(k)
				return ok
			}
			if ok = !seen && (v[0] == '{' || v[0] == 'n'); !ok || v[0] == 'n' {
				seen = true
				return ok
			}
			seen = true
			var seenFn uint8
			eachMember(v, func(k, v []byte) bool {
				var bit uint8
				switch string(k) {
				case `"name"`:
					bit = 1
				case `"arguments"`:
					bit = 2
				default:
					ok = liveOtherKey(k)
					return ok
				}
				if ok = seenFn&bit == 0; !ok {
					return false
				}
				seenFn |= bit
				var l int
				if ok = jsonStringLen(v, &l); ok {
					*n += l
				}
				return ok
			})
			return ok
		})
		return ok
	})
	return ok
}

// liveChatDecoded is liveChatContent by decoding the chunk whole.
func liveChatDecoded(b []byte) int {
	var v struct {
		Choices []struct {
			Delta liveChatDelta `json:"delta"`
		} `json:"choices"`
	}
	if decodeJSONFacts(b, &v) != nil {
		return 0
	}
	n := 0
	for _, ch := range v.Choices {
		n += liveChatDeltaLen(ch.Delta)
	}
	return n
}

func liveChatDeltaLen(d liveChatDelta) int {
	n := len(d.ReasoningContent) + len(d.Reasoning) + len(d.ReasoningText) + liveContentLen(d.Content)
	for _, tc := range d.ToolCalls {
		n += len(tc.Function.Name) + len(tc.Function.Arguments)
	}
	return n
}

// liveContentLen is a content field's: a string, or text parts.
func liveContentLen(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	switch raw[0] {
	case '"':
		if s, ok := factStringView(raw); ok && jsonCheck(raw) {
			return len(s)
		}
	case '[':
		var parts []struct {
			Text string `json:"text"`
		}
		if decodeJSONFacts(raw, &parts) == nil {
			n := 0
			for _, p := range parts {
				n += len(p.Text)
			}
			return n
		}
	}
	return 0
}

// liveResponsesContent counts *.delta events only: *.done says the same
// text again.
func liveResponsesContent(b []byte) int {
	// read in place, as decoding into
	//	struct {
	//		Type  string
	//		Delta json.RawMessage
	//		Item  struct{ Type, Name string }
	//	}
	// reads it: keys in any case, a later member over an earlier one (a
	// later item merged into the first), a null leaving a string as it
	// was but being Delta's value, any other kind of value failing it all.
	// Decoded, it was an allocation an event of every Responses reply.
	if !jsonCheck(b) {
		return 0
	}
	lead := skipJSONSpace(b, 0)
	if b[lead] != '{' {
		return 0 // null decodes to nothing; anything else fails
	}
	var typ, delta []byte
	var name int
	call, ok := false, true
	eachMember(b[lead:], func(k, v []byte) bool {
		switch {
		case jsonFieldIs(k, "TYPE"):
			switch v[0] {
			case 'n':
			case '"':
				typ = v
			default:
				ok = false
			}
		case jsonFieldIs(k, "DELTA"):
			delta = v
		case jsonFieldIs(k, "ITEM"):
			ok = jsonStructMembers(v, func(k, v []byte) bool {
				switch {
				case jsonFieldIs(k, "TYPE"):
					switch v[0] {
					case 'n':
					case '"':
						call = sseStrEq(v, "function_call")
					default:
						return false
					}
				case jsonFieldIs(k, "NAME"):
					return jsonStringLen(v, &name)
				}
				return true
			})
		}
		return ok
	})
	if !ok || typ == nil {
		return 0
	}
	t, sure := factStringView(typ)
	if !sure {
		return 0
	}
	if strings.HasSuffix(t, ".delta") {
		return liveContentLen(delta)
	}
	// a function call starts with its name; its arguments come as deltas
	if call && t == "response.output_item.added" {
		return name
	}
	return 0
}

// liveAnthropicContent counts content_block_delta's text, thinking and
// tool input, and a tool_use block's name.
func liveAnthropicContent(b []byte) int {
	// read in place, as decoding into
	//	struct {
	//		Type  string
	//		Delta struct{ Text, Thinking, PartialJSON string }
	//		ContentBlock struct{ Type, Name string }
	//	}
	// reads it: keys in any case, a later member over an earlier one, a
	// null leaving what was read, any other kind of value failing it all.
	// Decoded, it was an allocation an event of every native reply.
	if !jsonCheck(b) {
		return 0
	}
	lead := skipJSONSpace(b, 0)
	if b[lead] != '{' {
		return 0 // null decodes to nothing; anything else fails
	}
	var text, think, partial, name int
	tool, ok := false, true
	eachMember(b[lead:], func(k, v []byte) bool {
		switch {
		case jsonFieldIs(k, "TYPE"):
			ok = v[0] == '"' || v[0] == 'n'
		case jsonFieldIs(k, "DELTA"):
			ok = jsonStructMembers(v, func(k, v []byte) bool {
				switch {
				case jsonFieldIs(k, "TEXT"):
					return jsonStringLen(v, &text)
				case jsonFieldIs(k, "THINKING"):
					return jsonStringLen(v, &think)
				case jsonFieldIs(k, "PARTIAL_JSON"):
					return jsonStringLen(v, &partial)
				}
				return true
			})
		case jsonFieldIs(k, "CONTENT_BLOCK"):
			ok = jsonStructMembers(v, func(k, v []byte) bool {
				switch {
				case jsonFieldIs(k, "TYPE"):
					switch v[0] {
					case 'n':
					case '"':
						tool = sseStrEq(v, "tool_use")
					default:
						return false
					}
				case jsonFieldIs(k, "NAME"):
					return jsonStringLen(v, &name)
				}
				return true
			})
		}
		return ok
	})
	if !ok {
		return 0
	}
	n := text + think + partial
	if tool {
		n += name
	}
	return n
}

// jsonStructMembers reads v, a member's valid value, as a struct field
// does: null is nothing, an object each of its members, anything else
// fails. f says whether a member's value fits its field.
func jsonStructMembers(v []byte, f func(k, v []byte) bool) bool {
	switch v[0] {
	case 'n':
		return true
	case '{':
		ok := true
		eachMember(v, func(k, v []byte) bool {
			ok = f(k, v)
			return ok
		})
		return ok
	}
	return false
}

// jsonStringLen sets *n to the decoded length of v, a valid string value,
// as a string field takes it; null leaves *n. Anything else fails.
func jsonStringLen(v []byte, n *int) bool {
	switch v[0] {
	case 'n':
		return true
	case '"':
		l, ok := unquotedLen(v)
		if ok {
			*n = l
		}
		return ok
	}
	return false
}

// liveGeminiContent counts a chunk's parts, each new.
func liveGeminiContent(b []byte) int {
	var v struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text         string `json:"text"`
					FunctionCall struct {
						Name string          `json:"name"`
						Args json.RawMessage `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if decodeJSONFacts(b, &v) != nil {
		return 0
	}
	n := 0
	for _, c := range v.Candidates {
		for _, p := range c.Content.Parts {
			n += len(p.Text)
			if p.FunctionCall.Name != "" || len(p.FunctionCall.Args) > 0 {
				n += len(p.FunctionCall.Name) + len(p.FunctionCall.Args)
			}
		}
	}
	return n
}
