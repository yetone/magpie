package usage

import (
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// mergeDirect copied every session-file row in the period into a slice of
// its own before summing them. On All that was the whole history, at every
// poll of the Usage page (~2.6 GB of rows at the peak, on a test Mac's
// history), and the summing reads each row once anyway: it now reads them
// where they lie. The sums are the same.
func TestMergeDirectReadsRowsInPlace(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	const n = 4096
	rows := make([]Row, 0, n+2)
	for i := range n {
		var r Row
		r.Source, r.Time = "log", now.Add(-time.Duration(i)*time.Second)
		r.Agent, r.Provider, r.Model, r.Session = "codex", "codex", "gpt-6", "s"
		r.Input, r.Output = 10, 1
		rows = append(rows, r)
	}
	// a gateway row and one before the period are left out
	var gw, old Row
	gw.Source, gw.Time, gw.Agent, gw.Input = "gateway", now, "codex", 1000
	old.Source, old.Time, old.Agent, old.Input = "log", now.AddDate(0, 0, -2), "codex", 1000
	rows = append(rows, gw, old)

	s := mergeDirect(Summary{}, Today, now, rows, 100)
	if s.Calls != n || s.Input != 10*n || s.Output != n {
		t.Fatalf("merged %+v, want %d calls of 10 in, 1 out", s.Totals, n)
	}
	if len(s.Agents) != 1 || s.Agents[0].Calls != n || len(s.Sessions) != 1 || s.Sessions[0].Calls != n {
		t.Fatalf("agents %+v sessions %+v", s.Agents, s.Sessions)
	}
	if raceOn {
		return
	}
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	mergeDirect(Summary{}, Today, now, rows, 100)
	runtime.ReadMemStats(&b)
	copied := uint64(n) * uint64(unsafe.Sizeof(Row{}))
	if got := b.TotalAlloc - a.TotalAlloc; got > copied/4 {
		t.Fatalf("merging %d rows allocated %d bytes; a copy of them is %d", n, got, copied)
	}
}
