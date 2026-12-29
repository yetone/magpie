package ear

import (
	"context"
	"strings"
	"testing"
)

// What the gateway panics on while it asks for the words costs that piece.
func TestATranscriberThatPanics(t *testing.T) {
	asked := 0
	e, got := listening(t, func(context.Context, []byte) (string, error) {
		if asked++; asked == 1 {
			panic("on purpose")
		}
		return "open the page", nil
	})
	voice := make([]int16, rate)
	e.give(voice)
	if h := next(t, got); h.err == nil || !strings.Contains(h.err.Error(), "magpie broke") {
		t.Errorf("the first: %q (%v)", h.text, h.err)
	}
	e.give(voice)
	if h := next(t, got); h.text != "open the page" {
		t.Errorf("the next: %q (%v)", h.text, h.err)
	}
}

// One that panics on what it is told of ends the ear, and says so.
func TestAnEarThatPanicsEnds(t *testing.T) {
	got := make(chan heard, 1)
	e, err := New(Options{
		Context: t.Context(),
		Words:   func(context.Context, []byte) (string, error) { return "open the page", nil },
		Heard:   func(string) { panic("on purpose") },
		Failed:  func(err error) { got <- heard{err: err} },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	e.give(make([]int16, rate))
	if h := next(t, got); h.err == nil {
		t.Error("nothing is said of it")
	}
	<-e.ctx.Done()
}
