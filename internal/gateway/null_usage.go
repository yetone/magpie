package gateway

import (
	"bytes"
	"encoding/json"
)

// A Messages reply's token counts are numbers. Anthropic's own API writes
// each of the four as one; its schema lets the cache's two be null, and
// OpenRouter's Messages endpoint writes them so until it knows them, on
// message_start:
//
//	"usage":{"input_tokens":0,"output_tokens":0,
//	  "cache_creation_input_tokens":null,"cache_read_input_tokens":null}
//
// A client may read a count that is there as a number: dsh takes one that
// is left out, and ends the reply on a null, "DeepSeek Messages stream:
// invalid cache_read_input_tokens" (llm-deepseek's updateUsage), and asks
// again, which ends the same way. The turn never ran and magpie noted each
// as the agent's hanging up, a 499 (cxzlw on Discord).
//
// So a null count in a reply relayed as it came is 0 where the reply is
// first counted (message_start, a whole reply), as Anthropic writes one it
// has none of. On message_delta, whose counts replace message_start's, a
// null says nothing new and is left out, so the count the client has stays;
// output_tokens, which every message_delta has, is 0 there too. Every other
// null of usage (cache_creation, server_tool_use, service_tier) is
// Anthropic's own way to say none, and goes as it came.

// usageCounts are the counts of a Messages usage.
var usageCounts = [...]string{"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"}

// hasNullCount is whether b, JSON, may hold a *_tokens key whose value is
// null: a scan alone, asked of every read of a reply.
func hasNullCount(b []byte) bool {
	for {
		i := bodyIndex(b, `_tokens"`)
		if i < 0 {
			return false
		}
		b = b[i+len(`_tokens"`):]
		v, ok := bytes.CutPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte(":"))
		if ok && bytes.HasPrefix(bytes.TrimLeft(v, " \t\r\n"), []byte("null")) {
			return true
		}
	}
}

// numberedUsage is a Messages usage with no null count, and whether it had
// one. delta: it is a message_delta's.
func numberedUsage(raw json.RawMessage, delta bool) (json.RawMessage, bool) {
	var u map[string]json.RawMessage
	if !hasNullCount(raw) || json.Unmarshal(raw, &u) != nil {
		return nil, false
	}
	changed := false
	for _, k := range usageCounts {
		v, ok := u[k]
		if !ok || !isJSONNull(v) {
			continue
		}
		changed = true
		if delta && k != "output_tokens" {
			delete(u, k)
		} else {
			u[k] = json.RawMessage("0")
		}
	}
	if !changed {
		return nil, false
	}
	nb, err := marshalPlain(u)
	return nb, err == nil
}

// numberedEvent is a message_start or message_delta event whose usage had
// a null count, without it, and whether it was one.
func numberedEvent(data []byte) ([]byte, bool) {
	var ev map[string]json.RawMessage
	if json.Unmarshal(data, &ev) != nil {
		return nil, false
	}
	var typ string
	json.Unmarshal(ev["type"], &typ)
	switch typ {
	case "message_start":
		msg, ok := numberedReply(ev["message"])
		if !ok {
			return nil, false
		}
		ev["message"] = msg
	case "message_delta":
		u, ok := numberedUsage(ev["usage"], true)
		if !ok {
			return nil, false
		}
		ev["usage"] = u
	default:
		return nil, false
	}
	nb, err := marshalPlain(ev)
	return nb, err == nil
}

// numberedReply is a whole Messages reply, or a message_start's message,
// whose usage had a null count, with 0 for it, and whether it was one.
func numberedReply(b []byte) ([]byte, bool) {
	if !hasNullCount(b) {
		return nil, false
	}
	var reply map[string]json.RawMessage
	if json.Unmarshal(b, &reply) != nil {
		return nil, false
	}
	u, ok := numberedUsage(reply["usage"], false)
	if !ok {
		return nil, false
	}
	reply["usage"] = u
	nb, err := marshalPlain(reply)
	return nb, err == nil
}
