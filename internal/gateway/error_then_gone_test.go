package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// goneOnWord is an agent that hangs up as soon as what reached it says word.
type goneOnWord struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
	word   string
}

func (g *goneOnWord) Write(p []byte) (int, error) {
	n, err := g.ResponseRecorder.Write(p)
	if strings.Contains(g.Body.String(), g.word) {
		g.cancel()
	}
	return n, err
}

// cxzlw on Discord: OpenRouter began DeepSeek's reply, put an error in the
// stream, and DeepSeek Harness hung up on reading it, as pi-ai does (it
// throws on an error event). The call was in the usage log as 499, the
// agent's cancel, its error nowhere: "only OpenRouter has these 499s, and
// dsh has no record of canceling". An agent that leaves on the error it was
// given canceled nothing: the call is the vendor's failure, as one whose
// agent stays on is. One that leaves before the error is still its own
// cancel.
func TestAgentGoneOnTheStreamsErrorIsTheError(t *testing.T) {
	anthropicStart := []string{
		"event: message_start\n" + `data: {"type":"message_start","message":{"id":"gen-1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}`,
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello there"}}`,
	}
	chatStart := []string{`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hello there"}}]}`}
	responsesStart := []string{
		"event: response.created\n" + `data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
		"event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_1","delta":"hello there"}`,
	}
	thinkingStart := []string{
		anthropicStart[0],
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hello there"}}`,
	}
	const said = "Invalid Anthropic Messages API request"
	for _, up := range []struct {
		name   string
		speaks provider.Protocol
		start  []string
		fails  string
	}{
		{"messages", provider.Anthropic, anthropicStart, "event: error\n" + `data: {"type":"error","error":{"type":"invalid_request_error","message":"` + said + `"}}`},
		{"messages thinking", provider.Anthropic, thinkingStart, "event: error\n" + `data: {"type":"error","error":{"type":"invalid_request_error","message":"` + said + `"}}`},
		{"chat", provider.Chat, chatStart, `data: {"id":"c1","error":{"code":400,"message":"` + said + `"},"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}`},
		{"responses", provider.Responses, responsesStart, "event: response.failed\n" + `data: {"type":"response.failed","response":{"id":"r1","status":"failed","output":[],"error":{"code":"invalid_request_error","message":"` + said + `"}}}`},
		{"responses error", provider.Responses, responsesStart, "event: error\n" + `data: {"type":"error","code":"invalid_request_error","message":"` + said + `"}`},
	} {
		for _, ask := range []struct{ name, path, body string }{
			{"messages", "/v1/messages", `{"model":"one/m1","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
			{"chat", "/v1/chat/completions", `{"model":"one/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
			{"responses", "/v1/responses", `{"model":"one/m1","stream":true,"input":"hi"}`},
		} {
			// what the call is booked at when its agent stays on
			stayed := 0
			for _, gone := range []struct {
				name, word string
				canceled   bool
			}{{"never", "", false}, {"on the error", said, false}, {"before it", "hello there", true}} {
				if gone.canceled && up.name == "messages thinking" {
					continue // it is held: the agent has nothing yet to leave on
				}
				t.Run(up.name+" for "+ask.name+" gone "+gone.name, func(t *testing.T) {
					setup(t, provider.Anthropic, &fake{t: t})
					left := make(chan struct{})
					v := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						io.Copy(io.Discard, r.Body)
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, sse(up.start...))
						w.(http.Flusher).Flush()
						if gone.canceled {
							// it fails only once the agent has left
							select {
							case <-left:
							case <-r.Context().Done():
							case <-time.After(10 * time.Second):
							}
						}
						io.WriteString(w, sse(up.fails))
						w.(http.Flusher).Flush()
						if gone.word == "" {
							return
						}
						// and hangs up only after the agent has
						select {
						case <-left:
						case <-r.Context().Done():
						case <-time.After(10 * time.Second):
						}
					}))
					t.Cleanup(v.Close)
					p := provider.Provider{ID: "one", Name: "ONE", Key: "k", Models: []string{"m1"}}
					switch up.speaks {
					case provider.Anthropic:
						p.Anthropic = v.URL
					case provider.Responses:
						p.Responses = v.URL + "/v1"
					default:
						p.Chat = v.URL + "/v1"
					}
					if err := provider.Save(p); err != nil {
						t.Fatal(err)
					}
					s := New()
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					context.AfterFunc(ctx, func() { close(left) })
					w := &goneOnWord{ResponseRecorder: httptest.NewRecorder(), cancel: cancel, word: gone.word}
					if gone.word == "" {
						w.cancel = func() {}
					}
					s.Handler().ServeHTTP(w, httptest.NewRequestWithContext(ctx, "POST", ask.path, strings.NewReader(ask.body)))
					if !strings.Contains(w.Body.String(), gone.word) {
						t.Fatalf("the agent never had %q: %s", gone.word, w.Body.String())
					}
					r := lastRoute(s)
					recs := usageRows(t, "", 1)
					rec := recs[len(recs)-1]
					if gone.canceled {
						if r.Status != usage.StatusCanceled || !r.Canceled || !rec.Canceled() || rec.Failed() {
							t.Fatalf("route %d %q, row %d %q: want the agent's cancel", r.Status, r.Error, rec.Status, rec.Error)
						}
						return
					}
					if r.Canceled || r.Status == usage.StatusCanceled || !strings.Contains(r.Error, said) {
						t.Errorf("route %d canceled %v %q, want the vendor's error", r.Status, r.Canceled, r.Error)
					}
					if rec.Canceled() || !rec.Failed() || !strings.Contains(rec.Error, said) {
						t.Errorf("row %d canceled %v %q, want the vendor's error", rec.Status, rec.Canceled(), rec.Error)
					}
					if gone.word == "" {
						stayed = r.Status
					} else if r.Status != stayed || rec.Status != stayed {
						t.Errorf("route %d row %d, %d when the agent stays on", r.Status, rec.Status, stayed)
					}
				})
			}
		}
	}
}

