package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What a Responses vendor answers a turn that asks it to compact Codex's
// history: one compaction item, sealed, and no text (#11821).
const (
	compactedItem    = `{"type":"compaction","id":"cmp_a","encrypted_content":"synthetic-seal"}`
	compactedCounted = `"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}`
)

func outputItemEvent(at, item string) string {
	return "event: response.output_item." + at + "\ndata: " + `{"type":"response.output_item.` + at + `","output_index":0,"item":` + item + `}`
}

func endedWithEvent(output, usage string) string {
	return "event: response.completed\ndata: " + `{"type":"response.completed","response":{"id":"resp_a","status":"completed","output":` + output + `,` + usage + `}}`
}

var (
	begunEvent = "event: response.created\ndata: " + `{"type":"response.created","response":{"id":"resp_a","status":"in_progress","output":[]}}`
	// a's reasoning, shown to the agent as it comes
	reasonedFirst = []string{
		outputItemEvent("added", `{"type":"reasoning","id":"rs_a","summary":[]}`),
		"event: response.reasoning_summary_text.delta\ndata: " + `{"type":"response.reasoning_summary_text.delta","item_id":"rs_a","output_index":0,"summary_index":0,"delta":"reasoned-by-a"}`,
	}
	compactedByB = sse(begunEvent,
		outputItemEvent("done", `{"type":"compaction","id":"cmp_b","encrypted_content":"seal-of-b"}`),
		endedWithEvent(`[]`, compactedCounted))
)

// askCompacted sends Codex's compaction turn to a group of two Responses
// providers set to compact natively, the first of which answers with first.
func askCompacted(t *testing.T, stream bool, ctype, first string) (code int, body string, a, b *scripted, r Route) {
	t.Helper()
	fresh(t)
	a = &scripted{replies: []reply{{200, ctype, first}}}
	b = &scripted{replies: []reply{{200, "text/event-stream", compactedByB}}}
	if !stream {
		b.replies[0] = reply{200, "application/json", `{"id":"resp_b","object":"response","status":"completed","output":[{"type":"compaction","id":"cmp_b","encrypted_content":"seal-of-b"}],` + compactedCounted + `}`}
	}
	scriptedOn(t, "a", provider.Responses, a)
	scriptedOn(t, "b", provider.Responses, b)
	nativeOn(t, "a")
	nativeOn(t, "b")
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := `{"model":"group/g","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},{"type":"compaction_trigger"}]`
	if stream {
		ask += `,"stream":true`
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(ask+`}`)))
	return rec.Code, rec.Body.String(), a, b, lastRoute(s)
}

