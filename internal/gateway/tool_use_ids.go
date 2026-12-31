package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// Claude Code keeps every tool_use id of a session in one Set, and drops a
// block whose id it has already seen; a turn whose only block is dropped
// becomes the placeholder "[Tool use interrupted]" (#4910). An upstream
// that speaks Messages itself and is relayed as it came may number its
// calls' ids by their place in the reply (LiteLLM's bridge: fc_0 on every
// turn), so the id the client saw on one turn comes again on the next, and
// every later call of the session is lost. A reply whose tool_use id is one
// the client already holds — an assistant block of the request the reply
// answers, or one the reply itself said before it — goes out under the
// mark, the upstream's own id and a fresh salt (saltCallID), which nothing
// the client holds names; the answer comes back under the salted id and
// goes to the upstream as the id it gave (saltedCallIDsBack). An id the
// client has seen no more goes as it came, so an upstream whose ids are its
// own is relayed byte for byte.

// saltCallID is id for a Messages client, salted so that no two replies of
// a session make it alike: the mark and the base64url of the id, a NUL and
// the salt, which unsaltCallID turns back into the id alone.
func saltCallID(id, salt string) string {
	return anthropicIDMark + base64.RawURLEncoding.EncodeToString([]byte(id+"\x00"+salt))
}

// unsaltCallID is the id saltCallID was given, and whether it was one. An
// id that wasn't — a client's own, or one another mark holds — is none.
func unsaltCallID(id string) (string, bool) {
	if !strings.HasPrefix(id, anthropicIDMark) || !safeIDChars.MatchString(id) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(id[len(anthropicIDMark):])
	if err != nil || !utf8.Valid(raw) {
		return "", false
	}
	at := bytes.IndexByte(raw, 0)
	if at <= 0 || at == len(raw)-1 {
		return "", false // no salt, or no id
	}
	return string(raw[:at]), true
}

// clientToolUseIDs is every tool_use id of a Messages request's assistant
// turns: what the client holds, and would drop a reply's block over saying
// again (#4910).
func clientToolUseIDs(body []byte) *heldIDs {
	if !bodyHasBytes(body, toolUseType) {
		return nil
	}
	msgs, found, ok := topMember(body, "messages")
	if !ok || !found || len(msgs) == 0 || msgs[0] != '[' {
		return nil
	}
	var seen *heldIDs
	// an id's block spells its kind as it is, unless the body escapes some
	// letter; where the next one spelled so is says which messages, and
	// which of their blocks, need reading
	escaped := mayEscapeASCII(body)
	kinds := cursorIn(msgs, bytesStr(toolUseType))
	message := func(el []byte) bool {
		ms := startIn(msgs, el)
		mi := ms + len(el)
		if len(el) > 0 && el[0] == '{' && (escaped || kinds.in(ms, mi)) {
			if content, ok := memberOf(el, "content"); ok && len(content) > 0 && content[0] == '[' {
				at := startIn(msgs, content)
				for bi := skipJSONSpace(content, 1); bi < len(content) && content[bi] != ']'; {
					bs := bi
					bi = skipJSONValue(content, bi)
					b := content[bs:bi]
					if len(b) > 0 && b[0] == '{' && (escaped || kinds.in(at+bs, at+bi)) {
						var typ, id []byte
						for ki := skipJSONSpace(b, 1); ki < len(b) && b[ki] != '}'; {
							ks := ki
							ki = skipJSONString(b, ki)
							k := b[ks:ki]
							ki = skipJSONSpace(b, ki)
							ki = skipJSONSpace(b, ki+1) // ':'
							vs := ki
							ki = skipJSONValue(b, ki)
							v := b[vs:ki]
							switch {
							case keyIs(k, "type"):
								if s, ok := stringBytes(v); ok {
									typ = s
								}
							case keyIs(k, "id"):
								if s, ok := stringBytes(v); ok {
									id = s
								}
							}
							ki = skipJSONSpace(b, ki)
							if ki >= len(b) || b[ki] != ',' {
								break
							}
							ki = skipJSONSpace(b, ki+1)
						}
						if string(typ) == "tool_use" && len(id) > 0 {
							if seen == nil {
								seen = &heldIDs{}
							}
							seen.add(id)
						}
					}
					bi = skipJSONSpace(content, bi)
					if bi >= len(content) || content[bi] != ',' {
						break
					}
					bi = skipJSONSpace(content, bi+1)
				}
			}
		}
		return true
	}
	if t, held := knownTalkOf(msgs); held {
		return t.idsOf(&seen, message)
	}
	eachElement(msgs, message)
	return seen
}

