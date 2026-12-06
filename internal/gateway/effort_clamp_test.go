package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// minicodeRefusal is minicode-free's 400 for a reasoning level it doesn't
// take (@EmotionAurora on X), its message as the agent showed it.
const minicodeRefusal = `{"error":{"message":"不支持的 reasoning.effort: 'xhigh' (可选: high, low, medium, minimal)","type":"invalid_request_error","param":null,"code":null}}`

// minicodeUp is a relay that takes minimal, low, medium and high and
// turns any other level away as minicode-free does.
type minicodeUp struct {
	mu    sync.Mutex
	asked []string
}

func (u *minicodeUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var q struct {
		Effort    string `json:"reasoning_effort"`
		Reasoning struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
	}
	json.Unmarshal(b, &q)
	e := q.Effort
	if strings.HasSuffix(r.URL.Path, "/responses") {
		e = q.Reasoning.Effort
	}
	u.mu.Lock()
	u.asked = append(u.asked, e)
	u.mu.Unlock()
	if e != "" && !slices.Contains([]string{"high", "low", "medium", "minimal"}, e) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, strings.Replace(minicodeRefusal, "'xhigh'", "'"+e+"'", 1))
		return
	}
	if strings.HasSuffix(r.URL.Path, "/responses") {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"deepseek-v4.1-flash"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
		return
	}
	if bytes.Contains(b, []byte(`"stream":true`)) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"pong"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`,
			`data: [DONE]`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"c1","choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
}

func (u *minicodeUp) took() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.asked
	u.asked = nil
	return out
}

// The relay's 400 for a level it doesn't take is asked again once at the
// nearest it lists, and the model goes at those from then on: from a
// Responses, Chat or Messages client, to a relay on either API, whether
// the model's levels in magpie are models.dev's (low, high, max) or not
// known. No rest, and the agent sees the answer, not the 400.
func TestEffortClampedToTheLevelsListed(t *testing.T) {
	clients := []struct{ name, path, body, asks string }{
		{"responses", "/v1/responses", `{"model":"minicode-free/deepseek-v4.1-flash","input":"ping","stream":true,"reasoning":{"effort":"xhigh"}}`, "xhigh"},
		{"chat", "/v1/chat/completions", `{"model":"minicode-free/deepseek-v4.1-flash","messages":[{"role":"user","content":"ping"}],"reasoning_effort":"xhigh"}`, "xhigh"},
		{"messages", "/v1/messages", `{"model":"minicode-free/deepseek-v4.1-flash","max_tokens":64000,"messages":[{"role":"user","content":"ping"}],"thinking":{"type":"enabled","budget_tokens":32000},"output_config":{"effort":"xhigh"}}`, "xhigh"},
	}
	for _, api := range []string{"responses", "chat"} {
		for _, levels := range [][]string{nil, {"low", "high", "max"}} {
			for _, c := range clients {
				t.Run(api+"/"+strings.Join(levels, ",")+"/"+c.name, func(t *testing.T) {
					fresh(t)
					up := &minicodeUp{}
					srv := httptest.NewServer(up)
					t.Cleanup(srv.Close)
					p := provider.Provider{ID: "minicode-free", Name: "minicode-free", Key: "k", Models: []string{"deepseek-v4.1-flash"}}
					if api == "responses" {
						p.Responses = srv.URL + "/v1"
					} else {
						p.Chat = srv.URL + "/v1"
					}
					if err := provider.Save(p); err != nil {
						t.Fatal(err)
					}
					if levels != nil {
						if err := provider.SetModelEfforts("minicode-free/deepseek-v4.1-flash", levels); err != nil {
							t.Fatal(err)
						}
					}
					s := New()
					code, body := postTo(t, s, c.path, c.body)
					asked := up.took()
					if code != 200 || !strings.Contains(body, "pong") {
						t.Fatalf("first: %d %s (asked %v)", code, body, asked)
					}
					if len(asked) != 2 || asked[0] == "high" || asked[1] != "high" {
						t.Fatalf("first asked %v, want the level sent and then high", asked)
					}
					code, body = postTo(t, s, c.path, c.body)
					if asked := up.took(); code != 200 || len(asked) != 1 || asked[0] != "high" {
						t.Fatalf("next: %d asked %v, want high at once: %s", code, asked, body)
					}
					if r := restingNow(t); len(r) > 0 {
						t.Fatalf("rested for a level: %v", r)
					}
				})
			}
		}
	}
}

// A refusal of something else, or one listing the level sent, is not
// asked again: it goes back as it came.
func TestEffortNotClampedForOtherRefusals(t *testing.T) {
	for _, refusal := range []string{
		`{"error":{"message":"不支持的 reasoning.effort: 'high' (可选: high, low, medium, minimal)","type":"invalid_request_error"}}`,
		`{"error":{"message":"不支持的 text.verbosity: 'high' (可选: low, medium)","type":"invalid_request_error"}}`,
		`{"error":{"message":"Invalid 'input[0].content': string too long.","type":"invalid_request_error"}}`,
	} {
		fresh(t)
		var n int
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			n++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, refusal)
		}))
		t.Cleanup(srv.Close)
		if err := provider.Save(provider.Provider{ID: "minicode-free", Name: "minicode-free", Key: "k", Models: []string{"deepseek-v4.1-flash"}, Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		code, _ := postTo(t, New(), "/v1/chat/completions", `{"model":"minicode-free/deepseek-v4.1-flash","messages":[{"role":"user","content":"ping"}],"reasoning_effort":"high"}`)
		mu.Lock()
		if code != 400 || n != 1 {
			t.Errorf("%d after %d tries, want the 400 once: %s", code, n, refusal)
		}
		mu.Unlock()
	}
}
