package bridge

import (
	"testing"
	"time"
)

// What a session's goroutine panics on ends that session, with what it
// held, and not magpie.
func TestASessionThatPanicsEndsAlone(t *testing.T) {
	broke := func(t *testing.T, c *hostClient) {
		t.Helper()
		if st := take(t, c.ended, "the end"); st.Why != "it broke" {
			t.Errorf("ended for %q", st.Why)
		}
		c.b.Close() // which waits for all it started
	}
	t.Run("on a message", func(t *testing.T) {
		c := hostStart(t, Options{Message: func(Message) ([]byte, []byte) { panic("on purpose") }}, nil, nil)
		isOpen(t, c.up)
		if err := c.up.SendText("hello"); err != nil {
			t.Fatal(err)
		}
		broke(t, c)
	})
	t.Run("on whether it may go on", func(t *testing.T) {
		open := make(chan struct{})
		c := hostStart(t, Options{Look: 10 * time.Millisecond, Live: func() ([]byte, bool) {
			select {
			case <-open:
				panic("on purpose")
			default:
				return nil, true
			}
		}}, nil, nil)
		take(t, c.open, "the channel to open")
		close(open)
		broke(t, c)
	})
}
