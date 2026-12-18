package gateway

import "unsafe"

// chatPiece is what chatDeltaInPlace reads of a chunk: its one choice's
// index as written (nil when it has none), its reasoning and its text.
type chatPiece struct {
	index       []byte
	think, text string
	// call is a piece of a tool call's arguments after them: the call's
	// index and its arguments, no id, no name, nothing else
	call     bool
	callAt   int
	callArgs string
}

// chatDeltaInPlace reads a Chat Completions chunk of text or reasoning
// where it lies, for chatDecoder.decode once a reply has begun: nearly
// every chunk of a reply is one, and decoding each into decode's struct
// by reflection, from a copy of the line, was a third of what a long
// translated reply allocated. ok is false for anything it can't be sure
// decodes the same: a chunk with usage, an error, a search, a tool call,
// a finish, typed content parts, more or fewer than one choice, a member
// the struct has a field for given twice or as another kind, a key that
// could fold to a field's name, a string that needs encoding/json's own
// reading; decode then decodes it as before.
func chatDeltaInPlace(data string) (p chatPiece, ok bool) {
	b := unsafe.Slice(unsafe.StringData(data), len(data))
	if len(b) < 20 || b[0] != '{' || !jsonCheck(b) {
		return chatPiece{}, false
	}
	ok = true
	var seen uint8 // choices 1, id 2, model 4, usage 8, error 16, magpie_search 32
	var choices []byte
	eachMember(b, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"choices"`:
			bit, ok, choices = 1, v[0] == '[', v
		case `"id"`: // read on a reply's first chunk only, but another
			// kind fails the whole decode
			bit, ok = 2, v[0] == '"' || v[0] == 'n'
		case `"model"`:
			bit, ok = 4, v[0] == '"' || v[0] == 'n'
		case `"usage"`:
			bit, ok = 8, v[0] == 'n'
		case `"error"`:
			bit, ok = 16, v[0] == 'n'
		case `"magpie_search"`:
			bit, ok = 32, v[0] == 'n'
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
		return chatPiece{}, false
	}
	var choice []byte
	n := 0
	eachElement(choices, func(el []byte) bool {
		choice, n = el, n+1
		return n < 2
	})
	if n != 1 || choice[0] != '{' {
		return chatPiece{}, false
	}
	var delta []byte
	seen = 0 // index 1, delta 2, finish_reason 4
	eachMember(choice, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"index"`:
			bit, p.index = 1, v
		case `"delta"`:
			bit, ok, delta = 2, v[0] == '{', v
		case `"finish_reason"`:
			bit, ok = 4, v[0] == 'n'
		default:
			ok = liveOtherKey(k)
		}
		if seen&bit != 0 {
			ok = false
		}
		seen |= bit
		return ok
	})
	if !ok || delta == nil {
		return chatPiece{}, false
	}
	var think [3][]byte
	var text, calls []byte
	seen = 0 // content 1, reasoning_content 2, reasoning 4, reasoning_text 8, tool_calls 16
	eachMember(delta, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"content"`:
			bit, text = 1, v
		case `"reasoning_content"`:
			bit, think[0] = 2, v
		case `"reasoning"`:
			bit, think[1] = 4, v
		case `"reasoning_text"`:
			bit, think[2] = 8, v
		case `"tool_calls"`:
			bit, ok = 16, v[0] == 'n' || v[0] == '['
			if v[0] == '[' {
				calls = v
			}
		case `"extra_content"`:
			ok = v[0] == 'n'
		default:
			ok = liveOtherKey(k)
		}
		if seen&bit != 0 {
			ok = false
		}
		seen |= bit
		return ok
	})
	if !ok {
		return chatPiece{}, false
	}
	if p.text, ok = chatPieceString(text); !ok {
		return chatPiece{}, false
	}
	// reasoning_content, else reasoning, else reasoning_text: some relays
	// send the same thought under two names, and one is enough
	for _, t := range think {
		s, sure := chatPieceString(t)
		if !sure {
			return chatPiece{}, false
		}
		if p.think == "" {
			p.think = s
		}
	}
	if calls != nil {
		if p.callAt, p.callArgs, ok = chatCallArgs(calls); !ok {
			return chatPiece{}, false
		}
		p.call = true
	}
	return p, true
}

// chatCallArgs reads a chunk's tool_calls where they lie when they are one
// more piece of a call's arguments, as nearly every chunk of a call is:
// one call, its index plain digits or none, its function's arguments and
// nothing more of it a decode would read, no id or name (a call's first
// chunk), no extra_content (Gemini's signature). Decoding each such chunk
// whole by reflection was over a third of what a long reply with a call
// allocated. ok is false for anything else, decoded whole as before.
func chatCallArgs(calls []byte) (at int, args string, ok bool) {
	var call []byte
	n := 0
	eachElement(calls, func(el []byte) bool {
		call, n = el, n+1
		return n < 2
	})
	if n != 1 || call[0] != '{' {
		return 0, "", false
	}
	ok = true
	var fn []byte
	var seen uint8 // index 1, id 2, type 4, function 8
	eachMember(call, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"index"`:
			bit = 1
			if v[0] != 'n' {
				at, ok = callIndex(v)
			}
		case `"id"`:
			bit, ok = 2, v[0] == 'n' || string(v) == `""`
		case `"type"`:
			bit, ok = 4, v[0] == 'n' || v[0] == '"'
		case `"function"`:
			bit, ok, fn = 8, v[0] == '{', v
		case `"extra_content"`:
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
	if !ok || fn == nil {
		return 0, "", false
	}
	var raw []byte
	seen = 0 // name 1, arguments 2
	eachMember(fn, func(k, v []byte) bool {
		var bit uint8
		switch string(k) {
		case `"name"`:
			bit, ok = 1, v[0] == 'n' || string(v) == `""`
		case `"arguments"`:
			bit, raw = 2, v
		default:
			ok = liveOtherKey(k)
		}
		if seen&bit != 0 {
			ok = false
		}
		seen |= bit
		return ok
	})
	if !ok {
		return 0, "", false
	}
	args, ok = chatPieceString(raw)
	return at, args, ok
}

// callIndex is an index written as plain digits (plainIndex), read as an
// int field decodes it; anything else (a sign, a fraction, an exponent,
// one too long to be sure it fits) is not sure.
func callIndex(v []byte) (int, bool) {
	if len(v) == 0 || len(v) > 9 {
		return 0, false
	}
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// chatPieceString is a string member's value as decodeJSON reads it into a
// string field: null and absent are "". A piece with no escape, valid
// UTF-8, as nearly every one is, is data's own bytes, a string's, never
// written, as anthropicDeltaInPlace reads one. Any other kind (typed
// parts, a number) is not sure, and the chunk is decoded whole.
func chatPieceString(v []byte) (string, bool) {
	if len(v) == 0 || v[0] == 'n' {
		return "", true
	}
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if in := v[1 : len(v)-1]; plainJSONString(in) {
			return unsafe.String(unsafe.SliceData(in), len(in)), true
		}
	}
	return unquoteJSON(v)
}
