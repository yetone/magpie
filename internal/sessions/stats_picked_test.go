package sessions

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// tokensOf is what a range's days count, by session agent.
func tokensOf(st Stats) map[string]int {
	out := map[string]int{}
	for _, d := range st.Days {
		for _, u := range d.Usage {
			out[u.Agent] += u.Tokens.Input + u.Tokens.Output + u.Tokens.CacheRead + u.Tokens.CacheWrite
		}
	}
	maps.DeleteFunc(out, func(_ string, n int) bool { return n == 0 })
	return out
}

// Every session picked is the whole range. Each one picked alone is itself
// and nothing else, and together they count what the whole does: a branch's
// copied turns stay the session's it was made of, whichever is picked. The
// range the page keeps is left as it was.
func TestStatsPicked(t *testing.T) {
	claude, _ := setup(t)
	ccForkFixture(t, claude,
		[2]string{"compacted.jsonl", ccCompacted},
		[2]string{"compacted-branch.jsonl", ccCopyIDs[0]},
		[2]string{"compacted-branch-on.jsonl", ccBranch})
	whole, native := StatsAndNative(0)
	if len(whole.Keys) < 4 || !slices.Contains(whole.Keys, "claude:"+ccBranch) {
		t.Fatalf("the fixtures' sessions: %v", whole.Keys)
	}
	all, keys := StatsPicked(0, func(string, string) bool { return true })
	if !reflect.DeepEqual(all, whole) || !maps.Equal(keys, native) {
		t.Fatalf("every session picked:\n%+v\nthe whole:\n%+v", all, whole)
	}
	sum := map[string]int{}
	for _, key := range whole.Keys {
		agent, id, _ := strings.Cut(key, ":")
		one, _ := StatsPicked(0, func(a, i string) bool { return a == agent && i == id })
		if !slices.Equal(one.Keys, []string{key}) {
			t.Errorf("%s picked: sessions %v", key, one.Keys)
		}
		for a, n := range tokensOf(one) {
			sum[a] += n
		}
	}
	if want := tokensOf(whole); !maps.Equal(sum, want) {
		t.Errorf("each picked alone counts %v together, the whole %v", sum, want)
	}
	none, _ := StatsPicked(0, func(string, string) bool { return false })
	if len(none.Keys) != 0 || len(tokensOf(none)) != 0 {
		t.Errorf("none picked: %v, %v", none.Keys, tokensOf(none))
	}
	if again, _ := StatsAndNative(0); !reflect.DeepEqual(again, whole) || &again.Sessions[0] != &whole.Sessions[0] {
		t.Error("picking changed the range the page keeps")
	}
}

// A label on a Codex conversation takes the agents it spawned with it, whose
// files are sessions of their own; one on an agent it spawned is that alone.
func TestStatsPickedCodexConversation(t *testing.T) {
	_, codex := setup(t)
	const main, child, other = "0199a000-0000-7000-8000-0000000000a1", "0199a000-0000-7000-8000-0000000000a2", "0199a000-0000-7000-8000-0000000000a3"
	spent := func(in int) string {
		u := map[string]int{"input_tokens": in, "output_tokens": 1, "total_tokens": in + 1}
		return codexDetailsLine(t, "event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": u, "last_token_usage": u}})
	}
	model := codexDetailsLine(t, "turn_context", map[string]string{"model": "gpt-5.6", "cwd": "/w"})
	codexDetailsRollout(t, codex, main, codexDetailsMeta(t, main, main, "", ""), model, codexDetailsSpawn(t, "c1", "look"), codexDetailsSubagentEvent(t, "c1", child), spent(1000))
	codexDetailsRollout(t, codex, child, codexDetailsMeta(t, child, main, main, "Ada"), model, spent(200))
	codexDetailsRollout(t, codex, other, codexDetailsMeta(t, other, other, "", ""), model, spent(30))
	for id, want := range map[string]int{main: 1202, child: 201, other: 31} {
		st, _ := StatsPicked(0, func(agent, i string) bool { return agent == "codex" && i == id })
		if got := tokensOf(st)["codex"]; got != want {
			t.Errorf("%s picked: %d tokens, want %d (%v)", id, got, want, st.Keys)
		}
	}
}
