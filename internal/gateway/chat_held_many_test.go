package gateway

import (
	"fmt"
	"testing"
)

// TestManyCallsHeldAreFoundAtOnce: a reply that begins many calls before
// the first one's arguments are whole holds each of them, and a fragment
// finds its own without reading every one held before it.
func TestManyCallsHeldAreFoundAtOnce(t *testing.T) {
	calls := 60_000 // fewer than a reply may have (placesMost)
	if raceOn {     // each event costs some ten times as much there
		calls = 40_000
	}
	begins, goes := make([]string, calls), make([]string, calls)
	for i := range calls {
		begins[i] = fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":"c%d","function":{"name":"Read","arguments":"{"}}]}}]}`, i, i)
		goes[i] = fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"function":{"arguments":"}"}}]}}]}`, i)
	}
	inOneGo(t, "a reply of many calls begun before the first is whole", func() {
		d := &chatDecoder{started: true, tool: -1, choice: "0", past: true}
		began, args := 0, 0
		emit := func(ev Event) {
			switch ev.Kind {
			case KToolStart:
				began++
			case KToolArgs:
				args += len(ev.Text)
			}
		}
		for _, chunks := range [][]string{begins, goes} {
			for _, c := range chunks {
				if err := d.decode(c, emit); err != nil {
					t.Fatal(err)
				}
			}
		}
		d.giveHeld(emit)
		if began != calls || args != 2*calls {
			t.Fatalf("%d calls with %d bytes of arguments, want %d with %d", began, args, calls, 2*calls)
		}
	})
}
