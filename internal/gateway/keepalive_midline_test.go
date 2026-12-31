package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A Chat vendor that stops inside a data line. OpenCode got
//
//	data: {"id":"gw-…","object":"chat.completion.chunk","cre: keepalive
//
// and the blank line after it made an event of it, whose JSON it refuses
// without asking again (#7012). The comment is magpie's own, while the
// vendor says nothing, or one the vendor's relay put there itself; each
// goes out between two lines, and the vendor's half line is whole again or
// never told. With something in the request masked the reply goes through
// the writer that puts the values back, so both are tried.
func TestKeepaliveStaysOutOfAHalfLine(t *testing.T) {
	const (
		first = `data: {"id":"gw-1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"hel"}}]}` + "\n\n"
		half  = `data: {"id":"gw-1","object":"chat.completion.chunk","cre`
		rest  = `ated":1,"model":"m1","choices":[{"index":0,"delta":{"content":"lo"}}]}` + "\n\n"
		done  = `data: {"id":"gw-1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	)
	for _, tc := range []struct {
		name  string
		own   string // the vendor's own comment inside its half line
		after string // what follows once the client has read a keepalive
		cut   bool
	}{
		{"goes on", "", rest + done, false},
		{"is cut", "", "", true},
		{"the vendor's comment, goes on", ": keepalive\n", rest + done, false},
		{"the vendor's comment and blank line, goes on", ": keepalive\n\n", rest + done, false},
		{"the vendor's comment and blank line, is cut", ": keepalive\n\n", "", true},
	} {
		for _, masks := range []bool{false, true} {
			name := tc.name
			if masks {
				name += ", masked"
			}
			t.Run(name, func(t *testing.T) {
				fresh(t)
				quietFast(t)
				heard := make(chan struct{})
				var sent []byte
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					sent, _ = io.ReadAll(r.Body)
					w.Header().Set("Content-Type", "text/event-stream")
					flush := w.(http.Flusher).Flush
					io.WriteString(w, first+half)
					flush()
					select {
					case <-heard:
					case <-time.After(5 * time.Second):
						t.Error("no keepalive while the vendor said nothing")
					case <-r.Context().Done():
						return
					}
					if tc.own != "" {
						io.WriteString(w, tc.own)
						flush()
						time.Sleep(20 * time.Millisecond) // a read of its own
					}
					io.WriteString(w, tc.after)
				}))
				t.Cleanup(up.Close)
				if err := provider.Save(provider.Provider{ID: "fixture", Name: "Fixture", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
					t.Fatal(err)
				}
				if err := settings.Save(settings.Settings{Redact: masks, RedactPersonal: masks}); err != nil {
					t.Fatal(err)
				}
				gw := httptest.NewServer(New().Handler())
				t.Cleanup(gw.Close)
				resp, err := http.Post(gw.URL+"/v1/chat/completions", "application/json",
					strings.NewReader(`{"model":"fixture/m1","stream":true,"messages":[{"role":"user","content":"write to moon.shard@proton.me"}]}`))
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				body := readQuiet(resp.Body, heard, "hel")
				if masks == strings.Contains(string(sent), "moon.shard@proton.me") {
					t.Fatalf("masked %v, sent %s", masks, sent)
				}
				words := ""
				if err := readSSE(strings.NewReader(body), func(_, data string) error {
					if data == "[DONE]" {
						return nil
					}
					var ev struct {
						Choices []struct{ Delta struct{ Content string } }
					}
					if err := json.Unmarshal([]byte(data), &ev); err != nil {
						t.Errorf("an event no client can parse: %q", data)
					}
					for _, c := range ev.Choices {
						words += c.Delta.Content
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				if tc.cut {
					if words != "hel" || !strings.Contains(body, `"error"`) {
						t.Errorf("a reply cut in a line: %q", body)
					}
				} else if words != "hello" || strings.Contains(body, `"error"`) || !strings.Contains(body, "[DONE]") {
					t.Errorf("a reply that went on: %q", body)
				}
			})
		}
	}
}
