package gateway

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/yetone/magpie/internal/testenv"
)

// prevLongReply is a Responses stream of n text deltas, one message item
// and its end, as a long reply a kept turn reads back.
func prevLongReply(n int) string {
	var b strings.Builder
	b.WriteString("event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_7\",\"status\":\"in_progress\",\"output\":[]}}\n\n")
	for i := range n {
		fmt.Fprintf(&b, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":%d,\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"word%d and more \"}\n\n", i+1, i)
	}
	item := `{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"the whole text"}]}`
	b.WriteString("event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":" + item + "}\n\n")
	b.WriteString("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_7\",\"object\":\"response\",\"status\":\"completed\",\"output\":[]}}\n\n")
	return b.String()
}

// spoolOf is a spool holding s, as a captured reply's.
func spoolOf(t *testing.T, s string) *spool {
	t.Helper()
	sp := &spool{limit: prevReplyMax, pattern: "magpie-prevtest-*"}
	for len(s) > 0 {
		n := min(len(s), 4096)
		sp.add([]byte(s[:n]))
		s = s[n:]
	}
	t.Cleanup(sp.discard)
	return sp
}

// TestPrevReplyInReadsAsWhole: a reply read from its spool is what it was
// read whole: a stream's every shape (TestPrevReplyFindsItsEventsPastTheDeltas'
// with a long one), a whole body's, and one that never completed. Each
// want is what the reply read whole into one buffer gave.
func TestPrevReplyInReadsAsWhole(t *testing.T) {
	for name, c := range map[string]struct {
		ctype, reply string
		id           string
		items        int
	}{
		"long stream":      {"text/event-stream", prevLongReply(3000), "resp_7", 1},
		"stream unnamed":   {"", prevLongReply(5), "resp_7", 1},
		"data first":       {"", strings.TrimPrefix(strings.ReplaceAll(prevLongReply(5), "event: response.output_text.delta\n", ""), "event: response.created\n"), "resp_7", 1},
		"whole body":       {"application/json", `{"id":"resp_3","object":"response","status":"completed","output":[{"type":"message","id":"m","content":[]}]}`, "resp_3", 1},
		"whole failed":     {"application/json", `{"id":"resp_3","object":"response","status":"failed","output":[]}`, "", 0},
		"short body":       {"application/json", `{}`, "", 0},
		"no end":           {"text/event-stream", strings.Split(prevLongReply(5), "event: response.completed")[0], "", 0},
		"escaped type":     {"text/event-stream", "data: {\"type\":\"response\\u002ecompleted\",\"response\":{\"id\":\"resp_e\",\"status\":\"completed\",\"output\":[]}}\n\n", "resp_e", 0},
		"bare error after": {"text/event-stream", prevLongReply(5) + "{\"error\":{\"code\":400,\"message\":\"x\"}}\n", "resp_7", 1},
		"comment first":    {"text/event-stream", ": keepalive\n\n" + prevLongReply(5), "resp_7", 1},
	} {
		wantID, wantOut, wantOK := prevReply(c.ctype, []byte(c.reply))
		if wantID != c.id || wantOK != (c.id != "") || len(wantOut) != c.items {
			t.Fatalf("%s read whole: %q %d items %v, want %q %d items", name, wantID, len(wantOut), wantOK, c.id, c.items)
		}
		r, size, err := spoolOf(t, c.reply).open()
		if err != nil || size != int64(len(c.reply)) {
			t.Fatalf("%s: open %d %v", name, size, err)
		}
		id, out, ok := prevReplyIn(c.ctype, r, size)
		if id != wantID || ok != wantOK || fmt.Sprintf("%s", out) != fmt.Sprintf("%s", wantOut) {
			t.Fatalf("%s: %q %s %v, read whole %q %s %v", name, id, out, ok, wantID, wantOut, wantOK)
		}
		if c.items == 1 && name != "whole body" && !strings.Contains(string(out[0]), "the whole text") {
			t.Fatalf("%s: item %s", name, out[0])
		}
	}
}

