package gateway

import "encoding/json"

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
		it := &t.items[i]
		// an item is a raw value of the decoded body, so valid JSON
		// (decodePart), and none of its strings outlives the three
		// (shareText)
		if decodePart(raw, &it.toolFields, shareText) == nil {
			continue
		}
		it.toolFields, it.joinBad = toolFields{}, true
		var narrow struct {
			Type   string          `json:"type"`
			CallID string          `json:"call_id"`
			Output json.RawMessage `json:"output"`
		}
		if decodePart(raw, &narrow, shareText) != nil {
			it.bad = true
			continue
		}
		it.Type, it.CallID, it.Output = narrow.Type, narrow.CallID, narrow.Output
	}
	return t
}

// mendToolItems is joinToolRuns (join), then orphanedToolOutputs
// (orphans), then pairToolItems of a Responses body, its input read once
// for the three unless one of them changes it.
func mendToolItems(body []byte, join, orphans bool) []byte {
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
	return body
}
