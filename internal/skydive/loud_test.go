package skydive

import (
	"fmt"
	"io"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoudness(t *testing.T) {
	db := func(d float64) float64 { return math.Pow(10, d/20) }
	for _, c := range []struct{ rms, want float64 }{
		{0, 0}, {math.NaN(), 0}, {-1, 0}, {db(-70), 0}, {db(-50), 0}, {db(-35), .5}, {db(-20), 1}, {1, 1}, {4, 1},
	} {
		if got := loudness(c.rms); got != c.want {
			t.Errorf("%v is %v, not %v", c.rms, got, c.want)
		}
	}
}

// The window is told how loud the user is while they are listened to: the
// loudest since the last time, not at every buffer, and nothing of a
// microphone that is closed.
func TestLoud(t *testing.T) {
	p := started(t, Config{})
	var up atomic.Int64
	up.Store(1000)
	p.up = func() time.Duration { return time.Duration(up.Load()) * time.Millisecond }
	hears := func(ms int, level float64) {
		up.Add(int64(ms))
		p.Loud(math.Pow(10, (-50+30*level)/20))
	}
	told := func(want ...float64) {
		t.Helper()
		p.mu.Lock()
		defer p.mu.Unlock()
		var got []float64
		for _, n := range p.notes {
			if n.Note == "loud" {
				got = append(got, n.Level)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("told %v, not %v", got, want)
		}
	}
	mic := func(on bool) {
		t.Helper()
		p.until("the microphone", func() bool { return strings.Contains(p.box.running(), fmt.Sprintf("mic %v", on)) })
	}
	hears(0, 1)
	told() // it isn't listened to
	p.Do(Order{Do: "voice", On: true})
	mic(true)
	hears(100, 0)
	told() // a quiet room is what it shows already
	hears(100, .5)
	told(.5)
	hears(10, 1)
	hears(10, .2)
	told(.5)
	hears(80, .3)
	told(.5, 1) // the loudest since
	hears(100, 1)
	told(.5, 1) // the same again
	p.Do(Order{Do: "mute", On: true})
	mic(false)
	told(.5, 1, 0)
	hears(100, 1) // the last of what was heard
	told(.5, 1, 0)
	p.Do(Order{Do: "mute"})
	mic(true)
	hears(1, .4)
	told(.5, 1, 0, .4)
	p.Do(Order{Do: "pause"})
	mic(false)
	told(.5, 1, 0, .4, 0)
}

// How loud the user is wakes no reader of the view, and is no sign that the
// engine hears its orders.
func TestClientLoud(t *testing.T) {
	told := make(chan float64, 9)
	nr, nw := io.Pipe()
	t.Cleanup(func() { nw.Close() })
	cl := &Client{closeIn: time.Millisecond, Loud: func(l float64) { told <- l }, Spawn: func() (Process, error) {
		or, ow := io.Pipe()
		go io.Copy(io.Discard, or)
		return Process{In: ow, Out: nr, Kill: func() { nw.Close() }}, nil
	}}
	t.Cleanup(cl.Close)
	if err := cl.Do(Order{Do: "start", Config: &Config{}}); err != nil {
		t.Fatal(err)
	}
	stands := func() [2]any {
		cl.mu.Lock()
		defer cl.mu.Unlock()
		return [2]any{cl.view.Seq, cl.heard}
	}
	was := stands()
	for _, want := range []float64{.35, 0} {
		_, _ = io.WriteString(nw, strings.Replace(`{"note":"loud","level":L}`, "L", fmt.Sprint(want), 1)+"\n")
		select {
		case got := <-told:
			if got != want {
				t.Errorf("told %v, not %v", got, want)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the window wasn't told")
		}
	}
	if got := stands(); got != was {
		t.Errorf("the view and the answers went from %v to %v", was, got)
	}
}
