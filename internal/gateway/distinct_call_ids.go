package gateway

import (
	"crypto/rand"
	"encoding/hex"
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
	ids replyCallIDs
}

func (e *distinctIDEncoder) event(ev Event) {
	if ev.Kind == KToolStart {
		ev.ID = e.ids.distinct(ev.ID)
	}
	e.streamEncoder.event(ev)
}

// distinctIDResult is a whole reply each of whose calls has an id of its own.
func distinctIDResult(res Result, msgs []Message) Result {
	ids := replyCallIDs{msgs: msgs}
	var parts []Part // res's, copied once one changes
	for i, p := range res.Parts {
		if p.Kind != ToolCall {
			continue
		}
		id := ids.distinct(p.ID)
		if id == p.ID {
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

// replyCallIDs is the ids a reply's calls can't have: those of the calls the
// agent sent with the request, and of the reply's own so far.
type replyCallIDs struct {
	msgs []Message
	// said and held are the reply's ids and msgs', without their reason
	// keys; held is made once scanFew calls have looked through msgs, or
	// when msgs is let go (letTurns)
	said, held map[string]struct{}
	looked     int
}

// distinct is id, or a new one when a call has it already, as the reply's
// next. An empty one is the encoder's to make. One that carries a Gemini
// signature stays: magpie made it, and the signature has to come back on
// it. The key of the reasoning before a call (reasonedID) stays at the end
// of a new id: it comes off as the request is read, which is when two calls
// would have one id again.
func (r *replyCallIDs) distinct(id string) string {
	if own := reasonlessID(id); own != "" && callSignature(own) == "" && r.has(own) {
		id = anotherCallID(own) + id[len(own):]
	}
	r.say(id)
	return id
}

// say notes a call's id as one the reply gave.
func (r *replyCallIDs) say(id string) {
	if r.said == nil {
		r.said = map[string]struct{}{}
	}
	r.said[reasonlessID(id)] = struct{}{}
}

func (r *replyCallIDs) has(own string) bool {
	if _, ok := r.said[own]; ok {
		return true
	}
	if r.held == nil {
		if r.looked++; r.looked <= scanFew {
			return callHeld(own, r.msgs)
		}
		r.hold()
	}
	_, ok := r.held[own]
	return ok
}

// hold makes held, which answers for msgs from then on.
func (r *replyCallIDs) hold() {
	r.held = map[string]struct{}{}
	for _, m := range r.msgs {
		for i := range m.Parts {
			if p := &m.Parts[i]; p.Kind == ToolCall {
				r.held[reasonlessID(p.ID)] = struct{}{}
			}
		}
	}
}

// letTurns lets go of the conversation: its calls' ids are all that is kept
// of it.
func (r *replyCallIDs) letTurns() {
	if r.held == nil {
		r.hold()
	}
	r.msgs = nil
}

// anotherCallID is a new id for a call whose own another call has.
func anotherCallID(own string) string {
	n := make([]byte, distinctLen/2)
	rand.Read(n)
	made := firstCallID(own) + distinctMark + hex.EncodeToString(n)
	if len(made) > 64 { // the most a Responses upstream takes
		made = "call_" + newID()
	}
	return made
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

// firstCallID is the id the upstream gave a call replyCallIDs gave a new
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
