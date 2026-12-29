package gateway

import (
	"fmt"
	"sync/atomic"
)

// A reply translated as it streams is kept too: what it has said, for a cut
// one to go on from (continuation), and the texts and calls its closing
// events say again whole. A vendor that never stops is given up on at these.
var (
	// wordsMost is the most text, reasoning and arguments one reply has:
	// far over the output limit of any model.
	wordsMost int64 = 64 << 20
	// streamMost is the longest stream one is read of. Most of a stream is
	// each event's own JSON, some hundred bytes a token.
	streamMost int64 = 1 << 30
)

// relayMost is the longest stream handed on as it comes: some of the filters
// it passes hold a call until its end. One translated is given up on first,
// between two of its events (replyKept).
func relayMost() int64 { return streamMost + streamMost/4 }

func errStreamTooLong() error {
	return tooLongError(fmt.Sprintf("the provider's stream is over %d MB, more "+tooLongToHold, streamMost>>20))
}

func errWordsTooLong() error {
	return tooLongError(fmt.Sprintf("the provider's reply has over %d MB of text, more "+tooLongToHold, wordsMost>>20))
}

// blockKept is what a call or another block takes kept, its words apart.
const blockKept = 256

// replyKept counts what is kept of one reply, over all of its tries and
// rounds.
type replyKept struct{ words, all, read atomic.Int64 }

// of is dec, ending with a tooLongError once the reply is longer than
// magpie holds: over wordsMost of words, over wholeMost with its pictures
// and searches, or over streamMost as it came.
func (k *replyKept) of(dec func(string, func(Event)) error) func(string, func(Event)) error {
	return func(data string, emit func(Event)) error {
		if k.read.Add(int64(len(data))) > streamMost {
			return errStreamTooLong()
		}
		if err := dec(data, func(ev Event) {
			k.add(ev)
			emit(ev)
		}); err != nil {
			return err
		}
		if k.words.Load() > wordsMost {
			return errWordsTooLong()
		}
		if k.all.Load() > wholeMost {
			return errWholeTooLong
		}
		return nil
	}
}

func (k *replyKept) add(ev Event) {
	n := len(ev.Text) + len(ev.ID) + len(ev.Name)
	switch ev.Kind {
	case KText, KThink, KToolArgs:
		k.words.Add(int64(n))
	case KUsage, KAlive:
		return // counts, kept once each (keepEnd), and nothing said
	default:
		n += blockKept
		for _, h := range ev.Hits {
			n += blockKept + len(h.Title) + len(h.URL) + len(h.Cited)
		}
	}
	k.all.Add(int64(n))
}
