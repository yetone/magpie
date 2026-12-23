package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"
)

// A call's id is its own in the conversation. An agent pairs a call with
// its result by it: Claude Code drops a tool_use whose id it has seen
// (#4910), and Infinitary refuses a reply two of whose calls share one, or
// whose call has the id of an earlier turn's (#11235, jinpwng). An upstream
// may number its calls by their place in the reply, or give a batch one id.
// Relayed Messages have theirs salted (tool_use_ids.go); a translated
// reply's such a call goes out under an id magpie makes. The agent sends it
// back on the call and on its result, and the upstream reads it there: two
// calls, each with its own answer. An id not said before goes as it came.

// distinctIDEncoder hands its encoder a reply each of whose calls has an id of
// its own.
type distinctIDEncoder struct {
	streamEncoder
	msgs []Message // what the agent holds
	said []string  // this reply's own ids, so far
}

func (e *distinctIDEncoder) event(ev Event) {
	if ev.Kind == KToolStart {
		ev.ID = distinctCallID(ev.ID, e.said, e.msgs)
		e.said = append(e.said, ev.ID)
	}
	e.streamEncoder.event(ev)
}

// distinctIDResult is a whole reply each of whose calls has an id of its own.
func distinctIDResult(res Result, msgs []Message) Result {
	var said []string
	var parts []Part // res's, copied once one changes
	for i, p := range res.Parts {
		if p.Kind != ToolCall {
			continue
		}
		id := distinctCallID(p.ID, said, msgs)
		if said = append(said, id); id == p.ID {
			continue
		}
		if parts == nil {
			parts = append(parts, res.Parts...)
		}
		parts[i].ID = id
	}
	if parts != nil {
		res.Parts = parts
	}
	return res
}

// distinctMark is what a new id has between the one the upstream gave and
// distinctLen hex digits of its own: the reasoning kept by a call's id
// (reasoning_recall.go) is found again by the part before it.
const (
	distinctMark = "__dk_"
	distinctLen  = 8
)

// distinctCallID is id, or a new one when said or a call of msgs has it. An
// empty one is the encoder's to make. One that carries a Gemini signature
// stays: magpie made it, and the signature has to come back on it. The key
// of the reasoning before a call (reasonedID) stays at the end of a new id:
// it comes off as the request is read, which is when two calls would have
// one id again.
func distinctCallID(id string, said []string, msgs []Message) string {
	own := reasonlessID(id)
	if own == "" || callSignature(own) != "" {
		return id
	}
	if !slices.ContainsFunc(said, func(s string) bool { return reasonlessID(s) == own }) && !callHeld(own, msgs) {
		return id
	}
	n := make([]byte, distinctLen/2)
	rand.Read(n)
	made := firstCallID(own) + distinctMark + hex.EncodeToString(n)
	if len(made) > 64 { // the most a Responses upstream takes
		made = "call_" + newID()
	}
	return made + id[len(own):]
}

// callHeld reports whether a call of msgs has the id.
func callHeld(id string, msgs []Message) bool {
	for _, m := range msgs {
		for i := range m.Parts {
			if p := &m.Parts[i]; p.Kind == ToolCall && reasonlessID(p.ID) == id {
				return true
			}
		}
	}
	return false
}

// firstCallID is the id the upstream gave a call distinctCallID gave a new
// one; any other id comes back as it is.
func firstCallID(id string) string {
	at := len(id) - distinctLen - len(distinctMark)
	if at < 1 || id[at:at+len(distinctMark)] != distinctMark {
		return id
	}
	for _, c := range id[at+len(distinctMark):] {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return id
		}
	}
	return id[:at]
}
