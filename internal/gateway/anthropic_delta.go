package gateway

import "unsafe"

// anthropicDeltaInPlace reads a content_block_delta of text, a tool's
// input or thinking where it lies, for decodeAnthropic: nearly every
// event of a reply is one, and decoding each into decodeAnthropic's
// struct by reflection, from a copy of the line, was 4.5% of a long
// translated reply's CPU. ok is false for anything it can't be sure
// decodes the same: another event, another kind of delta, a member the
// struct has a field for given twice or as another kind, a key that
// could fold to a field's name, a string that needs encoding/json's own
// reading; decodeAnthropic then decodes it as before.
func anthropicDeltaInPlace(data string) (ev Event, ok bool) {
	b := unsafe.Slice(unsafe.StringData(data), len(data))
	if len(b) < 40 || !jsonCheck(b) {
		return Event{}, false
	}
	ok = true
	var seen uint8 // type 1, index 2, delta 4
	var delta []byte
	eachMember(b, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"type"`:
			bit, ok = 1, string(v) == `"content_block_delta"`
		case `"index"`:
			bit, ok = 2, plainIndex(v)
		case `"delta"`:
			bit, ok, delta = 4, v[0] == '{', v
		case `"message"`, `"content_block"`, `"usage"`, `"error"`:
			ok = false
		default:
			ok = liveOtherKey(k)
		}
		if seen&bit != 0 {
			ok = false
		}
		seen |= bit
		return ok
	})
	if !ok || seen&5 != 5 {
		return Event{}, false
	}
	var kind EventKind
	var text, args, think []byte
	seen = 0 // type 1, text 2, partial_json 4, thinking 8
	eachMember(delta, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"type"`:
			bit = 1
			switch string(v) {
			case `"text_delta"`:
				kind = KText
			case `"input_json_delta"`:
				kind = KToolArgs
			case `"thinking_delta"`:
				kind = KThink
			default:
				ok = false
			}
		case `"text"`:
			bit, ok, text = 2, v[0] == '"' || v[0] == 'n', v
		case `"partial_json"`:
			bit, ok, args = 4, v[0] == '"' || v[0] == 'n', v
		case `"thinking"`:
			bit, ok, think = 8, v[0] == '"' || v[0] == 'n', v
		case `"estimated_tokens"`, `"signature"`, `"stop_reason"`, `"stop_sequence"`, `"safeguard_results"`, `"stop_details"`:
			ok = false
		default:
			ok = liveOtherKey(k)
		}
		if seen&bit != 0 {
			ok = false
		}
		seen |= bit
		return ok
	})
	if !ok || seen&1 == 0 {
		return Event{}, false
	}
	raw := text
	switch kind {
	case KToolArgs:
		raw = args
	case KThink:
		raw = think
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		if in := raw[1 : len(raw)-1]; plainJSONString(in) {
			// a piece with no escape, valid UTF-8, as nearly every one is,
			// is what unquoteJSON would make of it: the text is data's own
			// bytes, a string's, never written. A part that keeps it
			// keeps the event's line with it, a few hundred bytes; a
			// reply gathered whole joins its pieces into strings of its
			// own (ir.go). A copy of each was an allocation an event of
			// every reply read from Anthropic's protocol.
			return Event{Kind: kind, Text: unsafe.String(unsafe.SliceData(in), len(in))}, true
		}
	}
	if len(raw) > 0 && raw[0] == '"' {
		// as decodeJSON reads a string field; what it can't read goes
		// to encoding/json there, and here to decodeJSON
		s, sure := unquoteJSON(raw)
		if !sure {
			return Event{}, false
		}
		return Event{Kind: kind, Text: s}, true
	}
	return Event{Kind: kind}, true
}

// plainIndex is whether an index is one decodeJSON reads into an int as
// it is: a few digits, or null.
func plainIndex(v []byte) bool {
	if string(v) == "null" {
		return true
	}
	if len(v) == 0 || len(v) > 9 {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
