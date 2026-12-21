package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// zhuzhuzacx on X: a client's stream:false request, translated to a Chat
// relay of the user's own, went to the relay as stream:true. The relay's
// own upstream ended its stream without [DONE] or a finish_reason, so
// magpie read an empty reply and asked again for ~44s before a 502, while
// the relay answered stream:false whole. A translation whose client asked
// for one body asks a provider the user added for one body too.

// wholeRelay is a Chat relay that answers stream:false with a whole
// chat.completion, and stream:true as streamed says: "void" its role chunk
// and nothing after it, "cut" text with no finish_reason and no [DONE],
// "whole" the whole chat.completion as for stream:false. It keeps the
// stream field of every request.
type wholeRelay struct {
	mu       sync.Mutex
	streams  []bool
	streamed string
	refuse   bool // stream:false is turned away, as a backend that only streams does
}

func (f *wholeRelay) asks() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.streams...)
}

func (f *wholeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	stream := gjson.GetBytes(b, "stream").Bool()
	f.mu.Lock()
	f.streams = append(f.streams, stream)
	f.mu.Unlock()
	const whole = `{"id":"c1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"the whole answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`
	if !stream && f.refuse {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"Stream must be set to true","type":"invalid_request_error"}}`)
		return
	}
	if !stream || f.streamed == "whole" {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, whole)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`+"\n\n")
	switch f.streamed {
	case "cut":
		io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"content":"the streamed "}}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"content":"answer"}}]}`+"\n\n")
	case "done":
		io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"content":"the streamed answer"}}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}
}

// wholeClients are the requests for one body that a Chat-only provider
// translates: Messages and Responses.
var wholeClients = []struct{ path, body, text string }{
	{"/v1/messages", `{"model":"ag/m1","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hi"}]}`, "content.0.text"},
	{"/v1/responses", `{"model":"ag/m1","stream":false,"input":"hi"}`, "output.0.content.0.text"},
}

func TestTranslatedWholeAskedWhole(t *testing.T) {
	for _, streamed := range []string{"void", "cut", "whole"} {
		for _, c := range wholeClients {
			t.Run(streamed+c.path, func(t *testing.T) {
				fresh(t)
				f := &wholeRelay{streamed: streamed}
				up := httptest.NewServer(f)
				defer up.Close()
				if err := provider.Save(provider.Provider{ID: "ag", Name: "autogateway", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				code, body := post(t, c.path, c.body)
				if code != 200 || gjson.Get(body, c.text).String() != "the whole answer" {
					t.Fatalf("HTTP %d after %s and %d asks %v: %s", code, time.Since(start), len(f.asks()), f.asks(), body)
				}
				if asks := f.asks(); len(asks) != 1 || asks[0] {
					t.Fatalf("the relay was asked %v (stream per ask), not once for one body", asks)
				}
				// the whole reply's usage is the request's
				if recs := usage.Load(time.Time{}); len(recs) != 1 || recs[0].Input != 7 || recs[0].Output != 3 || recs[0].Status != 200 {
					t.Fatalf("records %+v", recs)
				}
			})
		}
	}
}

// A backend that turns a request for one body away ("Stream must be set
// to true") is asked streamed at once, and from then on, as a relayed
// request to it is (TestWholeReplyFromAStreamOnlyBackend).
func TestTranslatedWholeRefusedAsksStreamed(t *testing.T) {
	fresh(t)
	f := &wholeRelay{streamed: "done", refuse: true}
	up := httptest.NewServer(f)
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "ag", Name: "autogateway", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	c := wholeClients[0]
	h := New().Handler()
	for i := range 2 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.body)))
		if rec.Code != 200 || gjson.Get(rec.Body.String(), c.text).String() != "the streamed answer" {
			t.Fatalf("ask %d: HTTP %d: %s", i, rec.Code, rec.Body.String())
		}
	}
	if asks := f.asks(); len(asks) != 3 || asks[0] || !asks[1] || !asks[2] {
		t.Fatalf("the relay was asked %v (stream per ask), want refused whole once, then streamed", asks)
	}
}

// A preset vendor's provider, and one the user set to stream off, are
// asked as before: the preset's streamed, the stream-off one whole.
func TestTranslatedWholeScope(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    provider.Provider
		want bool // asked streamed
	}{
		{"preset", provider.Provider{ID: "ag", Name: "Mistral", Preset: "mistral", Key: "k", Models: []string{"m1"}}, true},
		{"stream off", provider.Provider{ID: "ag", Name: "autogateway", Key: "k", Models: []string{"m1"}, StreamOff: true}, false},
		{"stream only", provider.Provider{ID: "ag", Name: "autogateway", Key: "k", Models: []string{"m1"}, StreamOnly: true}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fresh(t)
			f := &wholeRelay{streamed: "done"}
			up := httptest.NewServer(f)
			defer up.Close()
			tt.p.Chat = up.URL + "/v1"
			if err := provider.Save(tt.p); err != nil {
				t.Fatal(err)
			}
			c := wholeClients[0]
			code, body := post(t, c.path, c.body)
			if code != 200 || !strings.HasPrefix(gjson.Get(body, c.text).String(), "the ") {
				t.Fatalf("HTTP %d: %s", code, body)
			}
			if asks := f.asks(); len(asks) != 1 || asks[0] != tt.want {
				t.Fatalf("asked %v (stream per ask), want one ask, streamed %v", asks, tt.want)
			}
		})
	}
}
