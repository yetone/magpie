package gateway

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// respTidyStream is a Responses stream of n text deltas with a reasoning
// item magpie makes over, an event outside the enum and a keepalive, as a
// reply to a client that isn't Codex goes through the Responses tidies.
func respTidyStream(n int) string {
	var b strings.Builder
	b.WriteString("event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\",\"output\":[]}}\n\n")
	b.WriteString("event: codex.rate_limits\ndata: {\"type\":\"codex.rate_limits\",\"primary\":{}}\n\n")
	b.WriteString("event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"id\":\"rs_1\",\"type\":\"reasoning\",\"summary\":[],\"content\":[{\"type\":\"reasoning_text\",\"text\":\"thinking it over\"}]}}\n\n")
	b.WriteString("event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"output_index\":1,\"item\":{\"id\":\"msg_1\",\"type\":\"message\"}}\n\n")
	for i := range n {
		fmt.Fprintf(&b, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":%d,\"item_id\":\"msg_1\",\"output_index\":1,\"content_index\":0,\"delta\":\"word%d \"}\r\n\r\n", i+4, i)
	}
	b.WriteString("event: keepalive\ndata: {\"type\":\"keepalive\"}\n\n")
	b.WriteString("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"output\":[{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[]}]}}\n\n")
	return b.String()
}

// respTidies runs stream through the Responses tidies, step bytes a write,
// the caller's buffer written over after each, as a reply's read buffer is.
func respTidies(stream string, step int) []byte {
	made, ids, enum := &reasoningTidy{sse: true}, &idTidy{}, &responsesEnumTidy{}
	defer func() { made.buf.free(); ids.buf.free(); enum.buf.free() }()
	var got []byte
	read := make([]byte, step)
	for i := 0; i < len(stream); i += step {
		b := read[:copy(read, stream[i:min(i+step, len(stream))])]
		got = append(got, enum.write(ids.write(made.write(b)))...)
		clear(b)
	}
	got = append(got, enum.write(ids.write(made.flush()))...)
	got = append(got, enum.write(ids.flush())...)
	return append(got, enum.flush()...)
}

// TestResponsesTidiesHandOnViews: the Responses tidies hand each other
// views of what they hold, so a stream comes out the same however its
// writes fall: the reasoning item made over, the event outside the enum
// gone, the keepalive a comment, every other line as it came.
func TestResponsesTidiesHandOnViews(t *testing.T) {
	stream := respTidyStream(40)
	whole := respTidies(stream, len(stream))
	if bytes.Contains(whole, []byte("codex.rate_limits")) || !bytes.Contains(whole, []byte(": keepalive\n\n")) || bytes.Contains(whole, []byte(`"reasoning_text"`)) {
		t.Fatalf("not tidied:\n%s", whole)
	}
	if !bytes.Contains(whole, []byte("\"delta\":\"word39 \"}\r\n\r\n")) || !bytes.Contains(whole, []byte(`"id":"msg_1"`)) {
		t.Fatalf("a line lost:\n%s", whole)
	}
	for _, step := range []int{1, 3, 7, 64, 333, 4096} {
		if got := respTidies(stream, step); !bytes.Equal(got, whole) {
			t.Fatalf("written %d bytes at a time:\n%s\nwant\n%s", step, got, whole)
		}
	}
}

// TestResponsesTidiesCopyNoEvent: what a stream allocates going through
// the Responses tidies is the same for 3,000 events as for 300. Each
// event's lines were copied out of the reasoning tidy and split into a
// slice for the enum's lookup, and its data copied for the id tidy's.
func TestResponsesTidiesCopyNoEvent(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	run := func(n int) float64 {
		stream := respTidyStream(n)
		return testenv.AllocsPerRun(20, func() { respTidies(stream, 4096) })
	}
	few, many := run(300), run(3000)
	if many-few > 60 {
		t.Fatalf("%.0f allocations for 3,000 events, %.0f for 300: want about the same", many, few)
	}
}
