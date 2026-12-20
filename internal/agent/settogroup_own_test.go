package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #10147 (JJasonSun): magpie recorded Codex's model as its own bare
// gpt-6.3-astra (a takeover ending, the sign-in back on ChatGPT), and
// SetToGroup read it as the found group auto/gpt-6.3-astra, so the gateway
// sent every bare request of Codex's past its ChatGPT account to the
// group's other providers. A bare id the agent's own subscription serves
// is its model; the group picked by its ref still holds.
func TestSetToGroupOwnModelIsNoGroupPick(t *testing.T) {
	reseatHome(t) // cop and ds serve gpt-5: a found group auto-gpt-5
	if _, ok := provider.GroupFor("gpt-5"); !ok {
		t.Fatal("no found group for gpt-5")
	}
	own := true
	was := ownServes
	t.Cleanup(func() { ownServes = was })
	ownServes = func(agent, id string) bool {
		if i := len(id) - len(":high"); i > 0 && id[i:] == ":high" {
			id = id[:i]
		}
		return own && agent == "codex" && id == "gpt-5"
	}
	for _, c := range []struct {
		v    string
		own  bool
		want bool
		why  string
	}{
		{"gpt-5", true, false, "the own model, bare"},
		{"gpt-5:high", true, false, "the own model at an effort"},
		{"gpt-5", false, true, "a bare name no subscription of Codex's serves (#750)"},
		{"auto/gpt-5", true, true, "the found group by its ref"},
		{"group/auto-gpt-5", true, true, "the found group by its old ref"},
	} {
		own = c.own
		record("codex", "model", c.v)
		if got := SetToGroup("codex", "group/auto-gpt-5"); got != c.want {
			t.Errorf("%s (%q): set to the group %v, want %v", c.why, c.v, got, c.want)
		}
	}
}
