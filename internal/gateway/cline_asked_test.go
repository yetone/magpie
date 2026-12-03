package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A ClinePass reply that names a route of its own (vmc/…-contributor-
// fallbacks) and no provider leaves its try saying what was asked for, so
// the Routing page can tell "asked for, not said who answered" from
// "nothing asked for" (zRain on Discord, 10-24). Since 2026-11-06 Cline
// refuses providerOptions (#5442), so a DeepSeek request asks for nothing
// with the Upstream tick or without it, and the try doesn't say it asked
// DeepSeek; glm-5.3-flash, pinned by OpenRouter's provider.only, which
// Cline still takes, says z-ai with the tick. On a Chat client's path and
// on the Responses one Codex takes.
func TestClinePassTryKeepsWhatWasAsked(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
		for _, c := range []struct {
			model string
			tick  bool
			want  string
		}{
			{"cline-pass/deepseek-v4.1-flash-1017", false, ""},
			{"cline-pass/deepseek-v4.1-flash-1017", true, ""},
			{"cline-pass/glm-5.3-flash", false, ""},
			{"cline-pass/glm-5.3-flash", true, "z-ai"},
		} {
			model, tick, want := c.model, c.tick, c.want
			name := path + "/" + model + "/tick-off"
			if tick {
				name = path + "/" + model + "/tick-on"
			}
			t.Run(name, func(t *testing.T) {
				fresh(t)
				var sent string
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					sent = string(b)
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, `data: {"id":"g1","object":"chat.completion.chunk","model":"vmc/deepseek-v4p1-flash-1017-contributor-fallbacks","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"}}]}`+"\n\n")
					io.WriteString(w, `data: {"id":"g1","object":"chat.completion.chunk","model":"vmc/deepseek-v4p1-flash-1017-contributor-fallbacks","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`+"\n\n")
					io.WriteString(w, "data: [DONE]\n\n")
				}))
				t.Cleanup(up.Close)
				p := provider.Provider{ID: "clinepass", Name: "ClinePass", Preset: "clinepass", Key: "k", Chat: up.URL + "/v1",
					Models: []string{model}, PinUpstream: tick}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				body := `{"model":"clinepass/` + model + `","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
				if path == "/v1/responses" {
					body = `{"model":"clinepass/` + model + `","stream":true,"input":"hi"}`
				}
				s := New()
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
				if rec.Code != 200 {
					t.Fatalf("%d %s", rec.Code, rec.Body)
				}
				if strings.Contains(sent, `providerOptions`) {
					t.Errorf("providerOptions sent with the tick %v: %s", tick, sent)
				}
				if pinned := strings.Contains(sent, `"provider":{"only":["z-ai"]}`); pinned != (want != "") {
					t.Errorf("provider.only sent %v, want %v: %s", pinned, want != "", sent)
				}
				r := lastRoute(s)
				if len(r.Tries) != 1 {
					t.Fatalf("tries %+v", r.Tries)
				}
				tr := r.Tries[0]
				if tr.Pin != want || tr.Upstream != "" || !strings.HasPrefix(tr.Served, "vmc/") {
					t.Errorf("try pin %q (want %q), upstream %q, served %q", tr.Pin, want, tr.Upstream, tr.Served)
				}
			})
		}
	}
}

// From 11-30 ClinePass names every reply by a cw-…-fallbacks config, the
// version's dot dropped (leon38998 on Discord, 12-03, these names as the
// replies carried them, a private pool answering glm-5.3-flash). Such a
// reply is the model asked for, its Upstream the provider the reply names;
// glm-5.3 answered by glm-5.3-flash's config is still a swap.
func TestClinePassFallbacksConfigIsTheModelAsked(t *testing.T) {
	for _, c := range []struct {
		model, served string
		swapped       bool
	}{
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/cw-deepseek-v41-flash-1017-fallbacks", false},
		{"cline-pass/glm-5.3-flash", "vmc/cw-glm-53-flash-fallbacks", false},
		{"cline-pass/glm-5.3", "vmc/cw-glm-53-fallbacks", false},
		{"cline-pass/glm-5.3", "vmc/cw-glm-53-flash-fallbacks", true},
	} {
		c := c
		t.Run(c.model+"/"+c.served, func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, `data: {"id":"g1","object":"chat.completion.chunk","model":"`+c.served+`","choices":[{"index":0,"delta":{"role":"assistant","content":"hi","provider_metadata":{"gateway":{"routing":{"finalProvider":"openai-compatible-private"}}}}}]}`+"\n\n")
				io.WriteString(w, `data: {"id":"g1","object":"chat.completion.chunk","model":"`+c.served+`","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`+"\n\n")
				io.WriteString(w, "data: [DONE]\n\n")
			}))
			t.Cleanup(up.Close)
			p := provider.Provider{ID: "clinepass", Name: "ClinePass", Preset: "clinepass", Key: "k", Chat: up.URL + "/v1", Models: []string{c.model}}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			s := New()
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"clinepass/`+c.model+`","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			r := lastRoute(s)
			if len(r.Tries) != 1 {
				t.Fatalf("tries %+v", r.Tries)
			}
			tr := r.Tries[0]
			if tr.Served != c.served || tr.Swapped != c.swapped || r.Swapped != c.swapped {
				t.Errorf("served %q: try swapped %v, route swapped %v, want %v", tr.Served, tr.Swapped, r.Swapped, c.swapped)
			}
			if tr.Upstream != "openai-compatible-private" {
				t.Errorf("upstream %q", tr.Upstream)
			}
		})
	}
}
