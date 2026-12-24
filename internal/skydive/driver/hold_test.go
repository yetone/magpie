package driver

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/skydive/turn"
)

// asker is a session whose pictures are asked for on the channel, and are
// the test's to give.
func asker(t *testing.T) (*Driver, chan string) {
	t.Helper()
	asks := make(chan string, 1000)
	d := New(t.Context(), Options{Tell: func(b []byte) error {
		if r, err := turn.ParseRequest(b); err == nil && r.ID != "" {
			asks <- r.ID
		}
		return nil
	}})
	t.Cleanup(d.Close)
	return d, asks
}

func awaits(t *testing.T, asks chan string) string {
	t.Helper()
	select {
	case id := <-asks:
		return id
	case <-time.After(20 * time.Second):
		t.Fatal("no picture was asked for")
		return ""
	}
}

// says is the event of the user saying text.
func says(text string) []byte {
	b, _ := json.Marshal(map[string]string{"type": "input.text.append", "text": text})
	return b
}

func total(s []string) (n int) {
	for _, v := range s {
		n += len(v)
	}
	return n
}

// What a user says while a picture is waited for is held in no more than
// the history has of it, the newest first.
func TestHoldsWhatIsSaidMeanwhile(t *testing.T) {
	d, asks := asker(t)
	d.Hear(says("begin"))
	awaits(t, asks)
	for i := range 1000 {
		d.Hear(says(fmt.Sprintf("%d %s", i, strings.Repeat("x", 1000))))
	}
	held := func() []string {
		d.mu.Lock()
		defer d.mu.Unlock()
		var texts []string
		for _, l := range d.texts {
			texts = append(texts, l.text)
		}
		return texts
	}
	got := held()
	if n := total(got); n > words || n < words-2000 {
		t.Errorf("%d bytes are held, want up to %d", n, words)
	}
	if len(got) == 0 || !strings.HasPrefix(got[len(got)-1], "999 ") {
		t.Error("the newest isn't")
	}
	d.Hear(says(strings.Repeat("y", 2*words)))
	if got := held(); len(got) != 1 || len(got[0]) != 2*words {
		t.Errorf("a long one is held as %d of %d bytes", len(got), total(got))
	}
	d.Hear(says("short"))
	if got := held(); len(got) != 1 || got[0] != "short" {
		t.Errorf("after it %d of %d bytes are held", len(got), total(got))
	}
}

// The history is kept short while the model is never asked, as the user
// goes on speaking.
func TestHistoryWithoutAnAsk(t *testing.T) {
	d, asks := asker(t)
	d.o.Model = nil // asking it panics
	speaks := func(i int) { d.Hear(says(fmt.Sprintf("%d %s", i, strings.Repeat("x", 1000)))) }
	speaks(0)
	const last = 60 // a task has more steps
	for i := range last {
		id := awaits(t, asks)
		speaks(i + 1)
		for _, e := range (turn.Still{ID: id, Width: 10, Height: 10, Type: turn.StillType, At: time.Now(), Data: []byte("a picture")}).Events() {
			d.Hear(e)
		}
	}
	awaits(t, asks) // the last of them is read
	d.Close()
	n := 0
	for _, l := range d.log {
		n += len(l.text)
	}
	if n > words+2000 {
		t.Errorf("the history has %d bytes, want up to %d", n, words)
	}
	if l := d.log[len(d.log)-1]; !l.user || !strings.HasPrefix(l.text, fmt.Sprint(last, " ")) {
		t.Errorf("it ends with %.20q", l.text)
	}
}

// A client's code for what it didn't do is told to the model cut short.
func TestLongCode(t *testing.T) {
	d, _ := asker(t)
	d.mu.Lock()
	d.waits = map[string]bool{"a": true}
	d.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"type": "computer.command.results", "results": []any{map[string]any{"command_id": "a", "status": "failed", "code": strings.Repeat("no_", 50_000)}}})
	d.Hear(b)
	d.mu.Lock()
	defer d.mu.Unlock()
	if n := len(d.failed); n < codes || n > codes+3 || !strings.HasPrefix(d.failed, "no_no_") {
		t.Errorf("it is %d bytes: %.20q", n, d.failed)
	}
}
