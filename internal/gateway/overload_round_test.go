package gateway

import (
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Both members of a group overloaded, each resting its own jittered while
// (restOverload): the one back first is asked in the next round, and the
// other, still resting at that moment but back well inside the group's
// patience, is asked in the round after, not held as the last one left
// with the agent answered 529 (#9367: TestGroupWaitsOutEveryMemberOverloaded
// red about one run in six, whenever b's rest ended before a's). Both
// orders are run: a back first is the old path.
func TestGroupAsksAMemberBackAfterTheRound(t *testing.T) {
	overloaded := reply{529, "", `{"error":{"message":"Our servers are currently overloaded. Please try again later.","code":"server_is_overloaded"}}`}
	for _, c := range []struct {
		name        string
		first, rest float64 // a's rest is jittered first, b's after; set past ±20% so a busy machine's lag between the two can't swap them
	}{
		{"b back first", 3, 0.5},
		{"a back first", 0.5, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			var mu sync.Mutex
			n := 0
			jitter := overloadJitter
			overloadJitter = func() float64 {
				mu.Lock()
				defer mu.Unlock()
				n++
				if n == 1 {
					return c.first
				}
				return c.rest
			}
			t.Cleanup(func() { overloadJitter = jitter })
			a := &scripted{replies: []reply{overloaded, {200, "", chatOK}}}
			b := &scripted{replies: []reply{overloaded, overloaded}}
			scriptedOn(t, "a", provider.Chat, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			code, body := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "hello") || a.n != 2 || b.n > overloadAsks {
				t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
			}
		})
	}
}
