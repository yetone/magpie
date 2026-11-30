package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// @roeaeor on X: a custom provider's Responses URL saved as the endpoint
// itself (…/v1/responses) had magpie ask POST /v1/responses/responses, a
// 404. An agent's request through the gateway goes to …/v1/responses once,
// and a chat URL saved as …/v1/chat/completions is asked once too.
func TestEndpointSavedWholeIsAskedOnce(t *testing.T) {
	for _, tc := range []struct{ name, field, path, at, body string }{
		{"responses", "responses", "/v1/responses", "/v1/responses", `{"model":"relay/gpt-6.2-soll","input":"hi"}`},
		{"responses with a slash", "responses", "/v1/responses/", "/v1/responses", `{"model":"relay/gpt-6.2-soll","input":"hi"}`},
		{"chat", "chat", "/v1/chat/completions", "/v1/chat/completions", `{"model":"relay/gpt-6.2-soll","messages":[{"role":"user","content":"hi"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			var mu sync.Mutex
			var asked []string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				mu.Lock()
				asked = append(asked, r.Method+" "+r.URL.Path)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "POST /v1/responses":
					io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"gpt-6.2-soll","output":[{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"HELLO"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`)
				case "POST /v1/chat/completions":
					io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"gpt-6.2-soll","choices":[{"index":0,"message":{"role":"assistant","content":"HELLO"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
				default:
					w.WriteHeader(http.StatusNotFound)
					io.WriteString(w, `{"error":{"message":"not found"}}`)
				}
			}))
			defer up.Close()
			p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-6.2-soll"}}
			if tc.field == "chat" {
				p.Chat = up.URL + tc.path
			} else {
				p.Responses = up.URL + tc.path
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", strings.TrimSuffix(tc.at, "/"), strings.NewReader(tc.body)))
			mu.Lock()
			defer mu.Unlock()
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "HELLO") {
				t.Fatalf("%d %s, asked %v", rec.Code, rec.Body, asked)
			}
			for _, a := range asked {
				if a != "POST "+tc.at {
					t.Fatalf("asked %v, want only POST %s", asked, tc.at)
				}
			}
		})
	}
}
