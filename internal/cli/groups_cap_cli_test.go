package cli

import (
	"strings"
	"testing"
)

// cap= holds a group's member to some requests at once (sloceanxc on X):
// it sets those it names and keeps the rest, 0 takes one's off, the group
// shows each member's, and one outside 0 to 1000 or not in the group is
// refused.
func TestGroupCapCLI(t *testing.T) {
	groupsHome(t)
	g, err := addGroup("Held", []string{"models=a/m:high,b/vendor/m", "cap=a/m:high=3"})
	if err != nil {
		t.Fatal(err)
	}
	if g.MemberCap("a/m:high") != 3 || g.MemberCap("b/vendor/m") != 0 {
		t.Fatalf("caps %v", g.Caps)
	}
	out, err := said(t, func() error { return showGroup(g) })
	if err != nil || !strings.Contains(out, "· 3 at once") || strings.Count(out, "at once") != 1 {
		t.Fatalf("shown %v:\n%s", err, out)
	}
	if g, err = setGroup("held", []string{"cap=b/vendor/m=5"}); err != nil || g.MemberCap("a/m:high") != 3 || g.MemberCap("b/vendor/m") != 5 {
		t.Fatalf("cap=b/vendor/m=5: %v %v", g.Caps, err)
	}
	if g, err = setGroup("held", []string{"cap=a/m:high=0"}); err != nil || g.MemberCap("a/m:high") != 0 || g.MemberCap("b/vendor/m") != 5 {
		t.Fatalf("cap=a/m:high=0: %v %v", g.Caps, err)
	}
	for _, bad := range []string{"cap=b/vendor/m=-1", "cap=b/vendor/m=1001", "cap=b/vendor/m", "cap=c/m=2"} {
		if _, err := setGroup("held", []string{bad}); err == nil {
			t.Fatalf("%s taken", bad)
		}
	}
	if g, err = setGroup("held", []string{"cap="}); err != nil || len(g.Caps) != 0 {
		t.Fatalf("cap= %v %v", g.Caps, err)
	}
}
