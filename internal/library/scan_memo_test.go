package library

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/yetone/magpie/internal/skillscan"
)

// the page opened again while the first check runs asks for the same
// folders: each is read once, and the second asker gets that report
func TestScanWaitsForTheOneRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c reports
		var reads atomic.Int32
		hold := make(chan struct{})
		read := func() *skillscan.Report {
			reads.Add(1)
			<-hold
			return &skillscan.Report{}
		}
		got := make([]*skillscan.Report, 5)
		var wg sync.WaitGroup
		for i := range got {
			wg.Go(func() { got[i] = c.get("a", "1", read) })
		}
		synctest.Wait()
		if n := reads.Load(); n != 1 {
			t.Errorf("read %d times at once", n)
		}
		// another skill isn't held up by it
		if c.get("b", "1", func() *skillscan.Report { return &skillscan.Report{} }) == nil {
			t.Error("no report of another")
		}
		close(hold)
		wg.Wait()
		for i, r := range got {
			if r == nil || r != got[0] {
				t.Errorf("asker %d: %p, the first one's is %p", i, r, got[0])
			}
		}
		if n := reads.Load(); n != 1 {
			t.Errorf("read %d times", n)
		}
		// its files changed: read again
		if c.get("a", "2", read) == got[0] || reads.Load() != 2 {
			t.Error("a changed folder has the old report")
		}
	})
}

// a report made while the check is off stands for nothing, and a read
// that panics leaves nobody waiting
func TestScanKeepsNoReportOfNothing(t *testing.T) {
	var c reports
	reads := 0
	off := func() *skillscan.Report { reads++; return &skillscan.Report{Off: true} }
	c.get("a", "1", off)
	if c.get("a", "1", off); reads != 2 {
		t.Errorf("read %d times", reads)
	}
	func() {
		defer func() { _ = recover() }()
		c.get("a", "1", func() *skillscan.Report { panic("read") })
	}()
	if r := c.get("a", "1", func() *skillscan.Report { return &skillscan.Report{} }); r == nil || r.Off {
		t.Errorf("after a panic: %+v", r)
	}
}
