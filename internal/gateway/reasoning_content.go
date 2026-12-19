package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
)

// OpenAI takes a reasoning item sent back to it only with its content
// empty ("Invalid 'input[n].content': array too long", #1411) and cannot
// open a seal that is not its own. A client stores what magpie hands it
// and replays it when the conversation goes back to OpenAI, on magpie or
// off it: an item another vendor wrote with its text in it would stick the
// conversation there (#2855, the reporter's rollout: 25 reasoning items a
// DeepSeek phase had left, each with its text in content parts and a
// 38-character encrypted_content of the vendor's own, against the
// thread's own GPT-phase items, which carry none). So an item that carries
// its text goes to the client as one magpie makes: the text a summary,
// nothing sealed.

// reasoningWithText is whether a Responses reasoning item carries its
// reasoning as content parts (reasoning_text), another vendor's shape:
// OpenAI's own carry summaries.
func reasoningWithText(item map[string]any) bool {
	if t, _ := item["type"].(string); t != "reasoning" {
		return false
	}
	parts, _ := item["content"].([]any)
	return len(parts) > 0
}

// magpieMadeReasoning is the reasoning item magpie makes of one a
// Responses upstream wrote with its text in it, nil of one that carries no
// content, which goes as it came. Its text (else its summaries) becomes
// one summary of magpie's; its content and its seal go, the text kept, so
// an upstream that wants its reasoning back is sent it (withReasoningText).
// Its own id is kept, the events of a stream naming the item by it.
func magpieMadeReasoning(item map[string]any) map[string]any {
	if !reasoningWithText(item) {
		return nil
	}
	// the text, else the summaries: a vendor that writes both may write
	// the same words twice (#2855's later rollout: each item's content
	// the summary over again), and the text is what a vendor that wants
	// its reasoning back reads
	text := func(key, typ string) string {
		var b strings.Builder
		parts, _ := item[key].([]any)
		for _, p := range parts {
			pm, _ := p.(map[string]any)
			if pm == nil {
				continue
			}
			if t, _ := pm["type"].(string); typ != "" && t != typ {
				continue
			}
			s, _ := pm["text"].(string)
			b.WriteString(s)
		}
		return b.String()
	}
	said := text("content", "reasoning_text")
	if said == "" {
		said = text("summary", "")
	}
	id, _ := item["id"].(string)
	if id == "" {
		id = "rs_" + newID()
	}
	return map[string]any{"id": id, "type": "reasoning", "status": "completed",
		"summary": []map[string]any{{"type": "summary_text", "text": said}}}
}

// magpieMadeReasoningRaw is the item's bytes, made over when the item
// carries its text; id, when not empty, is the id the item's events have
// already carried, which its done event must keep.
func magpieMadeReasoningRaw(raw json.RawMessage, id string) json.RawMessage {
	var it map[string]any
	if decodeJSON(raw, &it) != nil {
		return raw
	}
	made := magpieMadeReasoning(it)
	if made == nil {
		return raw
	}
	if id != "" {
		made["id"] = id
	}
	b, err := json.Marshal(made)
	if err != nil {
		return raw
	}
	return b
}

// reasoningTidy makes a Responses upstream's reasoning items that carry
// their text in it into the items magpie makes, in a reply relayed as it
// came, its events' sequence numbers and every other line kept as the
// upstream wrote them. A reply that isn't a stream is gone through whole.
// Lines with no reasoning item in them go on as a view of the stage: each
// was copied out of it, the whole reply once more for every reply on
// Responses, nearly none of which carry such an item.
type reasoningTidy struct {
	sse bool
	buf stageBuf
}

func (t *reasoningTidy) write(b []byte) []byte {
	held := t.buf.add(b)
	if !t.sse {
		return nil
	}
	i := bytes.LastIndexByte(held, '\n')
	if i < 0 {
		return nil
	}
	return t.lines(t.buf.give(i + 1))
}

func (t *reasoningTidy) flush() []byte {
	b := t.buf.take()
	if !t.sse {
		if out, ok := t.event(b); ok {
			return out
		}
		return b
	}
	return t.lines(b)
}

// openResponsesReasoningEvent maps OpenResponses's reasoning event names
// (Vercel AI Gateway, #10779) to OpenAI's Responses streaming event enum,
// which typed Responses clients and responsesEnum recognize.
func openResponsesReasoningEvent(name string) (string, bool) {
	switch name {
	case "response.reasoning.delta":
		return "response.reasoning_text.delta", true
	case "response.reasoning.done":
		return "response.reasoning_text.done", true
	case "response.reasoning_summary.delta":
		return "response.reasoning_summary_text.delta", true
	case "response.reasoning_summary.done":
		return "response.reasoning_summary_text.done", true
	}
	return "", false
}

func hasReasoningRewrite(b []byte) bool {
	return bodyHas(b, `"reasoning"`) || bodyHas(b, "response.reasoning.") || bodyHas(b, "response.reasoning_summary.")
}

func (t *reasoningTidy) lines(b []byte) []byte {
	if !hasReasoningRewrite(b) {
		return b
	}
	var out lineEdits
	for at := 0; at < len(b); {
		line := nextLine(b[at:])
		body := bytes.TrimRight(line, "\r\n")
		if ev, ok := bytes.CutPrefix(body, []byte("event:")); ok {
			if to, hit := openResponsesReasoningEvent(bytesStr(bytes.TrimSpace(ev))); hit {
				out.event(b, at, to, line[len(body):])
				at += len(line)
				continue
			}
		}
		if data, ok := bytes.CutPrefix(body, []byte("data:")); ok && hasReasoningRewrite(data) {
			if nb, ok := t.event(data); ok {
				out.data(b, at, nb, line[len(body):])
				at += len(line)
				continue
			}
		}
		out.same(line)
		at += len(line)
	}
	return out.or(b)
}

// event is an SSE event's data, or a whole reply, with its reasoning items
// that carry their text made into magpie's (and OpenResponses reasoning
// event names rewritten to OpenAI's enum, #10779), and whether anything
// changed.
func (t *reasoningTidy) event(data []byte) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var ev map[string]any
	if dec.Decode(&ev) != nil || ev == nil {
		return nil, false
	}
	changed := false
	if typ, _ := ev["type"].(string); typ != "" {
		if to, hit := openResponsesReasoningEvent(typ); hit {
			ev["type"] = to
			changed = true
		}
	}
	if madeOver(ev["item"]) {
		changed = true
	}
	res, _ := ev["response"].(map[string]any)
	if res == nil && ev["object"] == "response" {
		res = ev
	}
	if res != nil {
		out, _ := res["output"].([]any)
		for _, it := range out {
			if madeOver(it) {
				changed = true
			}
		}
	}
	if !changed {
		return nil, false
	}
	nb, err := marshalPlain(ev)
	if err != nil {
		return nil, false
	}
	return nb, true
}

// madeOver makes item, a reasoning item with its text in it, one of
// magpie's, in place, and reports whether it was.
func madeOver(item any) bool {
	im, _ := item.(map[string]any)
	made := magpieMadeReasoning(im)
	if made == nil {
		return false
	}
	for k := range im {
		delete(im, k)
	}
	for k, v := range made {
		im[k] = v
	}
	return true
}
