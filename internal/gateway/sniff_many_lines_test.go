package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// manyLined is a response.completed of about n bytes sent over many data
// lines, one tool a line, as a relay that pretty-prints its events sends
// it. The tools' words hold brackets, quotes and backslashes in strings,
// which close nothing.
func manyLined(n int) string {
	var b strings.Builder
	b.WriteString("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_lines\",\"tools\":[\n")
	for b.Len() < n {
		b.WriteString("data:   {\"name\":\"tool\",\"description\":\"Reads a record: {\\\"id\\\": [1]} or }]\\\\\"},\n")
	}
	b.WriteString("data:   {\"name\":\"last\"}\ndata: ],\ndata: \"usage\":{\"input_tokens\":313185,\"output_tokens\":107}}}\n\n")
	return b.String()
}

// An event past a megabyte keeps its usage when it comes over many data
// lines too (#5505), and what the stream says after it is read: a relay
// that ends its events with one newline has each line read as a whole.
func TestSniffManyLinedEventPastOneMiB(t *testing.T) {
	stream := manyLined(3 << 20)
	s := newSniffer(provider.Responses, "text/event-stream")
	inChunks(s, stream)
	if u := s.usage(); u.Input != 313185 || u.Output != 107 || u.ResponseID != "resp_lines" {
		t.Fatalf("usage %+v", u)
	}
	if !s.whole() {
		t.Fatal("the stream's last event wasn't seen")
	}
	inChunks(s, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r2\",\"usage\":{\"input_tokens\":9,\"output_tokens\":2}}}\n")
	// s.u, not usage(): the line is read as it comes, not at the end
	if u := s.u; u.Input != 9 || u.Output != 2 || u.ResponseID != "r2" {
		t.Fatalf("usage of the next line %+v", u)
	}
}

// What a data line closes is read as JSON reads it: a bracket in a string,
// after an escaped quote or an escaped backslash, closes nothing, and the
// event is parsed when the line that ends the value comes, with no blank
// line after it. Lines that closed what they opened and are not one value
// are never one, as json.Valid read them on every line.
func TestSniffManyLinedEventEndsWhereItsValueDoes(t *testing.T) {
	for _, c := range []struct {
		name, stream string
		in           int
	}{
		{"brackets in strings", "data: {\"a\":\"}]\",\ndata: \"b\":\"\\\"}\",\ndata: \"c\":\"\\\\\",\ndata: \"response\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}}\n", 7},
		{"white space first", "data:   \ndata: {\"response\":{\"usage\":\ndata: {\"input_tokens\":7,\"output_tokens\":3}}}\n", 7},
		{"closed and not a value", "data: [DONE\ndata: ]\ndata: {\"response\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}}\n", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSniffer(provider.Responses, "text/event-stream")
			for i := 0; i < len(c.stream); i += 5 {
				s.write([]byte(c.stream[i:min(i+5, len(c.stream))]))
			}
			// s.u, not usage(), which reads what is held at the end
			if u := s.u; u.Input != c.in {
				t.Fatalf("usage %+v before the blank line", u)
			}
		})
	}
}

// An event of megabytes over tens of thousands of data lines is read
// once, not from its start on every line: asking json.Valid on each line
// took minutes at 4 MiB, and the cap now lets an event reach 32 (#5505).
// The bound leaves a slow machine a hundred times what a read takes.
func TestSniffManyLinedEventIsReadOnce(t *testing.T) {
	stream := manyLined(4 << 20)
	s := newSniffer(provider.Responses, "text/event-stream")
	start := time.Now()
	inChunks(s, stream)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("%v to read a 4 MiB event", took)
	}
	if u := s.usage(); u.Input != 313185 {
		t.Fatalf("usage %+v", u)
	}
}
