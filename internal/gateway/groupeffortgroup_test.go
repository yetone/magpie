package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A group in the group set at a level of its own (tmr11235 on X) has
// every model a request reaches through it asked for that level, in
// place of the one its own member is fixed at or the agent asked; the
// nested group asked for on its own, and another group that follows it,
// reason as it says. Its window is the nested group's.
func TestGroupEffortReachesUpstream(t *testing.T) {
	s, a, b := ruled(t)
	for _, id := range []string{"a/small", "b/big"} {
		if err := provider.SetModelEfforts(id, []string{"low", "medium", "high", "xhigh"}); err != nil {
			t.Fatal(err)
		}
	}
	// group/r: a/small fixed at high, b/big following the agent
	setMembers(t, []string{"a/small:high", "b/big"})
	for _, g := range []provider.Group{
		{ID: "top", Name: "Top", Members: []string{"group/r"}, GroupEfforts: map[string]string{"group/r": "low"}},
		{ID: "follows", Name: "Follows", Members: []string{"group/r"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(group, from string) {
		t.Helper()
		body := strings.Replace(chat("hi", nil, 0, `,"reasoning_effort":"medium"`), `"group/r"`, `"`+group+`"`, 1)
		if out, _ := postOK(t, s, "", body); !strings.Contains(out, "from "+from) {
			t.Fatalf("%s: not from %s: %s", group, from, out)
		}
	}
	cases := []struct{ group, a, b string }{
		{"group/top", "low", "low"},         // set at low through top
		{"group/r", "high", "medium"},       // the nested group on its own
		{"group/follows", "high", "medium"}, // a group that follows it
	}
	for _, c := range cases {
		ask(c.group, "ka")
		if sent := sentBody(t, a); sent["model"] != "small" || sent["reasoning_effort"] != c.a {
			t.Errorf("%s: a sent %v, want %s", c.group, sent["reasoning_effort"], c.a)
		}
	}
	// b/big, once a/small fails
	a.mu.Lock()
	a.fail = 500
	a.mu.Unlock()
	for _, c := range cases {
		ask(c.group, "kb")
		if sent := sentBody(t, b); sent["model"] != "big" || sent["reasoning_effort"] != c.b {
			t.Errorf("%s: b sent %v, want %s", c.group, sent["reasoning_effort"], c.b)
		}
	}
	// the window agents are told stays the nested group's
	window := map[string]int{}
	for _, e := range provider.Catalog() {
		window[e.ID] = e.Context
	}
	if window["group/top"] == 0 || window["group/top"] != window["group/r"] {
		t.Errorf("windows: top %d, r %d", window["group/top"], window["group/r"])
	}
}
