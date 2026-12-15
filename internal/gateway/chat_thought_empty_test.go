package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// chatThoughtStop is #7446's stream: reasoning deltas, a usage frame, and
// finish_reason "stop" with no text and no tool call.
var chatThoughtStop = sse(
	`data: {"id":"r1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
	`data: {"id":"r1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"reasoning_content":"let me call read_file next"}}]}`,
	`data: {"id":"r1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	`data: {"id":"r1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":1200,"completion_tokens":320,"total_tokens":1520,"completion_tokens_details":{"reasoning_tokens":320}}}`,
	`data: [DONE]`,
)

// Passthrough Chat stream: reasoning + usage + finish_reason "stop" with no
// text or tool call drops the held stop chunk and writes the empty-reply
// error + [DONE] instead of pretending the turn succeeded (#7446).
func TestChatThoughtOnlyStopPassthroughStreamFails(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", chatThoughtStop}}}
	scriptedOn(t, "a", provider.Chat, a)

	code, body := postAs(t, New(), "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 {
		t.Fatalf("status=%d body=%s", code, body)
	}
	if !strings.Contains(body, emptyReply) || !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("want empty-reply error and [DONE], got: %s", body)
	}
	if strings.Contains(body, `"finish_reason":"stop"`) {
		t.Fatalf("held finish_reason=stop must be dropped, got: %s", body)
	}
}

// Passthrough Chat non-streaming: a whole JSON reply with only
// message.reasoning_content, usage and finish_reason "stop" returns 502 empty
// reply and fails over to the next group member (#7446).
func TestChatThoughtOnlyStopPassthroughWholeFailsOver(t *testing.T) {
	fresh(t)
	wholeThought := `{"id":"r1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":"plan to call tool"},"finish_reason":"stop"}],"usage":{"prompt_tokens":500,"completion_tokens":280,"total_tokens":780}}`
	wholeB := `{"id":"r2","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"from b"},"finish_reason":"stop"}],"usage":{"prompt_tokens":500,"completion_tokens":4,"total_tokens":504}}`
	a := &scripted{replies: []reply{{200, "application/json", wholeThought}}}
	b := &scripted{replies: []reply{{200, "application/json", wholeB}}}
	c := &scripted{replies: []reply{{200, "application/json", wholeB}}}
	threeGroup(t, a, b, c)

	code, body := postAs(t, New(), "", `{"model":"group/g","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 1 {
		t.Fatalf("code=%d a=%d b=%d body=%s", code, a.n, b.n, body)
	}
}

// Translated streaming (/v1/messages -> Chat upstream): reasoning + usage +
// finish_reason "stop" retries in place once; if the retry answers, the client
// receives the answer seamlessly (#7446).
func TestChatThoughtOnlyStopTranslatedStreamRetriesInPlace(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{
		{200, "text/event-stream", chatThoughtStop},
		{200, "text/event-stream", chatFromB},
	}}
	scriptedOn(t, "a", provider.Chat, a)

	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"a/m","max_tokens":1024,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, req)
	body := w.Body.String()
	if w.Code != 200 || a.n != 2 || !strings.Contains(body, "from b") {
		t.Fatalf("code=%d a.n=%d body=%s", w.Code, a.n, body)
	}
}

// Translated streaming (/v1/messages -> Chat upstream) inside a routing group:
// when member a keeps returning reasoning-only stops, the try fails as an
// empty reply and the next member answers (#7446).
func TestChatThoughtOnlyStopTranslatedStreamFailsOver(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{
		{200, "text/event-stream", chatThoughtStop},
		{200, "text/event-stream", chatThoughtStop},
		{200, "text/event-stream", chatThoughtStop},
	}}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	c := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	threeGroup(t, a, b, c)

	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/g","max_tokens":1024,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, req)
	body := w.Body.String()
	if w.Code != 200 || b.n != 1 || !strings.Contains(body, "from b") {
		t.Fatalf("code=%d a.n=%d b.n=%d body=%s", w.Code, a.n, b.n, body)
	}
}

// Translated non-streaming (/v1/messages stream:false -> Chat upstream):
// reasoning + usage + finish_reason "stop" returns 502 empty reply and fails
// over to the next group member (#7446).
func TestChatThoughtOnlyStopTranslatedWholeFailsOver(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", chatThoughtStop}}}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	c := &scripted{replies: []reply{{200, "text/event-stream", chatFromB}}}
	threeGroup(t, a, b, c)

	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/g","max_tokens":1024,"stream":false,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, req)
	body := w.Body.String()
	if w.Code != 200 || a.n != 1 || b.n != 1 || !strings.Contains(body, "from b") {
		t.Fatalf("code=%d a.n=%d b.n=%d body=%s", w.Code, a.n, b.n, body)
	}
}
