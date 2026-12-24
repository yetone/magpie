package gateway

import (
	"bytes"

	"github.com/tidwall/gjson"
)

// eventHead is where the members a streamed reply's stages read of one
// event lie in its data, found in one pass that says too whether the data
// is one whole JSON object. A stage asked for each member with a search of
// its own, from the event's start, and the stages behind asked again: a
// reply that comes a word at a time is hundreds of events, each read cold.
type eventHead struct {
	data []byte
	typ  headAt // type
	seq  headAt // sequence_number
	id   headAt // item_id
	out  headAt // output_index
	part headAt // content_index
	// delta is a string on a Responses event, an object on a Messages one
	delta headAt
	index headAt // index, a Messages event's block
	// more: it has a member that isn't one of a text delta's. deep: one
	// that isn't the delta holds an object or a list with something in it
	more, deep bool
}

// headAt is one value's place in the data, 0 to 0 for one not there.
type headAt struct{ from, to int }

func (a headAt) there() bool { return a.to > 0 }

// read finds data's members. False is data to read in another way: it is
// not one whole object, it is long, or a name in it is said twice or with
// an escape, where readers differ on which counts.
func (h *eventHead) read(data []byte) bool {
	*h = eventHead{data: data}
	if len(data) >= validMemoMin || len(data) == 0 || data[0] != '{' {
		return false
	}
	seen := 0 // the members named below that were had
	i, ok := skipJSONSpace(data, 1), false
	for {
		if i >= len(data) || data[i] != '"' {
			return false
		}
		k := i + 1
		if i, ok = validJSONString(data, i); !ok {
			return false
		}
		key := data[k : i-1]
		if i = skipJSONSpace(data, i); i >= len(data) || data[i] != ':' {
			return false
		}
		v := skipJSONSpace(data, i+1)
		if i, ok = validJSONValue(data, v, 1); !ok {
			return false
		}
		if (data[v] == '{' || data[v] == '[') && i-v > 2 && string(key) != "delta" {
			h.deep = true
		}
		bit := 0
		switch at := (headAt{v, i}); string(key) {
		case "type":
			h.typ, bit = at, 1
		case "sequence_number":
			h.seq, bit = at, 2
		case "item_id":
			h.id, bit = at, 4
		case "output_index":
			h.out, bit = at, 8
		case "content_index":
			h.part, bit = at, 16
		case "delta":
			h.delta, bit = at, 32
		case "index":
			h.index, bit = at, 64
		case "logprobs", "obfuscation", "summary_index", "call_id":
		default:
			if bytes.IndexByte(key, '\\') >= 0 {
				return false
			}
			h.more = true
		}
		if seen&bit != 0 {
			return false
		}
		seen |= bit
		if i = skipJSONSpace(data, i); i >= len(data) {
			return false
		}
		if data[i] == '}' {
			return skipJSONSpace(data, i+1) == len(data)
		}
		if data[i] != ',' {
			return false
		}
		i = skipJSONSpace(data, i+1)
	}
}

// raw is the value at a as it is written, nil for one not there.
func (h *eventHead) raw(a headAt) []byte {
	if !a.there() {
		return nil
	}
	return h.data[a.from:a.to]
}

// get is the value at a, none for one not there. Its strings share the
// data's bytes: one kept past the event is cloned.
func (h *eventHead) get(a headAt) gjson.Result {
	if !a.there() {
		return gjson.Result{}
	}
	return gjson.Parse(bytesStr(h.data[a.from:a.to]))
}

// typed is the event's type, for one written without an escape.
func (h *eventHead) typed() string {
	if h.typ.to-h.typ.from < 2 || h.data[h.typ.from] != '"' {
		return ""
	}
	typ := h.data[h.typ.from+1 : h.typ.to-1]
	if bytes.IndexByte(typ, '\\') >= 0 {
		return ""
	}
	return bytesStr(typ)
}

// is tells whether the event's type is typ, a plain word.
func (h *eventHead) is(typ string) bool {
	from, to := h.typ.from, h.typ.to
	return to-from == len(typ)+2 && h.data[from] == '"' && string(h.data[from+1:to-1]) == typ
}

// number is the number at a, for one written in its digits alone.
func (h *eventHead) number(a headAt) (int, bool) {
	return wholeNumber(bytesStr(h.data[a.from:a.to]))
}

// wholeNumber is the number s writes in its digits alone.
func wholeNumber(s string) (int, bool) {
	if len(s) == 0 || len(s) > 15 {
		return 0, false
	}
	n := 0
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}

// piece is what a Messages content_block_delta's delta says: its type and
// the string of that type, for a delta of just the two.
func (h *eventHead) piece() (typ string, said gjson.Result, ok bool) {
	b := h.data[h.delta.from:h.delta.to]
	if len(b) == 0 || b[0] != '{' {
		return "", gjson.Result{}, false
	}
	n, key := 0, ""
	eachMemberAt(b, func(k0, k1, v0, v1 int) bool {
		n++
		if b[v0] != '"' {
			return false
		}
		switch string(b[k0:k1]) {
		case `"type"`:
			typ = bytesStr(b[v0+1 : v1-1])
		case `"text"`, `"partial_json"`, `"thinking"`, `"signature"`:
			key, said = bytesStr(b[k0+1:k1-1]), gjson.Parse(bytesStr(b[v0:v1]))
		}
		return true
	})
	switch typ {
	case "text_delta":
		ok = key == "text"
	case "input_json_delta":
		ok = key == "partial_json"
	case "thinking_delta":
		ok = key == "thinking"
	case "signature_delta":
		ok = key == "signature"
	}
	return typ, said, ok && n == 2
}
