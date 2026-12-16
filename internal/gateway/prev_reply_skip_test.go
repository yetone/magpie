package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestPrevReplyFindsItsEventsPastTheDeltas: with the deltas passed over
// undecoded, a reply's items and end are still found: by the event's
// name, by its type alone, by a type the name contradicts, and by a type
// written with \u escapes.
func TestPrevReplyFindsItsEventsPastTheDeltas(t *testing.T) {
	item0 := `{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"hi response.completed"}]}`
	item1 := `{"type":"function_call","id":"fc_1","call_id":"c1","name":"f","arguments":"{}"}`
	done := func(name, typ string, i int, item string) string {
		return fmt.Sprintf("%sdata: {\"type\":%q,\"output_index\":%d,\"item\":%s}\n\n", name, typ, i, item)
	}
	deltas := func() string {
		var b strings.Builder
		for i := range 50 {
			fmt.Fprintf(&b, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"w%d \\u003cb\\u003e response.completed\"}\n\n", i)
		}
		return b.String()
	}
	end := `{"id":"resp_9","object":"response","status":"completed","output":[]}`
	for name, reply := range map[string]string{
		"named": deltas() + done("event: response.output_item.done\n", "response.output_item.done", 0, item0) + deltas() +
			done("event: response.output_item.done\n", "response.output_item.done", 1, item1) +
			"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":" + end + "}\n\n",
		"typed only": deltas() + done("", "response.output_item.done", 0, item0) + done("", "response.output_item.done", 1, item1) +
			"data: {\"type\":\"response.completed\",\"response\":" + end + "}\n\n",
		"name says delta": done("event: response.output_text.delta\n", "response.output_item.done", 0, item0) +
			done("", "response.output_item.done", 1, item1) +
			"event: response.output_text.delta\ndata: {\"type\":\"response.completed\",\"response\":" + end + "}\n\n",
		"escaped": done("", `response.output_item.done`, 0, item0) + done("", "response.output_item.done", 1, item1) +
			"data: {\"type\":\"response\\u002ecompleted\",\"response\":" + end + "}\n\n",
	} {
		reply = strings.ReplaceAll(reply, `\\u002e`, `.`)
		id, output, ok := prevReply("text/event-stream", []byte(reply))
		if !ok || id != "resp_9" || len(output) != 2 {
			t.Fatalf("%s: %q %d %v", name, id, len(output), ok)
		}
		var a, b any
		json.Unmarshal(output[0], &a)
		json.Unmarshal([]byte(item0), &b)
		if fmt.Sprint(a) != fmt.Sprint(b) || !strings.Contains(string(output[1]), `"fc_1"`) {
			t.Fatalf("%s: %s / %s", name, output[0], output[1])
		}
	}
	// a reply with no end is still not kept
	if _, _, ok := prevReply("text/event-stream", []byte(deltas()+done("", "response.output_item.done", 0, item0))); ok {
		t.Fatal("a reply with no end was kept")
	}
}
