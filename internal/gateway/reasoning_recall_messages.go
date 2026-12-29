package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// The Messages side of reasoning_recall.go (#9211, LoneFireBlossom). A
// Messages upstream that wants an earlier tool turn's thinking back
// (anthropicReplaysThinking, DeepSeek's; or learned, thinkingBackNeeded,
// such as Kimi Code's K3.1 Pro and K3.1 Pro Highspeed) is given a
// thinking block holding a space (withThinkingOnToolTurns) on each tool
// turn a client sent without one, and the model goes on without the
// thinking that led to its own calls. So the thinking such an upstream
// gave with a reply that made calls is remembered in the same store,
// keyed by its tool_use ids (and their names and inputs), and put back on
// an assistant message that carries those calls and no thinking of its
// own, in place of the space. With nothing remembered (after a restart,
// or for a turn another model or another magpie made) the space goes as
// before. What is put back is written the same way on every request, so
// the prompt's prefix stays as the vendor cached it.

// recallsThinking is whether p's Messages upstream, for model (magpie's
// name) and the body's own, is one whose thinking is remembered and
// given back: one that wants it back, by its host or model
// (anthropicReplaysThinking) or because it asked before
// (thinkingBackNeeded). Never Anthropic's API or a Claude model, whose
// thinking goes back signed by the client or not at all.
func (s *Server) recallsThinking(p provider.Provider, model string, body []byte) bool {
	host := p.VendorHost()
	wire := topGet(body, "model").String()
	if host == "api.anthropic.com" || anthropicModel.MatchString(model) || anthropicModel.MatchString(wire) {
		return false
	}
	return anthropicReplaysThinking(host, model) || anthropicReplaysThinking(host, wire) ||
		!s.fits(p.ID, thinkingBackNeeded(wire), provider.Anthropic)
}

