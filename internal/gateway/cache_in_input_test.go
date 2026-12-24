package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// cacheInInputTurn is a Claude Code turn as it reaches /v1/messages: a
// system prompt, a tool, and a conversation with a tool call and its
// result, about 130K characters, which estimate puts near 33K tokens.
func cacheInInputTurn(t *testing.T, model string, stream bool) string {
	t.Helper()
	code := strings.Repeat("func (s *Server) serve(w http.ResponseWriter, r *http.Request) { s.mu.Lock(); defer s.mu.Unlock() }\n", 900)
	prose := strings.Repeat("You are an interactive CLI tool that helps users with software engineering tasks. ", 500)
	body := map[string]any{
		"model": model, "max_tokens": 32000, "stream": stream,
		"system": []any{map[string]any{"type": "text", "text": prose, "cache_control": map[string]any{"type": "ephemeral"}}},
		"tools": []any{map[string]any{"name": "Read", "description": "Reads a file from the local filesystem.",
			"input_schema": map[string]any{"type": "object", "properties": map[string]any{"file_path": map[string]any{"type": "string"}}}}},
		"messages": []any{
			map[string]any{"role": "user", "content": "Why does serve hold the lock while it writes?"},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Read", "input": map[string]any{"file_path": "internal/gateway/gateway.go"}}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": code}}},
		},
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// cacheInInputReply is an Anthropic Messages reply, streamed or whole, with
// usage in Anthropic's names: in input_tokens, read in
// cache_read_input_tokens. A relay converting another vendor's stream
// knows the usage only at its end, so message_start counts nothing and
// message_delta counts it all.
func cacheInInputReply(w http.ResponseWriter, stream bool, model string, in, read, out int) {
	usage := fmt.Sprintf(`{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":0}`, in, out, read)
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"msg_01","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"It doesn't."}],"stop_reason":"end_turn","stop_sequence":null,"usage":%s}`, model, usage)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range []string{
		`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"msg_01","type":"message","role":"assistant","model":"` + model + `","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":0,"output_tokens":0}}}`,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"It doesn't."}}`,
		`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
		`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":` + usage + `}`,
		`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
	} {
		io.WriteString(w, ev+"\n\n")
	}
}

// counts is one reply's usage as an upstream tells it.
type counts struct{ in, read, out int }

// cacheInInputUpstream answers each request with the next of replies.
func cacheInInputUpstream(t *testing.T, model string, replies ...counts) *httptest.Server {
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		c := replies[min(n, len(replies)-1)]
		n++
		mu.Unlock()
		cacheInInputReply(w, strings.Contains(string(b), `"stream":true`), model, c.in, c.read, c.out)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// @LaooooooSong on X: Claude Code's calls to OpenKodo's
// deepseek-v4.1-flash-1017 through magpie were booked at 6.5 times what
// OpenKodo charged. 336 calls came to 13M of prompt, 97.6% of it read from
// the cache, 444K out: about 38,700 prompt tokens a call, 37,760 of them
// read, and 1,321 out. OpenKodo's Messages endpoint counts input_tokens as
// the whole prompt, the cache among it, as OpenAI's prompt_tokens does;
// magpie booked that input beside the read, so the cache was counted
// twice, once at the input's price. The call is booked with 940 in.
func TestAnthropicInputHoldingTheCacheCountsItOnce(t *testing.T) {
	const model = "deepseek-v4.1-flash-1017"
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			fresh(t)
			body := cacheInInputTurn(t, "okodo/"+model, stream)
			// the turn is about the size of the report's mean call
			if est := promptEstimate(provider.Anthropic, []byte(body)); est < 30000 || est > 38700 {
				t.Fatalf("the turn's estimate is %d tokens; the test wants 30000 to 38700", est)
			}
			up := cacheInInputUpstream(t, model, counts{38700, 37760, 1321})
			if err := provider.Save(provider.Provider{ID: "okodo", Name: "OpenKodo", Key: "k", Models: []string{model}, Anthropic: up.URL}); err != nil {
				t.Fatal(err)
			}
			code, reply := post(t, "/v1/messages", body)
			if code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			if r := lastUsage(t); r.Input != 940 || r.CacheRead != 37760 || r.Output != 1321 {
				t.Errorf("recorded in %d, cache read %d, out %d; want 940, 37760, 1321", r.Input, r.CacheRead, r.Output)
			}
		})
	}
}

// Told apart by the request's own size, so the request is still there to
// be measured at the end of a reply that came in pieces: the rest of what
// is kept of it is let go at the reply's second one (onceKept).
func TestAnthropicInputHoldingTheCacheInPieces(t *testing.T) {
	const model = "deepseek-v4.1-flash-1017"
	fresh(t)
	said := make(chan struct{}, 2)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		rec := httptest.NewRecorder()
		cacheInInputReply(rec, true, model, 38700, 37760, 1321)
		evs := strings.SplitAfter(rec.Body.String(), "\n\n")
		w.Header().Set("Content-Type", "text/event-stream")
		for _, part := range [][]string{evs[:3], evs[2:3], evs[3:]} {
			io.WriteString(w, strings.Join(part, ""))
			w.(http.Flusher).Flush()
			<-said
		}
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "okodo", Name: "OpenKodo", Key: "k", Models: []string{model}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		saw(t, pr, "It doesn't.", said)
		saw(t, pr, "It doesn't.", said)
		said <- struct{}{}
		io.Copy(io.Discard, pr)
	}()
	New().Handler().ServeHTTP(&streamingHold{h: http.Header{}, w: pw}, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(cacheInInputTurn(t, "okodo/"+model, true))))
	pw.Close()
	<-done
	if r := lastUsage(t); r.Input != 940 || r.CacheRead != 37760 || r.Output != 1321 {
		t.Errorf("recorded in %d, cache read %d, out %d; want 940, 37760, 1321", r.Input, r.CacheRead, r.Output)
	}
}

// A vendor that counts the Anthropic way is booked as it tells, whatever
// its numbers: a warm reply (less input than cache) and, after it, a
// reply whose input alone is about the estimate and whose cache is most
// of it, which with nothing learned would be taken for one that holds its
// cache; and, with nothing learned yet, a reply whose input and cache are
// close, which the estimate tells from one that holds its cache: input
// plus cache is about the prompt.
func TestAnthropicInputApartFromTheCacheAsTold(t *testing.T) {
	const model = "claude-sonnet-5"
	t.Run("warm first", func(t *testing.T) {
		fresh(t)
		body := cacheInInputTurn(t, "fake/"+model, true)
		up := cacheInInputUpstream(t, model, counts{940, 37760, 1321}, counts{38000, 30000, 900})
		if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{model}, Anthropic: up.URL}); err != nil {
			t.Fatal(err)
		}
		srv := New()
		for i, want := range []counts{{940, 37760, 1321}, {38000, 30000, 900}} {
			if code, reply := postTo(t, srv, "/v1/messages", body); code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			if r := lastUsage(t); r.Input != want.in || r.CacheRead != want.read || r.Output != want.out {
				t.Errorf("reply %d recorded in %d, cache read %d, out %d; want %d, %d, %d", i+1, r.Input, r.CacheRead, r.Output, want.in, want.read, want.out)
			}
		}
	})
	t.Run("nothing learned", func(t *testing.T) {
		fresh(t)
		body := cacheInInputTurn(t, "fake/"+model, false)
		// 38,700 of prompt, 45% of it read: input 21,285, read 17,415
		up := cacheInInputUpstream(t, model, counts{21285, 17415, 900})
		if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{model}, Anthropic: up.URL}); err != nil {
			t.Fatal(err)
		}
		if code, reply := post(t, "/v1/messages", body); code != 200 {
			t.Fatalf("%d %s", code, reply)
		}
		if r := lastUsage(t); r.Input != 21285 || r.CacheRead != 17415 {
			t.Errorf("recorded in %d, cache read %d; want 21285, 17415", r.Input, r.CacheRead)
		}
	})
}

// The same call on OpenKodo's Chat endpoint, in OpenAI's names:
// prompt_tokens holds the cached_tokens, and the call is booked with 940
// in, as it was before.
func TestChatPromptHoldingTheCacheCountsItOnce(t *testing.T) {
	const model = "deepseek-v4.1-flash-1017"
	fresh(t)
	up := chatStreamer(t, []string{
		`{"id":"c1","object":"chat.completion.chunk","model":"` + model + `","choices":[{"index":0,"delta":{"role":"assistant","content":"It doesn't."}}]}`,
		`{"id":"c1","object":"chat.completion.chunk","model":"` + model + `","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"c1","object":"chat.completion.chunk","model":"` + model + `","choices":[],"usage":{"prompt_tokens":38700,"completion_tokens":1321,"total_tokens":40021,"prompt_tokens_details":{"cached_tokens":37760}}}`,
	})
	if err := provider.Save(provider.Provider{ID: "okodo", Name: "OpenKodo", Key: "k", Models: []string{model}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if code, reply := post(t, "/v1/messages", cacheInInputTurn(t, "okodo/"+model, true)); code != 200 {
		t.Fatalf("%d %s", code, reply)
	}
	if r := lastUsage(t); r.Input != 940 || r.CacheRead != 37760 || r.Output != 1321 {
		t.Errorf("recorded in %d, cache read %d, out %d; want 940, 37760, 1321", r.Input, r.CacheRead, r.Output)
	}
}

// cacheTakenOut's bounds: a cache under three quarters of the input, an
// estimate over 6/5 of it, an input under its cache, no cache or no
// estimate leave the counts as told.
func TestCacheTakenOutBounds(t *testing.T) {
	for _, c := range []struct {
		name  string
		u     Usage
		est   int
		taken bool
	}{
		{"holds its cache", Usage{Input: 38700, CacheRead: 37760}, 34000, true},
		{"estimate a fifth over", Usage{Input: 10000, CacheRead: 8000}, 12000, true},
		{"estimate past a fifth over", Usage{Input: 10000, CacheRead: 8000}, 12001, false},
		{"cache three quarters", Usage{Input: 10000, CacheRead: 7000, CacheWrite: 500}, 10000, true},
		{"cache under three quarters", Usage{Input: 10000, CacheRead: 7499}, 10000, false},
		{"input under its cache", Usage{Input: 940, CacheRead: 37760}, 34000, false},
		{"no cache", Usage{Input: 38700}, 34000, false},
		{"no estimate", Usage{Input: 38700, CacheRead: 37760}, 0, false},
	} {
		got, taken := cacheTakenOut(c.u, c.est)
		want := c.u.Input
		if c.taken {
			want -= c.u.CacheRead + c.u.CacheWrite
		}
		if taken != c.taken || got.Input != want {
			t.Errorf("%s: input %d taken %v; want %d, %v", c.name, got.Input, taken, want, c.taken)
		}
	}
}