// heldIDs is a set of call ids kept end to end in one slice. A request
// holds tens to hundreds of them, and a reply asks only on a tool_use
// block of its own, if ever: a string and a map entry each came to ~87
// allocations a 200 KB request, for a set most replies never ask.
type heldIDs struct {
	b    []byte
	ends []int
}

func (c *heldIDs) add(id []byte) {
	c.b = append(c.b, id...)
	c.ends = append(c.ends, len(c.b))
}

func (c *heldIDs) has(id string) bool {
	if c == nil {
		return false
	}
	start := 0
	for _, end := range c.ends {
		if end-start == len(id) && string(c.b[start:end]) == id {
			return true
		}
		start = end
	}
	return false
}

// saltedCallIDsBack gives a Messages request the ids the upstream made: an
// id that went out salted comes back as the client holds it, and the
// upstream that made the call gets its own again, on the call and on the
// result answering it. The rest goes as it came.
//
// Two calls of one reply the upstream gave one id (a bridge numbering them
// by place, #4910) went out under two; they go back under two as well:
// the first under the upstream's id, each later one under the salted id
// the client holds, on the call and on its result. Given back the one id
// twice, the pairing (tool_blocks_paired.go) took the second result for a
// second answer to the first call and left it out, and the upstream got
// two calls with one result, a 400 "tool_use ids were found without
// tool_result blocks immediately after" on every later request of the
// conversation.
func saltedCallIDsBack(body []byte) []byte {
	if !bodyHas(body, `"`+anthropicIDMark) {
		return body
	}
	var reply map[string]json.RawMessage
	if decodeJSON(body, &reply) != nil || reply == nil {
		return body
	}
	var msgs []json.RawMessage
	if decodeJSON(reply["messages"], &msgs) != nil {
		return body
	}
	kept := sharedCallIDs(msgs)
	changed := false
	for i, m := range msgs {
		var one map[string]json.RawMessage
		if decodeJSON(m, &one) != nil || one == nil {
			continue
		}
		var blocks []map[string]json.RawMessage
		if decodeJSON(one["content"], &blocks) != nil {
			continue
		}
		mended := false
		for _, b := range blocks {
			for _, field := range []string{"id", "tool_use_id"} {
				var id string
				if decodeJSON(b[field], &id) != nil || id == "" || kept[id] {
					continue
				}
				raw, ok := unsaltCallID(id)
				if !ok {
					continue
				}
				b[field], _ = marshalPlain(raw)
				mended, changed = true, true
			}
		}
		if mended {
			one["content"], _ = marshalPlain(blocks)
			msgs[i], _ = marshalPlain(one)
		}
	}
	if !changed {
		return body
	}
	reply["messages"], _ = marshalPlain(msgs)
	nb, err := marshalPlain(reply)
	if err != nil {
		return body
	}
	return nb
}

// sharedCallIDs is the salted tool_use ids that would name the same call
// as another tool_use of their message once unsalted: an id that came
// plain takes it first, then the salted ones in order, the first of which
// takes it if no plain one did. Those after stay salted.
func sharedCallIDs(msgs []json.RawMessage) map[string]bool {
	var kept map[string]bool
	for _, m := range msgs {
		var one struct {
			Content json.RawMessage `json:"content"`
		}
		var blocks []struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if decodeJSON(m, &one) != nil || decodeJSON(one.Content, &blocks) != nil {
			continue
		}
		taken := map[string]bool{}
		var salted []string
		for _, b := range blocks {
			if b.Type != "tool_use" || b.ID == "" {
				continue
			}
			if _, ok := unsaltCallID(b.ID); ok {
				salted = append(salted, b.ID)
			} else {
				taken[b.ID] = true
			}
		}
		for _, id := range salted {
			raw, _ := unsaltCallID(id)
			if !taken[raw] {
				taken[raw] = true
				continue
			}
			if kept == nil {
				kept = map[string]bool{}
			}
			kept[id] = true
		}
	}
	return kept
}

