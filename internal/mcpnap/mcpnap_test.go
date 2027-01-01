package mcpnap

import (
	"testing"
	"time"
)

func TestNote(t *testing.T) {
	at := time.UnixMilli(1_800_000_000_123)
	for _, kept := range []string{"", `{"a": "b c"}`, " \n"} {
		n := note{1500 * time.Millisecond, at, kept}
		if got, ok := readNote(n.String()); !ok || got.waited != n.waited || !got.at.Equal(at) || got.kept != kept {
			t.Errorf("%q read back as %+v, %v", n.String(), got, ok)
		}
	}
	for _, s := range []string{"", "5", "5 6", "x 6 kept", "5 x kept"} {
		if n, ok := readNote(s); ok {
			t.Errorf("%q read as %+v", s, n)
		}
	}
}

func TestWokenOftenNapsLater(t *testing.T) {
	at := time.UnixMilli(1_800_000_000_000)
	for _, c := range []struct{ waited, slept, want time.Duration }{
		{quiet, time.Second, 2 * quiet},
		{2 * quiet, restful - time.Second, 4 * quiet},
		{restful, time.Second, restful},
		{restful, restful, quiet},
		{0, time.Second, quiet},
		{2 * quiet, -time.Hour, quiet}, // the clock was set back
	} {
		if got := (note{waited: c.waited, at: at}).next(at.Add(c.slept)); got != c.want {
			t.Errorf("waited %v, slept %v: waits %v, want %v", c.waited, c.slept, got, c.want)
		}
	}
}
