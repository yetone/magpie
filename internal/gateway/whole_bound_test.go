package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A reply the agent gets whole is held until its end, and a vendor that
// never ends one had all of it held, several times over: 700 MB sent took
// from 2.7 to 5.3 GB. Past wholeMost it is given up on, on every route that
// holds one, and the agent is told why, with none of the half reply.
func TestEndlessWholeReplyIsGivenUpOn(t *testing.T) {
	was := wholeMost
	wholeMost = 1 << 20
	t.Cleanup(func() { wholeMost = was })
	const most = 64 << 20 // where the vendor stops, should nobody stop it
	text := func(i int) string {
		var b strings.Builder
		for j := range 200 {
			fmt.Fprintf(&b, "word%d of piece %d, ", j*7919%1000+i, i)
		}
		return b.String()
	}
	const (
		chatHead = `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"`
		respHead = `{"id":"r","object":"response","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"`
		msgHead  = `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"`
	)
	chatEvent := func(i int) string {
		return `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"` + text(i) + `"}}]}` + "\n\n"
	}
	respEvent := func(i int) string {
		return "event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","item_id":"i","output_index":0,"content_index":0,"delta":"` + text(i) + `"}` + "\n\n"
	}
	msgEvent := func(i int) string {
		return "event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + text(i) + `"}}` + "\n\n"
	}
	const (
		respStart = "event: response.created\n" + `data: {"type":"response.created","response":{"id":"r1","object":"response","status":"in_progress","output":[]}}` + "\n\n"
		msgStart  = "event: message_start\n" + `data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}` + "\n\n" +
			"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n"
		chatAsk = `{"model":"MODEL","messages":[{"role":"user","content":"hi"}]}`
		respAsk = `{"model":"MODEL","input":"hi"}`
		msgAsk  = `{"model":"MODEL","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
	)
	const json, events = "application/json", "text/event-stream"
	for _, c := range []struct {
		name, path, ask string
		to              provider.Protocol
		ct, head        string
		piece           func(int) string
		by              string // what answers: a provider, another magpie, a plugin
	}{
		{"chat", "/v1/chat/completions", chatAsk, provider.Chat, json, chatHead, text, ""},
		{"chat, plain text", "/v1/chat/completions", chatAsk, provider.Chat, "text/plain", chatHead, text, ""},
		{"responses", "/v1/responses", respAsk, provider.Responses, json, respHead, text, ""},
		{"messages", "/v1/messages", msgAsk, provider.Anthropic, json, msgHead, text, ""},
		{"messages of a chat stream", "/v1/messages", msgAsk, provider.Chat, events, "", chatEvent, ""},
		{"responses of a chat stream", "/v1/responses", respAsk, provider.Chat, events, "", chatEvent, ""},
		{"responses of a messages stream", "/v1/responses", respAsk, provider.Anthropic, events, msgStart, msgEvent, ""},
		{"messages of a responses stream", "/v1/messages", msgAsk, provider.Responses, events, respStart, respEvent, ""},
		{"messages of another magpie's stream", "/v1/messages", msgAsk, provider.Anthropic, events, msgStart, msgEvent, "magpie"},
		{"responses of a plugin's stream", "/v1/responses", respAsk, provider.Responses, events, respStart, respEvent, "plugin"},
		{"messages of a plugin, as sent", "/v1/messages", msgAsk, provider.Anthropic, json, msgHead, text, "as sent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent, asked atomic.Int64
			vendor := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", c.ct)
				io.WriteString(w, c.head)
				for i, n := 0, 0; n < most && r.Context().Err() == nil; i++ {
					k, err := io.WriteString(w, c.piece(i))
					if n += k; err != nil {
						return
					}
					sent.Add(int64(k))
				}
			})
			model := "fake/m1"
			switch c.by {
			case "plugin":
				model = besideFake(t, "grok", vendor) + "/fake-resp"
			case "as sent":
				t.Setenv("FAKE_PASSTHROUGH", "1")
				model = besideFake(t, "fakeco", vendor) + "/fake-claude"
			default:
				fresh(t)
				up := httptest.NewServer(vendor)
				t.Cleanup(func() { up.CloseClientConnections(); up.Close() })
				p := provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}}
				if c.by == "magpie" {
					p.Preset, p.Chat = provider.RemoteMagpiePreset, up.URL
				}
				switch c.to {
				case provider.Chat:
					p.Chat = up.URL + "/v1"
				case provider.Responses:
					p.Responses = up.URL + "/v1"
				case provider.Anthropic:
					p.Anthropic = up.URL
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", c.path, strings.NewReader(strings.Replace(c.ask, "MODEL", model, 1)))
			if c.by == "as sent" {
				for k, v := range ccAsSentHeaders {
					req.Header.Set(k, v)
				}
			}
			New().Handler().ServeHTTP(rec, req)
			got := rec.Body.String()
			if rec.Code != http.StatusBadGateway || !strings.Contains(got, "more than magpie holds") {
				t.Errorf("the agent is told %d, %d bytes: %.300s", rec.Code, len(got), got)
			}
			if strings.Contains(got, "of piece") {
				t.Errorf("half a reply went with it, %d bytes", len(got))
			}
			if n := asked.Load(); n != 1 {
				t.Errorf("the same provider was asked %d times", n)
			}
			if n := sent.Load(); n >= most {
				t.Errorf("all %d MB of it were read", n>>20)
			}
		})
	}
}
