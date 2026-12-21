package access

import (
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// rgb_cn on X: an agent's own masking is kept by the id its lists are
// (a WSL distro's agent and a Claude Code config folder as the agent's),
// set from the words a key's are, and taken away by follow.
func TestAgentRedactKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := SetAgentRedact(" Claude@wsl:Ubuntu ", "ON"); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().AgentRedact; len(got) != 1 || got["claude"] != RedactOn {
		t.Fatalf("kept as %v", got)
	}
	for _, id := range []string{"claude", "claude#work", "Claude@wsl:Debian"} {
		if got := AgentRedact(id); got != RedactOn {
			t.Errorf("%s: %q", id, got)
		}
	}
	if got := AgentRedact("codex"); got != "" {
		t.Errorf("codex set nothing: %q", got)
	}
	if err := SetAgentRedact("claude", "sometimes"); err == nil || AgentRedact("claude") != RedactOn {
		t.Error("a word it doesn't know changed it:", err, AgentRedact("claude"))
	}
	if err := SetAgentRedact("", "on"); err == nil {
		t.Error("no agent was set")
	}
	if err := SetAgentRedact("claude", "follow"); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().AgentRedact; got != nil {
		t.Errorf("follow kept %v", got)
	}
	// a value the file holds that isn't one of the two follows Settings
	s := settings.Load()
	s.AgentRedact = map[string]string{"pi": "maybe"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := AgentRedact("pi"); got != "" {
		t.Errorf("an unknown value: %q", got)
	}
}

// RedactFor's order: on from either masks, a key's off beats an agent's
// following, and an agent's off holds only for this computer's own.
func TestRedactFor(t *testing.T) {
	for _, c := range []struct {
		key, agent string
		own        bool
		want       string
	}{
		{"", "", true, ""},
		{"", RedactOn, false, RedactOn},
		{RedactOff, RedactOn, true, RedactOn},
		{RedactOn, RedactOff, true, RedactOn},
		{RedactOff, "", false, RedactOff},
		{"", RedactOff, true, RedactOff},
		{"", RedactOff, false, ""},
	} {
		if got := RedactFor(c.key, c.agent, c.own); got != c.want {
			t.Errorf("key %q agent %q own %v: %q, want %q", c.key, c.agent, c.own, got, c.want)
		}
	}
}
