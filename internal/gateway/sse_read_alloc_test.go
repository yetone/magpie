package gateway

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// readSSE hands fn each event's name and data as the stream has them:
// data lines joined with newlines, one space after "data:" dropped,
// comments and unknown fields skipped, a last event without its blank
// line still handed on.
func TestReadSSEEvents(t *testing.T) {
	stream := ": hello\n" +
		"event: message_start\ndata: {\"a\":1}\n\n" +
		"data:no space\n\n" +
		"event:  spaced  \ndata: one\ndata:\ndata:  two\nid: 7\nretry: 10\n\n" +
		"event: alone\n\n" +
		"\n\n" +
		"data: a\r\ndata: b\r\n\r\n" +
		"event: message_start\ndata: last"
	type ev struct{ event, data string }
	var got []ev
	alive := 0
	err := readSSEAlive(strings.NewReader(stream), func(e, d string) error {
		got = append(got, ev{e, d})
		return nil
	}, func() { alive++ })
	if err != nil {
		t.Fatal(err)
	}
	want := []ev{
		{"message_start", `{"a":1}`},
		{"", "no space"},
		{"spaced", "one\n\n two"},
		{"", "a\nb"},
		{"message_start", "last"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events\n got %q\nwant %q", got, want)
	}
	if alive != len(want)+1 {
		t.Errorf("alive %d times, want %d", alive, len(want)+1)
	}
}

// Reading a stream allocates the data handed on and little else: each
// line was copied out of the scanner, the lines of an event joined into
// another copy, and each stream made its scanner a 64 KB buffer afresh.
func TestReadSSEAllocatesTheData(t *testing.T) {
	var sb strings.Builder
	for i := 0; sb.Len() < 4<<20; i++ {
		fmt.Fprintf(&sb, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"%s\"}}\n\n", strings.Repeat("w", i%200))
		if i%10 == 0 {
			sb.WriteString("event: ping\ndata: {\"type\":\n")
			sb.WriteString("data: \"ping\"}\n\n: keepalive\n\n")
		}
	}
	stream := sb.String()
	read := func() (n int) {
		if err := readSSE(strings.NewReader(stream), func(e, d string) error {
			n += len(d)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	read() // the pool's first buffer
	var data int
	alloc := allocated(func() { data = read() })
	t.Logf("a %d-byte stream with %d bytes of data: %d bytes", len(stream), data, alloc)
	// what is handed on is made at its size class, up to an eighth more
	if alloc > uint64(data+data/8)+256<<10 {
		t.Errorf("reading a %d-byte stream with %d bytes of data allocated %d bytes", len(stream), data, alloc)
	}
}
