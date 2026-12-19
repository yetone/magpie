package gateway

import (
	"bytes"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// replyStream is a long streamed Responses reply as magpie writes one:
// reasoning, text and a call, each in deltas, then its end. crlf ends
// its lines with \r\n, unnamed leaves out the event lines, and the rest
// put in what an event filter could get wrong: comments, a last event
// with no blank line after it, kept types written with \u escapes, and a
// delta longer than an event is held, and an end that names no items,
// which are then read from their done events. Every delta has HTML in it, which
// encoding/json writes as \u003c, \u003e and \u0026.
func replyStream(crlf, unnamed, comments, openEnd, escapedDone, longDelta, bareEnd bool) string {
	var b strings.Builder
	seq := 0
	ev := func(name string, v map[string]any) {
		v["type"], v["sequence_number"] = name, seq
		seq++
		s := string(sseBytes(name, v))
		if unnamed {
			s = s[strings.Index(s, "data:"):]
		}
		b.WriteString(s)
		if comments && seq%7 == 0 {
			b.WriteString(": keepalive\n\n")
		}
	}
	ev("response.created", map[string]any{"response": map[string]any{"id": "resp_1", "status": "in_progress", "output": []any{}}})
	rs := map[string]any{"id": "rs_1", "type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": "thinking it over"}}}
	ev("response.output_item.added", map[string]any{"output_index": 0, "item": map[string]any{"id": "rs_1", "type": "reasoning"}})
	for i := range 40 {
		ev("response.reasoning_summary_text.delta", map[string]any{"item_id": "rs_1", "delta": fmt.Sprintf("think %d ", i)})
	}
	done := "response.output_item.done"
	if escapedDone {
		done = "response.output_item.don\\u0065"
	}
	b.WriteString(strings.Replace(string(sseBytes("", map[string]any{"type": "response.output_item.done", "output_index": 0, "item": rs})), "response.output_item.done", done, 1))
	text := ""
	for i := range 300 {
		d := fmt.Sprintf("word%d <b>&</b> ", i)
		if i == 5 {
			d = "it said response.completed and response.output_item.done "
		}
		if i == 9 && longDelta {
			d = strings.Repeat("long words ", 1000)
		}
		text += d
		ev("response.output_text.delta", map[string]any{"item_id": "msg_1", "output_index": 1, "content_index": 0, "delta": d})
	}
	msg := map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": text}}}
	ev("response.output_text.done", map[string]any{"item_id": "msg_1", "text": text})
	ev("response.output_item.done", map[string]any{"output_index": 1, "item": msg})
	for i := range 30 {
		ev("response.function_call_arguments.delta", map[string]any{"item_id": "fc_1", "output_index": 2, "delta": fmt.Sprintf("ab%d", i)})
	}
	fc := map[string]any{"id": "fc_1", "type": "function_call", "call_id": "call_1", "name": "Read", "arguments": `{"path":"/a"}`}
	ev("response.output_item.done", map[string]any{"output_index": 2, "item": fc})
	output := []any{rs, msg, fc}
	if bareEnd {
		output = []any{} // the items are read from their done events alone
	}
	end := string(sseBytes("response.completed", map[string]any{"type": "response.completed", "sequence_number": seq, "response": map[string]any{"id": "resp_1", "status": "completed", "output": output}}))
	if escapedDone {
		end = strings.Replace(end, `"type":"response.completed"`, `"type":"response\u002Ecompleted"`, 1)
	}
	if unnamed {
		end = end[strings.Index(end, "data:"):]
	}
	b.WriteString(end)
	s := b.String()
	if openEnd {
		s = strings.TrimSuffix(s, "\n\n") + "\n"
	}
	if crlf {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	return s
}

