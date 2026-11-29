package gateway

import (
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// probeTail keeps a bounded native tail to end a small relayed probe at its
// length, without translating the events passed through to the client
type probeTail struct {
	proto   provider.Protocol
	spent   bool
	started bool
	invalid bool
	named   bool
	kept    int
	begun   json.RawMessage
	items   map[int]json.RawMessage
	pending map[int]string
	blocks  map[int]bool
	decoder responsesDecoder
}

func (p *probeTail) see(b []byte) {
	if p.invalid {
		return
	}
	// A cap is a request, not a promise the upstream keeps: bound all the
	// state retained across events, not just one line's size
	if len(b) > 1<<20-p.kept {
		*p = probeTail{invalid: true}
		return
	}
	p.kept += len(b)
	p.named = false
	if !json.Valid(b) {
		p.invalid = true
		return
	}
	var ev struct {
		Type        string          `json:"type"`
		Response    json.RawMessage `json:"response"`
		Item        json.RawMessage `json:"item"`
		OutputIndex *int            `json:"output_index"`
		ItemID      string          `json:"item_id"`
		Index       *int            `json:"index"`
	}
	if json.Unmarshal(b, &ev) != nil {
		p.invalid = true
		return
	}
	emit := func(ev Event) {
		p.spent = p.spent || spends(ev)
		p.invalid = p.invalid || ev.Kind == KError
	}
	if p.proto == provider.Anthropic {
		p.started = p.started || ev.Type == "message_start"
		switch ev.Type {
		case "content_block_start", "content_block_delta", "content_block_stop":
			if ev.Index == nil || *ev.Index < 0 {
				p.invalid = true
				return
			}
			index := *ev.Index
			if ev.Type == "content_block_start" {
				if p.blocks == nil {
					p.blocks = map[int]bool{}
				}
				if p.blocks[index] {
					p.invalid = true
				}
				p.blocks[index] = true
			} else if !p.blocks[index] {
				p.invalid = true
			} else if ev.Type == "content_block_stop" {
				delete(p.blocks, index)
			}
		}
		decodeAnthropic(string(b), emit)
		return
	}
	if err := p.decoder.decode(string(b), emit); err != nil {
		p.invalid = true
	}
	switch ev.Type {
	case "response.created", "response.in_progress":
		p.begun = ev.Response
	case "response.output_item.added", "response.output_item.done":
		var item struct {
			ID string `json:"id"`
		}
		if ev.OutputIndex == nil || json.Unmarshal(ev.Item, &item) != nil || item.ID == "" {
			p.invalid = true
			return
		}
		if p.pending == nil {
			p.pending = map[int]string{}
		}
		index := *ev.OutputIndex
		if ev.Type == "response.output_item.added" {
			p.pending[index] = item.ID
			return
		}
		if id := p.pending[index]; id != "" && id != item.ID {
			p.invalid = true
			return
		}
		delete(p.pending, index)
		if p.items == nil {
			p.items = map[int]json.RawMessage{}
		}
		p.items[index] = ev.Item
	default:
		if strings.HasSuffix(ev.Type, ".delta") {
			if ev.OutputIndex == nil || ev.ItemID == "" {
				p.invalid = true
				return
			}
			if p.pending == nil {
				p.pending = map[int]string{}
			}
			p.pending[*ev.OutputIndex] = ev.ItemID
		}
	}
}

func (p *probeTail) end(next int64, used Usage) []byte {
	if p.invalid || p.named || !p.spent {
		return nil
	}
	if p.proto == provider.Anthropic {
		if !p.started || len(p.blocks) != 0 {
			return nil
		}
		b, _ := json.Marshal(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "max_tokens", "stop_sequence": nil}, "usage": map[string]any{"output_tokens": used.Output}})
		return []byte("event: message_delta\ndata: " + string(b) + "\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}
	if len(p.begun) == 0 || p.begun[0] != '{' || len(p.pending) > 0 || len(p.items) == 0 {
		return nil
	}
	response := withStreamedOutput(incompleteAtLength(p.begun), p.items)
	if len(response) == 0 {
		return nil
	}
	b, _ := json.Marshal(map[string]any{"type": "response.incomplete", "sequence_number": next, "response": response})
	return []byte("event: response.incomplete\ndata: " + string(b) + "\n\n")
}
