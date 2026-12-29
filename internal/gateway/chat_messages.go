package gateway

import (
	"encoding/json"
	"strings"
)

// chatItem is a message of the list buildChat makes, written as the map of
// its fields would be (respItem, of the Responses body, is the same): a map
// for each message, each call, each call's function and each text was most
// of what the body's build allocated.
type chatItem struct {
	role      string
	text      string
	parts     []itemPart // a user's content where it is more than one text
	calls     []itemCall // an assistant's
	reasoning string     // an assistant's reasoning_content, "" for none
	prefill   string     // chatPrefill's field of a reply to go on from, "" for none
	callID    string     // the call a tool message answers
	silent    bool       // an assistant's calls with no text: no content
	failed    bool       // a tool message's is_error
}

// itemCall is a call of an assistant's message.
type itemCall struct {
	id, name, args string
	extra          map[string]any // its extra_content, nil for none
}

// itemPart is one part of a user's content: a text, or what media holds (an
// image, a video, a sound, a file).
type itemPart struct {
	text  string
	media map[string]any
	// apart stands between two user messages buildChat sends as one: a
	// blank line, written as it is into a string (joinTexts) and put before
	// the next text in a list of parts (itemParts)
	apart bool
}

// size is how long appendTo's text is (jsonSize).
func (m *chatItem) size() (int, bool) {
	n := len(`{"role":}`) + jsonStringSize(m.role)
	if !m.silent {
		c, ok := jsonStringSize(m.text), true
		if m.parts != nil {
			c, ok = chatPartsSize(m.parts)
		}
		if !ok {
			return 0, false
		}
		n += len(`"content":,`) + c
	}
	if m.failed {
		n += len(`"is_error":true,`)
	}
	if m.prefill != "" {
		n += len(`"":true,`) + len(m.prefill)
	}
	if m.reasoning != "" {
		n += len(`"reasoning_content":,`) + jsonStringSize(m.reasoning)
	}
	if m.role == "tool" {
		n += len(`,"tool_call_id":`) + jsonStringSize(m.callID)
	}
	if len(m.calls) == 0 {
		return n, true
	}
	n += len(`,"tool_calls":[]`) + len(m.calls) - 1
	for i := range m.calls {
		c := &m.calls[i]
		n += len(`{"function":{"arguments":,"name":},"id":,"type":"function"}`) +
			jsonStringSize(c.args) + jsonStringSize(c.name) + jsonStringSize(c.id)
		if c.extra != nil {
			x, ok := jsonSize(c.extra)
			if !ok {
				return 0, false
			}
			n += len(`"extra_content":,`) + x
		}
	}
	return n, true
}

// appendTo appends the message as json.Marshal writes a map of its fields:
// the keys in order.
func (m *chatItem) appendTo(dst []byte) (_ []byte, err error) {
	dst = append(dst, '{')
	if !m.silent {
		dst = append(dst, `"content":`...)
		if m.parts == nil {
			dst = appendJSONString(dst, m.text)
		} else if dst, err = appendChatParts(dst, m.parts); err != nil {
			return dst, err
		}
		dst = append(dst, ',')
	}
	if m.failed {
		dst = append(dst, `"is_error":true,`...)
	}
	if m.prefill != "" { // partial, prefix: both between is_error and reasoning_content
		dst = append(append(append(dst, '"'), m.prefill...), `":true,`...)
	}
	if m.reasoning != "" {
		dst = append(appendJSONString(append(dst, `"reasoning_content":`...), m.reasoning), ',')
	}
	dst = appendJSONString(append(dst, `"role":`...), m.role)
	if m.role == "tool" {
		dst = appendJSONString(append(dst, `,"tool_call_id":`...), m.callID)
	}
	if len(m.calls) > 0 {
		dst = append(dst, `,"tool_calls":[`...)
		for i := range m.calls {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = append(dst, '{')
			c := &m.calls[i]
			if c.extra != nil {
				if dst, err = appendJSONValue(append(dst, `"extra_content":`...), c.extra); err != nil {
					return dst, err
				}
				dst = append(dst, ',')
			}
			dst = appendJSONString(append(dst, `"function":{"arguments":`...), c.args)
			dst = appendJSONString(append(dst, `,"name":`...), c.name)
			dst = appendJSONString(append(dst, `},"id":`...), c.id)
			dst = append(dst, `,"type":"function"}`...)
		}
		dst = append(dst, ']')
	}
	return append(dst, '}'), nil
}

// MarshalJSON is for a body json.Marshal writes whole (marshalBody).
func (m *chatItem) MarshalJSON() ([]byte, error) { return m.appendTo(nil) }

// spend lets go of what the message holds, once it is written (respItem's).
func (m *chatItem) spend() {
	clear(m.parts)
	clear(m.calls)
	*m = chatItem{}
}

// asMap is the message as a map, for what mends one (mendedChat).
func (m *chatItem) asMap() map[string]any {
	out := map[string]any{"role": m.role}
	switch {
	case m.parts != nil:
		content := make([]map[string]any, len(m.parts))
		for i, p := range m.parts {
			if content[i] = p.media; p.media == nil {
				content[i] = map[string]any{"type": "text", "text": p.text}
			}
		}
		out["content"] = content
	case !m.silent:
		out["content"] = m.text
	}
	if m.failed {
		out["is_error"] = true
	}
	if m.prefill != "" {
		out[m.prefill] = true
	}
	if m.reasoning != "" {
		out["reasoning_content"] = m.reasoning
	}
	if m.role == "tool" {
		out["tool_call_id"] = m.callID
	}
	if len(m.calls) > 0 {
		calls := make([]map[string]any, len(m.calls))
		for i, c := range m.calls {
			calls[i] = map[string]any{"id": c.id, "type": "function",
				"function": map[string]any{"name": c.name, "arguments": c.args}}
			if c.extra != nil {
				calls[i]["extra_content"] = c.extra
			}
		}
		out["tool_calls"] = calls
	}
	return out
}

