package usage

import (
	"slices"
	"testing"
	"time"
)

// A filter keeps any of several agents, providers or models, PickSep
// apart (yapechan on Discord: Usage › Requests' filters picked one each),
// and one pick keeps only its own as before.
func TestFilterKeepsAnyOfSeveralPicks(t *testing.T) {
	resetUsageTest(t)
	at := time.Now().Add(-2 * time.Minute).Truncate(time.Second)
	recs := []Record{
		{Time: at, Agent: "claude", Session: "a", Provider: "anthropic", Model: "claude-x", Input: 10, Status: 200},
		{Time: at.Add(time.Second), Agent: "codex", Session: "b", Provider: "openai", Model: "gpt-x", Input: 20, Status: 200},
		{Time: at.Add(2 * time.Second), Agent: "opencode", Session: "c", Provider: "zhipu", Model: "GLM-5.4", Input: 30, Status: 200},
	}
	agents := func(f Filter) []string {
		rows, _, _, _ := ledgerWith(time.Time{}, f, recs, nil)
		var out []string
		for _, r := range rows {
			out = append(out, r.Agent)
		}
		slices.Sort(out)
		return out
	}
	for _, c := range []struct {
		name string
		f    Filter
		want []string
	}{
		{"one agent", Filter{Agent: "codex"}, []string{"codex"}},
		{"two agents", Filter{Agent: "claude" + PickSep + "opencode"}, []string{"claude", "opencode"}},
		{"two providers", Filter{Provider: "openai" + PickSep + "zhipu"}, []string{"codex", "opencode"}},
		{"two models, any case", Filter{Model: "claude-x" + PickSep + "glm-5.4"}, []string{"claude", "opencode"}},
		{"agents and a provider", Filter{Agent: "claude" + PickSep + "codex", Provider: "openai"}, []string{"codex"}},
		{"a pick no row has", Filter{Agent: "gemini" + PickSep + "kimi"}, nil},
	} {
		if got := agents(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAnyPicked(t *testing.T) {
	is := func(want string) func(string) bool { return func(s string) bool { return s == want } }
	for _, c := range []struct {
		picks, want string
		ok          bool
	}{
		{"a", "a", true},
		{"a", "b", false},
		{"a\nb\nc", "c", true},
		{"a\nb\nc", "b", true},
		{"a\nb", "a\nb", false}, // each pick alone, never the joined text
		{"a\n\nb", "", false},   // an empty pick keeps nothing
	} {
		if got := anyPicked(c.picks, is(c.want)); got != c.ok {
			t.Errorf("anyPicked(%q, %q) = %v, want %v", c.picks, c.want, got, c.ok)
		}
	}
}
