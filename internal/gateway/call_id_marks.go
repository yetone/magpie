package gateway

import (
	"encoding/json"
	"strconv"

	"github.com/yetone/magpie/internal/provider"
)

// magpie writes two marks onto the tool call ids a client is given: the
// key of a Responses upstream's sealed reasoning (reasonedID, __rk16__)
// and Gemini's thought signature (signedID, __tsk16__ for a kept one).
// A translation takes them off as it reads the request (afterParse). A
// client's own body relayed as it came had them still on, so an upstream
// that never made them was sent ids longer than the ones it gave: Claude
// Code's turn on a group's ChatGPT member gave it 45-character ids made
// 69 by the key, and the session's next turn, relayed on Messages to
// another member, was turned away by its relay — "Invalid
// 'input[298].call_id': string too long. Expected a string with maximum
// length 64, but got a string with length 69" (smithereens on Discord).
//
// So a relayed body's calls and the results answering them go to an
// upstream with the marks off (ownCallIDsOut), each the same way every
// turn, so the pair still matches and the upstream's prompt cache holds.
// Another magpie reads the marks itself and is sent them as they are: the
// reasoning or signature its key names is in its folder, not this one's.
// An id with no mark, a long one of another provider's included, goes as
// it came: whether it is bound is the upstream's to say (boundCallIDs).

// sigKeptTail is what an id carrying a kept signature ends with before its
// key (signedID).
var sigKeptTail = sigMark + sigKept + strconv.Itoa(reasonKeyLen) + sigEnd

// reasonlessID is id without the key reasonedID put on it, whether or not
// magpie still has the items it names; any other id comes back as it is.
func reasonlessID(id string) string {
	at := len(id) - reasonKeyLen - len(reasonTail)
	if at < 1 || id[at:at+len(reasonTail)] != reasonTail {
		return id
	}
	return id[:at]
}

// ownCallID is a call's id without the marks magpie put on it: the key
// of its sealed reasoning, and its thought signature, a kept one's key
// whether or not magpie still has the signature. Any other id comes back
// as it is.
func ownCallID(id string) string { return ownCallIDBy(id, nil) }

// ownCallIDBy is ownCallID with a kept signature read through k.
func ownCallIDBy(id string, k *keptReads) string {
	id = reasonlessID(id)
	if own, sig := unsignedBy(id, k); sig != "" {
		return own
	}
	if at := len(id) - reasonKeyLen - len(sigKeptTail); at >= 1 && id[at:at+len(sigKeptTail)] == sigKeptTail {
		return id[:at]
	}
	return id
}

// ownCallIDsOut is a body of proto relayed to p with every call's id and
// every result's as ownCallID has them, the rest byte for byte. A remote
// magpie gets the body as it came.
func ownCallIDsOut(p provider.Provider, proto provider.Protocol, body []byte) []byte {
	if p.IsRemoteMagpie() || !markedBody(body) {
		return body
	}
	var kept keptReads
	return mapCallIDs(proto, body, func(id string) string { return ownCallIDBy(id, &kept) }, nil)
}

// mapCallIDs is a body of proto with every call's id and every result's as
// call has them, and a Responses item's own id as item has it where one is
// given; the rest byte for byte.
func mapCallIDs(proto provider.Protocol, body []byte, call, item func(string) string) []byte {
	// put puts the id under key of m as as has it; true when it changed
	put := func(m map[string]json.RawMessage, key string, as func(string) string) bool {
		var id string
		if m == nil || decodeJSON(m[key], &id) != nil || id == "" {
			return false
		}
		o := as(id)
		if o == id {
			return false
		}
		m[key], _ = marshalPlain(o)
		return true
	}
	own := func(m map[string]json.RawMessage, key string) bool { return put(m, key, call) }
	switch proto {
	case provider.Anthropic:
		return editMessages(body, []string{"content"}, func(m map[string]json.RawMessage) bool {
			var blocks []map[string]json.RawMessage
			if decodeJSON(m["content"], &blocks) != nil {
				return false // a content of text alone
			}
			changed := false
			for _, b := range blocks {
				var typ string
				decodeJSON(b["type"], &typ)
				switch typ {
				case "tool_use":
					changed = own(b, "id") || changed
				case "tool_result":
					changed = own(b, "tool_use_id") || changed
				}
			}
			if changed {
				m["content"], _ = marshalPlain(blocks)
			}
			return changed
		})
	case provider.Chat:
		return editMessages(body, []string{"tool_calls", "tool_call_id"}, func(m map[string]json.RawMessage) bool {
			changed := own(m, "tool_call_id")
			var calls []map[string]json.RawMessage
			if decodeJSON(m["tool_calls"], &calls) != nil {
				return changed
			}
			edited := false
			for _, c := range calls {
				edited = own(c, "id") || edited
			}
			if edited {
				m["tool_calls"], _ = marshalPlain(calls)
			}
			return changed || edited
		})
	case provider.Responses:
		return editTop(body, "input", func(items []map[string]json.RawMessage) bool {
			changed := false
			for _, it := range items {
				changed = own(it, "call_id") || changed
				if item != nil && it["call_id"] != nil {
					changed = put(it, "id", item) || changed
				}
			}
			return changed
		})
	case provider.Gemini:
		return editTop(body, "contents", func(contents []map[string]json.RawMessage) bool {
			changed := false
			for _, c := range contents {
				var parts []map[string]json.RawMessage
				if decodeJSON(c["parts"], &parts) != nil {
					continue
				}
				edited := false
				for _, part := range parts {
					for _, key := range []string{"functionCall", "functionResponse"} {
						var f map[string]json.RawMessage
						if decodeJSON(part[key], &f) != nil || !own(f, "id") {
							continue
						}
						part[key], _ = marshalPlain(f)
						edited = true
					}
				}
				if edited {
					c["parts"], _ = marshalPlain(parts)
					changed = true
				}
			}
			return changed
		})
	}
	return body
}

// markedBody says whether body may hold an id ownCallID changes, without
// reading it: a reasoning key's or a kept signature's tail, or a
// signature written out (__ts or __tsr, then its length). A word of the
// client's such as __tests__ isn't one.
func markedBody(body []byte) bool {
	if bodyHas(body, reasonTail) || bodyHas(body, sigKeptTail) {
		return true
	}
	for at := 0; ; {
		i := bodyIndex(body[at:], sigMark)
		if i < 0 {
			return false
		}
		at += i + len(sigMark)
		rest := body[at:]
		if len(rest) > 0 && string(rest[0]) == sigRaw {
			rest = rest[1:]
		}
		if len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9' {
			return true
		}
	}
}

// editTop is body with the array of objects under its top-level key
// edited in place by edit, which says whether it changed any; body as it
// came when none changed or it doesn't read.
func editTop(body []byte, key string, edit func([]map[string]json.RawMessage) bool) []byte {
	var q map[string]json.RawMessage
	if decodeJSON(body, &q) != nil || q == nil {
		return body
	}
	var items []map[string]json.RawMessage
	if decodeJSON(q[key], &items) != nil || !edit(items) {
		return body
	}
	q[key], _ = marshalPlain(items)
	nb, err := marshalPlain(q)
	if err != nil {
		return body
	}
	return nb
}
