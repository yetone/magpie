package gui

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

type slowLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *slowLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *slowLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func heldReadOfSettings(secret string, let chan struct{}) int {
	<-let
	return len(secret)
}

// A page's read that hangs is named in the log with the function it waits
// in, never with what that was called with, and one that is quick is not.
func TestSlowReadSaysWhereItWaits(t *testing.T) {
	var l slowLog
	was := log.Writer()
	log.SetOutput(&l)
	t.Cleanup(func() { log.SetOutput(was) })

	noteSlow("quick", time.Hour)()

	let, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		defer noteSlow("settings", time.Millisecond)()
		heldReadOfSettings("sk-not-for-the-log", let)
	}()
	for end := time.Now().Add(30 * time.Second); !strings.Contains(l.String(), "still at it"); {
		if time.Now().After(end) {
			close(let)
			t.Fatalf("nothing said while the read hung: %q", l.String())
		}
		time.Sleep(time.Millisecond)
	}
	close(let)
	<-over
	got := l.String()
	for _, want := range []string{"slow: settings: still at it after 1ms: ", "chan receive", "gui.heldReadOfSettings < ", "slow: settings: took "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	for _, no := range []string{"quick", "sk-not", "0x", ".go:"} {
		if strings.Contains(got, no) {
			t.Errorf("%q in %q", no, got)
		}
	}
}