// recallThinkingInto is body with the thinking remembered for an
// assistant message's tool_use blocks put first in it, as a thinking
// block, when it has no thinking of its own: none, or a blank unsigned
// one (the space noReasoning). It is signed as it came only for the
// provider (from) that gave it. A body nothing changes in comes back as
// it came.
func recallThinkingInto(rr *reasoningRecall, scope, from string, body []byte) []byte {
	if !bodyHas(body, `"tool_use"`) {
		return body
	}
	var q map[string]json.RawMessage
	var msgs []json.RawMessage
	if decodeJSONView(body, &q) != nil || decodeJSONView(q["messages"], &msgs) != nil {
		return body
	}
	changed := false
	var said copies
	for i, raw := range msgs {
		var m map[string]json.RawMessage
		var role string
		var blocks []json.RawMessage
		if decodeJSONView(raw, &m) != nil || decodeJSONView(m["role"], &role) != nil || role != "assistant" ||
			decodeJSONView(m["content"], &blocks) != nil {
			continue
		}
		var got []*recallEntry
		own := false
		blank := make([]bool, len(blocks))
		for j, b := range blocks {
			var t struct {
				Type      string          `json:"type"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
				Thinking  string          `json:"thinking"`
				Signature string          `json:"signature"`
			}
			decodeJSONView(b, &t)
			switch t.Type {
			case "thinking":
				if strings.TrimSpace(t.Thinking) != "" || t.Signature != "" {
					own = true
				}
				blank[j] = true
			case "redacted_thinking":
				own = true
			case "tool_use":
				e, ok := rr.recall(scope, t.ID, t.Name)
				if ok && e.input(t.ID) == callInput(t.Input) && !containsEntry(got, e) && said.take(e, len(e.think)+len(e.sig)) {
					got = append(got, e)
				}
			}
		}
		if own || len(got) == 0 {
			continue
		}
		out := make([]json.RawMessage, 0, len(blocks)+len(got))
		for _, e := range got {
			out = append(out, e.thinkingBlock(from))
		}
		for j, b := range blocks {
			if !blank[j] {
				out = append(out, b)
			}
		}
		// written as withThinkingOnToolTurns writes a message it fills
		m["content"] = rawList(out)
		msgs[i], changed = sortedRawObject(m), true
	}
	if !changed {
		return body
	}
	if nb, ok := writeWithMessages(q, msgs); ok {
		return nb
	}
	q["messages"], _ = marshalJSON(msgs)
	nb, err := marshalJSON(q)
	if err != nil {
		return body
	}
	return nb
}

// thinkingBlock is e as the thinking block it goes back as: its
// signature only to the provider that gave it, as a client that kept the
// block would send it there; to another, its text unsigned, as magpie
// sends a replayed turn's thinking.
func (e *recallEntry) thinkingBlock(from string) json.RawMessage {
	b := aBlock{Type: "thinking", Thinking: e.think}
	if e.from == from {
		b.Signature = e.sig
	}
	out, _ := json.Marshal(b)
	return out
}

// input is what callInput made of the input e's call id was made with,
// "" for none (a Chat reply's).
func (e *recallEntry) input(id string) string {
	i := e.firstOf(id)
	if of := firstCallID(id); of != id {
		if j := e.firstOf(of); i < 0 || j >= 0 && j < i {
			i = j
		}
	}
	if i < 0 || i >= len(e.ins) {
		return ""
	}
	return e.ins[i]
}

// callInput is a tool_use input as a key: a hash of it written with its
// keys in order, so a client that writes it back otherwise still matches,
// and "" for none. A vendor whose call ids repeat across conversations
// (a counter, as Kimi's Chat API's functions.name:0) would otherwise have
// one conversation given another's thinking.
func callInput(raw json.RawMessage) string {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:12])
}

// recallBlock is a content block of a Messages reply, as recallTap reads
// it.
type recallBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
}

// event reads one data event of a Messages stream: a thinking or tool_use
// block's start, and the thinking, signature and input that follow it.
func (t *recallTap) event(d []byte) {
	var e struct {
		Type         string       `json:"type"`
		Index        int          `json:"index"`
		ContentBlock *recallBlock `json:"content_block"`
		Delta        struct {
			Type        string `json:"type"`
			Thinking    string `json:"thinking"`
			Signature   string `json:"signature"`
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
	}
	if json.Unmarshal(d, &e) != nil {
		return
	}
	switch e.Type {
	case "content_block_start":
		if e.ContentBlock != nil {
			t.block(e.Index, *e.ContentBlock)
		}
	case "content_block_delta":
		switch e.Delta.Type {
		case "thinking_delta":
			t.think.WriteString(e.Delta.Thinking)
		case "signature_delta":
			t.sig.WriteString(e.Delta.Signature)
		case "input_json_delta":
			if k, ok := t.byIdx[e.Index]; ok && e.Delta.PartialJSON != "" {
				// the input the start had ({}) is the deltas' once
				// one comes
				if !t.inDelta[k] {
					t.ins[k], t.inDelta[k] = nil, true
				}
				t.ins[k] = append(t.ins[k], e.Delta.PartialJSON...)
				t.inLen += len(e.Delta.PartialJSON)
			}
		}
	}
	if t.think.Len()+t.sig.Len() > recallOne || t.inLen > recallWhole {
		t.over = true
	}
}

// block reads a content block of a Messages reply at index at: its
// thinking, or its call. A streamed tool_use's input comes after it, in
// input_json_delta events, unless it has none; a whole reply's is in it.
func (t *recallTap) block(at int, b recallBlock) {
	switch b.Type {
	case "thinking":
		if t.thinks++; t.thinks > 1 && t.think.Len() > 0 {
			// a reply that thought twice goes back as one block, its
			// signatures, one a block, left off (msgsDone)
			t.think.WriteString("\n\n")
		}
		t.think.WriteString(b.Thinking)
		t.sig.WriteString(b.Signature)
	case "tool_use":
		if b.ID == "" || t.over {
			return
		}
		if t.byIdx == nil {
			t.byIdx = map[int]int{}
		}
		t.byIdx[at] = len(t.calls)
		t.calls = append(t.calls, recallCall{b.ID, b.Name})
		t.held(t.calls[len(t.calls)-1].bytes())
		t.ins = append(t.ins, slices.Clone([]byte(b.Input)))
		t.inDelta = append(t.inDelta, false)
	}
}

// msgsDone remembers what a Messages reply read through t thought before
// its calls.
func (t *recallTap) msgsDone() {
	if !t.sse && len(t.whole) > 0 && !t.over {
		var r struct {
			Content []recallBlock `json:"content"`
		}
		if json.Unmarshal(t.whole, &r) == nil {
			for i, b := range r.Content {
				t.block(i, b)
			}
		}
	}
	t.whole, t.line = nil, nil
	if t.over || len(t.calls) == 0 {
		return
	}
	ins := make([]string, len(t.calls))
	for i, raw := range t.ins {
		if ins[i] = callInput(raw); ins[i] == "" {
			// an input that doesn't read whole can't be matched
			return
		}
	}
	sig := t.sig.String()
	if t.thinks != 1 {
		sig = ""
	}
	t.rr.keep(t.scope, recallEntry{think: t.think.String(), sig: sig, from: t.from, calls: t.calls, ins: ins})
}
