package provider

import (
	"fmt"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

var heldKeySink string

// TestHeldKeyMadeOnce: a provider's held-read key is prefix+id, made once
// an id: a look at a provider's list doesn't build it again.
func TestHeldKeyMadeOnce(t *testing.T) {
	for _, c := range [][2]string{{"fetched:", "relay"}, {"fetched-all:", "relay"}, {"fetched:", ""}, {"fetched:", "a:b"}, {"fetched", ":a:b"}} {
		if got := heldKey(c[0], c[1]); got != c[0]+c[1] {
			t.Fatalf("heldKey(%q, %q) = %q", c[0], c[1], got)
		}
	}
	if raceOn {
		return
	}
	id := fmt.Sprintf("relay-%d", 7)
	heldKey("fetched:", id)
	// kept, as heldOf keeps a key it builds under: a key thrown away is
	// made on the stack, and would pass made each time
	if n := testenv.AllocsPerRun(100, func() { heldKeySink = heldKey("fetched:", id) }); n != 0 {
		t.Fatalf("%v allocations a look, want 0", n)
	}
}

// TestHeldKeysBounded: ids no longer used aren't kept for good.
func TestHeldKeysBounded(t *testing.T) {
	for i := range 3 * heldKeysCap {
		heldKey("fetched:", fmt.Sprint(i))
	}
	heldKeys.RLock()
	n := len(heldKeys.of)
	heldKeys.RUnlock()
	if n > heldKeysCap {
		t.Fatalf("%d keys kept, cap %d", n, heldKeysCap)
	}
	if got := heldKey("fetched:", "x"); got != "fetched:x" {
		t.Fatal(got)
	}
}
