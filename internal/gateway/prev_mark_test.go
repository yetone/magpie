package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// sentWhole keeps the turn a client makes of its whole conversation, as
// previousResponse does, and gives it back.
func sentWhole(s *prevStore, scope, id string, conv []json.RawMessage, out string) *prevTurn {
	k := s.kept(scope, nil, conv)
	t := &prevTurn{key: prevKey{scope, id}, items: k.items, own: k.own, chunks: k.chunks, ends: k.ends, asked: k.mark, mark: k.mark}
	t.add([]json.RawMessage{json.RawMessage(out)})
	s.put(t)
	return t
}

func userItem(text string) json.RawMessage {
	return json.RawMessage(`{"type":"message","role":"user","content":"` + text + `"}`)
}

// TestConversationsTakingTurnsShareKeptBytes: however many conversations
// one key has going, each shares its own last turn's history. Held against
// the newest four turns alone, every one of twelve was copied whole again
// at each turn.
func TestConversationsTakingTurnsShareKeptBytes(t *testing.T) {
	const convs, rounds = 12, 6
	s := newPrevStore(prevCap, prevTTL)
	held := map[int][]json.RawMessage{}
	for c := range convs {
		held[c] = []json.RawMessage{userItem("the same beginning"), userItem(fmt.Sprint(c, strings.Repeat(" long question", 4000)))}
	}
	last := map[int]*prevTurn{}
	for r := range rounds {
		for c := range convs {
			// every other conversation's client says the reply again in
			// its own words, without the id it came with
			said := fmt.Sprintf(`{"type":"message","id":"msg_%d_%d","role":"assistant","content":"part %d"}`, c, r, r)
			k := sentWhole(s, "key:a", fmt.Sprintf("resp_%d_%d", c, r), held[c], said)
			if was := last[c]; was != nil {
				if unsafe.SliceData(k.items[1]) != unsafe.SliceData(was.items[1]) {
					t.Fatalf("round %d: conversation %d's history is copied again", r, c)
				}
				if k.own > 600 {
					t.Fatalf("round %d: conversation %d's turn took %d bytes of its own", r, c, k.own)
				}
			}
			last[c] = k
			if c%2 == 1 {
				said = strings.Replace(said, fmt.Sprintf(`"id":"msg_%d_%d",`, c, r), "", 1)
			}
			held[c] = append(held[c], json.RawMessage(said), userItem(fmt.Sprint("and part ", r+1)))
		}
	}
	first := 0
	for c := range convs {
		first += len(held[c][1])
	}
	if s.size > first+convs*rounds*600 {
		t.Fatalf("%d bytes held for %d of history", s.size, first)
	}
}

// TestKeptTurnFurthestInIsFound: a conversation taken up again from an
// earlier turn shares that turn's history, and another key's never.
func TestKeptTurnFurthestInIsFound(t *testing.T) {
	s := newPrevStore(prevCap, prevTTL)
	conv := []json.RawMessage{userItem("one")}
	var turns []*prevTurn
	for i := range 8 {
		out := fmt.Sprintf(`{"type":"message","role":"assistant","content":"answer %d"}`, i)
		turns = append(turns, sentWhole(s, "key:a", fmt.Sprint("resp_", i), conv, out))
		conv = append(conv[:len(conv):len(conv)], json.RawMessage(out), userItem(fmt.Sprint("next ", i)))
	}
	again := append(turns[2].items[:len(turns[2].items):len(turns[2].items)], userItem("another way"))
	k := s.kept("key:a", nil, again)
	if k.own != len(again[len(again)-1]) {
		t.Fatalf("%d bytes copied, want the new item's %d", k.own, len(again[len(again)-1]))
	}
	total := 0
	for _, it := range again {
		total += len(it)
	}
	if k := s.kept("key:b", nil, again); k.own != total {
		t.Fatalf("another key's conversation took %d bytes of its own, want all %d", k.own, total)
	}
	// a turn that names the one before it is found by one that doesn't
	named := s.kept("key:a", turns[7], []json.RawMessage{userItem("named")})
	n := &prevTurn{key: prevKey{"key:a", "resp_named"}, items: named.items, own: named.own, chunks: named.chunks, ends: named.ends, asked: named.mark, mark: named.mark}
	s.put(n)
	for i := range 6 {
		sentWhole(s, "key:a", fmt.Sprint("other_", i), []json.RawMessage{userItem(fmt.Sprint("other ", i))}, `{"content":"x"}`)
	}
	if k := s.kept("key:a", nil, append(n.items[:len(n.items):len(n.items)], userItem("whole"))); k.own != len(userItem("whole")) {
		t.Fatalf("after a named turn %d bytes were copied", k.own)
	}
}

// TestMarksGoWithTheirTurns: nothing is found by a turn no longer kept, and
// of two turns of one conversation the one still kept is.
func TestMarksGoWithTheirTurns(t *testing.T) {
	s := newPrevStore(prevCap, prevTTL)
	conv := []json.RawMessage{userItem("asked twice")}
	a := sentWhole(s, "key:a", "resp_a", conv, `{"content":"one"}`)
	b := sentWhole(s, "key:a", "resp_b", conv, `{"content":"two"}`)
	s.mu.Lock()
	s.drop(s.m[a.key])
	s.mu.Unlock()
	if got := s.marks[b.asked]; got != b {
		t.Fatalf("the question finds %v, want the turn still kept", got)
	}
	s.mu.Lock()
	s.drop(s.m[b.key])
	s.mu.Unlock()
	if len(s.marks) != 0 {
		t.Fatalf("%d marks with nothing kept", len(s.marks))
	}
}

