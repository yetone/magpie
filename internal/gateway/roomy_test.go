package gateway

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// roomyMember saves a provider id serving model m on s, its window
// window tokens (0: not known).
func roomyMember(t *testing.T, id string, window int, s *scripted) {
	t.Helper()
	up := httptest.NewServer(s)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}
	if window > 0 {
		p.Contexts = map[string]int{"m": window}
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}

// A group's member whose model is known to take less than the request
// isn't asked it (dgqyushen on Discord: OpenCode Zen's free DeepSeek V4.1
// Flash, 200K, first, and a 1M subscription of it second). Asked, the
// free one only refuses it, and a refusal that doesn't say why, for a
// request not far enough past the window to be taken as too long for it
// (tooLongUnsaid's margin), reached the agent as the vendor's error while
// the next member had room. A request it holds still goes to it first.
func TestMemberTooSmallIsNotAsked(t *testing.T) {
	fresh(t)
	// the free member refuses a request past its window the way some
	// vendors do, without saying it is too long
	unsaid := `{"error":{"message":"Invalid request parameters"}}`
	free := &scripted{replies: []reply{{400, "", unsaid}}}
	paid := &scripted{replies: []reply{{200, "", chatOK}}}
	roomyMember(t, "free", 2000, free)
	roomyMember(t, "paid", 10000, paid)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"free/m", "paid/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	past := strings.Repeat("word ", 1760) // about 2200 tokens as estimated
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	r := lastRoute(s)
	if code != 200 || !strings.Contains(body, "hello") || free.n != 0 || paid.n != 1 {
		t.Fatalf("past the free member's window: %d %s (free %d, paid %d)", code, body, free.n, paid.n)
	}
	if len(r.Tries) != 1 || r.Tries[0].ID != "paid" {
		t.Fatalf("tries %+v", r.Tries)
	}
	if slices.ContainsFunc(r.Order, func(w Weighed) bool { return w.Provider == "free" }) {
		t.Fatalf("the free member is still in the order: %+v", r.Order)
	}
	// but the trace keeps it as left out, with the window it lacked, so
	// the Routing page keeps its row and says why (#3749)
	if i := slices.IndexFunc(r.Left, func(w Weighed) bool { return w.Provider == "free" }); i < 0 || r.Left[i].Window != 2000 {
		t.Fatalf("the free member isn't left out with its window: %+v", r.Left)
	}

	// a request it holds goes to it, first
	free.replies = []reply{{200, "", chatOK}}
	free.n, paid.n = 0, 0
	code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || free.n != 1 || paid.n != 0 {
		t.Fatalf("within the window: %d %s (free %d, paid %d)", code, body, free.n, paid.n)
	}
}

// A member left out as too small is the last resort: asked after all
// once every member with room is out of its allowance, for the agent to
// be told to compact (Kai on Discord: both Claude accounts spent until
// the next day, the Claude provider's Fallback a Codex model of 272K),
// but not for a failure of another kind, whose error the agent is told
// as before.
func TestMemberTooSmallIsTheLastResort(t *testing.T) {
	fresh(t)
	free := &scripted{replies: []reply{{200, "", chatOK}}}
	paid := &scripted{replies: []reply{{401, "", `{"error":{"message":"Invalid API key"}}`}}}
	roomyMember(t, "free", 2000, free)
	roomyMember(t, "paid", 10000, paid)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"paid/m", "free/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	past := strings.Repeat("word ", 1760) // about 2200 tokens as estimated
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	if code != 401 || free.n != 0 || paid.n != 1 {
		t.Fatalf("paid's key refused: %d %s (free %d, paid %d)", code, body, free.n, paid.n)
	}

	paid.replies = []reply{{429, "", `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota, please check your plan and billing details."}}`}}
	paid.n = 0
	code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	r := lastRoute(s)
	if code != 200 || free.n != 1 || paid.n != 1 {
		t.Fatalf("paid out of its allowance: %d %s (free %d, paid %d)", code, body, free.n, paid.n)
	}
	if len(r.Tries) != 2 || r.Tries[0].ID != "paid" || r.Tries[0].Rest == nil || r.Tries[1].ID != "free" {
		t.Fatalf("tries %+v", r.Tries)
	}
	if !slices.ContainsFunc(r.Order, func(w Weighed) bool { return w.Provider == "free" && w.Window == 0 }) {
		t.Fatalf("the free member asked isn't in the order: %+v", r.Order)
	}
	// asked after all, it is no longer told as left out (#3749)
	if slices.ContainsFunc(r.Left, func(w Weighed) bool { return w.Provider == "free" }) {
		t.Fatalf("the free member asked is still left out: %+v", r.Left)
	}

	// the free member asked fails otherwise than as too small (its key
	// refused): the agent is told paid's allowance run out, which had it
	// asked, not a 401 an agent takes for its own sign-in (#7367)
	free.replies = []reply{{401, "", `{"error":{"message":"Invalid API key"}}`}}
	paid.n, free.n = 0, 0
	code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	if code != 429 || !strings.Contains(body, "exceeded your current quota") || free.n != 1 {
		t.Fatalf("free's key refused after paid's allowance: %d %s (free %d, paid %d)", code, body, free.n, paid.n)
	}
}

