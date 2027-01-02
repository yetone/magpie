package gateway

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// longAsk is an ask of loopAsks with a conversation of more than n bytes
// before what the user says last, in the user's language throughout.
func longAsk(t *testing.T, path, body string, n int) string {
	t.Helper()
	const said, before = "parse 为什么会 panic？帮我看看", "这段代码为什么会出错，"
	past := strings.Repeat(before, n/len(before)+1)
	body = strings.NewReplacer(
		`"contents":[`, `"contents":[{"role":"user","parts":[{"text":"`+past+`"}]},`,
		`"input":"add TOML"`, `"input":[{"role":"user","content":"`+past+`"},{"role":"user","content":"add TOML"}]`,
		`"messages":[`, `"messages":[{"role":"user","content":"`+past+`"},`,
	).Replace(body)
	if !strings.Contains(body, past) {
		t.Fatalf("no long conversation for %s", path)
	}
	return strings.Replace(body, "add TOML", said, 1)
}

// A reply that loops after it said something is ended with a notice in the
// language of its conversation, though its request was let go of by then.
func TestLoopToldInItsLanguageOnceTheRequestIsLetGo(t *testing.T) {
	for _, x := range loopAsks {
		t.Run(x.name, func(t *testing.T) {
			v := &loopingVendor{said: "Looking at it.", letGo: make(chan bool, 4)}
			got := askStream(t, deepseekOn(t, v)+x.path, longAsk(t, x.path, x.body, 1<<20))
			if !strings.Contains(got, "Looking at it.") || !strings.Contains(got, "这条回复已停止") {
				t.Fatalf("no notice in the user's language:\n%.2000s", got)
			}
			if n := v.asked.Load(); n != 1 {
				t.Errorf("asked %d times, though it had said something", n)
			}
		})
	}
}

// A reply that loops before it said a word is asked again with its whole
// conversation, a Chat stream's too, some of which the agent has by then.
func TestLongRequestAskedAgainWhole(t *testing.T) {
	for _, x := range loopAsks {
		t.Run(x.name, func(t *testing.T) {
			v := &loopingVendor{loops: 1, letGo: make(chan bool, 4)}
			body := longAsk(t, x.path, x.body, 1<<20)
			if got := askStream(t, deepseekOn(t, v)+x.path, body); !strings.Contains(got, x.done) {
				t.Fatalf("no whole reply:\n%.2000s", got)
			}
			if n := v.asked.Load(); n != 2 {
				t.Fatalf("asked %d times, want 2", n)
			}
			if n := v.read.Load(); n < 2<<20 {
				t.Errorf("the two asks were %d bytes, of a conversation of %d", n, len(body))
			}
		})
	}
}

// A reply that thought up to its limit and said nothing is asked again with
// its whole conversation too. A Chat stream's thinking has passed by then.
func TestLongVoidReplyAskedAgainWhole(t *testing.T) {
	const model = "plain-lab"
	past := strings.Repeat("the page before this one, ", 1<<20/26+1)
	for _, a := range voidPaths() {
		if !a.stream {
			continue
		}
		t.Run(a.name, func(t *testing.T) {
			fresh(t)
			v := &spender{needs: 32768}
			var asked, whole atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				asked.Add(1)
				if strings.Contains(string(b), past+"draw the page") {
					whole.Add(1)
				}
				r.Body = io.NopCloser(strings.NewReader(string(b)))
				v.ServeHTTP(w, r)
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "od", Name: "OD", Key: "k", Models: []string{model}, Chat: up.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(a.body("od/"+model, 8192), "draw the page", past+"draw the page", 1)
			code, out := askTurn(New(), "one", a.path("od/"+model), body)
			if code != 200 || !strings.Contains(out, spenderSays) {
				t.Fatalf("%d, not answered: %.2000s", code, out)
			}
			if n, all := asked.Load(), whole.Load(); n != 2 || all != 2 {
				t.Errorf("asked %d times, %d of them with the whole conversation; want 2, 2", n, all)
			}
		})
	}
}

