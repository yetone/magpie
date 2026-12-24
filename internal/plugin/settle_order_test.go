package plugin

import (
	"slices"
	"testing"
)

// What the packages above leave running is waited for the last registered
// first: agent's round of the agents' lists begins provider's usage reads,
// so the reads are waited for once no round is left to begin one (#10390).
func TestSettleWaitsNewestFirst(t *testing.T) {
	onSettleMu.Lock()
	was := onSettle
	onSettle = nil
	onSettleMu.Unlock()
	t.Cleanup(func() {
		onSettleMu.Lock()
		onSettle = was
		onSettleMu.Unlock()
	})
	var ran []string
	for _, name := range []string{"provider", "agent"} {
		OnSettle(func() { ran = append(ran, name) })
	}
	Settle()
	if want := []string{"agent", "provider"}; !slices.Equal(ran, want) {
		t.Errorf("waited for %v, want %v", ran, want)
	}
}