// A member left out as too small is the last resort on an outage too
// (#7367): every member with room failed before any output (a 503), and
// the smaller one, asked after all, answers the overflow that tells the
// agent to compact — after which it holds the request — rather than the
// agent ending the turn on the 503, the narrower member never asked.
// The outage stays the trace's first try, the cause, and the agent is
// told it when the smaller one fails otherwise than as too small. A rate
// limit, a key refused and the request's own faults go to the agent as
// before.
func TestMemberTooSmallIsTheLastResortOnOutage(t *testing.T) {
	fresh(t)
	over := `{"error":{"message":"This model's maximum context length is 8000 tokens","code":"context_length_exceeded"}}`
	wide := &scripted{replies: []reply{{503, "", `{"error":{"type":"server_error","message":"fixture large service unavailable"}}`}}}
	narrow := &scripted{replies: []reply{{400, "", over}}}
	roomyMember(t, "wide", 40000, wide)
	roomyMember(t, "narrow", 8000, narrow)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"wide/m", "narrow/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	past := strings.Repeat("word ", 7000) // about 8800 tokens as estimated: wide holds it, narrow doesn't
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	r := lastRoute(s)
	if code != 400 || !strings.Contains(body, "context_length_exceeded") || wide.n == 0 || narrow.n != 1 {
		// wide's own call count is the 503's retries, which the test
		// doesn't hold; what it holds is that the narrower member was
		// asked at all and its overflow reached the agent
		t.Fatalf("wide down on a 503: %d %s (wide %d, narrow %d)", code, body, wide.n, narrow.n)
	}
	// the 503's retries each record a try; what the trace must show is
	// the wide member failing first and the narrower one asked last
	if len(r.Tries) < 2 || r.Tries[0].ID != "wide" || r.Tries[0].Status != 503 || r.Tries[len(r.Tries)-1].ID != "narrow" {
		t.Fatalf("tries: first %+v, last %+v, %d total", r.Tries[0], r.Tries[len(r.Tries)-1], len(r.Tries))
	}

	// compacted, the request fits the narrower member and is answered
	narrow.replies = []reply{{200, "", chatOK}}
	code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") {
		t.Fatalf("compacted: %d %s", code, body)
	}

	// the request's own fault still goes to the agent as before: the
	// smaller member is not asked
	wide.replies = []reply{{400, "", `{"error":{"message":"Invalid request parameters"}}`}}
	wide.n, narrow.n = 0, 0
	code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	if code != 400 || !strings.Contains(body, "Invalid request parameters") || narrow.n != 0 {
		t.Fatalf("the request's fault: %d %s (wide %d, narrow %d)", code, body, wide.n, narrow.n)
	}

	// the narrower member asked, failing otherwise than as too small: a
	// shorter request wouldn't help, and the agent is told the 503 that
	// had it asked, not the narrower member's own error
	wide.replies = []reply{{503, "", `{"error":{"type":"server_error","message":"fixture large service unavailable"}}`}}
	for _, own := range []reply{
		{500, "", `{"error":{"type":"server_error","message":"narrow broke too"}}`},
		{401, "", `{"error":{"message":"Invalid API key"}}`},
	} {
		narrow.replies = []reply{own}
		wide.n, narrow.n = 0, 0
		code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
		r = lastRoute(s)
		if code != 503 || !strings.Contains(body, "fixture large service unavailable") || narrow.n != 1 {
			t.Fatalf("narrow's own %d: %d %s (wide %d, narrow %d)", own.code, code, body, wide.n, narrow.n)
		}
		if l := r.Tries[len(r.Tries)-1]; l.ID != "narrow" || l.Status != own.code || !l.Earlier {
			t.Fatalf("narrow's own %d: last try %+v", own.code, l)
		}
	}
}

