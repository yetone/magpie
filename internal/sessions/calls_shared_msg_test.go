package sessions

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ManTouMT, #9382: two requests can share a Claude message id. Within a
// file claudeCall keeps them apart by their request ids, but across files
// a call was left out for its message id alone, so a request of another
// file that shared one was never counted. A resumed session's copy (the
// same message and request) is still counted once, and so is a copy with
// no request id of a message that had one request.
func TestCallsSharedMessageAcrossFiles(t *testing.T) {
	d := setupCalls(t)
	a := filepath.Join(d.claude, "projects", "-p", "sess1.jsonl")
	writeLines(t, a, claudeMsg("m1", "claude-opus-5-5", 1, 1, 0, 0, 1), claudeMsg("m2", "claude-opus-5-5", 2, 2, 0, 0, 2))
	b := filepath.Join(d.claude, "projects", "-p", "sessB.jsonl")
	own := func(line string) string { return swap(line, `"sessionId":"sess1"`, `"sessionId":"sessB"`) }
	writeLines(t, b,
		// the copy of what sess1 had
		own(claudeMsg("m1", "claude-opus-5-5", 1, 1, 0, 0, 1)),
		own(swap(claudeMsg("m2", "claude-opus-5-5", 2, 2, 0, 0, 2), `"requestId":"req_m2"`, `"requestId":""`)),
		// another request that answered with m1's id
		own(swap(claudeMsg("m1", "claude-opus-5-5", 5, 5, 0, 0, 10), `"requestId":"req_m1"`, `"requestId":"req_other"`)))
	os.Chtimes(a, callT0.Add(2*time.Second), callT0.Add(2*time.Second))
	os.Chtimes(b, callT0.Add(10*time.Second), callT0.Add(10*time.Second))

	cs := Calls(time.Time{})
	in := 0
	for _, c := range cs {
		in += c.Input
	}
	if len(cs) != 3 || in != 1+2+5 {
		t.Fatalf("each request once, the copies left out: %d calls, %d input: %+v", len(cs), in, cs)
	}
}

// The same for calls kept from a file no longer there (withKept): a kept
// request that shares a live call's message id is its own, counted and
// kept, and two kept ones are two. A kept copy of a live call is not
// counted again.
func TestKeptCallsSharedMessage(t *testing.T) {
	d := setupCalls(t)
	a := filepath.Join(d.claude, "projects", "-p", "sess1.jsonl")
	writeLines(t, a, claudeMsg("m1", "claude-opus-5-5", 1, 1, 0, 0, 1))
	os.Chtimes(a, callT0.Add(2*time.Second), callT0.Add(2*time.Second))
	live := Calls(time.Time{})
	if len(live) != 1 || live[0].RequestID != "req_m1" {
		t.Fatalf("live: %+v", live)
	}
	other := func(req string, in int) Call {
		c := live[0]
		c.RequestID, c.Input = req, in
		c.Time = c.Time.Add(time.Second)
		return c
	}
	if _, err := keepCallNumbers([]Call{live[0], other("req_x", 5), other("req_y", 7)}, ""); err != nil {
		t.Fatal(err)
	}
	if n := len(keptCallsOf(time.Time{}, "claude")); n != 3 {
		t.Fatalf("%d kept, want 3", n)
	}
	for range 2 {
		Reset()
		cs := Calls(time.Time{})
		in := 0
		for _, c := range cs {
			in += c.Input
		}
		if len(cs) != 3 || in != 1+5+7 {
			t.Fatalf("live and kept requests once each: %d calls, %d input: %+v", len(cs), in, cs)
		}
	}
	// the kept copy of the live call is taken out; the other two stay
	if n := len(keptCallsOf(time.Time{}, "claude")); n != 2 {
		t.Fatalf("%d kept after reading, want 2", n)
	}
}

// The reporter's own case: msg_shared answered req-first (100 input) and
// req-second (200 input) in one session file, and a resumed session copied
// the first.
func TestCallsSharedMessageReporterCase(t *testing.T) {
	d := setupCalls(t)
	line := func(req string, in, sec int) string {
		return swap(claudeMsg("msg_shared", "claude-opus-5-5", in, 1, 0, 0, sec), `"requestId":"req_msg_shared"`, `"requestId":"`+req+`"`)
	}
	a := filepath.Join(d.claude, "projects", "-p", "sess1.jsonl")
	writeLines(t, a, line("req-first", 100, 1), line("req-second", 200, 2))
	b := filepath.Join(d.claude, "projects", "-p", "sessB.jsonl")
	writeLines(t, b, swap(line("req-first", 100, 1), `"sessionId":"sess1"`, `"sessionId":"sessB"`))
	os.Chtimes(a, callT0.Add(2*time.Second), callT0.Add(2*time.Second))
	os.Chtimes(b, callT0.Add(3*time.Second), callT0.Add(3*time.Second))
	cs := Calls(time.Time{})
	in := 0
	for _, c := range cs {
		in += c.Input
	}
	if len(cs) != 2 || in != 300 {
		t.Fatalf("%d calls, %d input, want 2 and 300: %+v", len(cs), in, cs)
	}
}
