package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// calledHome is a home with Claude Code on relay's Opus through magpie,
// its haiku tier on relay's Haiku, and ClaudeCalled as at magpie's start.
func calledHome(t *testing.T) (a *Agent, path string, called func(), tier func(string) string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Anthropic: "https://relay.example/v1", Key: "k", Models: []string{"claude-opus-5-5", "claude-haiku-4-5"}},
		{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"flash", "pro"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	path = filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := claudeSettle
	claudeSettle = func() {}
	t.Cleanup(func() { claudeCalled.rounds.Wait(); claudeSettle = old })
	a = claude(home)
	if err := a.Field("model").Set("relay/claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	tier = func(name string) string { v, _ := edit.GetJSON(path, "env."+tierEnv(name)); return v }
	if got := tier("haiku"); got != "relay/claude-haiku-4-5" {
		t.Fatalf("the haiku tier beside Opus is %q", got)
	}
	called = func() { ClaudeCalled(); claudeCalled.rounds.Wait() }
	return a, path, called, tier
}

// JackyFill on X: Claude Code moved from Claude to another vendor's model in
// /model went on sending its small calls to Claude. /model saves the main
// model alone, and the haiku tier those calls name was brought along only
// while magpie's window was open. Now Claude Code's next request does it.
func TestClaudeCalledBringsTheTiersAlong(t *testing.T) {
	a, path, called, tier := calledHome(t)
	called()
	if got := tier("haiku"); got != "relay/claude-haiku-4-5" {
		t.Fatalf("with the main model unmoved the haiku tier went to %q", got)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "deepseek/pro"}); err != nil {
		t.Fatal(err)
	}
	called()
	for _, name := range []string{"haiku", "sonnet", "opus"} {
		if got := tier(name); got != "deepseek/pro" {
			t.Errorf("after /model the %s tier is on %q, want deepseek/pro", name, got)
		}
	}
	if got, _ := edit.GetJSON(path, "env.ANTHROPIC_SMALL_FAST_MODEL"); got != "deepseek/pro" {
		t.Errorf("after /model the small fast model is %q", got)
	}

	// a haiku tier the user picked stays through the next switch
	if err := a.Field("haiku").Set("deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "relay/claude-opus-5-5"}); err != nil {
		t.Fatal(err)
	}
	called()
	if got := tier("haiku"); got != "deepseek/flash" {
		t.Errorf("the user's own haiku tier went to %q", got)
	}
	if got := tier("sonnet"); got != "relay/claude-opus-5-5" {
		t.Errorf("the sonnet tier is on %q", got)
	}
}

// An unchanged settings.json starts no round, and one whose main model
// magpie doesn't serve is left as it is.
func TestClaudeCalledLeavesTheRest(t *testing.T) {
	_, path, called, tier := calledHome(t)
	called()
	claudeCalled.Lock()
	seen := claudeCalled.mod
	claudeCalled.Unlock()
	before, _ := os.ReadFile(path)
	ClaudeCalled()
	claudeCalled.Lock()
	running := claudeCalled.running
	claudeCalled.Unlock()
	if st, _ := os.Stat(path); running || !st.ModTime().Equal(seen) {
		t.Error("a request with settings.json unchanged started a round")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("settings.json was written:\n%s", after)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "claude-opus-5-5"}); err != nil {
		t.Fatal(err)
	}
	called()
	if got := tier("haiku"); got != "relay/claude-haiku-4-5" {
		t.Errorf("on a model that isn't magpie's the haiku tier went to %q", got)
	}
}

// A model picked in magpie is written to settings.json and then noted in
// the stash. A request that arrives between the two mustn't take the tiers
// for ones the user chose, or no later switch would move them.
func TestClaudeCalledWaitsForAPick(t *testing.T) {
	_, path, called, tier := calledHome(t)
	called()
	kvs := []edit.KV{{Path: "model", Value: "deepseek/pro"}}
	for _, name := range claudeTiers {
		if tier(name) != "" {
			kvs = append(kvs, edit.KV{Path: "env." + tierEnv(name), Value: "deepseek/pro"})
		}
	}
	if err := edit.SetJSON(path, kvs...); err != nil {
		t.Fatal(err)
	}
	// the file is written once more in the first wait, which makes a second,
	// and the pick is noted in that one
	waits := 0
	claudeSettle = func() {
		if waits++; waits == 1 {
			b, _ := os.ReadFile(path)
			if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
				t.Error(err)
			}
			return
		}
		stash(map[string]string{"claude.main": "deepseek/pro"})
	}
	called()
	if waits != 2 {
		t.Errorf("waited %d times, want 2: once more after the file changed", waits)
	}
	claudeSettle = func() {}
	for _, name := range claudeTiers {
		if stashShared()["claude.tier_own."+name] != "" {
			t.Errorf("the %s tier was taken for the user's own", name)
		}
	}
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "deepseek/flash"}); err != nil {
		t.Fatal(err)
	}
	called()
	if got := tier("haiku"); got != "deepseek/flash" {
		t.Errorf("the next switch left the haiku tier on %q", got)
	}
}