// Two members with room, each down on a 503, have the one left out as too
// small asked as well: the first outage isn't a failure of another kind
// that keeps it out, and it is the one the agent is told when the small
// one can't help either (#7367).
func TestMemberTooSmallIsTheLastResortAfterEveryOutage(t *testing.T) {
	fresh(t)
	over := `{"error":{"message":"This model's maximum context length is 8000 tokens","code":"context_length_exceeded"}}`
	first := &scripted{replies: []reply{{503, "", `{"error":{"type":"server_error","message":"first member unavailable"}}`}}}
	second := &scripted{replies: []reply{{502, "", `{"error":{"type":"server_error","message":"second member bad gateway"}}`}}}
	narrow := &scripted{replies: []reply{{400, "", over}}}
	roomyMember(t, "first", 40000, first)
	roomyMember(t, "second", 40000, second)
	roomyMember(t, "narrow", 8000, narrow)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"first/m", "second/m", "narrow/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	past := strings.Repeat("word ", 7000)
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	if code != 400 || !strings.Contains(body, "context_length_exceeded") || first.n == 0 || second.n == 0 || narrow.n != 1 {
		t.Fatalf("both down: %d %s (first %d, second %d, narrow %d)", code, body, first.n, second.n, narrow.n)
	}

	narrow.replies = []reply{{500, "", `{"error":{"type":"server_error","message":"narrow broke too"}}`}}
	narrow.n = 0
	code, body = postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"`+past+`"}]}`)
	if code != 503 || !strings.Contains(body, "first member unavailable") || narrow.n != 1 {
		t.Fatalf("narrow down too: %d %s (narrow %d)", code, body, narrow.n)
	}
}

// A conversation that began on the free member, and is kept there by
// affinity, moves once it has grown past that member's window.
func TestConversationOutgrowingItsMemberMoves(t *testing.T) {
	fresh(t)
	free := &scripted{replies: []reply{{200, "", chatOK}}}
	paid := &scripted{replies: []reply{{200, "", chatOK}}}
	roomyMember(t, "free", 2000, free)
	roomyMember(t, "paid", 10000, paid)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"free/m", "paid/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	if code, body := postAs(t, s, "conv", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`); code != 200 || free.n != 1 {
		t.Fatalf("first turn: %d %s (free %d)", code, body, free.n)
	}
	big := strings.Repeat("word ", 2400)
	code, body := postAs(t, s, "conv", `{"model":"group/g","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello"},{"role":"user","content":"`+big+`"}]}`)
	if code != 200 || free.n != 1 || paid.n != 1 {
		t.Fatalf("grown: %d %s (free %d, paid %d)", code, body, free.n, paid.n)
	}
}

// What the check leaves alone: a member whose window isn't known, a
// request no member holds (the first is asked, and the agent told it
// overflowed, to compact), and one whose size can't be estimated.
func TestRoomyLeavesWhatItCantJudge(t *testing.T) {
	fresh(t)
	over := `{"error":{"message":"This model's maximum context length is 2000 tokens","code":"context_length_exceeded"}}`
	unknown := &scripted{replies: []reply{{200, "", chatOK}}}
	small := &scripted{replies: []reply{{400, "", over}}}
	smaller := &scripted{replies: []reply{{400, "", over}}}
	roomyMember(t, "unknown", 0, unknown)
	roomyMember(t, "small", 2000, small)
	roomyMember(t, "smaller", 1500, smaller)
	for _, g := range []provider.Group{
		{Name: "Unknown", Members: []string{"unknown/m", "small/m"}, Routing: provider.Ordered},
		{Name: "None", Members: []string{"small/m", "smaller/m"}, Routing: provider.Ordered},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	big := strings.Repeat("word ", 2400)
	code, body := postAs(t, s, "", `{"model":"group/unknown","messages":[{"role":"user","content":"`+big+`"}]}`)
	if code != 200 || unknown.n != 1 || small.n != 0 {
		t.Fatalf("window not known: %d %s (unknown %d, small %d)", code, body, unknown.n, small.n)
	}
	code, body = postAs(t, s, "", `{"model":"group/none","messages":[{"role":"user","content":"`+big+`"}]}`)
	if code != 400 || !strings.Contains(body, "context_length_exceeded") || small.n != 1 || smaller.n != 0 {
		t.Fatalf("no member holds it: %d %s (small %d, smaller %d)", code, body, small.n, smaller.n)
	}

	// a body that doesn't parse is no estimate: every candidate is left
	cs := []candidate{
		{p: provider.Provider{ID: "small", Contexts: map[string]int{"m": 2000}}, model: "m", rest: "small"},
		{p: provider.Provider{ID: "big", Contexts: map[string]int{"m": 10000}}, model: "m", rest: "big"},
	}
	pl := planned{order: []Weighed{{ID: "small"}, {ID: "big"}}}
	got, gotPl, out, outW := roomy(cs, pl, provider.Chat, []byte(`{"messages":[`+strings.Repeat(`"word `, 4000)))
	if len(got) != 2 || len(gotPl.order) != 2 || out != nil || outW != nil {
		t.Fatalf("unparsed: %d candidates, order %+v", len(got), gotPl.order)
	}
	// and one that does leaves the small one out, its order with it,
	// both handed back for the last resort
	got, gotPl, out, outW = roomy(cs, pl, provider.Chat, []byte(`{"model":"g","messages":[{"role":"user","content":"`+big+`"}]}`))
	if len(got) != 1 || got[0].rest != "big" || len(gotPl.order) != 1 || gotPl.order[0].ID != "big" {
		t.Fatalf("parsed: %+v, order %+v", got, gotPl.order)
	}
	if len(out) != 1 || out[0].rest != "small" || len(outW) != 1 || outW[0].ID != "small" {
		t.Fatalf("left out: %+v, rows %+v", out, outW)
	}
}
