package skydive

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// A reader that doesn't read holds nobody up, and gets every note in order
// once it does.
func TestNotesNeverWait(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	n := newNotes(w)
	put := make(chan struct{})
	go func() {
		for i := range 500 {
			n.put(Note{Note: "trace", Event: fmt.Sprint(i)})
		}
		close(put)
	}()
	select {
	case <-put:
	case <-time.After(20 * time.Second):
		t.Fatal("put waits for the reader")
	}
	s := bufio.NewScanner(r)
	for i := range 500 {
		var v Note
		if !s.Scan() || json.Unmarshal(s.Bytes(), &v) != nil || v.Event != fmt.Sprint(i) {
			t.Fatalf("note %d read as %q", i, s.Text())
		}
	}
	n.flush(20 * time.Second)
	if n.busy {
		t.Error("still writing after flush")
	}
}

func TestOrdersNotRead(t *testing.T) {
	p := newPlay(t)
	p.Orders(strings.NewReader(`{"do":"start","config":{"speed":1}}
{"do":"dance"}
{"do":"status"}`), nil)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.notes) != 3 || p.notes[0].Reason != "invalid_order" || p.notes[1].Reason != "invalid_order" || len(p.notes[2].Displays) != 2 {
		t.Errorf("told %+v", p.notes)
	}
}
