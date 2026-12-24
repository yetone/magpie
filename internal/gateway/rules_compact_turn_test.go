package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
)

// ccSummary is the user message Claude Code (2.1.316) puts in place of a
// conversation it compacted, the most recent messages kept after it.
const ccSummary = "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary:\n1. Primary Request and Intent:\n   The parser deadlocks under load; find out why.\n\n" +
	"Continue the conversation from where it left off without asking the user any further questions. Resume directly — do not acknowledge the summary, do not recap what was happening, do not preface with \"I'll continue\" or similar. Pick up the last task as if the break never happened.\n\n" +
	"The messages after this summary are the most recent messages from before compaction, kept verbatim. The summary was written without seeing them, so something it says has not happened yet may already have happened in them."

// ccMessages posts Claude Code's Messages request, its messages given, in
// the session named.
func ccMessages(t *testing.T, s *Server, session, messages string) (string, Route) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/r","max_tokens":64,"messages":[`+messages+`]}`))
	req.Header.Set("x-claude-code-session-id", session)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String(), lastRoute(s)
}

func ccUser(text string) string { return `{"role":"user","content":` + quote(text) + `}` }

func ccTool(id string) string {
	return `{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"go test ./parser"}}]}`
}

func ccResult(id string, texts ...string) string {
	parts := []string{`{"type":"tool_result","tool_use_id":"` + id + `","content":"ok"}`}
	for _, x := range texts {
		parts = append(parts, `{"type":"text","text":`+quote(x)+`}`)
	}
	return `{"role":"user","content":[` + strings.Join(parts, ",") + `]}`
}

func join(ms ...string) string { return strings.Join(ms, ",") }

// heldOn is whether a request was held on the turn's rule for b/big, as
// decided when the turn began, and answered there.
func heldOn(t *testing.T, name, out string, r Route) {
	t.Helper()
	if !strings.Contains(out, "from kb") || r.Rule == nil || !r.Rule.Held || r.Rule.Waits || r.Rule.N != 1 || r.Rule.Use != "b/big" {
		t.Errorf("%s: %s %+v", name, out, r.Rule)
	}
}

// A turn an agent compacts its conversation in goes on as it was decided:
// Claude Code's auto-compact in the middle of a turn puts its summary
// first, so the conversation's rule key is another, and the turn's tool
// rounds after it found no decision and went to the group's first member
// until the user spoke again (Winnie7572 on X: an order group with three
// intent rules, 539 requests after 12 compactions on a:0, waits). They
// are held on the turn's rule now, its classifier not asked again, with
// the turn's kept messages after the summary and with the summary alone,
// and past a request beside them in the session (Claude Code's title);
// the user's next words are a turn of their own, decided as one.
func TestCompactedTurnKeepsItsRule(t *testing.T) {
	first := "the parser deadlocks under load, find out why"
	for _, c := range []struct {
		name string
		kept []string // what Claude Code keeps of the turn after its summary
	}{
		{"kept messages", []string{ccUser(first), ccTool("t1"), ccResult("t1")}},
		{"tool rounds kept", []string{ccTool("t1"), ccResult("t1")}},
		{"summary alone", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _, cls := intented(t, provider.Rule{Use: "b/big", Intent: "debugging"})
			cls.set("1", 0)
			session := "cc-" + c.name
			if out, r := ccMessages(t, s, session, ccUser(first)); !strings.Contains(out, "from kb") || r.Rule == nil || r.Rule.N != 1 {
				t.Fatalf("turn: %s %+v", out, r.Rule)
			}
			asked := cls.n()
			cls.set("0", 0) // asked again, the classifier would send the turn to a/small
			out, r := ccMessages(t, s, session, join(ccUser(first), ccTool("t1"), ccResult("t1")))
			heldOn(t, "tool round", out, r)
			out, r = ccMessages(t, s, session, join(ccUser(first), ccTool("t1"), ccResult("t1", ccCompactAsk)))
			heldOn(t, "compaction", out, r)
			// beside it, in the same session: a turn of its own
			if _, r := ccMessages(t, s, session, ccUser("Please write a 5-10 word title for the following conversation")); r.Rule == nil || r.Rule.Held || r.Rule.Waits {
				t.Errorf("beside it: %+v", r.Rule)
			}
			asked++
			after := append([]string{ccUser(ccSummary)}, c.kept...)
			out, r = ccMessages(t, s, session, join(append(after, ccTool("t2"), ccResult("t2"))...))
			heldOn(t, "after the compaction", out, r)
			out, r = ccMessages(t, s, session, join(append(after, ccTool("t2"), ccResult("t2"), ccTool("t3"), ccResult("t3"))...))
			heldOn(t, "the next round", out, r)
			if n := cls.n(); n != asked {
				t.Errorf("classifier asked %d more times", n-asked)
			}
			out, r = ccMessages(t, s, session, join(append(after, ccTool("t2"), ccResult("t2"), `{"role":"assistant","content":"found it"}`, ccUser("now add a test for it"))...))
			if !strings.Contains(out, "from ka") || r.Rule == nil || r.Rule.Held || r.Rule.Turn < 1 || cls.n() != asked+1 {
				t.Errorf("the user's next turn: %s %+v, classifier asked %d more times", out, r.Rule, cls.n()-asked)
			}
		})
	}
}

