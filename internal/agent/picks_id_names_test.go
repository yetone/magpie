package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The Agents page's pickers (Picks: the window, the TUI and settingsmcp)
// name magpie's models as the agent's list does under Model IDs as names,
// a name the user gave one and a routing group's kept (#8645).
func TestPicksFollowModelIDsAsNames(t *testing.T) {
	home := piExtensionHome(t)
	if err := provider.SaveGroup(provider.Group{ID: "fast", Name: "Fast", Members: []string{"mixed/deepseek-v4.1-flash"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName("art/text", "Jev"); err != nil {
		t.Fatal(err)
	}
	labels := func() map[string]string {
		out := map[string]string{}
		a := codex(home)
		for _, o := range a.Picks(a.Fields[0], nil) {
			if o.Ref != "" {
				out[o.Ref] = o.Label
			}
		}
		return out
	}
	before := labels()
	if l := before["mixed/deepseek-v4.1-flash"]; l == "" || l == "mixed/deepseek-v4.1-flash" {
		t.Fatalf("off: %q (%v)", l, before)
	}
	if err := provider.SetSuffixMode(provider.SuffixID); err != nil {
		t.Fatal(err)
	}
	after := labels()
	for ref, want := range map[string]string{"mixed/deepseek-v4.1-flash": "mixed/deepseek-v4.1-flash", "art/text": "Jev", "group/fast": before["group/fast"]} {
		if after[ref] != want || want == "" {
			t.Errorf("%s labelled %q, want %q (%v)", ref, after[ref], want, after)
		}
	}
}