// The same on the ChatGPT backend's own path: Codex signed in to ChatGPT
// drops the stream on its response.failed or error event.
func TestCodexGoneOnTheBackendsErrorIsTheError(t *testing.T) {
	const said = "The model is overloaded right now"
	for _, c := range []struct{ name, fails string }{
		{"failed", `data: {"type":"response.failed","response":{"id":"r1","status":"failed","error":{"code":"server_is_overloaded","message":"` + said + `"}}}`},
		{"error", `data: {"type":"error","error":{"type":"server_error","code":"server_is_overloaded","message":"` + said + `"}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, provider.Chat, &fake{t: t})
			chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				w.Header()["Content-Type"] = nil // as the ChatGPT backend sends it
				io.WriteString(w, sse(`data: {"type":"response.created","response":{"id":"r1","status":"in_progress"}}`,
					`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_1","delta":"wor"}`, c.fails))
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-time.After(10 * time.Second):
				}
			})
			s := New()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequestWithContext(ctx, "POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"hi"}`))
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set("chatgpt-account-id", "acct-1")
			s.Handler().ServeHTTP(&goneOnWord{ResponseRecorder: httptest.NewRecorder(), cancel: cancel, word: said}, req)
			if r := lastRoute(s); r.Canceled || r.Status == usage.StatusCanceled || !strings.Contains(r.Error, said) {
				t.Fatalf("route %d canceled %v %q, want the backend's error", r.Status, r.Canceled, r.Error)
			}
		})
	}
}

// And the agent's retry goes to the group's other member, as it does when the
// agent stays on: the member whose reply broke off isn't kept for it.
func TestRetryAfterTheStreamsErrorIsAnothers(t *testing.T) {
	const said = "The provider is overloaded"
	setup(t, provider.Anthropic, &fake{t: t})
	// the rest set long: the package's retryPause of 1ms makes it 24 to
	// 36ms, over before the retry came on a slow runner (#11571)
	jitter := overloadJitter
	overloadJitter = func() float64 { return 2000 }
	t.Cleanup(func() { overloadJitter = jitter })
	asked := map[string]int{}
	for _, id := range []string{"one", "two"} {
		serveOn(t, id, "k", []string{"m1"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			asked[id]++
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"hello there"}}]}`))
			if id == "one" {
				io.WriteString(w, sse(`data: {"id":"c1","error":{"code":503,"message":"`+said+`"},"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}`))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				return
			}
			io.WriteString(w, sse(`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, "data: [DONE]"))
		}))
	}
	if err := provider.SaveGroup(provider.Group{ID: "pair", Name: "Pair", Members: []string{"one/m1", "two/m1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", strings.NewReader(`{"model":"pair","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		s.Handler().ServeHTTP(&goneOnWord{ResponseRecorder: httptest.NewRecorder(), cancel: cancel, word: said}, req)
		cancel()
	}
	if asked["one"] != 1 || asked["two"] != 1 {
		t.Fatalf("one asked %d times, two %d: want the retry with two", asked["one"], asked["two"])
	}
}
