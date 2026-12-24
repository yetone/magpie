package awake

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

// holds counts what whileAway takes and lets go of, and says each as it
// happens.
type holds struct {
	t      *testing.T
	did    chan string
	mu     sync.Mutex
	refuse error
}

func (h *holds) take() (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.refuse != nil {
		h.did <- "refused"
		return nil, h.refuse
	}
	h.did <- "took"
	return func() { h.did <- "let go" }, nil
}

func (h *holds) refusing(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refuse = err
}

func (h *holds) want(what, when string) {
	h.t.Helper()
	select {
	case did := <-h.did:
		if did != what {
			h.t.Fatalf("%s: %s, want %s", when, did, what)
		}
	case <-time.After(30 * time.Second):
		h.t.Fatalf("%s: nothing was done, want %s", when, what)
	}
}

// wantNow is want for what must be done already, not soon.
func (h *holds) wantNow(what, when string) {
	h.t.Helper()
	select {
	case did := <-h.did:
		if did != what {
			h.t.Fatalf("%s: %s, want %s", when, did, what)
		}
	default:
		h.t.Fatalf("%s: returned before it %s", when, what)
	}
}

func (h *holds) wantNoMore(when string) {
	h.t.Helper()
	select {
	case did := <-h.did:
		h.t.Fatalf("%s: %s", when, did)
	default:
	}
}

func newHolds(t *testing.T) *holds { return &holds{t: t, did: make(chan string, 16)} }

func askAgainAfter(t *testing.T, d time.Duration) {
	t.Helper()
	was := watchAgain
	watchAgain = d
	t.Cleanup(func() { watchAgain = was })
}

func TestHeldOnlyWhileAway(t *testing.T) {
	h := newHolds(t)
	told := make(chan bool)
	over := make(chan struct{})
	release, err := whileAway(h.take, func(ctx context.Context, after time.Duration) (<-chan bool, error) {
		if after != 2*time.Minute {
			t.Errorf("asked to tell after %v", after)
		}
		context.AfterFunc(ctx, func() {
			close(told)
			close(over)
		})
		return told, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.want("took", "before anything is known")
	told <- true // told what it assumed
	told <- false
	h.want("let go", "at the first touch")
	told <- false
	told <- true
	h.want("took", "away")
	told <- true
	told <- false
	h.want("let go", "back")
	told <- true
	h.want("took", "away again")
	release()
	h.wantNow("let go", "released")
	h.wantNoMore("released")
	<-over
}

func TestReleasedWithSomebodyThere(t *testing.T) {
	h := newHolds(t)
	told := make(chan bool)
	release, err := whileAway(h.take, func(ctx context.Context, _ time.Duration) (<-chan bool, error) {
		context.AfterFunc(ctx, func() { close(told) })
		return told, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.want("took", "before anything is known")
	told <- false
	h.want("let go", "at the first touch")
	release()
	h.wantNoMore("released with nothing held")
}

// Where nobody can tell who is there it is held, as it was before, and the
// desktop is asked again: it may start after magpie, or have been restarted
func TestHeldWhereNobodyCanTell(t *testing.T) {
	askAgainAfter(t, time.Millisecond)
	h := newHolds(t)
	watches := make(chan chan bool)
	release, err := whileAway(h.take, func(ctx context.Context, _ time.Duration) (<-chan bool, error) {
		select {
		case told := <-watches:
			if told == nil {
				return nil, errors.New("no desktop")
			}
			return told, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	h.want("took", "before anything is known")
	watches <- nil
	watches <- nil
	h.wantNoMore("nobody can tell")
	first := make(chan bool)
	watches <- first
	first <- false
	h.want("let go", "a desktop that started later")
	close(first) // and ended, with somebody there
	h.want("took", "the desktop is gone")
	second := make(chan bool)
	watches <- second
	second <- false
	h.want("let go", "the desktop is back")
	close(second)
	h.want("took", "gone again")
	release()
	h.wantNow("let go", "released")
	h.wantNoMore("released")
}

func TestRefusedHolds(t *testing.T) {
	refusal := errors.New("Access denied")
	h := newHolds(t)
	h.refusing(refusal)
	if _, err := whileAway(h.take, func(context.Context, time.Duration) (<-chan bool, error) {
		t.Error("watched for a hold that was refused")
		return nil, errors.New("no")
	}); !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
	h.want("refused", "at the start")

	// later there is nobody to return it to
	var said bytes.Buffer
	was := log.Writer()
	log.SetOutput(&said)
	defer log.SetOutput(was)
	h.refusing(nil)
	told := make(chan bool)
	release, err := whileAway(h.take, func(ctx context.Context, _ time.Duration) (<-chan bool, error) {
		context.AfterFunc(ctx, func() { close(told) })
		return told, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.want("took", "before anything is known")
	told <- false
	h.want("let go", "somebody there")
	h.refusing(refusal)
	told <- true
	h.want("refused", "away")
	h.refusing(nil)
	told <- true
	h.want("took", "away, told again")
	release()
	h.wantNow("let go", "released")
	if !strings.Contains(said.String(), "Access denied; the computer may sleep") {
		t.Fatalf("the refusal wasn't said: %q", said.String())
	}
}
