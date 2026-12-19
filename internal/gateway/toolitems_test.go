package gateway

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// TestToolItemsReadOncePerTry: a relayed Responses request's input is
// read once for joinToolRuns, orphanedToolOutputs and pairToolItems
// together when none of them has anything to change, and again only
// after one has written a new body.
func TestToolItemsReadOncePerTry(t *testing.T) {
	reads := 0
	was := toolItemsRead
	toolItemsRead = func(body []byte) *toolItems { reads++; return was(body) }
	t.Cleanup(func() { toolItemsRead = was })

	var items []string
	for i := 0; i < 50; i++ {
		items = append(items,
			fmt.Sprintf(`{"type":"function_call","call_id":"c%d","name":"ls","arguments":"{}"}`, i),
			fmt.Sprintf(`{"type":"function_call_output","call_id":"c%d","output":"%s"}`, i, strings.Repeat("x", 200)))
	}
	body := []byte(`{"model":"m","input":[` + strings.Join(items, ",") + `]}`)
	for _, mode := range [][2]bool{{true, true}, {true, false}, {false, false}} {
		reads = 0
		if got := mendToolItems(body, mode[0], mode[1]); !bytes.Equal(got, body) {
			t.Fatalf("mode %v: an answered conversation changed:\n%s", mode, got)
		}
		if reads != 1 {
			t.Errorf("mode %v: input read %d times, want 1", mode, reads)
		}
	}

	// a call nothing answers: pairToolItems writes a new body, which
	// nothing after it reads again
	lone := []byte(`{"model":"m","input":[{"type":"function_call","call_id":"z","name":"ls","arguments":"{}"}]}`)
	reads = 0
	if got := mendToolItems(lone, true, true); bytes.Equal(got, lone) || !bytes.Contains(got, []byte(`"function_call_output"`)) {
		t.Fatalf("the lone call got no result: %s", got)
	}
	if reads != 1 {
		t.Errorf("lone call: input read %d times, want 1", reads)
	}

	// an output with no call: orphanedToolOutputs writes a new body, and
	// pairToolItems reads that one
	orphan := []byte(`{"model":"m","input":[{"type":"function_call","call_id":"a","name":"ls","arguments":"{}"},{"type":"function_call_output","call_id":"a","output":"ok"},{"type":"function_call_output","output":"note"}]}`)
	reads = 0
	got := mendToolItems(orphan, true, true)
	if !bytes.Contains(got, []byte(`"role":"user"`)) {
		t.Fatalf("the orphaned output stayed: %s", got)
	}
	if reads != 2 {
		t.Errorf("orphaned output: input read %d times, want 2 (before and after the rewrite)", reads)
	}
}
