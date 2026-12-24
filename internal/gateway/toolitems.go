package gateway

import (
	"encoding/json"
	"unsafe"
)

// toolItems is a Responses body's input as joinToolRuns,
// orphanedToolOutputs and pairToolItems read it. Each of them decoded the
// body and every item of its input itself, one after another on the same
// body, and on a long relayed conversation those three walks were about a
// tenth of a request's CPU (BenchmarkLargeRequest/responses). mendToolItems
// runs the three on one reading, read again only after one of them has
// written a new body.
type toolItems struct {
	q     map[string]json.RawMessage
	input []json.RawMessage
	items []toolItem
}

// toolItem is an input item as the three decode it. joinBad: it doesn't
// decode as joinToolRuns takes it ({type, role, call_id}), which reads it
// as nothing then; bad: nor as the others take it ({type, call_id} and
// orphanedToolOutputs' output), which never fails where joinToolRuns'
// does not, since a json.RawMessage takes any value.
type toolItem struct {
	toolFields
	joinBad, bad bool
}

type toolFields struct {
	Type   string          `json:"type"`
	Role   string          `json:"role"`
	CallID string          `json:"call_id"`
	Output json.RawMessage `json:"output"`
}

// toolItemsOf is *t, read from body first if it hasn't been: nil when the
// body isn't an object with an input list (or null), which each of the
// three gives back as it is.
func toolItemsOf(body []byte, t **toolItems) *toolItems {
	if *t == nil {
		*t = toolItemsRead(body)
	}
	if (*t).q == nil {
		return nil
	}
	return *t
}

// toolItemsRead is readToolItems; a test counts the readings through it.
var toolItemsRead = readToolItems

func readToolItems(body []byte) *toolItems {
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil || q == nil {
		return &toolItems{}
	}
	input, isList := inputList(q["input"])
	if !isList {
		return &toolItems{}
	}
	t := &toolItems{q: q, input: input, items: make([]toolItem, len(input))}
	for i, raw := range input {
		t.items[i].read(raw)
	}
	return t
}

// read is raw as the three read it. raw is a value of the decoded body, so
// valid JSON (decodePart), and none of its strings outlives the three
// (shareText).
func (it *toolItem) read(raw []byte) {
	if decodePart(raw, &it.toolFields, shareText) == nil {
		return
	}
	it.toolFields, it.joinBad = toolFields{}, true
	var narrow struct {
		Type   string          `json:"type"`
		CallID string          `json:"call_id"`
		Output json.RawMessage `json:"output"`
	}
	if decodePart(raw, &narrow, shareText) != nil {
		it.bad = true
		return
	}
	it.Type, it.CallID, it.Output = narrow.Type, narrow.CallID, narrow.Output
}

// toolsSettled says that mendToolItems has nothing to do on the input
// buildResponses made: no item stands between a call and its result, and
// each call has its result after it, which is every conversation but one
// with a turn interrupted or a note put inside a run. It is seen in the
// items as they were built. mendToolItems saw it by reading the whole
// body back, of thousands of items, each time to change nothing. An item
// it doesn't know is mendToolItems' to read: true is only ever said of an
// input that comes back from it byte for byte.
func toolsSettled(input []any) bool {
	open := map[string]bool{} // the calls whose result is still ahead
	for _, item := range input {
		if it, ok := item.(*respItem); ok {
			switch {
			case it.kind == respMessage:
				if len(open) > 0 {
					return false
				}
			case it.callID == "":
				return false
			case it.kind == respCall:
				open[it.callID] = true
			default:
				delete(open, it.callID)
			}
			continue
		}
		m, built := item.(map[string]any)
		if !built {
			// a client's own reasoning, sent back as it came
			raw, ok := item.(json.RawMessage)
			var it toolFields
			if !ok || len(open) > 0 || decodePart(raw, &it, shareText) != nil || it.Type != "reasoning" || it.CallID != "" {
				return false
			}
			continue
		}
		typ, _ := m["type"].(string)
		id, _ := m["call_id"].(string)
		switch typ {
		case "function_call":
			if id == "" {
				return false
			}
			open[id] = true
		case "function_call_output":
			if id == "" {
				return false
			}
			delete(open, id)
		case "message", "reasoning", "additional_tools":
			if len(open) > 0 || id != "" {
				return false
			}
		default:
			return false
		}
	}
	return len(open) == 0
}

// mendToolItems is joinToolRuns (join), then orphanedToolOutputs
// (orphans), then pairToolItems of a Responses body, its input read once
// for the three unless one of them changes it.
func mendToolItems(body []byte, join, orphans bool) []byte {
	talk, held := knownTalkIn(body, "input")
	if held && talk.itemsPair() {
		return body
	}
	came := body
	var t *toolItems
	var changed bool
	if join {
		if body, changed = joinToolRunsIn(body, &t); changed {
			t = nil
		}
	}
	if orphans {
		if body, changed = orphanedToolOutputsIn(body, &t); changed {
			t = nil
		}
	}
	body, _ = pairToolItemsIn(body, &t)
	if held && t != nil && unsafe.SliceData(body) == unsafe.SliceData(came) {
		// nothing was changed: t is of the conversation as it came
		talk.itemsRead(t.items)
	}
	return body
}
