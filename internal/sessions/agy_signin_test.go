package sessions

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The calls magpie's record of agy's switches may name (Q_in_Atl on X)
// are those agy and the stable Antigravity app made on agy's own sign-in,
// the keyring entry the switch writes: read from agy's own folder
// (testdata/agy, agy 1.2.16's) and the app's (testdata/antigravity-2.30-tools,
// Antigravity 2.30's). The same app's conversation in the Insiders app's
// folder, and T3 Code's agy profile (testdata/agy-t3), each on a sign-in
// of its own, are not, and neither is an id that isn't one.
func TestOnAgyOwnSignIn(t *testing.T) {
	claude, _ := setup(t)
	home := filepath.Join(filepath.Dir(claude), "home")
	copyTree(t, "testdata/agy", filepath.Join(home, ".gemini", "antigravity-cli"))
	copyTree(t, "testdata/antigravity-2.30-tools", filepath.Join(home, ".gemini", "antigravity"))
	copyTree(t, "testdata/antigravity-2.30-tools", filepath.Join(home, ".gemini", "antigravity-insiders"))
	copyTree(t, "testdata/agy-t3", t3AgyProfile(filepath.Join(home, ".t3")))
	Reset()

	const t3 = "f8dd5efd-4ce8-499e-8359-ac13b3b2dd03"
	kinds := map[string]int{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent != "agy" && c.Agent != "antigravity" {
			continue
		}
		kind := c.Agent
		switch {
		case c.Session == t3:
			kind = "t3"
		case strings.HasPrefix(c.Session, "insiders-"):
			kind = "insiders"
		}
		kinds[kind]++
		own := kind == "agy" || kind == "antigravity"
		if got := OnAgyOwnSignIn(c.Agent, c.Session); got != own {
			t.Errorf("%s call of %s (%s): on agy's own sign-in %v, want %v", c.Agent, c.Session, kind, got, own)
		}
	}
	for _, k := range []string{"agy", "antigravity", "insiders", "t3"} {
		if kinds[k] == 0 {
			t.Errorf("no %s call read: %v", k, kinds)
		}
	}
	for _, id := range []string{"", ".", "..", "../antigravity-cli", "brain/x", `a\b`} {
		for _, agent := range []string{"agy", "antigravity"} {
			if OnAgyOwnSignIn(agent, id) {
				t.Errorf("%s session %q is on agy's own sign-in", agent, id)
			}
		}
	}
	if OnAgyOwnSignIn("claude", "2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a") {
		t.Error("another agent's call with an agy conversation's id is on agy's sign-in")
	}
}
