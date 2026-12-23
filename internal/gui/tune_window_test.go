package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// tuneCalls is an agent's conversations on one model that grow by 5K a
// call from 20K, n calls each, and are never compacted: at 80 the largest
// prompt magpie has seen is 415K, whatever the model's window.
func tuneCalls(agent, model string, n int) []sessions.Call {
	var out []sessions.Call
	t0 := time.Now().Add(-48 * time.Hour)
	for s := range 2 {
		for i := range n {
			c := sessions.Call{Time: t0.Add(time.Duration(s)*time.Hour + time.Duration(i)*20*time.Second), Agent: agent,
				Session: fmt.Sprint("s", s), Model: model, File: fmt.Sprintf("/sessions/%s-%d.jsonl", agent, s)}
			c.Input, c.Output = 20000+5000*i, 800
			out = append(out, c)
		}
	}
	return out
}

// The windows Tuned for you offers Codex for a model (zhemu on Discord: a
// CLIProxyAPI provider's GPT model with 1M, Settings › Long conversations
// at 750K, offered no more than 412K, the largest prompt it had been sent).
// A model whose window magpie doesn't know is offered up to 1M, not capped
// under the user's 750K; one typed at 1M is offered to 1M and runs now at
// the 750K magpie tells Codex; one typed at 400K is capped at its window.
// Claude Code is offered no window for another vendor's model, whose
// window is magpie's own (Settings), and a Claude model keeps its 1M.
func TestTuneWindowsAreTheUsers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	home := t.TempDir()
	if err := provider.Save(provider.Provider{ID: "cpa", Name: "CPA", Key: "k", Chat: "http://127.0.0.1:1/v1",
		Models:   []string{"gpt-cpa-open", "gpt-cpa-1m", "gpt-cpa-400k"},
		Contexts: map[string]int{"gpt-cpa-1m": 1000000, "gpt-cpa-400k": 400000}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetCompactAt(750000); err != nil {
		t.Fatal(err)
	}
	for _, e := range provider.Catalog() {
		if e.ID == "cpa/gpt-cpa-open" && e.Context != 0 {
			t.Fatalf("cpa/gpt-cpa-open has a window of %d: the case needs one magpie doesn't know", e.Context)
		}
	}
	codex := func(model string) tuneAdvice {
		t.Helper()
		n := 80
		if model == "cpa/gpt-cpa-400k" {
			n = 70 // to 365K, inside its window
		}
		st := tuneOf(tuneCalls("codex", model, n), 7, home)
		if len(st.Agents) != 1 || len(st.Agents[0].Advice) != 1 || st.Agents[0].Advice[0].Compact == nil {
			t.Fatalf("%s: no compaction advice for Codex: %+v", model, st)
		}
		return st.Agents[0].Advice[0]
	}
	top := func(a tuneAdvice) int { return a.Compact.Curve[len(a.Compact.Curve)-1].Value }

	for _, c := range []struct {
		model             string
		top, window, curr int
	}{
		{"cpa/gpt-cpa-open", 1000000, 0, 1000000},
		{"cpa/gpt-cpa-1m", 1000000, 1000000, 750000},
		{"cpa/gpt-cpa-400k", 400000, 400000, 400000},
	} {
		a := codex(c.model)
		if got := top(a); got != c.top {
			t.Errorf("Codex on %s: windows offered up to %d; want %d", c.model, got, c.top)
		}
		if a.Compact.Window != c.window || a.Compact.Current != c.curr {
			t.Errorf("Codex on %s: window %d, now %d; want window %d, now %d", c.model, a.Compact.Window, a.Compact.Current, c.window, c.curr)
		}
	}

	// calls on the 400K model and on the one with no known window: that
	// one isn't capped by the other's 400K, and what Codex runs at now
	// isn't known for both
	both := tuneOf(append(tuneCalls("codex", "cpa/gpt-cpa-400k", 70), tuneCalls("codex", "cpa/gpt-cpa-open", 80)...), 7, home)
	if a := both.Agents[0].Advice[0]; top(a) != 1000000 || a.Compact.Window != 0 {
		t.Errorf("Codex on two models, one window unknown: offered up to %d, window %d; want 1M, unknown", top(a), a.Compact.Window)
	}

	for _, m := range []string{"cpa/gpt-cpa-open", "cpa/gpt-cpa-1m"} {
		st := tuneOf(tuneCalls("claude", m, 80), 7, home)
		for _, ag := range st.Agents {
			for _, a := range ag.Advice {
				if a.Compact != nil {
					t.Errorf("Claude Code on %s is offered windows %+v; its window is magpie's own", m, a.Compact.Curve)
				}
			}
		}
	}
	st := tuneOf(tuneCalls("claude", "claude-opus-4-6", 80), 7, home)
	if len(st.Agents) != 1 || len(st.Agents[0].Advice) == 0 || st.Agents[0].Advice[0].Compact == nil {
		t.Fatalf("no compaction advice for Claude Code on claude-opus-4-6: %+v", st)
	}
	if a := st.Agents[0].Advice[0]; top(a) != 1000000 || a.Compact.Window != 1000000 {
		t.Errorf("Claude Code on claude-opus-4-6, past 200K: offered up to %d of %d; want 1M", top(a), a.Compact.Window)
	}
}

// Claude Code (v2.1.334+) gives native 1M models (Fable, Sonnet 5+, Haiku
// 5.5+, Opus 4.7+) a 1M window by default and auto-compacts near 400K
// (royce on Discord: /context showed Auto-compact window: auto (400k), while
// Usage > Context showed 200K when prompts hadn't exceeded 200K yet).
// Older models (Opus/Sonnet 4.6) stay at 200K without [1m], and
// CLAUDE_CODE_DISABLE_1M_CONTEXT=1 caps native 1M models back to 200K.
func TestTuneClaudeNative1MDefaultsTo400K(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("CLAUDE_CODE_DISABLE_1M_CONTEXT", "")

	top := func(a tuneAdvice) int { return a.Compact.Curve[len(a.Compact.Curve)-1].Value }
	compactOf := func(home, model string, n int) tuneAdvice {
		t.Helper()
		st := tuneOf(tuneCalls("claude", model, n), 7, home)
		for _, ag := range st.Agents {
			for _, a := range ag.Advice {
				if a.Knob == agent.TuneCompact && a.Compact != nil {
					return a
				}
			}
		}
		t.Fatalf("no compaction advice for Claude Code on %s: %+v", model, st)
		return tuneAdvice{}
	}

	home := t.TempDir()
	// n=30 -> prompts 20K..165K (below 200K, 60 calls total, 0 compactions)
	for _, m := range []string{"claude-opus-5-5", "claude-sonnet-5", "claude-fable-5-2", "claude-haiku-5-5", "claude-opus-4-7", "anthropic/claude-opus-5.5"} {
		a := compactOf(home, m, 30)
		if a.Compact.Window != 1000000 || a.Compact.Current != 400000 || top(a) != 1000000 {
			t.Errorf("%s (prompts <= 165K): window=%d current=%d top=%d; want 1000000, 400000, 1000000", m, a.Compact.Window, a.Compact.Current, top(a))
		}
	}

	// Non-native-1M models without [1m] and prompts <= 200K stay at 200K.
	for _, m := range []string{"claude-opus-4-6", "claude-sonnet-4-6", "claude-opus-4-5", "claude-haiku-4-5"} {
		a := compactOf(home, m, 30)
		if a.Compact.Window != 200000 || a.Compact.Current != 200000 || top(a) != 200000 {
			t.Errorf("%s (prompts <= 165K): window=%d current=%d top=%d; want 200000, 200000, 200000", m, a.Compact.Window, a.Compact.Current, top(a))
		}
	}

	// Asked for with [1m], they have the 1M window with no prompt past 200K.
	if a := compactOf(home, "claude-opus-4-6[1m]", 30); a.Compact.Window != 1000000 || top(a) != 1000000 {
		t.Errorf("claude-opus-4-6[1m]: window=%d top=%d; want 1000000, 1000000", a.Compact.Window, top(a))
	}

	// Native 1M model whose prompts already went past 400K without compacting
	// (e.g. older Claude Code or resumed >400K session): don't claim Now 400K.
	past := compactOf(home, "claude-opus-5-5", 80) // prompts to 415K
	if past.Compact.Window != 1000000 || past.Compact.Current != 1000000 {
		t.Errorf("claude-opus-5-5 past 400K: window=%d current=%d; want 1000000, 1000000", past.Compact.Window, past.Compact.Current)
	}

	// Explicit model autoCompactWindow still takes precedence over 400K default.
	explicitHome := t.TempDir()
	os.MkdirAll(filepath.Join(explicitHome, ".claude"), 0o755)
	os.WriteFile(filepath.Join(explicitHome, ".claude", "settings.json"),
		[]byte(`{"modelSettings":{"claude-opus-5-5":{"autoCompactWindow":600000}}}`), 0o644)
	exp := compactOf(explicitHome, "claude-opus-5-5", 30)
	if exp.Compact.Window != 1000000 || exp.Compact.Current != 600000 {
		t.Errorf("explicit 600K setting: window=%d current=%d; want 1000000, 600000", exp.Compact.Window, exp.Compact.Current)
	}

	// CLAUDE_CODE_DISABLE_1M_CONTEXT=1 caps native 1M models back to 200K.
	disHome := t.TempDir()
	os.MkdirAll(filepath.Join(disHome, ".claude"), 0o755)
	os.WriteFile(filepath.Join(disHome, ".claude", "settings.json"),
		[]byte(`{"env":{"CLAUDE_CODE_DISABLE_1M_CONTEXT":"1"}}`), 0o644)
	dis := compactOf(disHome, "claude-opus-5-5", 30)
	if dis.Compact.Window != 200000 || dis.Compact.Current != 200000 || top(dis) != 200000 {
		t.Errorf("CLAUDE_CODE_DISABLE_1M_CONTEXT=1: window=%d current=%d top=%d; want 200000, 200000, 200000", dis.Compact.Window, dis.Compact.Current, top(dis))
	}
}

// The main conversation's cache and the subagents' are each advised on from
// their own calls: twenty minutes between a main one's and seconds between a
// subagent's want an hour for the one and five minutes for the other.
func TestTuneCacheAdviceIsEachPartsOwn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var cs []sessions.Call
	add := func(file string, n int, gap time.Duration) {
		t0 := time.Now().Add(-72 * time.Hour)
		for i := range n {
			c := sessions.Call{Time: t0.Add(time.Duration(i) * gap), Agent: "claude", Session: "s", Model: "claude-opus-5-5", File: file}
			c.Input, c.CacheRead, c.CacheWrite, c.Output = 5, 30000+3000*i, 3000, 800
			cs = append(cs, c)
		}
	}
	add("/sessions/s.jsonl", 160, 20*time.Minute)
	for i := range 4 {
		add(fmt.Sprintf("/sessions/s/subagents/agent-%d.jsonl", i), 45, 10*time.Second)
	}
	calls := map[string]int{}
	best := map[string]string{}
	for _, ag := range tuneOf(cs, 7, t.TempDir()).Agents {
		for _, a := range ag.Advice {
			if a.TTL != nil {
				calls[a.Knob], best[a.Knob] = a.TTL.Facts.Calls, a.TTL.Best
			}
		}
	}
	if calls[agent.TuneCache] != 160 || calls[agent.TuneSubCache] != 180 {
		t.Errorf("worked out from %v calls, want 160 of the main conversation and 180 of the subagents", calls)
	}
	if best[agent.TuneCache] != "1h" || best[agent.TuneSubCache] != "5m" {
		t.Errorf("advises %v, want 1h for the main conversation and 5m for the subagents", best)
	}
}
