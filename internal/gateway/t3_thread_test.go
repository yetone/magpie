package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// T3 Code runs Claude Code with the thread's model (--model), and Claude
// Code takes the rest from its own settings.json: the haiku tier and small
// fast model magpie writes there to follow Claude Code's own model, and
// the model set for its subagents. A T3 thread pinned to fake/m1 had its
// small calls on Claude Code's tier, its Explore on Claude Code's subagent
// model and its thread on one of Anthropic's ids moved to Claude Code's
// tier (target_current_ on X: "in T3 Code I picked one DeepSeek Flash
// provider, and it went on to pick other providers on its own"). The
// requests are those of Claude Code 2.1.316 run as T3 runs it, with T3's
// key and the thread's model in place of the tiers (agent.t3ClaudeArgs):
// every one goes on fake/m1, and is still counted as Claude Code's.
// Claude Code's own requests, with the plain token, still follow Claude
// Code's settings.
func TestT3ThreadSideCallsStayOnThreadModel(t *testing.T) {
	u := desktopSubagentSetup(t)
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, "claude-opus-4-7")
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	// Claude Code's own settings: its tiers and main model on fake/m3,
	// its subagents on fake/m2
	claudeSubagentSet(t, "fake/m2")
	wasStandIn := StandIn
	StandIn = func(agent, model string) string {
		if agent != "claude" {
			return ""
		}
		return "fake/m3"
	}
	t.Cleanup(func() { StandIn = wasStandIn })

	const (
		ua     = "claude-cli/2.1.316 (external, sdk-cli)"
		thread = "t3-thread" // gateway.T3ThreadModel
	)
	s := New()
	ask := func(key, kind, model, path, session string, sub bool) Route {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(string(claudeSubagentBody(t, kind, model))))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("User-Agent", ua)
		r.Header.Set("x-claude-code-session-id", session)
		if sub {
			r.Header.Set("x-claude-code-agent-id", "a65d7fda01a1379f3")
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s %s on %s: %d %s", path, kind, model, w.Code, w.Body.String())
		}
		return lastRoute(s)
	}
	t3 := Token + "-t3code" // TokenFor(T3Key)

	// the thread's own turn, then its side calls
	ask(t3, "general-purpose", "fake/m1", "/v1/messages", "t3-a", false)
	if got, _ := u.seen(); got != "m1" {
		t.Fatalf("the thread's turn sent %q, want m1", got)
	}
	r := ask(t3, "general-purpose", thread, "/v1/messages", "t3-a", false)
	if got, _ := u.seen(); got != "m1" {
		t.Fatalf("a small call of the thread's sent %q, want m1 (its thread's)", got)
	}
	if r.Moved == nil || r.Moved.To != "fake/m1" || r.Moved.Why != movedT3Thread {
		t.Fatalf("a small call's move: %+v", r.Moved)
	}
	ask(t3, "explore", "fake/m1", "/v1/messages", "t3-a", true)
	if got, _ := u.seen(); got != "m1" {
		t.Fatalf("the thread's Explore sent %q, want m1, not Claude Code's subagent model", got)
	}
	ask(t3, "general-purpose", thread, "/v1/messages/count_tokens", "t3-a", false)
	if got, path := u.seen(); got != "m1" || path != "/v1/messages/count_tokens" {
		t.Fatalf("a small call's count sent %q to %q, want m1", got, path)
	}

	// another thread on another model keeps its own
	ask(t3, "general-purpose", "fake/m2", "/v1/messages", "t3-b", false)
	ask(t3, "general-purpose", thread, "/v1/messages", "t3-b", false)
	if got, _ := u.seen(); got != "m2" {
		t.Fatalf("thread b's small call sent %q, want m2", got)
	}
	ask(t3, "general-purpose", thread, "/v1/messages", "t3-a", false)
	if got, _ := u.seen(); got != "m1" {
		t.Fatalf("thread a's small call after b's turn sent %q, want m1", got)
	}
	// a session with no turn yet (Claude Code's check as it starts): the
	// last thread's
	ask(t3, "general-purpose", thread, "/v1/messages", "t3-new", false)
	if got, _ := u.seen(); got != "m2" {
		t.Fatalf("a new session's small call sent %q, want m2 (the last turn's)", got)
	}

	// a thread on one of Anthropic's ids stays on it
	ask(t3, "general-purpose", "claude-opus-4-7", "/v1/messages", "t3-c", false)
	if got, _ := u.seen(); got != "claude-opus-4-7" {
		t.Fatalf("a thread on claude-opus-4-7 sent %q, not moved to Claude Code's tier", got)
	}

	// Claude Code's own requests still follow its settings
	ask(Token+"-claude", "explore", "fake/m1", "/v1/messages", "cc", true)
	if got, _ := u.seen(); got != "m2" {
		t.Fatalf("Claude Code's own Explore sent %q, want m2 (its subagent model)", got)
	}
	ask(Token+"-claude", "general-purpose", "claude-opus-4-7", "/v1/messages", "cc", false)
	if got, _ := u.seen(); got != "m3" {
		t.Fatalf("Claude Code's own claude-opus-4-7 sent %q, want m3 (its tier)", got)
	}

	// counted as Claude Code's
	var got []usage.Record
	for range 100 {
		if got = usage.Load(time.Time{}); len(got) >= 9 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(got) == 0 {
		t.Fatal("nothing recorded")
	}
	for _, rec := range got {
		if rec.Agent != "claude" {
			t.Fatalf("recorded as %q, want claude: %+v", rec.Agent, rec)
		}
	}
}

// The key T3's instance is given reads as Claude Code's for Claude Code
// alone: any other client sending it is counted by its own name, and
// nothing but that key makes a request T3's.
func TestT3ClaudeKeyOnlyWithClaudeCode(t *testing.T) {
	for _, c := range []struct {
		key, ua string
		t3      bool
		agent   string
	}{
		{Token + "-t3code", "claude-cli/2.1.316 (external, sdk-cli)", true, "claude"},
		{Token, "claude-cli/2.1.316 (external, sdk-cli)", false, usage.AgentOf("claude-cli/2.1.316 (external, sdk-cli)")},
		{Token + "-claude", "claude-cli/2.1.316 (external, cli)", false, "claude"},
		{Token + "-t3code", "T3 Code/0.0.24", false, "t3code"},
	} {
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.Header.Set("Authorization", "Bearer "+c.key)
		r.Header.Set("User-Agent", c.ua)
		if got := t3ClaudeCode(r); got != c.t3 {
			t.Errorf("%s %s: t3ClaudeCode %v", c.key, c.ua, got)
		}
		if got := agentOf(r); got != c.agent {
			t.Errorf("%s %s: agent %q, want %q", c.key, c.ua, got, c.agent)
		}
	}
}