// TestKeptTurnsGoWithoutARequest: what outlives its time goes though no
// request comes after it, and what doesn't stays to be looked at again.
func TestKeptTurnsGoWithoutARequest(t *testing.T) {
	s := newPrevStore(prevCap, time.Hour)
	now := time.Now()
	s.now = func() time.Time { return now }
	old := sentWhole(s, "key:a", "resp_old", []json.RawMessage{userItem("old")}, `{"content":"one"}`)
	if s.due == nil {
		t.Fatal("nothing will come for the kept turn")
	}
	now = now.Add(40 * time.Minute)
	newer := sentWhole(s, "key:a", "resp_new", []json.RawMessage{userItem("new")}, `{"content":"two"}`)
	// a turn asked for again is not younger for it, only further front
	if _, ok := s.get(old.key); !ok {
		t.Fatal("the old turn is gone before its time")
	}
	now = now.Add(30 * time.Minute)
	s.due.Stop()
	s.sweep()
	if s.m[old.key] != nil || s.m[newer.key] == nil {
		t.Fatalf("old kept %v, newer kept %v", s.m[old.key] != nil, s.m[newer.key] != nil)
	}
	if s.due == nil {
		t.Fatal("nothing will come for the turn left")
	}
	now = now.Add(time.Hour)
	s.due.Stop()
	s.sweep()
	if len(s.m) != 0 || s.size != 0 || s.heads != 0 || s.due != nil {
		t.Fatalf("%d turns, %d bytes, heads %d, another look %v with everything past its time", len(s.m), s.size, s.heads, s.due != nil)
	}
}

// TestTurnHoldingMoreIsTaken: a conversation whose last message was written
// again shares all but that message with the turn it was sent in, and a new
// one the instructions it begins with, as a newer turn holds them.
func TestTurnHoldingMoreIsTaken(t *testing.T) {
	s := newPrevStore(prevCap, prevTTL)
	rules := userItem(strings.Repeat("rules ", 3000))
	a1 := json.RawMessage(`{"content":"answer one"}`)
	file := userItem(strings.Repeat("a file ", 3000))
	sentWhole(s, "key:a", "resp_1", []json.RawMessage{rules}, string(a1))
	sentWhole(s, "key:a", "resp_2", []json.RawMessage{rules, a1, file, userItem("read it")}, `{"content":"read"}`)
	again := userItem("read it slowly")
	if k := s.kept("key:a", nil, []json.RawMessage{rules, a1, file, again}); k.own != len(again) {
		t.Fatalf("%d bytes copied for a message of %d written again", k.own, len(again))
	}
	s = newPrevStore(prevCap, prevTTL)
	sentWhole(s, "key:a", "resp_1", []json.RawMessage{rules, userItem("hello")}, `{"content":"hi"}`)
	hey := userItem("hey")
	if k := s.kept("key:a", nil, []json.RawMessage{rules, hey}); k.own != len(hey) {
		t.Fatalf("a new conversation of the same rules copied %d bytes, want %d", k.own, len(hey))
	}
}

// TestTwoKeysOneConversation: two keys sending the same conversation each
// find their own turn of it.
func TestTwoKeysOneConversation(t *testing.T) {
	s := newPrevStore(prevCap, prevTTL)
	conv := []json.RawMessage{userItem(strings.Repeat("the same ", 3000))}
	for _, scope := range []string{"key:a", "key:b"} {
		sentWhole(s, scope, "resp_"+scope, conv, `{"content":"one"}`)
	}
	for i := range 6 {
		for _, scope := range []string{"key:a", "key:b"} {
			sentWhole(s, scope, fmt.Sprint("other_", scope, i), []json.RawMessage{userItem(fmt.Sprint("other ", i))}, `{"content":"x"}`)
		}
	}
	next := userItem("go on")
	for _, scope := range []string{"key:a", "key:b"} {
		if k := s.kept(scope, nil, append(conv[:1:1], json.RawMessage(`{"content":"one"}`), next)); k.own != len(next) {
			t.Fatalf("%s copied %d bytes, want %d", scope, k.own, len(next))
		}
	}
}

// TestRepliesSentAgainWithoutTheirID: clients that send the reply back in
// their own words (no id) share what they asked, six of them at once.
func TestRepliesSentAgainWithoutTheirID(t *testing.T) {
	old := prevResponses
	prevResponses = newPrevStore(prevCap, prevTTL)
	t.Cleanup(func() { prevResponses = old })
	const convs = 6
	ask := func(c int) string { return string(userItem(fmt.Sprint(c, strings.Repeat(" long", 4000)))) }
	var first []*prevTurn
	for c := range convs {
		first = append(first, keepTurn(t, `{"model":"m","input":[`+ask(c)+`]}`, fmt.Sprint("resp_a", c), `{"type":"message","id":"msg_1","role":"assistant","content":"yes"}`))
	}
	for c := range convs {
		k := keepTurn(t, `{"model":"m","input":[`+ask(c)+`,{"role":"assistant","content":"yes"},`+string(userItem("and?"))+`]}`, fmt.Sprint("resp_b", c), `{"type":"message","id":"msg_2","role":"assistant","content":"no"}`)
		if unsafe.SliceData(k.items[0]) != unsafe.SliceData(first[c].items[0]) {
			t.Fatalf("conversation %d's question is copied again", c)
		}
	}
}
