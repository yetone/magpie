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
)

// heldThenSpent answers as agy-tui's Chat stream does: the role chunk at
// once, then first (when any), ": working" every 20ms for quiet, then
// the error frame and [DONE].
func heldThenSpent(t *testing.T, first string, quiet time.Duration, frame string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`+"\n\n")
		if first != "" {
			io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":`+first+`}]}`+"\n\n")
		}
		fl.Flush()
		for end := time.Now().Add(quiet); time.Now().Before(end); {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			io.WriteString(w, ": working\n\n")
			fl.Flush()
		}
		io.WriteString(w, "data: "+frame+"\n\ndata: [DONE]\n\n")
		fl.Flush()
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"gemini-4-neon"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
}

func askGeminiStream(s *Server) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/v1beta/models/fake/gemini-4-neon:streamGenerateContent?alt=sse",
		strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)))
	return w
}

const agySpent = `{"error":{"message":"Resource has been exhausted (e.g. check quota).","type":"rate_limit_error","status":429,"resets_in_seconds":3600}}`

// agy2api's report (12-17): a Gemini quota spent on agy-tui, its 429 said
// in the Chat stream after the role chunk the plugin opens with, reached
// a Gemini client as a 200 with Google's bare error inside: the caller
// booked it upstream_stream_error, and the same 429 answered as a status
// a second later was upstream_rate_limited. Nothing of the reply sent,
// the error is the answer's status, with its wait; once a part is sent,
// or the stream has waited past geminiHeadersAfter, it is said in the
// stream with the wait as google.rpc.RetryInfo.
func TestGeminiErrorBeforeStreamIsItsStatus(t *testing.T) {
	was := geminiHeadersAfter
	geminiHeadersAfter = 400 * time.Millisecond
	t.Cleanup(func() { geminiHeadersAfter = was })

	t.Run("far wait", func(t *testing.T) {
		fresh(t)
		heldThenSpent(t, "", 0, agySpent)
		s := New()
		w := askGeminiStream(s)
		if w.Code != 429 || strings.Contains(w.Header().Get("Content-Type"), "event-stream") {
			t.Fatalf("answered %d %v: %s", w.Code, w.Header(), w.Body)
		}
		b := w.Body.String()
		if !strings.Contains(b, `"status":"RESOURCE_EXHAUSTED"`) || !strings.Contains(b, `"code":429`) {
			t.Fatalf("body: %s", b)
		}
		// past farWait: the turn ends, its wait said as Google says it
		if !strings.Contains(b, geminiRetryInfo) || w.Header().Get("X-Should-Retry") != "false" || w.Header().Get("Retry-After") == "" {
			t.Fatalf("a far wait not said: %v %s", w.Header(), b)
		}
		if strings.Contains(b, "ErrorInfo") {
			t.Fatalf("a reason the vendor never named: %s", b)
		}
		state := s.Trace(context.Background(), 0, 0)
		if len(state.Routes) != 1 || state.Routes[0].Status != 429 {
			t.Fatalf("route: %+v", state.Routes)
		}
	})

	t.Run("near wait", func(t *testing.T) {
		fresh(t)
		heldThenSpent(t, "", 0, `{"error":{"message":"slow down","type":"rate_limit_error","status":429,"resets_in_seconds":30}}`)
		w := askGeminiStream(New())
		if w.Code != 429 || w.Header().Get("Retry-After") == "" || w.Header().Get("X-Should-Retry") != "" {
			t.Fatalf("answered %d %v: %s", w.Code, w.Header(), w.Body)
		}
	})

	// the stream waited past geminiHeadersAfter: its 200 went with a
	// keepalive, and the error is said in it, with the wait
	t.Run("after the headers", func(t *testing.T) {
		fresh(t)
		heldThenSpent(t, "", 3*geminiHeadersAfter, agySpent)
		w := askGeminiStream(New())
		b := w.Body.String()
		if w.Code != 200 || !strings.Contains(b, `"status":"RESOURCE_EXHAUSTED"`) || !strings.Contains(b, `"retryDelay":"3600s"`) {
			t.Fatalf("answered %d: %s", w.Code, b)
		}
	})

	t.Run("after a part", func(t *testing.T) {
		fresh(t)
		heldThenSpent(t, `{"content":"Hi"}`, 0, agySpent)
		w := askGeminiStream(New())
		b := w.Body.String()
		if w.Code != 200 || !strings.Contains(b, `"Hi"`) || !strings.Contains(b, geminiRetryInfo) || !strings.Contains(b, `"retryDelay":"3600s"`) {
			t.Fatalf("answered %d: %s", w.Code, b)
		}
	})
}
