package gateway

import (
	"encoding/json"
	"errors"
	"slices"
)

// aMessage is one message of a request built for a Messages upstream. It
// writes itself into the body (bodyItem).
type aMessage struct {
	Role    string   `json:"role"`
	Content []aBlock `json:"content"`
}

func (m *aMessage) size() (int, bool) {
	if m.Content == nil {
		return 0, false
	}
	n, ok := blocksSize(m.Content)
	return len(`{"role":,"content":}`) + jsonStringSize(m.Role) + n, ok
}

func (m *aMessage) appendTo(dst []byte) ([]byte, error) {
	dst = appendJSONString(append(dst, `{"role":`...), m.Role)
	return append(appendBlocks(append(dst, `,"content":`...), m.Content), '}'), nil
}

// spend lets go of what m says once it is written: the blocks of other
// messages share its array.
func (m *aMessage) spend() {
	clear(m.Content)
	*m = aMessage{}
}

func blocksSize(blocks []aBlock) (int, bool) {
	n := len(`[]`) + max(len(blocks)-1, 0)
	for i := range blocks {
		b, ok := blocks[i].size()
		if !ok {
			return 0, false
		}
		n += b
	}
	return n, true
}

func appendBlocks(dst []byte, blocks []aBlock) []byte {
	dst = append(dst, '[')
	for i := range blocks {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = blocks[i].append(dst)
	}
	return append(dst, ']')
}

var errBlockJSON = errors.New("a block's JSON is not valid")

// MarshalJSON writes a thinking block's text even when it is empty.
// Messages requires the field: a signed block with no text (Claude Code's
// thinking when its display is omitted) sent without it is refused,
// "messages.N.content.0.thinking.thinking: Field required" (#1447). It
// always says its signature too, empty for one magpie sends unsigned
// (noReasoning, or a turn's thinking replayed): the Messages API schema has
// it as a string, and OpenRouter's endpoint turns a block without one away
// (#2883). Every other block leaves its empty fields out.
func (b aBlock) MarshalJSON() ([]byte, error) {
	n, ok := b.size()
	if !ok {
		return nil, errBlockJSON
	}
	return b.append(make([]byte, 0, n)), nil
}

// answers says that b is a tool_result whose answer is its Text.
func (b *aBlock) answers() bool {
	return b.Type == "tool_result" && len(b.Content) == 0 && len(b.holds) == 0
}

// size is how long MarshalJSON's answer is; false when it fails.
func (b *aBlock) size() (int, bool) {
	if len(b.sealed) > 0 {
		return compactJSONSize(b.sealed)
	}
	n := len(`{"type":}`) + jsonStringSize(b.Type)
	field := func(key, s string) {
		if s != "" {
			n += len(key) + jsonStringSize(s)
		}
	}
	raw := func(key string, v json.RawMessage) bool {
		if len(v) == 0 {
			return true
		}
		m, ok := compactJSONSize(v)
		n += len(key) + m
		return ok
	}
	if b.answers() {
		n += len(`,"content":`) + jsonStringSize(b.Text)
	} else {
		field(`,"text":`, b.Text)
	}
	if s := b.Source; s != nil {
		n += len(`,"source":{"type":}`) + jsonStringSize(s.Type)
		field(`,"media_type":`, s.MediaType)
		field(`,"data":`, s.Data)
		field(`,"url":`, s.URL)
	}
	field(`,"id":`, b.ID)
	field(`,"name":`, b.Name)
	field(`,"tool_use_id":`, b.ToolUseID)
	if !raw(`,"input":`, b.Input) || !raw(`,"content":`, b.Content) {
		return 0, false
	}
	if len(b.holds) > 0 {
		m, ok := blocksSize(b.holds)
		if !ok {
			return 0, false
		}
		n += len(`,"content":`) + m
	}
	if b.IsError {
		n += len(`,"is_error":true`)
	}
	if b.Type == "thinking" {
		n += len(`,"thinking":,"signature":`) + jsonStringSize(b.Thinking) + jsonStringSize(b.Signature)
	} else {
		field(`,"thinking":`, b.Thinking)
		field(`,"signature":`, b.Signature)
	}
	if len(b.CacheControl) > 0 {
		m, ok := jsonSize(b.CacheControl)
		if !ok {
			return 0, false
		}
		n += len(`,"cache_control":`) + m
	}
	return n, true
}

func (b *aBlock) appendTo(dst []byte) ([]byte, error) { return b.append(dst), nil }

func (b *aBlock) spend() { *b = aBlock{} }

