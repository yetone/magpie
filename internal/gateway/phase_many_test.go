package gateway

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// walkedPhases is what a relayed Responses stream's done messages are to
// say, each found by going through every item added before it: the plain
// way, for the one that doesn't to agree with.
type walkedPhases struct{ added []place }

func (w *walkedPhases) before(a, b place) (yes, ok bool) {
	if a.index >= 0 && b.index >= 0 {
		return a.index < b.index, true
	}
	ai, bi := -1, -1
	for i, at := range w.added {
		if a.id != "" && at.id == a.id && ai < 0 {
			ai = i
		}
		if b.id != "" && at.id == b.id && bi < 0 {
			bi = i
		}
	}
	if ai < 0 || bi < 0 {
		return false, false
	}
	return ai < bi, true
}

func (w *walkedPhases) after(msg place) bool {
	for _, at := range w.added {
		if msg.id != "" && at.id == msg.id {
			continue
		}
		if yes, ok := w.before(msg, at); ok && yes {
			return true
		}
	}
	return false
}

// itemEvent is an output item's added or done event, with no output_index
// for -1 and no id for "".
func itemEvent(what, typ string, at place) string {
	index, id := "", ""
	if at.index >= 0 {
		index = fmt.Sprintf(`"output_index":%d,`, at.index)
	}
	if at.id != "" {
		id = fmt.Sprintf(`"id":%q,`, at.id)
	}
	return fmt.Sprintf(`data: {"type":"response.output_item.%s",%s"item":{%s"type":%q,"role":"assistant"}}`, what, index, id, typ) + "\n\n"
}

// A message done after others were added is commentary by the same rule as
// when each was compared with all of them, whether or not their events say
// their place and their id.
func TestPhaseByPlaceAsWalked(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	commentary, held := 0, 0
	for range 20_000 {
		w, p := walkedPhases{}, &phaseTidy{sse: true}
		some := func() place {
			at := place{index: int64(r.Intn(8)) - 2, id: fmt.Sprint("i", r.Intn(6))}
			at.index = max(at.index, -1)
			if r.Intn(6) == 0 {
				at.id = ""
			}
			return at
		}
		var said strings.Builder
		for range r.Intn(9) {
			at := some()
			ev := itemEvent("added", []string{"message", "function_call"}[r.Intn(2)], at)
			said.WriteString(ev)
			w.added = append(w.added, at)
			if got := string(p.write([]byte(ev))); got != ev {
				t.Fatalf("an added item went as %q, want %q", got, ev)
			}
		}
		msg := some()
		done := itemEvent("done", "message", msg)
		said.WriteString(done)
		got := string(p.write([]byte(done)))
		if w.after(msg) {
			commentary++
			if phase := gjson.Get(strings.TrimPrefix(got, "data: "), "item.phase").String(); phase != phaseCommentary {
				t.Fatalf("the message went as %q, want commentary, after:\n%s", got, said.String())
			}
			continue
		}
		held++
		if got != "" {
			t.Fatalf("the message went on as %q, want it held, after:\n%s", got, said.String())
		}
		// another message done while the first is held
		other := some()
		done = itemEvent("done", "message", other)
		said.WriteString(done)
		got = string(p.write([]byte(done)))
		first := gjson.Get(strings.TrimPrefix(got, "data: "), "item.phase").String()
		if yes, ok := w.before(msg, other); ok && yes {
			if first != phaseCommentary {
				t.Fatalf("the held message went as %q, want commentary, after:\n%s", got, said.String())
			}
			continue
		}
		if got != "" {
			t.Fatalf("%q went on, want both held, after:\n%s", got, said.String())
		}
		rest := strings.Split(string(p.flush()), "\n\n")
		want := ""
		if yes, ok := w.before(other, msg); ok && yes {
			want = phaseCommentary
		}
		if phase := gjson.Get(strings.TrimPrefix(rest[1], "data: "), "item.phase").String(); phase != want {
			t.Fatalf("the second message has the phase %q, want %q, after:\n%s", phase, want, said.String())
		}
	}
	if commentary < 1000 || held < 1000 {
		t.Fatalf("%d messages were commentary and %d held: too few of one to tell", commentary, held)
	}
}

// Many messages, each done after all were added, take as long as reading
// them: each was compared with every item added.
func TestPhasesOfManyMessages(t *testing.T) {
	n := 100_000
	if raceOn {
		n = 20_000
	}
	for name, at := range map[string]func(i int) place{
		"each with its place": func(i int) place { return place{index: int64(i), id: fmt.Sprint("m", i)} },
		"none with its place": func(i int) place { return place{index: -1, id: fmt.Sprint("m", i)} },
	} {
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			for i := range n {
				b.WriteString(itemEvent("added", "message", at(i)))
			}
			// the last first: none added after it, so it is held, and the
			// one before it lets it go
			for i := n - 1; i >= 0; i-- {
				b.WriteString(itemEvent("done", "message", at(i)))
			}
			stream := []byte(b.String())
			inOneGo(t, name, func() {
				p := &phaseTidy{sse: true}
				p.write(stream)
				p.flush()
			})
		})
	}
}

// What waits on a message's phase has a limit of bytes as well as of
// events.
func TestHeldBehindAMessageInBounds(t *testing.T) {
	p := &phaseTidy{sse: true}
	p.write([]byte(itemEvent("added", "message", place{index: 0, id: "m"})))
	if got := p.write([]byte(itemEvent("done", "message", place{index: 0, id: "m"}))); len(got) > 0 {
		t.Fatalf("the message went on as %.80q", got)
	}
	big := []byte(`data: {"type":"response.reasoning_text.delta","delta":"` + strings.Repeat("x", 8<<20) + `"}` + "\n\n")
	for i := range 32 {
		if len(p.write(big)) > 0 {
			if i < 4 {
				t.Fatalf("%d events of 8 MB let the message go", i+1)
			}
			return
		}
	}
	t.Fatal("256 MB wait behind one message")
}