// filtered is what replyEvents keeps of body, written in random pieces.
func filtered(t *testing.T, rng *rand.Rand, ctype, body string, limit int64) (*replyEvents, []byte) {
	t.Helper()
	r := newReplyEvents(&spool{limit: limit, pattern: "magpie-test-*"}, func() string { return ctype })
	t.Cleanup(r.sp.discard)
	for p := body; len(p) > 0; {
		n := 1 + rng.Intn(200)
		if rng.Intn(4) == 0 {
			n = 1 + rng.Intn(3) // a \r and its \n apart
		}
		n = min(n, len(p))
		r.add([]byte(p[:n]))
		p = p[n:]
	}
	r.end()
	got, err := r.sp.read()
	if err != nil {
		t.Fatal(err)
	}
	return r, got
}

// TestReplyEventsReadAsWhole: what is kept of a reply reads as the whole
// reply did, for every way an event can be framed and named and every
// way the reply can come in pieces; and of a stream, the deltas are left
// out, though every one has an escape in it.
func TestReplyEventsReadAsWhole(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for mask := range 128 {
		bit := func(i int) bool { return mask&(1<<i) != 0 }
		body := replyStream(bit(0), bit(1), bit(2), bit(3), bit(4), bit(5), bit(6))
		if !strings.Contains(body, `\u003c`) {
			t.Fatal("the deltas have no escape in them")
		}
		wantID, wantOut, wantOK := prevReplyIn("text/event-stream", strings.NewReader(body), int64(len(body)))
		if !wantOK || len(wantOut) != 3 {
			t.Fatalf("variant %07b: the whole reply reads as %q %d %v", mask, wantID, len(wantOut), wantOK)
		}
		for round := range 4 {
			r, kept := filtered(t, rng, "text/event-stream; charset=utf-8", body, prevReplyMax)
			id, out, ok := prevReplyIn("text/event-stream", bytes.NewReader(kept), int64(len(kept)))
			if id != wantID || ok != wantOK || !reflect.DeepEqual(out, wantOut) {
				t.Fatalf("variant %07b round %d: read %q %v\n%s\nwant %q %v\n%s", mask, round, id, ok, out, wantID, wantOK, wantOut)
			}
			if r.cut() {
				t.Fatalf("variant %07b: cut", mask)
			}
			// of the deltas, only the one that names the end and the one
			// longer than an event is held are kept
			want := 1
			if bit(5) {
				want++
			}
			for typ, n := range map[string]int{"response.output_text.delta": want, "response.reasoning_summary_text.delta": 0, "response.function_call_arguments.delta": 0} {
				if got := bytes.Count(kept, []byte(`"type":"`+typ+`"`)); got != n {
					t.Fatalf("variant %07b: %d %s events kept, want %d (%d of %d bytes kept)", mask, got, typ, n, len(kept), len(body))
				}
			}
		}
	}
}

// TestReplyEventsKeepsAReplyWhole: a reply that isn't a stream is kept
// as it came.
func TestReplyEventsKeepsAReplyWhole(t *testing.T) {
	body := `{"id":"resp_1","object":"response","status":"completed","output":[{"type":"message","content":[]}]}` + "\n\n" + replyStream(false, false, false, false, false, false, false)
	_, kept := filtered(t, rand.New(rand.NewSource(2)), "application/json", body, prevReplyMax)
	if string(kept) != body {
		t.Fatalf("kept %d of %d bytes of a JSON reply", len(kept), len(body))
	}
}

// TestReplyEventsCountsWhatIsDropped: a reply longer than the spool keeps
// is cut though what it keeps of it fits, as when it kept every byte.
func TestReplyEventsCountsWhatIsDropped(t *testing.T) {
	body := replyStream(false, false, false, false, false, false, false)
	rng := rand.New(rand.NewSource(3))
	r, kept := filtered(t, rng, "text/event-stream", body, int64(len(body)-1))
	if len(kept) >= len(body)-1 || !r.cut() {
		t.Fatalf("%d of %d bytes kept under a limit of %d: cut %v, want true", len(kept), len(body), len(body)-1, r.cut())
	}
	if r, _ := filtered(t, rng, "text/event-stream", body, int64(len(body))); r.cut() {
		t.Fatal("cut at a limit the reply fits")
	}
}
