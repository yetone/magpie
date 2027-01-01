package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestPhaseTidyDeltaAllocatesNothing: a delta relayed through phaseTidy,
// most of a long reply's events, is passed on with no allocation; its
// type was copied out of every one.
func TestPhaseTidyDeltaAllocatesNothing(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	p := &phaseTidy{sse: true}
	ev := []byte(`data: {"type":"response.output_text.delta","item_id":"m1","output_index":0,"content_index":0,"delta":"word <b>"}` + "\n\n")
	if a := testenv.AllocsPerRun(200, func() { p.event(ev) }); a != 0 {
		t.Fatalf("%.0f allocations a delta, want 0", a)
	}
}

// TestPhaseTidyReadsEveryTypeSpelling: an event's type read in place is
// the type, however it is written: with \u escapes, after the rest of the
// event, and in an event long enough to be looked into member by member.
func TestPhaseTidyReadsEveryTypeSpelling(t *testing.T) {
	long := strings.Repeat("long words ", 4000) // past validMemoMin
	last := func(ev string) string {            // the type moved to the end
		head, rest, _ := strings.Cut(ev, `"type":"`)
		typ, rest, _ := strings.Cut(rest, `",`)
		return head + rest[:len(rest)-1] + `,"type":"` + typ + `"}`
	}
	for _, tc := range []struct {
		name string
		edit func(string) string
	}{
		{"escaped", func(ev string) string {
			return strings.NewReplacer(`"response.output_item.done"`, `"response.output_item.done"`, `"response.completed"`, `"response.completed"`, `"response.output_item.added"`, `"response.output_item.added"`).Replace(ev)
		}},
		{"type last", last},
		{"long", func(ev string) string {
			return strings.Replace(ev, `"Checking."`, `"`+long+`"`, 1)
		}},
		{"long, type last", func(ev string) string {
			return last(strings.Replace(strings.Replace(ev, `"Checking."`, `"`+long+`"`, 1), `"status":"completed"`, `"status":"completed","note":"`+long+`"`, 1))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var evs []string
			for _, ev := range []string{evMsg, evRsAdd, evRs, evFcAdd, evDone} {
				evs = append(evs, "data: "+tc.edit(strings.TrimPrefix(ev, "data: ")))
			}
			body := tidied(t, true, sse(evs...))
			streamed, ended := phases(body)
			if strings.Join(streamed, ",") != "commentary" || strings.Join(ended, ",") != "final_answer" {
				t.Fatalf("streamed %q, ended %q; want commentary, final_answer\n%.600s", streamed, ended, body)
			}
		})
	}
}
