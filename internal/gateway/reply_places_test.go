package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// countedOut is a client that reads its reply and keeps the end of it, so
// what is held while it is answered is what magpie holds.
type countedOut struct {
	head http.Header
	code int
	n    int
	tail []byte
}

func (c *countedOut) Header() http.Header  { return c.head }
func (c *countedOut) WriteHeader(code int) { c.code = code }
func (c *countedOut) Flush()               {}
func (c *countedOut) Write(b []byte) (int, error) {
	c.n += len(b)
	c.tail = append(c.tail, b...)
	if len(c.tail) > 8<<10 {
		c.tail = append(c.tail[:0], c.tail[len(c.tail)-4<<10:]...)
	}
	return len(b), nil
}

// streamOfCalls is a Chat Completions stream of n tool calls, a thousand an event.
func streamOfCalls(n int, call func(i int) string) string {
	var b strings.Builder
	for i := range n {
		if i%1000 == 0 {
			b.WriteString(`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[`)
		} else {
			b.WriteByte(',')
		}
		b.WriteString(call(i))
		if i%1000 == 999 || i == n-1 {
			b.WriteString("]}}]}\n\n")
		}
	}
	return b.String() + "data: [DONE]\n\n"
}

func bareCall(i int) string  { return fmt.Sprintf(`{"index":%d}`, i) }
func namedCall(i int) string { return fmt.Sprintf(`{"index":%d,"function":{"name":"f"}}`, i) }

// streamOfMany is a stream of n events between a first one and a last.
func streamOfMany(n int, first, each, last string) string {
	var b strings.Builder
	b.WriteString(sse("data: " + first))
	for i := range n {
		b.WriteString("data: " + strings.ReplaceAll(each, "#", fmt.Sprint(i)) + "\n\n")
	}
	return b.String() + sse("data: "+last)
}

func askedAs(t *testing.T, proto provider.Protocol, path, reply string) (*countedOut, uint64) {
	t.Helper()
	setup(t, proto, &fake{t: t, reply: reply})
	h := New().Handler()
	body := map[string]string{
		"/v1/chat/completions": `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"go"}],"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object"}}}]}`,
		"/v1/responses":        `{"model":"fake/m1","stream":true,"input":"go","tools":[{"type":"function","name":"f","parameters":{"type":"object"}}]}`,
		"/v1/messages":         `{"model":"fake/m1","stream":true,"max_tokens":100,"messages":[{"role":"user","content":"go"}],"tools":[{"name":"f","input_schema":{"type":"object"}}]}`,
	}[path]
	w := &countedOut{head: http.Header{}, code: 200}
	watched := mostHeld
	if raceOn { // what it holds isn't asked there, and looking is slow
		watched = func(f func()) uint64 { f(); return 0 }
	}
	held := watched(func() {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, r)
	})
	return w, held
}