func chatPartsSize(parts []itemPart) (int, bool) {
	n := 2 + max(len(parts)-1, 0)
	for i := range parts {
		if parts[i].media == nil {
			n += len(`{"text":,"type":"text"}`) + jsonStringSize(parts[i].text)
			continue
		}
		m, ok := jsonSize(parts[i].media)
		if !ok {
			return 0, false
		}
		n += m
	}
	return n, true
}

func appendChatParts(dst []byte, parts []itemPart) (_ []byte, err error) {
	dst = append(dst, '[')
	for i := range parts {
		if i > 0 {
			dst = append(dst, ',')
		}
		if m := parts[i].media; m != nil {
			if dst, err = appendJSONValue(dst, m); err != nil {
				return dst, err
			}
			continue
		}
		dst = appendJSONString(append(dst, `{"text":`...), parts[i].text)
		dst = append(dst, `,"type":"text"}`...)
	}
	return append(dst, ']'), nil
}

// itemParts is seen's parts and then content's as a message's own, each
// apart's blank line at the start of the text after it, and left out where
// none follows.
func itemParts(seen, content []itemPart) []itemPart {
	out := append(make([]itemPart, 0, len(seen)+len(content)), seen...)
	for i, p := range content {
		switch {
		case p.apart:
			continue
		case p.media == nil && i > 0 && content[i-1].apart:
			p.text = "\n\n" + p.text
		}
		out = append(out, p)
	}
	return out
}

// joinTexts joins text parts once, at their joined size: a long turn
// is many parts, and a Builder grown part by part copied the turn
// several times over on every request
func joinTexts(content []itemPart) string {
	if len(content) == 1 {
		return content[0].text
	}
	n := 0
	for i := range content {
		n += len(content[i].text)
	}
	var b strings.Builder
	b.Grow(n)
	for i := range content {
		b.WriteString(content[i].text)
	}
	return b.String()
}

// textIn is text(parts), not copied where one part holds all of it: for
// what is written and let go, as it holds on to the body it was read from.
func textIn(parts []Part) string {
	at := -1
	for i := range parts {
		if parts[i].Kind != Text || parts[i].Text == "" {
			continue
		}
		if at >= 0 {
			return text(parts)
		}
		at = i
	}
	if at < 0 {
		return ""
	}
	return parts[at].Text
}

// thoughtIn is what of a message's parts was thought, one after the other.
// Most have one, which isn't copied.
func thoughtIn(parts []Part) string {
	var one [1]string
	thought := one[:0]
	for i := range parts {
		if p := &parts[i]; p.Kind == Thinking && p.Text != "" {
			thought = append(thought, p.Text)
		}
	}
	return strings.Join(thought, "")
}

// chatSlab makes a conversation's messages and their calls, and says of its
// results whether one holds an image.
type chatSlab struct {
	msgs  slab[chatItem]
	calls slab[itemCall]
	shown bool
}

// newChatSlab is one for the messages ms, and the list for theirs: a result
// is a message, and so is what a user says beside it, as is all an
// assistant says.
func newChatSlab(ms []Message) (*chatSlab, []any) {
	s := &chatSlab{}
	s.msgs.left = 1 // the system message
	for i := range ms {
		if ms[i].Role == "assistant" {
			s.msgs.left++
			for j := range ms[i].Parts {
				if ms[i].Parts[j].Kind == ToolCall {
					s.calls.left++
				}
			}
			continue
		}
		said := 0
		for j := range ms[i].Parts {
			p := &ms[i].Parts[j]
			if p.Kind != ToolResult {
				said = 1
				continue
			}
			s.msgs.left++
			s.shown = s.shown || len(p.Images) > 0
		}
		s.msgs.left += said
	}
	return s, make([]any, 0, s.msgs.left)
}

// chatSettled says that withoutSilentAssistants and pairToolMessages would
// leave msgs, buildChat's own, as they are: no assistant message with
// nothing in it, and each call answered once, in the calls' order, before
// anything else is said.
func chatSettled(msgs []any) bool {
	var open []itemCall // the calls whose results come next
	for _, x := range msgs {
		m := x.(*chatItem)
		if m.role == "tool" {
			if len(open) == 0 || open[0].id != m.callID {
				return false
			}
			open = open[1:]
			continue
		}
		if len(open) > 0 {
			return false
		}
		if m.role != "assistant" {
			continue
		}
		if len(m.calls) == 0 && strings.TrimSpace(m.text) == "" || !callsDiffer(m.calls) {
			return false
		}
		open = m.calls
	}
	return len(open) == 0
}

// callsDiffer says that no two of calls have one id. More calls than a turn
// makes are not looked through.
func callsDiffer(calls []itemCall) bool {
	if len(calls) > slabMost {
		return false
	}
	for i := range calls {
		for j := range i {
			if calls[i].id == calls[j].id {
				return false
			}
		}
	}
	return true
}

// mendedChat is msgs as a Chat upstream takes them.
func mendedChat(msgs []any) any {
	if chatSettled(msgs) {
		return msgs
	}
	ms := make([]map[string]any, len(msgs))
	for i, m := range msgs {
		ms[i] = m.(*chatItem).asMap()
	}
	ms, _ = withoutSilentAssistants(ms)
	return pairToolMessages(ms)
}

var _ json.Marshaler = (*chatItem)(nil)
