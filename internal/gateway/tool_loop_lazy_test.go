package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A conversation in no loop has its newest two turns summed, not every
// turn of its tail: each turn's results were copied into a key and its
// calls' arguments decoded and written again, on every agent request.
func TestToolLoopSumsOnlyWhatItCompares(t *testing.T) {
	const turns, size = 60, 20 << 10
	result := strings.Repeat("x", size)
	msgs := []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "go"}}}}
	for i := range turns {
		id := fmt.Sprintf("c%d", i)
		msgs = append(msgs,
			Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: id, Name: "Read", Args: json.RawMessage(fmt.Sprintf(`{"file_path":"/src/f%d.go","limit":200}`, i))}}},
			Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: result}}})
	}
	var ok bool
	n := allocated(func() { _, ok = toolLoopOf(msgs) })
	if ok {
		t.Fatal("different calls taken for a loop")
	}
	t.Logf("%d turns of %d B results: %d B allocated", turns, size, n)
	if n > size {
		t.Errorf("toolLoopOf allocated %d B for a conversation in no loop: it copied the results of turns it never compared (one is %d B)", n, size)
	}
	// the same newest turn eight times over is still a loop, its turns
	// counted back to the first that differs
	for i := len(msgs) - 16; i < len(msgs); i += 2 {
		msgs[i].Parts[0].Args = json.RawMessage(`{"limit":200,"file_path":"/src/same.go"}`)
	}
	loop, ok := toolLoopOf(msgs)
	if !ok || loop.turns != toolLoopRepeats {
		t.Errorf("a loop of %d turns read as %d (%v)", toolLoopRepeats, loop.turns, ok)
	}
}
