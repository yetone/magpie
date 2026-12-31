package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// refusedConvGroup is group G of a/m, b/m and c/m in order, affinity off
// so each turn is routed afresh: a refuses every request with Claude's
// stop_reason "refusal" and nothing said, b and c answer.
func refusedConvGroup(t *testing.T, rules ...provider.Rule) (a, b, c *scripted) {
	t.Helper()
	fresh(t)
	a = &scripted{replies: []reply{{200, "text/event-stream", anthropicRefusal}}}
	b = &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
	c = &scripted{replies: []reply{{200, "text/event-stream", strings.ReplaceAll(anthropicAnswer, "from b", "from c")}}}
	scriptedOn(t, "a", provider.Anthropic, a)
	scriptedOn(t, "b", provider.Anthropic, b)
	scriptedOn(t, "c", provider.Anthropic, c)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m", "c/m"}, Routing: provider.Ordered, Affinity: provider.AffinityOff, Rules: rules}); err != nil {
		t.Fatal(err)
	}
	return a, b, c
}

// askConv sends Claude Code's turn of the conversation session names,
// its user's words said.
func askConv(s *Server, session string, said ...string) (int, string) {
	var ms []string
	for i, w := range said {
		if i > 0 {
			ms = append(ms, `{"role":"assistant","content":"done"}`)
		}
		ms = append(ms, `{"role":"user","content":`+quote(w)+`}`)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/g","max_tokens":10,"stream":true,"messages":[`+strings.Join(ms, ",")+`]}`))
	req.Header.Set("x-claude-code-session-id", session)
	s.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// A member that refused a conversation for its content isn't asked first
// again in it (FremontDango on Discord: a's refusal went to b, and the
// next turn went back to a, which refused the same words again). The
// next turn goes to b; a is still last in the order, for when the others
// fail; and another conversation goes to a as before.
func TestRefusedConversationPassesOverWhoRefused(t *testing.T) {
	a, b, _ := refusedConvGroup(t)
	s := New()
	if code, body := askConv(s, "conv-1", "first"); code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 1 {
		t.Fatalf("turn 1: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	if code, body := askConv(s, "conv-1", "first", "second"); code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 2 {
		t.Fatalf("turn 2 went back to the member that refused: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	r := lastRoute(s)
	if len(r.Order) != 3 || r.Order[0].Provider != "b" || r.Order[2].Provider != "a" || !r.Order[2].Refused || r.Order[0].Refused {
		t.Fatalf("order: %+v", r.Order)
	}
	if code, body := askConv(s, "conv-2", "other"); code != 200 || !strings.Contains(body, "from b") || a.n != 2 {
		t.Fatalf("another conversation passed over a: %d %s (a %d)", code, body, a.n)
	}
}

// A rule's refused condition sends a conversation a member refused to
// the rule's model from its next turn (within the turn:
// TestRefusedWithinTurnMovesToItsRule); one never refused stays with the
// group's order.
func TestRuleRefusedConditionDecides(t *testing.T) {
	a, b, c := refusedConvGroup(t, provider.Rule{Use: "c/m", Where: []provider.Cond{{Field: "refused", Op: "is"}}})
	s := New()
	if code, body := askConv(s, "conv-1", "first"); code != 200 || !strings.Contains(body, "from b") || a.n != 1 || c.n != 0 {
		t.Fatalf("turn 1: %d %s (a %d, b %d, c %d)", code, body, a.n, b.n, c.n)
	}
	if hit := lastRoute(s).Rule; hit != nil && hit.N != 0 {
		t.Fatalf("turn 1 had nothing refused, rule hit: %+v", hit)
	}
	code, body := askConv(s, "conv-1", "first", "second")
	if code != 200 || !strings.Contains(body, "from c") || a.n != 1 || b.n != 1 || c.n != 1 {
		t.Fatalf("turn 2: %d %s (a %d, b %d, c %d)", code, body, a.n, b.n, c.n)
	}
	if hit := lastRoute(s).Rule; hit == nil || hit.N != 1 || hit.Use != "c/m" {
		t.Fatalf("turn 2's rule: %+v", hit)
	}
}

// The refused condition reads and writes as its words say, and the
// check holds by what the request says.
func TestRefusedCondWords(t *testing.T) {
	for _, tc := range []struct {
		typed string
		want  provider.Cond
		text  string
	}{
		{"refused", provider.Cond{Field: "refused", Op: "is"}, "refused"},
		{"not refused", provider.Cond{Field: "refused", Op: "not"}, "not refused"},
		{"refused is not", provider.Cond{Field: "refused", Op: "not"}, "not refused"},
	} {
		c, err := provider.ParseCond(tc.typed)
		if err != nil || c != tc.want || c.Text() != tc.text || c.Words() != tc.text {
			t.Errorf("%q: %+v %v (text %q, words %q)", tc.typed, c, err, c.Text(), c.Words())
		}
		if c.Holds(provider.RuleRequest{Refused: true}) != (c.Op == "is") || c.Holds(provider.RuleRequest{}) != (c.Op == "not") {
			t.Errorf("%q holds wrong", tc.typed)
		}
	}
}
