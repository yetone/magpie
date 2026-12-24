package gateway

import (
	"slices"
	"strings"
	"sync/atomic"
)

// talkKnown is what the steps that go over a whole conversation, only to
// find on almost every request that nothing in it is theirs to change, know
// of its first part (bodyPast). A turn adds a message or two to a thousand,
// and each of them read the thousand again: whether every call has its
// result, which ids the client holds, whether a reasoning item lacks its
// text. Each says of that part how many of its elements it has gone over,
// and a later request of the conversation is read from there on.
//
// A count is only said of elements that come out the same whatever follows
// them: a call is among them with its result or not at all.
type talkKnown struct {
	paired atomic.Int32 // messagesPairedFast
	mended atomic.Int32 // mendToolItems
	texted atomic.Int32 // withReasoningText, where it isn't required
	ids    atomic.Pointer[idsKnown]
}

// idsKnown is the tool_use ids of a conversation's first n messages.
type idsKnown struct {
	n   int
	ids heldIDs
}

// idsMost bounds the ids kept of a conversation past its request.
const idsMost = 64 << 10

// from is all that is known of the part this one goes on from.
func (k *talkKnown) from(was *talkKnown) {
	k.paired.Store(was.paired.Load())
	k.mended.Store(was.mended.Load())
	k.texted.Store(was.texted.Load())
	k.ids.Store(was.ids.Load())
}

// knownTalk is a held body's conversation as such a step reads it: the list,
// its elements, and what is known of the first ones.
type knownTalk struct {
	list  []byte
	ends  talkEnds
	first int // how many elements known is of
	known *talkKnown
}

// knownTalkOf is the conversation list is; ok is false when nothing can be
// known of it.
func knownTalkOf(list []byte) (t knownTalk, ok bool) {
	talk, ok := talkOf(list)
	if !ok || talk.past == nil {
		return t, false
	}
	return knownTalk{list, talk.all(), len(talk.past.ends), &talk.past.known}, true
}

// knownTalkIn is knownTalkOf of body's member key.
func knownTalkIn(body []byte, key string) (t knownTalk, ok bool) {
	if len(body) < validMemoMin {
		return t, false
	}
	if _, held := heldLongOf(body); !held {
		return t, false
	}
	list, found, ok := topMember(body, key)
	if !ok || !found {
		return t, false
	}
	return knownTalkOf(list)
}

// from is how many elements a step passes over that has said count. A step
// that stopped at one it has to change reads the conversation from its start
// as well, so it goes on only from the second half of it.
func (t knownTalk) from(count *atomic.Int32) int { return t.enough(int(count.Load())) }

func (t knownTalk) enough(n int) int {
	if n < t.ends.len()/2 {
		return 0
	}
	return n
}

// after calls f with the elements from the n'th on, until it returns false.
func (t knownTalk) after(n int, f func(el []byte) bool) { t.ends.each(t.list, n, f) }

// goneOver raises count to n, one of the known elements, unless a request
// beside this one has said more.
func (t knownTalk) goneOver(count *atomic.Int32, n int) {
	for {
		was := count.Load()
		if int(was) >= n || count.CompareAndSwap(was, int32(n)) {
			return
		}
	}
}

// itemsPair says that mendToolItems has nothing to do on the input t is,
// read on from the items it had nothing to do on before.
func (t knownTalk) itemsPair() bool {
	from := t.from(&t.known.mended)
	if from == 0 {
		return false
	}
	items := make([]toolItem, 0, t.ends.len()-from)
	t.after(from, func(el []byte) bool {
		items = append(items, toolItem{})
		items[len(items)-1].read(el)
		return true
	})
	closed, all := itemsClosed(items, t.first-from)
	t.goneOver(&t.known.mended, from+closed)
	return all
}

// itemsRead is told all the items of t, when nothing had to be done on them.
func (t knownTalk) itemsRead(items []toolItem) {
	closed, _ := itemsClosed(items, t.first)
	t.goneOver(&t.known.mended, closed)
}

// itemsClosed is how many of the first most of items mendToolItems has
// nothing to do on whatever follows them, and whether it has nothing to do
// on any. It is said of fewer than it could be: of calls that are answered,
// each by a result of its kind, with nothing between a call and its result
// but the model's other calls and its reasoning before the first result
// came.
func itemsClosed(items []toolItem, most int) (closed int, all bool) {
	// the calls whose result is still ahead, and whether pairToolItems
	// asks one for it
	open := map[string]bool{}
	answering := false
	for i := range items {
		it := &items[i]
		if it.joinBad {
			return closed, false
		}
		result := it.Type == "function_call_output" || it.Type == "custom_tool_call_output"
		switch {
		case it.CallID == "":
			if result || len(open) > 0 && (answering || it.Type != "reasoning" && !strings.HasSuffix(it.Type, "_call")) {
				return closed, false
			}
		case strings.HasSuffix(it.Type, "_output"):
			asks, called := open[it.CallID]
			if asks && !result {
				return closed, false
			}
			if called {
				delete(open, it.CallID)
				answering = true
			}
		default:
			open[it.CallID] = open[it.CallID] || it.Type == "function_call" || it.Type == "custom_tool_call"
		}
		if len(open) == 0 {
			if answering = false; i < most {
				closed = i + 1
			}
		}
	}
	return closed, len(open) == 0
}

// textGiven says that withReasoningText has no text to give in the input t
// is, read on from the items it had none for before.
func (t knownTalk) textGiven() bool {
	from := t.from(&t.known.texted)
	if from == 0 {
		return false
	}
	none := true
	t.after(from, func(el []byte) bool {
		_, _, given := withItemText(el, false)
		none = !given
		return none
	})
	if none {
		t.goneOver(&t.known.texted, t.first)
	}
	return none
}

// idsOf is the ids message, given a message of t, adds to seen: those known
// of the first messages, and what the rest have.
func (t knownTalk) idsOf(seen **heldIDs, message func(el []byte) bool) *heldIDs {
	at := 0
	if was := t.known.ids.Load(); was != nil && t.enough(was.n) > 0 {
		if at = was.n; len(was.ids.ends) > 0 {
			// another request goes on from the same ones: what this one
			// adds goes into slices of its own
			*seen = &heldIDs{slices.Clip(was.ids.b), slices.Clip(was.ids.ends)}
		}
	}
	from := at
	t.after(from, func(el []byte) bool {
		if at == t.first && at > from {
			t.keepIDs(*seen)
		}
		at++
		return message(el)
	})
	return *seen
}

// keepIDs keeps the ids of t's first messages, unless they are too many.
func (t knownTalk) keepIDs(seen *heldIDs) {
	now := &idsKnown{n: t.first}
	if seen != nil {
		if now.ids = *seen; len(now.ids.b)+8*len(now.ids.ends) > idsMost {
			return
		}
	}
	t.known.ids.Store(now)
}
