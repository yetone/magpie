package agent

import (
	syncatomic "sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A round SyncCatalogSoon left behind an answer goes on past the test that
// saved: it lists the plugins' models, has their accounts' usage read and
// writes the agents' files, in a folder being removed by then or in the
// next test's (#10390). The settle at a plugin test's end waits for it.
func TestSettleWaitsForARoundBehindASave(t *testing.T) {
	desktopSandbox(t)
	held, begun := make(chan struct{}), make(chan struct{})
	var wrote syncatomic.Bool
	was := syncAgents
	syncAgents = func() []*Agent {
		return []*Agent{{ID: "slow", Name: "Slow", Sync: func() error {
			close(begun)
			<-held
			wrote.Store(true)
			return nil
		}}}
	}
	t.Cleanup(func() { syncAgents = was })
	t.Cleanup(SyncCatalogSettled)

	SyncCatalogSoon()
	<-begun
	settled := make(chan struct{})
	go func() { plugin.Settle(); close(settled) }()
	select {
	case <-settled:
		t.Error("settled with a round still writing the agents' files")
	case <-time.After(time.Second):
	}
	close(held)
	<-settled
	if !wrote.Load() {
		t.Error("settled before the round had written")
	}
}
