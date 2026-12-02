package sessions

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// mtul0729 (plugins#1878): an agent searching from inside a session got
// that session back, and read what it had just been told as an earlier
// session's. The session the search runs from is left out, named in
// LeftOut, and doesn't count toward the limit.
func TestSearchLeavesOutItsCaller(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	list := []saidSession{
		saidFile(t, dir, "claude", "c1", now.Add(-time.Hour), claudeAsked, claudeTool, claudeSaid),
		saidFile(t, dir, "codex", "x1", now,
			`{"type":"session_meta","payload":{"id":"x1"}}`,
			cxSaid("user", "Why does the rainbow build fail?")),
	}
	x := saidTestIndex(t, func() []saidSession { return list })
	ctx := context.Background()

	// the newest says it too, and is the caller: limit 1 is the other one
	f, err := x.searchSince(ctx, NeedleOf("rainbow"), "", time.Time{}, 1, Caller{"codex", "x1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := saidAgents(f); !reflect.DeepEqual(got, []string{"claude:c1"}) || f.Cut {
		t.Fatalf("from codex:x1, rainbow found in %v (cut %v)", got, f.Cut)
	}
	if !reflect.DeepEqual(f.LeftOut, []string{"codex:x1"}) {
		t.Fatalf("left out %v", f.LeftOut)
	}

	// only that agent's session of that exact id
	for _, c := range []Caller{{"claude", "x1"}, {"codex", "x"}, {"codex", "x1 "}, {"codex", ""}} {
		f, _ := x.searchSince(ctx, NeedleOf("rainbow"), "", time.Time{}, 10, c)
		if got := saidAgents(f); !reflect.DeepEqual(got, []string{"codex:x1", "claude:c1"}) || f.LeftOut != nil {
			t.Fatalf("from %+v: %v, left out %v", c, got, f.LeftOut)
		}
	}
	// a caller that doesn't say it isn't named
	if f, _ := x.searchSince(ctx, NeedleOf("salt"), "", time.Time{}, 10, Caller{"codex", "x1"}); f.LeftOut != nil || len(f.Hits) != 1 {
		t.Fatalf("salt from codex:x1: %v, left out %v", saidAgents(f), f.LeftOut)
	}
}

// Each agent's variable names its session as Session.ID has it, and only
// that agent's.
func TestCallersOf(t *testing.T) {
	env := map[string]string{
		"CLAUDE_CODE_SESSION_ID": "11111111-2222-3333-4444-555555555555",
		"PI_SESSION_ID":          "019a-pi",
		"HERMES_SESSION_ID":      "20261203_101010_abc123",
		"OPENCODE_SESSION_ID":    "  ",
	}
	callers := CallersOf(func(k string) string { return env[k] })
	want := []Caller{
		{"claude", "11111111-2222-3333-4444-555555555555"},
		{"pi", "019a-pi"}, {"omp", "019a-pi"},
		{"hermes", "20261203_101010_abc123"},
	}
	if !reflect.DeepEqual(callers, want) {
		t.Fatalf("callers %+v", callers)
	}
	hermes := hermesID("/home/u/.hermes/state.db", "20261203_101010_abc123")
	for _, c := range []struct {
		s    Session
		want bool
	}{
		{Session{Agent: "claude", ID: "11111111-2222-3333-4444-555555555555"}, true},
		{Session{Agent: "qoder", ID: "11111111-2222-3333-4444-555555555555"}, false},
		{Session{Agent: "omp", ID: "019a-pi"}, true},
		{Session{Agent: "pi", ID: "019a"}, false},
		{Session{Agent: "hermes", ID: hermes}, true},
		{Session{Agent: "hermes", ID: hermes + "x"}, false},
		{Session{Agent: "hermes", ID: "20261203_101010_abc123"}, false},
	} {
		if got := calledFrom(c.s, callers); got != c.want {
			t.Errorf("%s:%s called from: %v, want %v", c.s.Agent, c.s.ID, got, c.want)
		}
	}
	if CallersOf(func(string) string { return "" }) != nil {
		t.Error("no variable, no caller")
	}
}