// TestReplyOfEndlessCallsIsCut: something is kept of each call and item of a
// reply until its end, many times what the few bytes that began it take, so
// a provider that begins them one after another is stopped, and the client
// is told why.
func TestReplyOfEndlessCallsIsCut(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	n, items := 400_000, 200_000
	if raceOn {
		n, items = 70_000, 70_000 // over placesMost still
	}
	const made = `{"type":"response.created","response":{"id":"r"}}`
	const done = `{"type":"response.completed","response":{"id":"r","status":"completed","output":[]}}`
	const begun = `{"type":"message_start","message":{"id":"m","role":"assistant","content":[],"usage":{"input_tokens":1}}}`
	for _, c := range []struct {
		name  string
		proto provider.Protocol
		path  string
		reply func() string
		most  uint64 // MB
	}{
		{"calls without a name", provider.Chat, "/v1/chat/completions", func() string { return streamOfCalls(n, bareCall) }, 100},
		{"calls without a name, translated", provider.Chat, "/v1/messages", func() string { return streamOfCalls(n, bareCall) }, 40},
		{"named calls, translated", provider.Chat, "/v1/responses", func() string { return streamOfCalls(n, namedCall) }, 200},
		{"choices", provider.Chat, "/v1/chat/completions", func() string {
			return streamOfMany(items, `{"object":"chat.completion.chunk","choices":[]}`, `{"object":"chat.completion.chunk","choices":[{"index":#,"delta":{"tool_calls":[{}]}}]}`, "[DONE]")
		}, 120},
		{"items", provider.Responses, "/v1/responses", func() string {
			return streamOfMany(items, made, `{"type":"response.output_item.added","output_index":#,"item":{"type":"function_call","id":"i#"}}`, done)
		}, 100},
		{"items without a name, translated", provider.Responses, "/v1/messages", func() string {
			return streamOfMany(items, made, `{"type":"response.output_item.added","output_index":#,"item":{"type":"function_call","id":"i#"}}`, done)
		}, 60},
		// cut, it held 20 to 51 MB alone and 63 on CI's macOS; uncut,
		// 80 to 106 (#11917)
		{"server tools, translated", provider.Anthropic, "/v1/chat/completions", func() string {
			return streamOfMany(items, begun, `{"type":"content_block_start","index":#,"content_block":{"type":"server_tool_use","id":"i#","name":"web_search"}}`, `{"type":"message_stop"}`)
		}, 75},
	} {
		t.Run(c.name, func(t *testing.T) {
			reply := c.reply()
			w, held := askedAs(t, c.proto, c.path, reply)
			t.Logf("sent %.1f MB, held %d MB, answered %d bytes", float64(len(reply))/1e6, held>>20, w.n)
			if !raceOn && held>>20 > c.most {
				t.Errorf("held %d MB of a reply of %.1f MB", held>>20, float64(len(reply))/1e6)
			}
			if !strings.Contains(string(w.tail), "calls or other parts") {
				t.Errorf("the client isn't told: %.300s", w.tail[max(0, len(w.tail)-300):])
			}
		})
	}
}

// TestReplyOfManyCallsGoesThrough: a reply of far more calls than any has is
// still answered whole.
func TestReplyOfManyCallsGoesThrough(t *testing.T) {
	const n = 30_000
	for path, end := range map[string]string{"/v1/chat/completions": "[DONE]", "/v1/responses": "response.completed", "/v1/messages": "message_stop"} {
		w, _ := askedAs(t, provider.Chat, path, streamOfCalls(n, namedCall))
		if !strings.Contains(string(w.tail), end) || strings.Contains(string(w.tail), "calls or other parts") {
			t.Errorf("%s ends %.300s", path, w.tail[max(0, len(w.tail)-300):])
		}
	}
}

// A Messages stream gathered into the one body its client asked for keeps
// every block it opens, the same.
func TestGatheredReplyOfEndlessBlocksIsCut(t *testing.T) {
	gathered := func(n int) (body []byte, status int, held uint64, err error) {
		stream := streamOfMany(n, `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[]}}`,
			`{"type":"content_block_start","index":#,"content_block":{"type":"text","text":""}}`+"\n\n"+`data: {"type":"content_block_stop","index":#}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`+"\n\n"+`data: {"type":"message_stop"}`)
		held = mostHeld(func() { body, status, err = gatherMessages(strings.NewReader(stream)) })
		return
	}
	body, status, _, err := gathered(30_000)
	if err != nil || status != 200 || strings.Count(string(body), `"type":"text"`) != 30_000 {
		t.Fatalf("a reply of 30,000 blocks: %d %v, %d bytes", status, err, len(body))
	}
	most := 200_000
	if raceOn {
		most = 70_000
	}
	body, status, held, err := gathered(most)
	t.Logf("held %.1f MB", float64(held)/1e6)
	if err == nil || status != 502 || body != nil || !strings.Contains(err.Error(), "calls or other parts") {
		t.Fatalf("a reply of %d blocks: %d %v, %d bytes", most, status, err, len(body))
	}
}
