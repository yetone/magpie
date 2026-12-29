package gateway

import (
	"encoding/json"
	"strings"
)

// A request names some things by a few bytes that magpie writes out whole
// for the upstream: the thought signature and the sealed reasoning a
// call's id refers to (signedID, reasonedID), the reasoning remembered for
// a call (reasoningRecall, withCopilotOpaque), a picture's description
// (seenBody). An agent sends each back once, on the call it came with. A
// request that names one in every call has it written as many times: 20 KB
// of calls sharing the key of a 64 KB signature were 12.8 MB on the wire,
// and a signature may be a megabyte.

// copiesMost is how much a request has written again, in bytes, of the
// things it names by a key: the first of each is always written, and what
// repeats goes without once this is used up.
const copiesMost = 1 << 20

// copies is what one request has had written of the things it names by a
// key, a string or what it was found to name. Its zero value is ready.
type copies struct {
	said  map[any]struct{}
	again int
}

// take is whether what key names, size bytes long, is to be written here,
// and counts it when it is.
func (c *copies) take(key any, size int) bool {
	if _, ok := c.said[key]; !ok {
		if c.said == nil {
			c.said = map[any]struct{}{}
		}
		c.said[key] = struct{}{}
		return true
	}
	if c.again+size > copiesMost {
		return false
	}
	c.again += size
	return true
}

// keptReads is what the ids of one request refer to: each kept signature
// and each call's reasoning is read once, however many ids name it, and
// its copies are counted. Its zero value is ready, and a nil one reads the
// file at each id.
type keptReads struct {
	sigs   map[string]string
	seals  map[string]struct{}
	copies copies
}

// signature is keptSignature(key), read once.
func (k *keptReads) signature(key string) string {
	if k == nil {
		return keptSignature(key)
	}
	sig, ok := k.sigs[key]
	if !ok {
		sig = keptSignature(key)
		if k.sigs == nil {
			k.sigs = map[string]string{}
		}
		k.sigs[key] = sig
	}
	return sig
}

// call splits a call's id as unsignedID does, for its signature to be
// written on it: signed is whether the id carried one, and sig is "" too
// when the request has had its copies of that one (copiesMost). One the id
// carries whole is as long as the id, and isn't counted.
func (k *keptReads) call(id string) (own, sig string, signed bool) {
	own, sig = unsignedBy(id, k)
	if sig == "" {
		return id, "", false
	}
	if key, kept := strings.CutPrefix(id[len(own)+len(sigMark):], sigKept); kept && !k.copies.take(key, len(sig)) {
		sig = ""
	}
	return own, sig, true
}

// reasoning splits an id as unreasonedID does, with the items its key
// refers to the first time an id of the request has it: the same sealed
// item said twice is one too many for the API that sealed it.
func (k *keptReads) reasoning(id string) (string, []json.RawMessage) {
	own := reasonlessID(id)
	if own == id {
		return id, nil
	}
	key := id[len(own)+len(reasonTail):]
	if _, ok := k.seals[key]; ok {
		return own, nil
	}
	if k.seals == nil {
		k.seals = map[string]struct{}{}
	}
	k.seals[key] = struct{}{}
	return unreasonedID(id)
}

// openCalls is the ids of one function's calls with no result yet, in the
// order they were made. A result takes its call's out without a look
// through the rest.
type openCalls struct {
	ids  []string
	open map[string]int // how many of ids each id is, not answered yet
	done map[string]int // and answered: left in ids until they are first
}

func (o *openCalls) call(id string) {
	if o.open == nil {
		o.open, o.done = map[string]int{}, map[string]int{}
	}
	o.ids = append(o.ids, id)
	o.open[id]++
}

// first is the id of the first call with no result, "" when all have one.
func (o *openCalls) first() string {
	for len(o.ids) > 0 {
		id := o.ids[0]
		if o.done[id] == 0 {
			return id
		}
		o.done[id]--
		o.ids = o.ids[1:]
	}
	return ""
}

func (o *openCalls) answer(id string) {
	if n := o.open[id]; n > 0 {
		o.done[id] += n
		delete(o.open, id)
	}
}
