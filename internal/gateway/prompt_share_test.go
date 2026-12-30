package gateway

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/textkeep"
)

// conversation is a request body of a conversation n turns long, each turn
// size bytes: the next request is this one with a turn more.
func grownConversation(n, size int) []byte {
	var b bytes.Buffer
	b.WriteString(`{"system":"you help","messages":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"role":"user","content":"turn %d %s"}`, i, bytes.Repeat([]byte{'a' + byte(i%26)}, size))
	}
	b.WriteString(`]}`)
	return b.Bytes()
}

// A conversation's requests share what they have alike, and each reads
// back as it was sent.
func TestKeptBodiesShareAConversation(t *testing.T) {
	var tr trace
	var sent [][]byte
	for id := int64(1); id <= 40; id++ {
		body := grownConversation(int(id)+2, 16<<10)
		sent = append(sent, bytes.Clone(body))
		tr.keepBody(id, provider.Anthropic, body, false)
	}
	var all, last textkeep.Tally
	for _, b := range tr.bodies {
		all.Add(b.text)
	}
	last.Add(tr.bodies[len(tr.bodies)-1].text)
	if n := len(tr.bodies); n != promptBodies {
		t.Fatalf("%d bodies kept, want %d", n, promptBodies)
	}
	// the last one has every whole block of the ones before it
	if all.Blocks() != last.Blocks() {
		t.Fatalf("ten requests of a conversation keep %d blocks, its last one %d", all.Blocks(), last.Blocks())
	}
	for id := int64(1); id <= 40; id++ {
		kb, done, ok := tr.keptBodyOf(id)
		done()
		if ok != (id > 40-promptBodies) {
			t.Fatalf("body %d kept %v", id, ok)
		}
		if ok && !bytes.Equal(kb.body, sent[id-1]) {
			t.Fatalf("body %d reads back changed", id)
		}
	}
}

// Bodies that share a little or nothing read back as they were sent:
// another conversation, a small body, and one that starts as a much longer
// one did (a summary).
func TestKeptBodiesUnlikeEachOther(t *testing.T) {
	var tr trace
	long := grownConversation(40, 16<<10)
	tr.keepBody(1, provider.Anthropic, long, false)
	cases := map[int64][]byte{
		2: grownConversation(3, 16<<10),                                                            // starts as 1 does, a small part of it
		3: bytes.ReplaceAll(grownConversation(41, 16<<10), []byte("you help"), []byte("you test")), // differs early
		4: []byte(`{"system":"you help","messages":[]}`),
	}
	for id := int64(2); id <= 4; id++ {
		tr.keepBody(id, provider.Anthropic, cases[id], false)
	}
	for id, want := range cases {
		if kb, done, ok := tr.keptBodyOf(id); !ok || !bytes.Equal(kb.body, want) {
			t.Fatalf("body %d: %v", id, ok)
		} else {
			done()
		}
	}
}

// A plain body masked on its read is kept masked, and a body sharing its
// start still reads back as it was sent.
func TestKeptBodyMaskedBesideSharers(t *testing.T) {
	var tr trace
	a, b := grownConversation(10, 16<<10), grownConversation(11, 16<<10)
	wantB := bytes.Clone(b)
	tr.keepBody(1, provider.Anthropic, a, true)
	tr.keepBody(2, provider.Anthropic, b, true)
	masked := bytes.ToUpper(a)
	tr.maskedBody(1, masked)
	kb, done, _ := tr.keptBodyOf(1)
	done()
	if kb.plain || !bytes.Equal(kb.body, masked) {
		t.Fatal("masked body not kept")
	}
	kb, done, _ = tr.keptBodyOf(2)
	done()
	if !kb.plain || !bytes.Equal(kb.body, wantB) {
		t.Fatal("sharer changed")
	}
}
