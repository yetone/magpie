package usage

import (
	"hash/maphash"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// withMessagePairs is pairs with the calls the gateway and a session file
// both name by one message id: the id of the reply the gateway sent its
// client (the record's ResponseID), which Claude Code writes on each line
// of that reply. Its lines on the gateway's translated path name no
// request id, so such a call was paired only by its session, tokens and
// an end within 2 s of the record's, and the only call of those, and one
// written late, with an error noted on the reply, or beside a subagent's
// same call was counted twice: by the gateway under the model that served
// it and again by its session file under the one it asked for (#9098).
// A pair is kept only when the id is one gateway call's and one session
// file call's; a row of skip, or already in pairs, is left out. pairs
// itself is returned when nothing is added.
func withMessagePairs(gateways, locals []*rowChunk, skip refSet, pairs map[rowRef]rowRef) map[rowRef]rowRef {
	if len(gateways) == 0 || len(locals) == 0 {
		return pairs
	}
	var paired refSet
	if len(pairs) > 0 {
		paired = refSet{}
		for gateway, local := range pairs {
			paired.add(gateway)
			paired.add(local)
		}
	}
	scratch := keptMessagePicks.Swap(nil)
	need := rowsOfAll(gateways)
	if scratch == nil || !scratchFits(scratch.made, need) {
		scratch = &messagePickScratch{}
	}
	scratch.made = max(scratch.made, need)
	defer scratch.release()
	rows := lentRows() // an id is hashed, never kept
	defer rows.release()
	withID := 0
	for _, chunk := range gateways {
		open := rows.of(chunk)
		for i := range open.Rows {
			if open.text(&open.Rows[i], rowResponseID) != 0 {
				withID++
			}
		}
	}
	if withID == 0 {
		return pairs
	}
	scratch.picks = mapFor(scratch.picks, withID)
	picks := scratch.picks
	slab := slices.Grow(scratch.slab, withID)
	defer func() { scratch.slab = slab }()
	for _, chunk := range gateways {
		open := rows.of(chunk)
		for i := range open.Rows {
			p := &open.Rows[i]
			id := open.Strings[open.text(p, rowResponseID)]
			if id == "" {
				continue
			}
			k := messageKey(id)
			at, ok := picks[k]
			if !ok {
				at = int32(len(slab))
				picks[k] = at
				slab = append(slab, messagePick{})
			}
			pk := &slab[at]
			pk.gateways++
			pk.gateway = rowRef{chunk, i}
			pk.gatewayOK = open.servedCall(p) && !paired.has(pk.gateway)
		}
	}
	found := 0
	visit := func(chunk *rowChunk, keys []msgKey) {
		for _, key := range keys {
			at, ok := picks[key.id()]
			if !ok {
				continue
			}
			ref := rowRef{chunk, int(key.at)}
			if skip.has(ref) {
				continue
			}
			pk := &slab[at]
			pk.locals++
			pk.local = ref
			pk.localOK = !paired.has(ref)
			found++
		}
	}
	kept := keptMsgKeys(locals)
	var read []msgKey
	for i, chunk := range locals {
		if kept[i] != nil {
			visit(chunk, kept[i])
			continue
		}
		read = appendMsgKeys(read[:0], rows.of(chunk))
		visit(chunk, read)
	}
	if found == 0 {
		return pairs
	}
	var out map[rowRef]rowRef
	for i := range slab {
		pk := &slab[i]
		if pk.gateways != 1 || pk.locals != 1 || !pk.gatewayOK || !pk.localOK {
			continue
		}
		if out == nil {
			out = make(map[rowRef]rowRef, len(pairs)+found)
			for gateway, local := range pairs {
				out[gateway] = local
			}
		}
		out[pk.gateway] = pk.local
	}
	if out == nil {
		return pairs
	}
	return out
}

// messageKey is id's key as msgKey.id has a session file's message id
func messageKey(id string) [2]uint64 {
	return msgKey{maphash.String(msgSeeds[0], id), uint32(maphash.String(msgSeeds[1], id)), 0}.id()
}

// servedCall is whether p, a row of c, is a call the gateway served and
// logged itself: not IsRejected and not SourceReported, read from p's
// strings alone, as codexGatewayCall judges a Codex call.
func (c *rowChunk) servedCall(p *packedRow) bool {
	if p.Flags&4 != 0 || c.text(p, 1) == 0 && p.Status >= 400 {
		return false
	}
	return c.Strings[c.text(p, 16)] != SourceReported
}

// keptMsgKeys are the message keys msgKeysOf keeps of chunks, nil for a
// chunk it keeps none of, looked up without counting a turn of its: the
// page's pairing asked msgKeysOf for them a moment before (visibleLocal).
func keptMsgKeys(chunks []*rowChunk) [][]msgKey {
	out := make([][]msgKey, len(chunks))
	msgKeys.Lock()
	defer msgKeys.Unlock()
	for i, c := range chunks {
		if k := msgKeys.by[c.serial]; c.serial != 0 && k != nil {
			out[i] = k.keys
		}
	}
	return out
}

// messagePick is what withMessagePairs knows of one message id
type messagePick struct {
	gateways, locals   int
	gateway, local     rowRef
	gatewayOK, localOK bool
}

// messagePickScratch is what one withMessagePairs call works in, kept for
// the next as pickScratch is (#2278).
type messagePickScratch struct {
	made  int // the gateway's rows of the largest call it served
	picks map[[2]uint64]int32
	slab  []messagePick
}

var keptMessagePicks atomic.Pointer[messagePickScratch]

// release empties s, so it holds no chunk of this call, and keeps it
// scratchLinger after the last call put it back, as lingerScratch keeps
// the matcher's. Its own timer keeps this file out of the code the log's
// blocks are keyed by (logSource), which lingerScratch is.
func (s *messagePickScratch) release() {
	clear(s.picks)
	clear(s.slab)
	s.slab = s.slab[:0]
	keptMessagePicks.Store(s)
	messagePicksSweep.Lock()
	defer messagePicksSweep.Unlock()
	if messagePicksSweep.t == nil {
		messagePicksSweep.t = time.AfterFunc(scratchLinger, func() { keptMessagePicks.Store(nil) })
		return
	}
	messagePicksSweep.t.Reset(scratchLinger)
}

var messagePicksSweep struct {
	sync.Mutex
	t *time.Timer
}
