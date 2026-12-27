package browsermcp

import (
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

// TestReadReply: an answer is passed on as far as it came, its length said
// or not, and one whose length is said is read into a buffer of it.
func TestReadReply(t *testing.T) {
	text := strings.Repeat("a picture, ", 200000)
	for _, c := range []struct {
		name string
		said int64
		body string
	}{
		{"said", int64(len(text)), text},
		{"not said", -1, text},
		{"cut off", int64(len(text)) + 5000, text},
		{"none", 0, ""},
		{"said, and nothing came", 5000, ""},
		{"said to be 0", 0, text},
	} {
		got := readReply(&http.Response{ContentLength: c.said, Body: io.NopCloser(strings.NewReader(c.body))})
		if string(got) != c.body {
			t.Errorf("%s: %d bytes of %d", c.name, len(got), len(c.body))
		}
	}
	// a length past the most that is passed on isn't set aside for
	got := readReply(&http.Response{ContentLength: 1 << 50, Body: io.NopCloser(strings.NewReader("little"))})
	if string(got) != "little" {
		t.Errorf("%q", got)
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	readReply(&http.Response{ContentLength: int64(len(text)), Body: io.NopCloser(strings.NewReader(text))})
	runtime.ReadMemStats(&after)
	if took := after.TotalAlloc - before.TotalAlloc; took > uint64(len(text))*3/2 {
		t.Errorf("%d KB set aside for %d KB", took>>10, len(text)>>10)
	}
}
