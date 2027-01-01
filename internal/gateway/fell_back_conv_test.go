package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// fellBackGroup is group/g over a Claude subscription, whose Claude Code
// goes on with its fallback model after a safeguards refusal, and b/m.
func fellBackGroup(t *testing.T, lines []string, rules ...provider.Rule) (*Server, *scripted) {
	t.Helper()
	refusedConvs.Lock()
	refusedConvs.m = map[string]convRefusals{}
	refusedConvs.Unlock()
	turnRules.Lock()
	turnRules.m = map[string]turnRule{}
	turnRules.Unlock()
	said := filepath.Join(t.TempDir(), "lines")
	os.WriteFile(said, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	claudeSubscriptionFirstSays(t, "    cat '"+said+"'\n")
	b := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
	scriptedOn(t, "b", provider.Anthropic, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"claude/claude-sonnet-5", "b/m"}, Routing: provider.Ordered, Affinity: provider.AffinityOff, Rules: rules}); err != nil {
		t.Fatal(err)
	}
	return New(), b
}

// fbAsk sends msgs (JSON) as Claude Code does, for the conversation
// session names and the subagent sub in it ("" for none).
func fbAsk(t *testing.T, s *Server, session, sub string, stream bool, msgs ...string) Route {
	t.Helper()
	body := `{"model":"group/g","max_tokens":50,"messages":[` + strings.Join(msgs, ",") + `]}`
	if stream {
		body = strings.Replace(body, `"max_tokens"`, `"stream":true,"max_tokens"`, 1)
	}
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("x-claude-code-session-id", session)
	if sub != "" {
		req.Header.Set("x-claude-code-agent-id", sub)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return lastRoute(s)
}

const (
	fbFirst = `{"role":"user","content":"look at the sample"}`
	fbCalls = `{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]}`
	fbTool  = `{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"sample.bin"}]}`
	fbDone  = `{"role":"assistant","content":"done"}`
	fbNext  = `{"role":"user","content":"go on"}`
)

var refusedToB = provider.Rule{Use: "b/m", Where: []provider.Cond{{Field: "refused", Op: "is"}}}

// fbBy is the member whose try answered, by its model.
func fbBy(r Route) string {
	if len(r.Tries) == 0 {
		return ""
	}
	if r.Tries[len(r.Tries)-1].Model == "m" {
		return "b"
	}
	return "claude"
}

// Claude Code going on with its fallback model after a safeguards refusal
// answers 200, and the session stays on that model (koohoko, #9705): a
// group's rule "refused earlier in this conversation" counts it. The next
// turn goes to the rule's member, and so does the next request of the same
// turn, a subagent's whole run being one; another conversation, and
// another agent of this one, go to Claude as before.
func TestFellBackConversationCountsAsRefusedForRules(t *testing.T) {
	for _, stream := range []bool{true, false} {
		for _, sub := range []string{"", "a1"} {
			for _, next := range []struct {
				name string
				msgs []string
				turn bool // within the turn
			}{
				{"next turn", []string{fbFirst, fbDone, fbNext}, false},
				{"same turn", []string{fbFirst, fbCalls, fbTool}, true},
			} {
				t.Run(map[bool]string{true: "stream", false: "whole"}[stream]+" "+sub+" "+next.name, func(t *testing.T) {
					s, _ := fellBackGroup(t, joined(refusedAttempt, fallbackAnswer), refusedToB)
					if r := fbAsk(t, s, "s1", sub, stream, fbFirst); fbBy(r) != "claude" || r.Rule != nil && r.Rule.N != 0 {
						t.Fatalf("first: by %q, rule %+v", fbBy(r), r.Rule)
					}
					r := fbAsk(t, s, "s1", sub, stream, next.msgs...)
					if fbBy(r) != "b" || len(r.Tries) != 1 || r.Rule == nil || r.Rule.N != 1 || r.Rule.Turned != next.turn {
						t.Fatalf("after the fallback: by %q, tries %+v, rule %+v", fbBy(r), r.Tries, r.Rule)
					}
					// the rest of the turn is held there
					if next.turn {
						r = fbAsk(t, s, "s1", sub, stream, fbFirst, fbCalls, fbTool, strings.ReplaceAll(fbCalls, "toolu_1", "toolu_2"), strings.ReplaceAll(fbTool, "toolu_1", "toolu_2"))
						if fbBy(r) != "b" || r.Rule == nil || !r.Rule.Held || r.Rule.Turned {
							t.Fatalf("later in the turn: by %q, rule %+v", fbBy(r), r.Rule)
						}
					}
					if r := fbAsk(t, s, "s2", sub, stream, fbFirst, fbDone, fbNext); fbBy(r) != "claude" {
						t.Fatalf("another conversation: by %q, rule %+v", fbBy(r), r.Rule)
					}
					if r := fbAsk(t, s, "s1", "other", stream, fbFirst, fbDone, fbNext); fbBy(r) != "claude" {
						t.Fatalf("another agent: by %q, rule %+v", fbBy(r), r.Rule)
					}
				})
			}
		}
	}
}

// A rule for the conversations not refused stops deciding within the turn
// too, once another takes them.
func TestFellBackLeavesTheRuleForUnrefused(t *testing.T) {
	s, _ := fellBackGroup(t, joined(refusedAttempt, fallbackAnswer),
		provider.Rule{Use: "claude/claude-sonnet-5", Where: []provider.Cond{{Field: "refused", Op: "not"}}},
		provider.Rule{Use: "b/m", Where: []provider.Cond{{Field: "tokens", Op: "gt", Value: "1"}}})
	if r := fbAsk(t, s, "s1", "", true, fbFirst); fbBy(r) != "claude" || r.Rule == nil || r.Rule.N != 1 {
		t.Fatalf("first: by %q, rule %+v", fbBy(r), r.Rule)
	}
	if r := fbAsk(t, s, "s1", "", true, fbFirst, fbCalls, fbTool); fbBy(r) != "b" || r.Rule == nil || r.Rule.N != 2 || !r.Rule.Turned {
		t.Fatalf("within the turn: by %q, rule %+v", fbBy(r), r.Rule)
	}
}

// A refusal answered as one moves the turn to the rule's member at once
// too, not only from the next turn: b answered the refused request, as the
// group's order has it, and the turn's next request goes to c.
func TestRefusedWithinTurnMovesToItsRule(t *testing.T) {
	a, b, c := refusedConvGroup(t, provider.Rule{Use: "c/m", Where: []provider.Cond{{Field: "refused", Op: "is"}}})
	s := New()
	fbAsk(t, s, "s1", "", true, fbFirst)
	r := fbAsk(t, s, "s1", "", true, fbFirst, fbCalls, fbTool)
	if a.n != 1 || b.n != 1 || c.n != 1 || r.Rule == nil || r.Rule.N != 1 || !r.Rule.Turned {
		t.Fatalf("within the turn: a %d, b %d, c %d, rule %+v", a.n, b.n, c.n, r.Rule)
	}
}

// With no rule that asks, a conversation Claude Code's fallback model
// answers stays where it was, and nothing says Claude refused it.
func TestFellBackAloneMovesNothing(t *testing.T) {
	s, b := fellBackGroup(t, joined(refusedAttempt, fallbackAnswer))
	fbAsk(t, s, "s1", "", true, fbFirst)
	r := fbAsk(t, s, "s1", "", true, fbFirst, fbDone, fbNext)
	if fbBy(r) != "claude" || b.n != 0 {
		t.Fatalf("by %q, b asked %d", fbBy(r), b.n)
	}
	for _, w := range r.Order {
		if w.Refused {
			t.Fatalf("marked refused: %+v", w)
		}
	}
}

// The model that refused answering the same request again is no fallback.
func TestSameModelAnsweringIsNoFallback(t *testing.T) {
	var again []string
	for _, l := range fallbackAnswer {
		again = append(again, strings.ReplaceAll(l, "claude-opus-4-8", "claude-opus-5-5"))
	}
	for name, lines := range map[string][]string{"fallback": joined(refusedAttempt, fallbackAnswer), "same model": joined(refusedAttempt[:9], again)} {
		fell := false
		for _, ev := range claudeEvents(t, lines) {
			fell = fell || ev.Usage.fellBack
		}
		if fell != (name == "fallback") {
			t.Errorf("%s: fell back %v", name, fell)
		}
	}
}

// A long request is let go of once its reply speaks, and Claude Code's
// fallback comes after that: a conversation known only by its opening, its
// agent naming no session, still counts as refused.
func TestFellBackLongConversationKnownByItsOpening(t *testing.T) {
	s, _ := fellBackGroup(t, joined(refusedAttempt, fallbackAnswer), refusedToB)
	s.cacheApart.Store("claude\x00claude-sonnet-5", true) // nothing reads the body at the end
	first := `{"role":"user","content":"` + strings.Repeat("look at the sample ", 4000) + `"}`
	if r := fbAsk(t, s, "", "", true, first); fbBy(r) != "claude" {
		t.Fatalf("first: by %q, rule %+v", fbBy(r), r.Rule)
	}
	if r := fbAsk(t, s, "", "", true, first, fbDone, fbNext); fbBy(r) != "b" || r.Rule == nil || r.Rule.N != 1 {
		t.Fatalf("after the fallback: by %q, rule %+v", fbBy(r), r.Rule)
	}
}
