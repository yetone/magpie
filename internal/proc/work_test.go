package proc

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// Work goes up by about what this process computes, and stays where it is,
// or near it, while it only waits: the units of three systems.
func TestWork(t *testing.T) {
	at := func() time.Duration {
		t.Helper()
		d, err := Work(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		if _, err := Work(os.Getpid()); err != ErrNoWork {
			t.Fatalf("on %s: %v, want ErrNoWork", runtime.GOOS, err)
		}
		return
	}
	before := at()
	// spun for as long as it takes, on a busy machine too: what is measured
	// is the processor's time, and a wrong unit is 40 times off or more
	var n uint64
	start := time.Now()
	for at()-before < 300*time.Millisecond {
		for i := range uint64(1 << 20) {
			n = n*31 + i
		}
		if time.Since(start) > time.Minute {
			t.Fatalf("a minute of work counts as %v (%d)", at()-before, n)
		}
	}
	// other goroutines and the runtime's own threads use some besides
	if took := time.Since(start); took < 300*time.Millisecond/time.Duration(runtime.NumCPU()) {
		t.Errorf("300ms of processor time in %v on %d processors (%d)", took, runtime.NumCPU(), n)
	}
}

func TestWorkOfNoProcess(t *testing.T) {
	if d, err := Work(1<<30 + 7); err == nil {
		t.Errorf("a process that isn't there has used %v", d)
	}
}