// append adds what size measured to dst.
func (b *aBlock) append(dst []byte) []byte {
	if len(b.sealed) > 0 {
		return appendCompactJSON(dst, b.sealed, true)
	}
	field := func(key, s string) {
		if s != "" {
			dst = appendJSONString(append(dst, key...), s)
		}
	}
	dst = appendJSONString(append(dst, `{"type":`...), b.Type)
	if !b.answers() {
		field(`,"text":`, b.Text)
	}
	if s := b.Source; s != nil {
		dst = appendJSONString(append(dst, `,"source":{"type":`...), s.Type)
		field(`,"media_type":`, s.MediaType)
		field(`,"data":`, s.Data)
		field(`,"url":`, s.URL)
		dst = append(dst, '}')
	}
	field(`,"id":`, b.ID)
	field(`,"name":`, b.Name)
	if len(b.Input) > 0 {
		dst = appendCompactJSON(append(dst, `,"input":`...), b.Input, true)
	}
	field(`,"tool_use_id":`, b.ToolUseID)
	switch {
	case len(b.Content) > 0:
		dst = appendCompactJSON(append(dst, `,"content":`...), b.Content, true)
	case len(b.holds) > 0:
		dst = appendBlocks(append(dst, `,"content":`...), b.holds)
	case b.Type == "tool_result":
		dst = appendJSONString(append(dst, `,"content":`...), b.Text)
	}
	if b.IsError {
		dst = append(dst, `,"is_error":true`...)
	}
	mark := func() {
		if len(b.CacheControl) > 0 {
			// strings alone, which json.Marshal never refuses
			dst, _ = appendJSONValue(append(dst, `,"cache_control":`...), b.CacheControl)
		}
	}
	if b.Type == "thinking" {
		mark()
		dst = appendJSONString(append(dst, `,"thinking":`...), b.Thinking)
		dst = appendJSONString(append(dst, `,"signature":`...), b.Signature)
	} else {
		field(`,"thinking":`, b.Thinking)
		field(`,"signature":`, b.Signature)
		mark()
	}
	return append(dst, '}')
}

// turnBlocks makes the messages of a request built for a Messages
// upstream, their blocks 64 to an array.
type turnBlocks struct {
	blocks slab[aBlock]
	msgs   []aMessage
	role   string // whose blocks are being added
}

func newTurnBlocks(ms []Message) *turnBlocks {
	t := &turnBlocks{msgs: make([]aMessage, 0, len(ms))}
	for _, m := range ms {
		t.blocks.left += len(m.Parts)
	}
	return t
}

// add adds what a message of role says, its results first: to the message
// before when that is of the same role, as Messages wants the roles to take
// turns. A system message stays one of its own.
func (t *turnBlocks) add(role string, results, rest []aBlock) {
	if len(results)+len(rest) == 0 {
		return
	}
	if role != t.role || role == "system" {
		t.end()
		t.role = role
	}
	for i := range results {
		t.blocks.add(results[i])
	}
	for i := range rest {
		t.blocks.add(rest[i])
	}
}

func (t *turnBlocks) end() {
	if run := t.blocks.made(); run != nil {
		t.msgs = append(t.msgs, aMessage{Role: t.role, Content: run})
	}
}

func (t *turnBlocks) done() []aMessage {
	t.end()
	return t.msgs
}

// answersCalls says that blocks answer calls as Messages wants it: each
// once, before anything else is said. More calls than a turn makes are not
// looked through.
func answersCalls(blocks []aBlock, calls []string) bool {
	if len(calls) > slabMost {
		return false
	}
	n := 0
	for n < len(blocks) && blocks[n].Type == "tool_result" {
		n++
	}
	if n != len(calls) {
		return false
	}
	for i := range n {
		id := blocks[i].ToolUseID
		again := func(b aBlock) bool { return b.ToolUseID == id }
		if !slices.Contains(calls, id) || slices.ContainsFunc(blocks[:i], again) {
			return false
		}
	}
	for i := n; i < len(blocks); i++ {
		if blocks[i].Type == "tool_result" {
			return false
		}
	}
	return true
}

// callsLastAlready says that blocksCallsLast has nothing to move.
func callsLastAlready(blocks []aBlock) bool {
	called := false
	for i := range blocks {
		switch b := &blocks[i]; {
		case b.Type == "tool_use":
			called = true
		case called && b.Type != "thinking" && b.Type != "redacted_thinking" && len(b.sealed) == 0:
			return false
		}
	}
	return true
}

// compactJSONSize is how long appendCompactJSON makes src with its HTML
// escaped; false when src isn't valid JSON.
func compactJSONSize(src []byte) (int, bool) {
	if !jsonCheck(src) {
		return 0, false
	}
	n := len(src)
	for i := 0; i < len(src); {
		switch c := src[i]; {
		case c == '"':
			j := skipJSONString(src, i)
			n += htmlEscapes(src[i:j])
			i = j
		case isJSONSpace(c):
			n--
			i++
		default:
			i++
		}
	}
	return n, true
}

// htmlEscapes is how much longer appendHTMLEscaped makes s.
func htmlEscapes(s []byte) int {
	n := 0
	for i := range s {
		switch c := s[i]; {
		case c == '<' || c == '>' || c == '&':
			n += len(`\u003c`) - 1
		case c == 0xE2 && i+2 < len(s) && s[i+1] == 0x80 && s[i+2]&^1 == 0xA8:
			n += len(`\u2028`) - 3
		}
	}
	return n
}
