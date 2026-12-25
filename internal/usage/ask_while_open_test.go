package usage

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

// A session file's chunk is unpacked once for what is asked of it before
// the pairing: its rows before the cut, its calls' ids, its hints and its
// message keys, the answers those each unpacked it for (#2278).
func TestLocalChunkAskedWhileOpen(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	cut := now.Add(-48 * time.Hour)
	// two recent chunks, one before what the message keys are read of
	// (settledBefore) and one unnamed, of which nothing can be kept
	made := func() []*rowChunk {
		var set []*rowChunk
		for k := range 4 {
			at := now
			if k == 2 {
				at = settledBefore(now).Add(-time.Hour)
			}
			c := &rowChunk{}
			for i := range 30 {
				r := Record{Time: at.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "relay", Session: fmt.Sprint("s", k, i/10), Input: i % 5, Output: k,
					RequestID: fmt.Sprint("req-", k, i), ResponseID: fmt.Sprint("resp-", k, i), Status: 200}
				msg := ""
				if i%2 == 0 {
					msg = fmt.Sprint("msg-", k, i)
				}
				c.add(Row{Record: r, Source: "log"}, msg, int64(i), false)
			}
			if k < 3 {
				c.serial = nextChunkSerial()
			}
			set = append(set, c)
		}
		return set
	}
	var ids, keys int
	foldHashing = func(*rowChunk) { ids++ }
	msgKeysOpening = func(*rowChunk) { keys++ }
	t.Cleanup(func() { foldHashing, msgKeysOpening = nil, nil })
	kept := func(c *rowChunk) (*chunkHints, *chunkMsgKeys) {
		matchHints.Lock()
		defer matchHints.Unlock()
		msgKeys.Lock()
		defer msgKeys.Unlock()
		return matchHints.by[c.serial], msgKeys.by[c.serial]
	}

	gateways, others, locals := made(), made(), made()
	heatBefore(cut, [3][]*rowChunk{gateways, locals, others})
	if ids != 3 || keys != 2 {
		t.Fatalf("asked %d chunks for their ids and %d for their message keys; want 3 and 2", ids, keys)
	}
	for i, c := range gateways[:3] {
		g, gk := kept(c)
		o, ok := kept(others[i])
		if g != nil || gk != nil || o != nil || ok != nil {
			t.Fatalf("chunk %d of a set the pairing asks nothing of has its answers kept", i)
		}
	}

	// the pairing asks again and unpacks the unnamed chunk alone
	ids, keys = 0, 0
	rows := lentRows()
	defer rows.release()
	calls, hints, words := chunkIDs(locals, &rows, true), hintsOf(locals, &rows), msgKeysOf(locals)
	if ids != 1 || keys != 1 {
		t.Fatalf("the pairing asked %d chunks for their ids and %d for their message keys; want the unnamed one alone", ids, keys)
	}
	for i, c := range locals[:3] {
		h, k := kept(c)
		if h == nil || h != hints[i] || k != words[i] || (k == nil) != (i == 2) {
			t.Fatalf("chunk %d: its hints or message keys were made again", i)
		}
	}

	// and what was kept is what each makes of the rows on its own
	fresh := made()
	freshCalls, freshHints, freshWords := chunkIDs(fresh, &rows, true), hintsOf(fresh, &rows), msgKeysOf(fresh)
	for i := range fresh {
		if a, b := calls[locals[i]].calls, freshCalls[fresh[i]].calls; len(a) != 30 || !reflect.DeepEqual(a, b) {
			t.Fatalf("chunk %d: ids %v, want %v", i, a, b)
		}
		a, b := *hints[i], *freshHints[i]
		a.turn, b.turn = 0, 0
		if len(a.ids) != 30 || !reflect.DeepEqual(a, b) {
			t.Fatalf("chunk %d: hints %+v, want %+v", i, a, b)
		}
		if i == 2 {
			continue
		}
		if a, b := words[i].keys, freshWords[i].keys; len(a) != 15 || !reflect.DeepEqual(a, b) {
			t.Fatalf("chunk %d: message keys %v, want %v", i, a, b)
		}
	}
}
