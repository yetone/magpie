package presence

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// long is how long a test waits for something that should come at once,
// before it says that it didn't.
const long = 30 * time.Second

// nextTold is the watch's next answer; ok is false once it is over.
func nextTold(t *testing.T, told <-chan bool) (away, ok bool) {
	t.Helper()
	select {
	case away, ok = <-told:
		return away, ok
	case <-time.After(long):
		t.Fatal("the watch told nothing")
		return false, false
	}
}

func wantTold(t *testing.T, told <-chan bool, want bool, when string) {
	t.Helper()
	if away, ok := nextTold(t, told); !ok || away != want {
		t.Fatalf("%s: away = %v (told %v), want %v", when, away, ok, want)
	}
}

func wantOver(t *testing.T, told <-chan bool, when string) {
	t.Helper()
	if away, ok := nextTold(t, told); ok {
		t.Fatalf("%s: told away = %v, want the watch over", when, away)
	}
}

// wantLeft waits for the client to hang up, passing over what it asks.
func wantLeft[T any](t *testing.T, asks <-chan T, when string) {
	t.Helper()
	late := time.After(long)
	for {
		select {
		case _, ok := <-asks:
			if !ok {
				return
			}
		case <-late:
			t.Fatalf("%s: the client is still connected", when)
		}
	}
}

func TestTellGivesUpWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	told := make(chan bool, 1)
	go func() { told <- tell(ctx, make(chan bool), true) }()
	if ok, _ := nextTold(t, told); ok {
		t.Fatal("told, though nobody listens")
	}
}