// What the turn a compaction came in was decided is the turn's alone: a
// /compact the user typed, then their own words, is a turn of its own,
// decided as one; and a conversation that names no session (whose rule
// key is any conversation's with the same first words) is one no model is
// known to have answered once its summary opens it: the turn is decided at
// the first request seen, not taken for the one before.
func TestCompactedTurnOnlyCarriesOnItsTurn(t *testing.T) {
	first := "the parser deadlocks under load, find out why"
	s, _, _, cls := intented(t, provider.Rule{Use: "b/big", Intent: "debugging"})
	cls.set("1", 0)
	if out, _ := ccMessages(t, s, "typed", ccUser(first)); !strings.Contains(out, "from kb") {
		t.Fatalf("turn: %s", out)
	}
	if out, _ := ccMessages(t, s, "typed", join(ccUser(first), `{"role":"assistant","content":"done"}`, ccUser(ccCompactAsk))); !strings.Contains(out, "from k") {
		t.Fatalf("compaction: %s", out)
	}
	cls.set("0", 0)
	asked := cls.n()
	out, r := ccMessages(t, s, "typed", join(ccUser(ccSummary), `{"role":"assistant","content":"ok"}`, ccUser("now add a test for it")))
	if !strings.Contains(out, "from ka") || r.Rule == nil || r.Rule.Held || cls.n() != asked+1 {
		t.Errorf("after /compact: %s %+v, classifier asked %d more times", out, r.Rule, cls.n()-asked)
	}

	// no session: decided anew, by the summary's words for want of others
	cls.set("1", 0)
	again := first + " again"
	for _, ms := range []string{ccUser(again), join(ccUser(again), ccTool("t1"), ccResult("t1", ccCompactAsk)), join(ccUser(ccSummary), ccTool("t2"), ccResult("t2"))} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/r","max_tokens":64,"messages":[`+ms+`]}`)))
		if rec.Code != 200 {
			t.Fatalf("no session: %d %s", rec.Code, rec.Body.String())
		}
	}
	if r := lastRoute(s); r.Rule == nil || r.Rule.Waits || r.Rule.Held {
		t.Errorf("no session: %+v", r.Rule)
	}
}

// Codex's compaction keeps the user's messages and puts its summary after
// them (magpie's own, for a magpie model, codexsummary's): the rule key
// is the same, but the summary counts as another turn, and the turn's
// tool rounds after it waited the same way. They are held on its rule.
func TestCodexCompactedTurnKeepsItsRule(t *testing.T) {
	s, _, _, cls := intented(t, provider.Rule{Use: "b/big", Intent: "debugging"})
	cls.set("1", 0)
	user := func(text string) string {
		return `{"type":"message","role":"user","content":[{"type":"input_text","text":` + quote(text) + `}]}`
	}
	call := func(id string) string {
		return `{"type":"function_call","call_id":"` + id + `","name":"shell","arguments":"{}"},{"type":"function_call_output","call_id":"` + id + `","output":"ok"}`
	}
	post := func(input ...string) (string, Route) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"group/r","input":[`+join(input...)+`]}`))
		req.Header.Set("session_id", "codex-1")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String(), lastRoute(s)
	}
	first := "the parser deadlocks under load, find out why"
	if out, r := post(user(first)); !strings.Contains(out, "from kb") || r.Rule == nil || r.Rule.N != 1 {
		t.Fatalf("turn: %s %+v", out, r.Rule)
	}
	asked := cls.n()
	cls.set("0", 0)
	out, r := post(user(first), call("c1"))
	heldOn(t, "tool round", out, r)
	summary := user(codexsummary.Prefix + "\nThe parser holds its lock while it reads; c1 ran the tests.")
	out, r = post(user(first), summary, call("c2"))
	heldOn(t, "after the compaction", out, r)
	out, r = post(user(first), summary, call("c2"), call("c3"))
	heldOn(t, "the next round", out, r)
	if n := cls.n(); n != asked {
		t.Errorf("classifier asked %d more times", n-asked)
	}
}