// A reply with nothing in it but the history compacted is the answer to
// the turn that asked for that: Codex gets it, once, and no other member
// is asked. It was taken for an empty reply, and with every member's
// taken so Codex was told 502 "an empty reply" (#11821, hechieh151889 on
// X).
func TestCompactedHistoryIsNoEmptyReply(t *testing.T) {
	reasoned := func(evs ...string) string {
		return sse(append(append([]string{begunEvent}, reasonedFirst...), evs...)...)
	}
	for _, x := range []struct {
		name, reply string
	}{
		{"item", sse(begunEvent, outputItemEvent("added", `{"type":"compaction","id":"cmp_a"}`), outputItemEvent("done", compactedItem), endedWithEvent(`[]`, compactedCounted))},
		{"item and output", sse(begunEvent, outputItemEvent("done", compactedItem), endedWithEvent(`[`+compactedItem+`]`, compactedCounted))},
		{"output alone", sse(begunEvent, endedWithEvent(`[`+compactedItem+`]`, compactedCounted))},
		{"no tokens counted", sse(begunEvent, outputItemEvent("done", compactedItem), endedWithEvent(`[]`, `"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}`))},
		{"compaction_summary", sse(begunEvent, outputItemEvent("done", strings.Replace(compactedItem, `"compaction"`, `"compaction_summary"`, 1)), endedWithEvent(`[]`, compactedCounted))},
		{"context_compaction", sse(begunEvent, outputItemEvent("done", strings.Replace(compactedItem, `"compaction"`, `"context_compaction"`, 1)), endedWithEvent(`[]`, compactedCounted))},
		{"reasoned first", reasoned(outputItemEvent("done", compactedItem), endedWithEvent(`[]`, compactedCounted))},
		{"reasoned first, no tokens counted", reasoned(outputItemEvent("done", compactedItem), endedWithEvent(`[]`, `"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}`))},
		{"reasoned first, output alone", reasoned(endedWithEvent(`[`+compactedItem+`]`, compactedCounted))},
	} {
		t.Run(x.name, func(t *testing.T) {
			code, body, a, b, r := askCompacted(t, true, "text/event-stream", x.reply)
			if code != 200 || !strings.Contains(body, "synthetic-seal") || strings.Contains(body, emptyReply) {
				t.Fatalf("%d %s %+v", code, body, r.Tries)
			}
			if n := strings.Count(body, "event: response.completed"); n != 1 {
				t.Fatalf("completed %d times: %s", n, body)
			}
			if n, want := strings.Count(body, "synthetic-seal"), strings.Count(x.reply, "synthetic-seal"); n != want {
				t.Fatalf("the compacted history %d times, want %d: %s", n, want, body)
			}
			if a.n != 1 || b.n != 0 || len(r.Tries) != 1 || r.Tries[0].Status != 200 || r.Tries[0].Error != "" {
				t.Fatalf("a asked %d, b asked %d, tries %+v", a.n, b.n, r.Tries)
			}
		})
	}
	t.Run("whole", func(t *testing.T) {
		code, body, a, b, r := askCompacted(t, false, "application/json", `{"id":"resp_a","object":"response","status":"completed","output":[`+compactedItem+`],`+compactedCounted+`}`)
		if code != 200 || !strings.Contains(body, "synthetic-seal") || a.n != 1 || b.n != 0 {
			t.Fatalf("%d %s (a %d, b %d) %+v", code, body, a.n, b.n, r.Tries)
		}
	})
}

// What has no compacted history to go on from stays the empty reply it
// was, and one that fails after giving it, while it is still held, goes to
// the next member as any failed stream does.
func TestNoCompactedHistoryFailsOver(t *testing.T) {
	bare := func(item string) string {
		return sse(begunEvent, outputItemEvent("added", `{"type":"compaction","id":"cmp_a"}`), outputItemEvent("done", item), endedWithEvent(`[]`, compactedCounted))
	}
	for _, x := range []struct {
		name, reply string
	}{
		{"no seal", bare(`{"type":"compaction","id":"cmp_a"}`)},
		{"empty seal", bare(`{"type":"compaction","id":"cmp_a","encrypted_content":""}`)},
		{"null seal", bare(`{"type":"compaction","id":"cmp_a","encrypted_content":null}`)},
		{"added alone", sse(begunEvent, outputItemEvent("added", compactedItem), endedWithEvent(`[]`, compactedCounted))},
		{"failed after it", sse(begunEvent, outputItemEvent("done", compactedItem),
			"event: response.failed\ndata: "+`{"type":"response.failed","response":{"id":"resp_a","status":"failed","error":{"code":"server_error","message":"boom"}}}`)},
	} {
		t.Run(x.name, func(t *testing.T) {
			code, body, a, b, r := askCompacted(t, true, "text/event-stream", x.reply)
			if code != 200 || !strings.Contains(body, "seal-of-b") || strings.Contains(body, "synthetic-seal") || b.n != 1 {
				t.Fatalf("%d %s (a %d, b %d) %+v", code, body, a.n, b.n, r.Tries)
			}
			if len(r.Tries) < 2 || r.Tries[0].Status < 500 {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
	t.Run("whole, no seal", func(t *testing.T) {
		code, body, _, b, r := askCompacted(t, false, "application/json", `{"id":"resp_a","object":"response","status":"completed","output":[{"type":"compaction","id":"cmp_a"}],`+compactedCounted+`}`)
		if code != 200 || !strings.Contains(body, "seal-of-b") || b.n != 1 {
			t.Fatalf("%d %s (b %d) %+v", code, body, b.n, r.Tries)
		}
	})
}
