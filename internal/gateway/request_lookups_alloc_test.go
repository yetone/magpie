package gateway

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// loopGuardMessageMade is loopGuardMessage as it was, each needle made on
// every ask.
func loopGuardMessageMade(msg string) bool {
	if strings.Contains(msg, "magpie ended this reply") {
		return true
	}
	for _, n := range loopNotices {
		if before, _, _ := strings.Cut(n.blank, "%d"); strings.Contains(msg, n.prefix+n.colon+before) {
			return true
		}
		for _, form := range []string{n.lines, n.runOn, n.cycle} {
			before, _, _ := strings.Cut(form, "%d")
			for _, channel := range []string{n.reasoning, n.text, n.tool} {
				if strings.Contains(msg, n.prefix+n.colon+fmt.Sprintf(before, channel)) {
					return true
				}
			}
		}
	}
	return false
}

// TestLoopGuardMessageAsMadeEachTime: the needles made once find what the
// ones made on each ask found, every notice in every language, as said
// and as a peer relays it inside its own error, and nothing else.
func TestLoopGuardMessageAsMadeEachTime(t *testing.T) {
	var msgs []string
	for lang := range loopNotices {
		for _, trip := range []loopTrip{
			{units: []string{"a", "b"}, window: 40},
			{reasoning: true, units: []string{"a", "b"}, window: 40},
			{runOn: true, units: []string{"x"}, window: 900},
			{reasoning: true, runOn: true, units: []string{"x"}, window: 900},
			{cycle: 3, units: []string{"a", "b", "c"}, window: 60},
			{reasoning: true, cycle: 3, units: []string{"a", "b", "c"}, window: 60},
			{tool: true, cycle: 1, window: 656},
			{tool: true, runOn: true, units: []string{"repeat"}, window: 16384},
			{blank: true, window: 4000},
		} {
			m := trip.message(lang)
			msgs = append(msgs, m, `{"error":{"message":"`+m+`"}}`, m[:len(m)/2])
		}
		n := loopNotices[lang]
		msgs = append(msgs, n.prefix, n.prefix+n.colon, n.prefix+n.colon+"you exceeded your quota")
	}
	msgs = append(msgs, "", "magpie ended this reply: it looped", "rate limit exceeded",
		`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	found := 0
	for _, m := range msgs {
		want := loopGuardMessageMade(m)
		if got := loopGuardMessage(m); got != want {
			t.Errorf("loopGuardMessage(%q) = %v, made each time %v", m, got, want)
		}
		if want {
			found++
		}
	}
	if found < 7*2*len(loopNotices) {
		t.Fatalf("only %d of %d messages are notices: the cases test nothing", found, len(msgs))
	}
}

// TestRequestLookupsAllocateNothing: what every request asks of its headers
// (its session, its subagent, Codex's kind of call, the forwarded client)
// and whether a failure is a loop notice, allocate nothing. Each header name
// was made canonical again on every Get, about 175 allocations a request for
// the session headers alone, and the loop notices' needles 120.
func TestRequestLookupsAllocateNothing(t *testing.T) {
	h := http.Header{}
	h.Set("User-Agent", "codex_cli_rs/0.80.0")
	h.Set("Originator", "codex_cli_rs")
	h.Set("X-Codex-Turn-Metadata", `{"turn_id":"t-1"}`)
	h.Set("X-Forwarded-For", "203.0.113.9")
	empty := http.Header{}
	named := http.Header{}
	named.Set("session_id", "s-1")
	named.Set("x-claude-code-agent-id", "agent-1")
	named.Set("x-claude-code-parent-agent-id", "agent-0")
	if sessionOf(named) != "s-1" || nativeSessionOf(named) != "s-1" {
		t.Fatalf("session_id not found: %q %q", sessionOf(named), nativeSessionOf(named))
	}
	if a, p := subagentOf(named); a != "agent-1" || p != "agent-0" {
		t.Fatalf("subagent %q of %q", a, p)
	}
	grok := http.Header{}
	grok.Set(grokSessionHeader, "g-1")
	grok.Set("x-grok-conv-id", "turn-summary-1")
	if v := sessionOf(grok); v != "" {
		t.Fatalf("Grok's summary named session %q", v)
	}
	grok.Set("x-grok-conv-id", "g-1")
	if v := sessionOf(grok); v != "g-1" {
		t.Fatalf("Grok's turn named session %q", v)
	}
	if !codexNamed(h) || forwardedFor(&http.Request{Header: h}, netip.MustParseAddr("10.0.0.1")) == "" {
		t.Fatal("Codex's headers not read")
	}
	notice := `{"error":{"message":"Your credit balance is too low"}}`
	for name, f := range map[string]func(){
		"sessionOf":        func() { sessionOf(h); sessionOf(empty); sessionOf(named) },
		"nativeSessionOf":  func() { nativeSessionOf(h) },
		"subagentOf":       func() { subagentOf(named) },
		"callKind":         func() { callKind(h) },
		"codexNamed":       func() { codexNamed(h); hostedCodex(h) },
		"dshCompacts":      func() { dshCompacts(h) },
		"loopGuardMessage": func() { loopGuardMessage(notice) },
	} {
		if n := testenv.AllocsPerRun(50, f); n != 0 && !raceOn {
			t.Errorf("%s: %.0f allocations, want 0", name, n)
		}
	}
}
