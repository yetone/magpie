package gateway

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// withMaxOutput on a body its request has decoded already reads the few
// members it asks for, not the conversation again: under a cap it takes
// a fraction of one walk over the body (json.Valid's), where
// json.Unmarshal took more than a whole one.
func TestWithMaxOutputReadsAKnownBodyOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector slows each side differently")
	}
	body := largeConversation(provider.Anthropic, "m", 300000)
	var seen struct {
		Model string `json:"model"`
	}
	if err := decodeJSONView(body, &seen); err != nil {
		t.Fatal(err)
	}
	best := func(f func()) time.Duration {
		var b time.Duration
		for i := range 7 {
			start := time.Now()
			f()
			if d := time.Since(start); i == 0 || d < b {
				b = d
			}
		}
		return b
	}
	walk := best(func() { json.Valid(body) })
	capped := best(func() {
		if out := withMaxOutput(provider.Anthropic, body, 64000); len(out) != len(body) {
			t.Fatal("a request under the cap was changed")
		}
	})
	if capped*4 > walk {
		t.Fatalf("withMaxOutput under the cap took %v, a walk over the body %v", capped, walk)
	}
	if n := testenv.AllocsPerRun(20, func() { withMaxOutput(provider.Anthropic, body, 64000) }); n > 2 {
		t.Fatalf("withMaxOutput under the cap: %v allocations", n)
	}
}
