package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// wait-full=yes has a group's request wait for a member whose requests at
// once are all out, no (or empty) moves it on again, and anything else is
// refused, the value kept.
func TestGroupWaitFullPairs(t *testing.T) {
	none := func(string) (string, error) { return "", nil }
	g := provider.Group{}
	for _, c := range []struct {
		v    string
		want bool
	}{{"yes", true}, {"no", false}, {" ON ", true}, {"", false}} {
		if err := applyGroupPairs(&g, []string{"wait-full=" + c.v}, none, false); err != nil || g.WaitFull != c.want {
			t.Fatalf("%q: %v %v", c.v, err, g.WaitFull)
		}
	}
	g.WaitFull = true
	if err := applyGroupPairs(&g, []string{"wait-full=maybe"}, none, false); err == nil || !strings.Contains(err.Error(), "wait-full=yes") || !g.WaitFull {
		t.Fatalf("maybe: %v %v", err, g.WaitFull)
	}
}
