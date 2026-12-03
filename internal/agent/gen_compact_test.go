package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// genCompact is CLAUDE_CODE_AUTO_COMPACT_WINDOW in the Claude Code files
// Generate makes (what /v1/magpie/agent-config answers), "" when unset,
// and the notes beside them.
func genCompact(t *testing.T, s settings.Settings) (string, []string) {
	t.Helper()
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	res, err := Generate(GenRequest{Agent: "claude", Gateway: genTestGW, Key: genTestKey, Model: "fake/m1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Files {
		if f.Path != ".claude/settings.json" {
			continue
		}
		var j struct {
			Env map[string]string `json:"env"`
		}
		if err := json.Unmarshal([]byte(f.Content), &j); err != nil {
			t.Fatal(err)
		}
		return j.Env[claudeCompactEnv], res.Notes
	}
	t.Fatal("no .claude/settings.json")
	return "", nil
}

// A Docker user's Claude Code config (zjy040525 on X) had
// CLAUDE_CODE_AUTO_COMPACT_WINDOW at 272000 whatever Settings › General ›
// Long conversations said. Every agent's row reaches the files: magpie's
// 272K by default, a size typed, none under Full window. Claude Code's
// own Long conversations, set where a gateway's page shows no Agents page
// to change it, wins over that row, and the answer says so, with the way
// to follow every agent's again.
func TestGenCompactFollowsLongConversations(t *testing.T) {
	genHome(t)
	for _, c := range []struct {
		name string
		s    settings.Settings
		want string
	}{
		{"default", settings.Settings{}, "272000"},
		{"full window", settings.Settings{FullContext: true}, ""},
		{"a size", settings.Settings{CompactAt: 500000}, "500000"},
		{"a size under the floor", settings.Settings{CompactAt: 50000}, "100000"},
	} {
		got, notes := genCompact(t, c.s)
		if got != c.want {
			t.Errorf("%s: %s = %q, want %q", c.name, claudeCompactEnv, got, c.want)
		}
		for _, n := range notes {
			if strings.Contains(n, "Long conversations") {
				t.Errorf("%s: a note on Long conversations with no agent's own: %q", c.name, n)
			}
		}
	}

	// Claude Code's own, at magpie's 272K, over every agent's Full window
	got, notes := genCompact(t, settings.Settings{FullContext: true, AgentCompacts: map[string]settings.AgentCompact{"claude": {}}})
	if got != "272000" {
		t.Errorf("Claude Code's own 272K: %s = %q", claudeCompactEnv, got)
	}
	said := strings.Join(notes, "\n")
	if !strings.Contains(said, "claude has its own (compacts at 272K)") || !strings.Contains(said, "magpie model compact claude every") {
		t.Errorf("the answer doesn't say Claude Code's own holds: %q", notes)
	}
	// Codex's own is not Claude Code's
	got, notes = genCompact(t, settings.Settings{CompactAt: 600000, AgentCompacts: map[string]settings.AgentCompact{"codex": {Full: true}}})
	if got != "600000" || strings.Contains(strings.Join(notes, "\n"), "Long conversations") {
		t.Errorf("Codex's own reached Claude Code: %q, %q", got, notes)
	}
	// its own Full window
	got, notes = genCompact(t, settings.Settings{AgentCompacts: map[string]settings.AgentCompact{"claude": {Full: true}}})
	if got != "" || !strings.Contains(strings.Join(notes, "\n"), "claude has its own (the model's whole window)") {
		t.Errorf("Claude Code's own Full window: %q, %q", got, notes)
	}
}
