package agent

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// joinedLookKey is lookKey as it was made before it was held.
func joinedLookKey(a *Agent, what string) string {
	return strings.Join([]string{"agent look", what, a.ID, a.WSL, a.Path, a.Dir, a.Bin}, "\x00")
}

// A held key is the key the parts make, for every agent and every fill
// of the map, past its cap too.
func TestLookKeyHeldAsJoined(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	word := func() string {
		if r.IntN(4) == 0 {
			return ""
		}
		return fmt.Sprintf("w%d", r.IntN(50))
	}
	var agents []*Agent
	for range 3 * lookKeysCap {
		agents = append(agents, &Agent{ID: word(), WSL: word(), Path: word(), Dir: word(), Bin: word()})
	}
	for round := range 3 {
		for _, a := range agents {
			for _, what := range []string{"detected", "shared", ""} {
				if got, want := a.lookKey(what), joinedLookKey(a, what); got != want {
					t.Fatalf("round %d: lookKey(%q) of %+v = %q, want %q", round, what, a, got, want)
				}
			}
		}
		lookKeys.RLock()
		n := len(lookKeys.of)
		lookKeys.RUnlock()
		if n > lookKeysCap {
			t.Fatalf("%d keys held, more than %d", n, lookKeysCap)
		}
	}
}

// Two agents with the same parts share a key; one part apart, they don't.
func TestLookKeyApartByEveryPart(t *testing.T) {
	base := Agent{ID: "claude", WSL: "Ubuntu", Path: "/p", Dir: "/d", Bin: "claude"}
	k := base.lookKey("detected")
	if same := base; same.lookKey("detected") != k {
		t.Fatalf("same parts, other key")
	}
	if base.lookKey("shared") == k {
		t.Fatalf("other what, same key %q", k)
	}
	for i, change := range []func(*Agent){
		func(a *Agent) { a.ID = "codex" },
		func(a *Agent) { a.WSL = "" },
		func(a *Agent) { a.Path = "/q" },
		func(a *Agent) { a.Dir = "/e" },
		func(a *Agent) { a.Bin = "claude2" },
	} {
		other := base
		change(&other)
		if other.lookKey("detected") == k {
			t.Fatalf("part %d changed, same key %q", i, k)
		}
	}
}

// An agent looked at again makes no string: Agents are built anew for
// every list, and the key was joined again for each, ~100 a Providers
// refresh.
func TestLookKeyMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	a := &Agent{ID: "claude", Path: "/usr/local/bin/claude", Dir: "/Users/x/.claude", Bin: "claude"}
	a.lookKey("detected")
	again := &Agent{ID: "claude", Path: "/usr/local/bin/claude", Dir: "/Users/x/.claude", Bin: "claude"}
	if n := testenv.AllocsPerRun(100, func() { again.lookKey("detected") }); n != 0 {
		t.Fatalf("lookKey of an agent looked at before: %v allocations, want none", n)
	}
}

func TestLookKeyHeldConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 2000 {
				a := &Agent{ID: fmt.Sprintf("a%d", (i+g)%300), Bin: "b"}
				if a.lookKey("detected") != joinedLookKey(a, "detected") {
					t.Error("wrong key")
					return
				}
			}
		}()
	}
	wg.Wait()
}
