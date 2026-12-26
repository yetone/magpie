package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// smallAndBig is Goodwu's group (Discord, #general): the model whose
// allowance should go first, a's, has the smaller context, and agents are
// told the larger one's, b's. Both report a warm cache.
func smallAndBig(t *testing.T, routing, stays string) *Server {
	t.Helper()
	fresh(t)
	no := false
	for id, window := range map[string]int{"a": 20_000, "b": 1_000_000} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"from `+id+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9000,"completion_tokens":9,"prompt_tokens_details":{"cached_tokens":8000}}}`)
		}))
		t.Cleanup(up.Close)
		base := up.URL + "/v1"
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k" + id, Models: []string{"m"}, Chat: base}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, base, []catalog.Model{{ID: "m", Context: window, ImageInput: &no}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: []string{"a/m", "b/m"}, Routing: routing, Affinity: stays, Context: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	return New()
}

// An agent left to work by itself is one turn for hours, so a conversation
// that outgrew the group's first model went to the larger one and stayed
// there however often the agent compacted it: the first model's allowance
// was never used again (Goodwu on Discord). Under Stays: Auto the first
// request after a compaction is routed afresh, within a turn too, and only
// that one: one that merely got shorter, and the rounds after, stay. What
// the user set in Stays holds as it did.
func TestCompactionIsRoutedAfresh(t *testing.T) {
	long := strings.Repeat("the parser deadlocks under load, find out why. ", 4000) // ~40K tokens, past a's window
	summary := func(what string) string {
		return ccUser(strings.Replace(ccSummary, "The parser deadlocks", what, 1))
	}
	round := func(id string) string { return join(ccTool(id), ccResult(id)) }
	for _, c := range []struct {
		name, routing, stays string
		repicked             bool
	}{
		{"smart", "", "", true},
		{"in order", provider.Ordered, "", true},
		{"by pace", provider.Pace, "", true},
		{"stays within a turn", provider.Ordered, provider.AffinityTurn, false},
		{"stays for the session", provider.Ordered, provider.AffinitySession, false},
		{"stays strictly", provider.Ordered, provider.AffinityStrict, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := smallAndBig(t, c.routing, c.stays)
			ask := func(step, want, why, messages string) {
				t.Helper()
				out, r := ccMessages(t, s, "cc-"+c.name, messages)
				if !strings.Contains(out, "from "+want) {
					t.Errorf("%s: answered %q, want from %s (%+v)", step, out, want, r.Affinity)
				}
				if why != "" && (r.Affinity == nil || r.Affinity.Why != why || r.Affinity.Kept) {
					t.Errorf("%s: affinity %+v, want %s", step, r.Affinity, why)
				}
			}
			moved, why := "b", ""
			if c.repicked {
				moved, why = "a", "compaction"
			}
			ask("past a's window", "b", "", ccUser(long))
			ask("the next round", "b", "", join(ccUser(long), round("t1")))
			// its old tool output cleared, no summary: it would fit a again,
			// but nothing says the vendor's cache of it is gone
			ask("shorter", "b", "", join(ccUser("find out why"), round("t1"), round("t2")))
			ask("compacted", moved, why, join(summary("The parser deadlocks"), round("t2")))
			ask("the round after", moved, "", join(summary("The parser deadlocks"), round("t2"), round("t3")))
			ask("grown again", "b", "", join(summary("The parser deadlocks"), ccUser(long), round("t3")))
			ask("shorter, the same summary", "b", "", join(summary("The parser deadlocks"), round("t3"), round("t4")))
			ask("compacted again", moved, why, join(summary("The lexer deadlocks"), round("t5")))
		})
	}
}

// A conversation answered before magpie kept which compaction it goes on
// from isn't moved for what isn't known, and is from the next one on; a
// side question of the session's holds no summary, and doesn't make the
// one the conversation goes on from look new; what is known outlives a
// restart.
func TestCompactionKnownFromTheAnswer(t *testing.T) {
	fresh(t)
	c := candidate{rest: "b", model: "m", p: provider.Provider{ID: "b", Key: "kb"}}
	const key = "group:r|cc-1"
	of := func() stick {
		sticks.Lock()
		defer sticks.Unlock()
		return sticks.m[key]
	}
	answer := func(summed uint64) {
		answeredStanding(key, &c, 1, Usage{Input: 9000}, false, true, time.Now(), summed)
	}
	sticks.Lock()
	sticks.m[key] = stick{rest: "b", who: c.who(), model: "m", turn: 1, at: time.Now()}
	sticks.Unlock()
	if of().resummed(7) {
		t.Error("a conversation from an older file counts as compacted")
	}
	answer(0)
	if of().resummed(7) {
		t.Error("a request without a summary made the older file's known")
	}
	answer(7)
	if st := of(); st.resummed(7) || !st.resummed(8) || st.resummed(0) {
		t.Errorf("after an answer: %+v", st)
	}
	answer(0) // Claude Code's title
	if st := of(); st.resummed(7) || !st.resummed(8) {
		t.Errorf("after a side question: %+v", st)
	}
	st := of()
	b, err := appendSavedStick(nil, &st)
	if err != nil {
		t.Fatal(err)
	}
	var saved savedStick
	if err := json.Unmarshal(b, &saved); err != nil || saved.Summed != 7 {
		t.Errorf("saved as %s: %+v, %v", b, saved, err)
	}
	const other = "group:r|cc-2"
	answeredStanding(other, &c, 1, Usage{Input: 9000}, false, false, time.Now(), 0)
	sticks.Lock()
	first := sticks.m[other]
	sticks.Unlock()
	if !first.resummed(7) {
		t.Errorf("a conversation's first compaction isn't seen: %+v", first)
	}
}

// Which compaction a conversation goes on from is told by its last
// summary, each agent's own, and stays the same as the conversation goes
// on after it.
func TestSummedOf(t *testing.T) {
	said := func(texts ...string) *Request {
		req := &Request{}
		for _, x := range texts {
			req.Messages = append(req.Messages, Message{Role: "user", Parts: []Part{{Kind: Text, Text: x}}})
		}
		return req
	}
	if got := summedOf(said("find out why the parser deadlocks")); got != 0 {
		t.Errorf("no summary: %d", got)
	}
	seen := map[uint64]string{0: "none", notSummed: "none yet"}
	for _, lead := range compactedLeads {
		one := summedOf(said(lead + "\n\nthe parser deadlocks"))
		if was, dup := seen[one]; dup && !strings.HasPrefix(was, lead) {
			t.Errorf("%.40q reads as %s", lead, was)
		}
		seen[one] = lead
		if on := summedOf(said(lead+"\n\nthe parser deadlocks", "go on", "and test it")); on != one {
			t.Errorf("%.40q: gone on, %d, was %d", lead, on, one)
		}
		if two := summedOf(said(lead + "\n\nthe lexer deadlocks")); two == one {
			t.Errorf("%.40q: another summary reads as the same", lead)
		}
		if last := summedOf(said(lead+"\n\nthe lexer deadlocks", lead+"\n\nthe parser deadlocks")); last != one {
			t.Errorf("%.40q: not told by the last one", lead)
		}
	}
}