// toolUseType is the kind of block whose id the client holds against a
// reply's own.
var toolUseType = []byte(`"tool_use"`)

// toolUseIDs salts the tool_use ids of a Messages reply relayed as it came:
// one the client already holds, or one this reply itself has said, goes out
// salted, so no block of the session names another's id again (#4910). A
// line that names no tool_use, or an id the client holds no more, passes as
// it came; a reply that isn't a stream is held whole and gone through at
// the end.
type toolUseIDs struct {
	client *heldIDs        // the client's
	seen   map[string]bool // this reply's own, so far
	sse    bool
	buf    stageBuf
	places *relayPlaces
}

// said is whether the client holds id or this reply has said it.
func (t *toolUseIDs) said(id string) bool { return t.seen[id] || t.client.has(id) }

func (t *toolUseIDs) write(b []byte) []byte {
	t.buf.add(b)
	if !t.sse {
		return nil
	}
	return tidyEvents(&t.buf, t.event)
}

func (t *toolUseIDs) flush() []byte {
	if !t.sse {
		return t.whole(t.buf.take())
	}
	// what events remain go as they came, the reply may end inside one
	out := tidyEvents(&t.buf, t.event)
	return append(out, t.buf.take()...)
}

func (t *toolUseIDs) event(ev []byte) []byte {
	data := eventData(ev)
	if len(data) == 0 || !bodyHasBytes(data, toolUseType) || !jsonread.ValidBytes(data) {
		return ev
	}
	e := gjson.ParseBytes(data)
	if e.Get("type").String() != "content_block_start" ||
		e.Get("content_block.type").String() != "tool_use" {
		return ev
	}
	id := e.Get("content_block.id").String()
	if id == "" {
		return ev
	}
	if !t.said(id) {
		if t.seen == nil {
			t.seen = map[string]bool{}
		}
		t.seen[id] = true
		t.places.saw(len(t.seen))
		return ev
	}
	salted := saltCallID(id, newID())
	var m map[string]any
	if decodeNumbers(data, &m) != nil {
		return ev
	}
	if cb, _ := m["content_block"].(map[string]any); cb != nil {
		cb["id"] = salted
	} else {
		return ev
	}
	nd, err := marshalPlain(m)
	if err != nil {
		return ev
	}
	if t.seen == nil {
		t.seen = map[string]bool{}
	}
	t.seen[salted] = true
	t.places.saw(len(t.seen))
	return withData(ev, nd)
}

// whole is a reply that came whole: the tool_use ids of its content the
// client already holds, or an earlier block of the reply said, go out
// salted.
func (t *toolUseIDs) whole(b []byte) []byte {
	if !bodyHasBytes(b, toolUseType) {
		return b
	}
	var reply map[string]json.RawMessage
	if decodeJSON(b, &reply) != nil || reply == nil {
		return b
	}
	var blocks []map[string]json.RawMessage
	if decodeJSON(reply["content"], &blocks) != nil {
		return b
	}
	changed := false
	for _, cb := range blocks {
		var typ, id string
		if decodeJSON(cb["type"], &typ) != nil || typ != "tool_use" {
			continue
		}
		if decodeJSON(cb["id"], &id) != nil || id == "" {
			continue
		}
		if !t.said(id) {
			if t.seen == nil {
				t.seen = map[string]bool{}
			}
			t.seen[id] = true
			continue
		}
		cb["id"], _ = marshalPlain(saltCallID(id, newID()))
		changed = true
	}
	if !changed {
		return b
	}
	reply["content"], _ = marshalPlain(blocks)
	nb, err := marshalPlain(reply)
	if err != nil {
		return b
	}
	return nb
}
