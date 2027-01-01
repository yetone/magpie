package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/yetone/magpie/internal/provider"
)

// A plugin's reply keeps no body of its request once it has spoken, as no
// other vendor's does (TestStreamingRepliesKeepNoBody): the body in the
// request's context, which the plugin's fetch takes its bytes from, is let
// go once the request was answered.
func TestPluginRepliesKeepNoBody(t *testing.T) {
	const n = 4
	turn := strings.Repeat("some text of the conversation, ", 1200)
	for _, c := range []struct {
		model, path, list, begin string
		piece                    func(string) string
	}{
		{"fake-1", "/v1/chat/completions", "messages", "",
			func(s string) string {
				return "data: " + `{"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"` + s + `"},"finish_reason":null}]}` + "\n\n"
			}},
		// kept for a previous_response_id once it was answered, not before
		{"fake-resp", "/v1/responses", "input",
			"event: response.created\ndata: " + `{"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","model":"m1","output":[]}}` + "\n\n" +
				"event: response.output_item.added\ndata: " + `{"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","status":"in_progress","role":"assistant","content":[]}}` + "\n\n",
			func(s string) string {
				return "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"` + s + `"}` + "\n\n"
			}},
	} {
		t.Run(c.model, func(t *testing.T) {
			said, release := make(chan struct{}), make(chan struct{})
			pid := besideFake(t, "keeps-one-body", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, c.begin+c.piece("first words"))
				w.(http.Flusher).Flush()
				<-said
				io.WriteString(w, c.piece("second words"))
				w.(http.Flusher).Flush()
				<-release
			}))
			var sb strings.Builder
			fmt.Fprintf(&sb, `{"model":%q,"stream":true,%q:[`, pid+"/"+c.model, c.list)
			for i := range 40 {
				fmt.Fprintf(&sb, `{"role":%q,"content":%q},`, []string{"user", "assistant"}[i%2], fmt.Sprint(i, turn))
			}
			sb.WriteString(`{"role":"user","content":"go on"}]}`)
			body := sb.String()
			h := New().Handler()
			first, second := make(chan struct{}, n), make(chan struct{}, n)
			before := heapAtRest()
			var wg sync.WaitGroup
			defer wg.Wait()
			once := sync.OnceFunc(func() { close(release) })
			defer once()
			for range n {
				wg.Go(func() {
					pr, pw := io.Pipe()
					go func() {
						saw(t, pr, "first words", first)
						saw(t, pr, "second words", second)
						io.Copy(io.Discard, pr)
					}()
					h.ServeHTTP(&streamingHold{h: http.Header{}, w: pw}, httptest.NewRequest("POST", c.path, strings.NewReader(body)))
					pw.Close()
				})
			}
			for range n {
				<-first
			}
			close(said)
			for range n {
				<-second
			}
			most := int64(len(body)) * 3 / 5
			if c.list == "input" { // kept for a previous_response_id
				most = int64(len(body)) * 9 / 5
			}
			held := heapDownTo(before+n*most) - before
			once()
			t.Logf("%.2f times the body each", float64(held)/n/float64(len(body)))
			if held/n > most {
				t.Errorf("%d replies to requests of %d KB hold %d KB, %.1f times the body each", n, len(body)>>10, held>>10, float64(held)/n/float64(len(body)))
			}
		})
	}
}

// Both ways a request goes to a plugin, refitted for it (forwardOnce) and as
// the agent sent it (forwardAsSent), hand the plugin's fetch the body it was
// made of, not a copy of it, and hold on to neither once it was answered,
// its reply still open.
func TestPluginRequestsHandTheirBodyOver(t *testing.T) {
	type send func(context.Context, provider.Provider, provider.Protocol, string, []byte, http.Header) (*http.Response, error)
	release := make(chan struct{})
	pid := besideFake(t, "hands-its-body-over", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {}\n\n")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer close(release)
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	text := strings.Repeat("some text of the conversation, ", 120_000)
	for name, f := range map[string]send{"refitted": s.forwardOnce, "as sent": s.forwardAsSent} {
		t.Run(name, func(t *testing.T) {
			ask := func() (*http.Response, weak.Pointer[byte], uint64) {
				body := fmt.Appendf(make([]byte, 0, len(text)+256), `{"model":"fake-1","stream":true,"messages":[{"role":"user","content":%q}]}`, text)
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				res, err := f(t.Context(), *p, provider.Chat, "/chat/completions", body, http.Header{})
				runtime.ReadMemStats(&after)
				if err != nil {
					t.Fatal(err)
				}
				return res, weak.Make(&body[0]), after.TotalAlloc - before.TotalAlloc
			}
			// the least of four: the first asks start the plugin's host,
			// and TotalAlloc counts what every goroutine makes
			least := ^uint64(0)
			for range 4 {
				res, body, made := ask()
				defer res.Body.Close()
				if res.StatusCode != http.StatusOK {
					t.Fatalf("status %d", res.StatusCode)
				}
				least = min(least, made)
				for end := time.Now().Add(10 * time.Second); body.Value() != nil; time.Sleep(5 * time.Millisecond) {
					if runtime.GC(); time.Now().After(end) {
						t.Fatal("the request's body is held while its reply is open")
					}
				}
			}
			t.Logf("%.2f times the body made to send it", float64(least)/float64(len(text)))
			if !raceOn && least > uint64(len(text))/2 {
				t.Errorf("%d KB made to send a body of %d KB", least>>10, len(text)>>10)
			}
		})
	}
}