// The request let go of is memory to hand back: a look is taken again once it
// is, against a heap less by it. One whose body is still read at the reply's
// end (cacheOnce) gives nothing back yet, and is neither.
// eachHeard is a recorder that closes said's i-th once its i-th words came.
type eachHeard struct {
	*httptest.ResponseRecorder
	words []string
	said  []chan struct{}
	heard int
}

func hearsEach(words ...string) *eachHeard {
	h := &eachHeard{ResponseRecorder: httptest.NewRecorder(), words: words}
	for range words {
		h.said = append(h.said, make(chan struct{}))
	}
	return h
}

func (h *eachHeard) Write(b []byte) (int, error) {
	n, err := h.ResponseRecorder.Write(b)
	for h.heard < len(h.words) && strings.Contains(h.Body.String(), h.words[h.heard]) {
		close(h.said[h.heard])
		h.heard++
	}
	return n, err
}

func TestBodyLetGoIsSettled(t *testing.T) {
	for _, c := range []struct {
		name, path, list string
		proto            provider.Protocol
		apart, lets      bool
	}{
		{"chat", "/v1/chat/completions", "messages", provider.Chat, false, true},
		{"responses", "/v1/responses", "input", provider.Responses, false, true},
		{"anthropic, its cache counted apart", "/v1/messages", "messages", provider.Anthropic, true, true},
		{"anthropic", "/v1/messages", "messages", provider.Anthropic, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			const base = 100 << 20
			_, heap, _ := settling(t, time.Hour)
			s := New()
			m := &s.settled
			m.held = heap.Load
			unarm := func() {
				if m.due != nil {
					m.due.Stop()
				}
				m.due = nil
			}
			var armed atomic.Bool
			var held, after atomic.Uint64 // for a reply yet to speak
			rec := hearsEach("one there", "two there", "three there", "four there")
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				m.mu.Lock()
				armed.Store(m.due != nil) // the request's own look
				held.Store(m.waits)
				unarm()
				// as memory was handed back with the request still held:
				// what is let go of is counted out of that heap
				m.base, m.gave = base, monoNow()+time.Hour
				m.mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				first, text, last := "", `data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m1","delta":"%s"}`+"\n\n",
					`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[],"usage":{"input_tokens":10,"output_tokens":3}}}`+"\n\n"
				switch c.proto {
				case provider.Chat:
					text, last = "data: "+chatText("plain-lab", "%s")+"\n\n", "data: "+chatStop("plain-lab")+"\n\ndata: [DONE]\n\n"
				case provider.Anthropic:
					first = `data: {"type":"message_start","message":{"id":"msg_01","type":"message","role":"assistant","model":"plain-lab","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}` + "\n\n" +
						`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n"
					text = `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"%s"}}` + "\n\n"
					last = `data: {"type":"content_block_stop","index":0}` + "\n\n" +
						`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}` + "\n\n" +
						`data: {"type":"message_stop"}` + "\n\n"
				}
				io.WriteString(w, first)
				for i, word := range rec.words { // a piece of the reply each
					fmt.Fprintf(w, text, word)
					w.(http.Flusher).Flush()
					select {
					case <-rec.said[i]:
					case <-r.Context().Done():
						return
					case <-time.After(30 * time.Second):
						t.Errorf("%q never came", word)
						return
					}
				}
				m.mu.Lock()
				after.Store(m.waits)
				m.mu.Unlock()
				io.WriteString(w, last)
			}))
			t.Cleanup(up.Close)
			p := provider.Provider{ID: "od", Name: "OD", Key: "k", Models: []string{"plain-lab"}}
			rest := `"max_tokens":4000`
			switch c.proto {
			case provider.Chat:
				p.Chat = up.URL + "/v1"
			case provider.Responses:
				p.Responses = up.URL + "/v1"
				rest = `"store":false,"max_output_tokens":4000`
			default:
				p.Anthropic = up.URL
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if c.apart {
				s.cacheApart.Store("od\x00plain-lab", true)
			}
			said := strings.Repeat("look at file 12 ", (longRequest+1<<10)/16)
			body := `{"model":"od/plain-lab",` + rest + `,"stream":true,"` + c.list + `":[{"role":"user","content":"` + said + `"}]}`
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(body)))
			if rec.Code != http.StatusOK || !armed.Load() {
				t.Fatalf("answered %d, its own look armed %v: %.200s", rec.Code, armed.Load(), rec.Body)
			}
			if held.Load() != uint64(len(body)) || after.Load() != 0 {
				t.Errorf("%d bytes of %d held for the reply before it spoke, %d after", held.Load(), len(body), after.Load())
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			looks, now := m.due != nil, m.base
			unarm()
			if looks != c.lets || (now < base-longRequest+1<<10) != c.lets {
				t.Fatalf("looks again %v, from a heap of %d KB, %d KB before", looks, now>>10, base>>10)
			}
		})
	}
}

// A Chat reply is asked again in place while it passes only until its request
// is let go of: what reads a void's end and what lets the request go are two
// readers of the stream, and were they ever to differ the vendor would be
// asked with nothing.
func TestVoidNotAskedAgainOnceTheRequestIsLetGo(t *testing.T) {
	for _, asked := range []bool{false, true} {
		h := newHoldWriter(httptest.NewRecorder(), true)
		h.alive = &keptAlive{proto: provider.Chat}
		h.passing, h.asked = true, asked
		if again := h.letGoVoid(nil, "cut"); again == asked {
			t.Errorf("request let go of %v: asked again %v", asked, again)
		}
	}
}

// The request a try sends its vendor has a context that reaches the try's reply
// (withReplySink), and one made under it is kept long past the try: the runtime
// keeps the timer of a deadline met in time until it is due or a sweep takes
// it. So what the reply was still to call at its next write goes with the try,
// for a reply through in one write has no next, and it holds the request's
// body (#12182), as the language kept for a streamed one's loop guard does.
func TestContextKeptPastItsTryHoldsNoBody(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if bytes.Contains(asked, []byte(`"stream":true`)) {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"this model can't do that","type":"invalid_request_error"}}`)
			return
		}
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1,"total_tokens":11}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "up", Name: "Up", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	var kept []context.Context
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		ctx, over := context.WithTimeout(r.Context(), time.Hour)
		over()
		kept = append(kept, ctx)
		return http.DefaultTransport.RoundTrip(r)
	})}
	h := s.Handler()
	for _, c := range []struct {
		path, stream string
		code         int
	}{
		{"/v1/chat/completions", "false", http.StatusOK},
		{"/v1/messages", "false", http.StatusOK},
		{"/v1/chat/completions", "true", http.StatusBadRequest},
		{"/v1/messages", "true", http.StatusBadRequest},
	} {
		path, size := c.path+" stream "+c.stream, 0
		ask := func(i int) {
			text := strings.Repeat(fmt.Sprintf("some text of conversation %d, ", i), 36_000)
			body := fmt.Sprintf(`{"model":"up/m1","max_tokens":100,"stream":%s,"messages":[{"role":"user","content":%q}]}`, c.stream, text)
			size = len(body)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", c.path, strings.NewReader(body)))
			if w.Code != c.code {
				t.Fatalf("%s: status %d: %s", path, w.Code, w.Body)
			}
		}
		const n = 8
		ask(0) // what a first request leaves for good
		was, asked := heapAtRest(), len(kept)
		for i := range n {
			ask(i + 1)
		}
		if got := len(kept) - asked; got < n {
			t.Fatalf("%s: %d requests to the vendor, want %d or more", path, got, n)
		}
		held := heapAtRest() - was
		t.Logf("%s: %d requests of %d KB over, %d KB held", path, n, size>>10, held>>10)
		if held > int64(size) {
			t.Errorf("%s: %d requests of %d KB that are over still hold %d KB", path, n, size>>10, held>>10)
		}
		runtime.KeepAlive(kept)
	}
}

// A long request that ends with no reply is no longer waited for.
func TestLongRequestRefusedIsWaitedForNoMore(t *testing.T) {
	fresh(t)
	settling(t, time.Hour)
	s := New()
	body := `{"model":"nobody/nothing","messages":[{"role":"user","content":"` + strings.Repeat("a", longRequest) + `"}]}`
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	m := &s.settled
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.due != nil {
		m.due.Stop()
	}
	if w.Code < 400 || m.waits != 0 {
		t.Fatalf("answered %d, %d bytes still held for a reply", w.Code, m.waits)
	}
}