// TestPrevReplyInKeepsPastALongLine: a line past the scanner's limit after
// the reply completed stops the scan, not the turn, as read whole.
func TestPrevReplyInKeepsPastALongLine(t *testing.T) {
	reply := prevLongReply(5) + "data: " + strings.Repeat("x", 33<<20) + "\n\n"
	if id, out, ok := prevReplyIn("text/event-stream", strings.NewReader(reply), int64(len(reply))); !ok || id != "resp_7" || len(out) != 1 {
		t.Fatalf("%q %d %v, want resp_7 kept", id, len(out), ok)
	}
}

// TestPrevReplyInReadFails: a spool that can't be read to its end keeps
// no turn, as a read that failed kept none when the reply was read whole.
func TestPrevReplyInReadFails(t *testing.T) {
	reply := prevLongReply(50)
	broken := io.MultiReader(strings.NewReader(reply[:len(reply)-40]), iotest.ErrReader(errors.New("disk gone")))
	if id, _, ok := prevReplyIn("text/event-stream", broken, int64(len(reply))); ok {
		t.Fatalf("a reply whose read failed was kept as %q", id)
	}
	// the end read in full before the failure is no reply either
	broken = io.MultiReader(strings.NewReader(reply), iotest.ErrReader(errors.New("disk gone")))
	if id, _, ok := prevReplyIn("text/event-stream", broken, int64(len(reply))); ok {
		t.Fatalf("a reply whose read failed was kept as %q", id)
	}
	body := `{"id":"resp_3","object":"response","status":"completed","output":[]}`
	broken = io.MultiReader(strings.NewReader(body[:20]), iotest.ErrReader(errors.New("disk gone")))
	if id, _, ok := prevReplyIn("application/json", broken, int64(len(body))); ok {
		t.Fatalf("a body whose read failed was kept as %q", id)
	}
	// a body whole before the failure (its trailing space unread) neither
	broken = io.MultiReader(strings.NewReader(body), iotest.ErrReader(errors.New("disk gone")))
	if id, _, ok := prevReplyIn("application/json", broken, int64(len(body)+3)); ok {
		t.Fatalf("a body whose read failed was kept as %q", id)
	}
}

// TestPrevReplyInHoldsNoWholeStream: a long stream kept for the next turn
// is read from its spool an event at a time. It was read back into one
// buffer of its size (~600 KB here), and each of its 3,000 events copied
// out again as a string.
func TestPrevReplyInHoldsNoWholeStream(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	reading := func(n int) (func(), string) {
		reply := prevLongReply(n)
		sp := spoolOf(t, reply)
		read := func() {
			r, size, err := sp.open()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, ok := prevReplyIn("text/event-stream", r, size); !ok {
				t.Fatal("not read")
			}
		}
		read()
		return read, reply
	}
	// what a read allocates is the same for 300 events as for 3,000: none
	// of it is an event's (each was one string, and the reply one buffer)
	few, _ := reading(300)
	read, reply := reading(3000)
	a, b := testenv.AllocsPerRun(20, few), testenv.AllocsPerRun(20, read)
	if b-a > 4 || b > 200 {
		t.Fatalf("%.0f allocations a reply of 3,000 events, %.0f of 300: want the same, at most 200", b, a)
	}
	// the fewest bytes of a few reads: another test's allocations only add
	least := uint64(1 << 62)
	var m0, m1 runtime.MemStats
	for range 5 {
		runtime.ReadMemStats(&m0)
		read()
		runtime.ReadMemStats(&m1)
		least = min(least, m1.TotalAlloc-m0.TotalAlloc)
	}
	if least > uint64(len(reply))/4 {
		t.Fatalf("%d bytes allocated to read a %d-byte reply, want at most a quarter of it", least, len(reply))
	}
}
