package gui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// resetReaching ends every loop keepReaching ran and forgets them.
func resetReaching() {
	reaching.Lock()
	if reaching.cancel != nil {
		reaching.cancel()
	}
	reaching.runs, reaching.ctx, reaching.cancel, reaching.paused = nil, nil, nil, false
	reaching.Unlock()
	reaching.done.Wait()
}

// aLoop is a loop for keepReaching that counts its runs and says whether
// one is running.
type aLoop struct {
	starts, running atomic.Int32
	ctx             atomic.Pointer[context.Context] // its last run's
}

func (l *aLoop) run(ctx context.Context) {
	l.ctx.Store(&ctx)
	l.starts.Add(1)
	l.running.Add(1)
	defer l.running.Add(-1)
	<-ctx.Done()
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what)
}

// #8280: the loops that reach other computers end as a handover begins,
// one kept meanwhile waits, and both run again once the handover stayed.
func TestReachingLoopsPauseForAHandover(t *testing.T) {
	resetReaching()
	t.Cleanup(resetReaching)
	var a, b aLoop
	keepReaching(a.run)
	waitFor(t, "the loop never ran", func() bool { return a.running.Load() == 1 })

	pauseReaching()
	waitFor(t, "the loop ran on through the handover", func() bool { return a.running.Load() == 0 })
	keepReaching(b.run)
	time.Sleep(50 * time.Millisecond)
	if b.starts.Load() != 0 {
		t.Fatal("a loop kept during the handover ran")
	}

	resumeReaching()
	waitFor(t, "the loops didn't run again", func() bool { return a.running.Load() == 1 && b.running.Load() == 1 })
	if a.starts.Load() != 2 || b.starts.Load() != 1 {
		t.Errorf("runs: %d and %d, want 2 and 1", a.starts.Load(), b.starts.Load())
	}
	resumeReaching() // not paused: nothing more
	time.Sleep(50 * time.Millisecond)
	if a.starts.Load() != 2 {
		t.Errorf("a second resume ran the loop again: %d runs", a.starts.Load())
	}
}
