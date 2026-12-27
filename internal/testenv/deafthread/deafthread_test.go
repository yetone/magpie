//go:build darwin && cgo

package deafthread

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A garbage collection stops every goroutine, and waits for the one that
// spins on the thread no signal reaches. LoseSignal has to end all the
// same. It runs in a process of its own: one that hangs so runs no timer
// of Go's either, -test.timeout's included.
func TestLoseSignalEndsUnderGC(t *testing.T) {
	const child = "MAGPIE_TEST_DEAF_CHILD"
	if os.Getenv(child) != "" {
		go func() {
			time.Sleep(60 * time.Millisecond) // the thread spins for 200
			runtime.GC()
		}()
		if err := LoseSignal(); err != nil {
			t.Fatal(err)
		}
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestLoseSignalEndsUnderGC$", "-test.v")
	cmd.Env = append(os.Environ(), child+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("losing a signal while garbage is collected: %v\n%s", err, out)
	}
}
