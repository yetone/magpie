package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Output, which the menu bar bird's pace is read from, is the replies'
// tokens so far: it grows as a reply streams, says nothing (not rated)
// while no reply in flight has a known rate, and counts a reply once,
// whether it is in flight or ended, so a reply ending never makes it
// drop or jump.
func TestOutputCountsEachReplyOnce(t *testing.T) {
	fresh(t)
	freshRates(t)
	// each reply writes "hello" (5 content bytes), holds, then " world"
	// (6 more) when let go
	started := make(chan string, 2)
	release := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		which := "a"
		if strings.Contains(string(body), `"content":"b"`) {
			which = "b"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		started <- which
		<-release[which]
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"content":" world"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	gw := httptest.NewServer(s.Handler())
	defer gw.Close()
	var wg sync.WaitGroup
	defer wg.Wait()
	letA := sync.OnceFunc(func() { close(release["a"]) })
	letB := sync.OnceFunc(func() { close(release["b"]) })
	defer letA()
	defer letB()

	post := func(content string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := http.Post(gw.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"up/m","stream":true,"messages":[{"role":"user","content":"`+content+`"}]}`))
			if err == nil {
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
		}()
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				tok, rated := s.Output()
				t.Fatalf("never %s: output %d rated %v, %+v", what, tok, rated, s.Busy())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	outIs := func(what string, want int64, wantRated bool) {
		t.Helper()
		waitFor(what, func() bool {
			tok, rated := s.Output()
			return tok == want && rated == wantRated
		})
	}

	// no rate learned for up/m: content flows, but Output says nothing of it
	post("a")
	<-started
	waitFor("a's content counted", func() bool {
		s.active.mu.Lock()
		var f *inflight
		for _, g := range s.active.m {
			f = g
		}
		s.active.mu.Unlock()
		_, content, _ := liveOfInflight(f).totals()
		return content == 5
	})
	if tok, rated := s.Output(); tok != 0 || rated {
		t.Fatalf("with no rate known: output %d rated %v, want 0 and not rated", tok, rated)
	}

	// a token a content byte, learned: a's 5 bytes are 5 tokens
	for range liveRateMin {
		liveRates.learn("up", "m", 100, 100)
	}
	outIs("a's 5 tokens", 5, true)
	post("b")
	<-started
	outIs("a's and b's 5 tokens each", 10, true)

	// b ends with its 11: counted once, and a is still rated in flight
	letB()
	waitFor("b ended", func() bool { return s.Busy().Requests == 1 })
	outIs("b's 11 ended beside a's 5", 16, true)

	// a ends: its 11 kept, and with nothing in flight not rated
	letA()
	waitFor("a ended", func() bool { return s.Busy().Requests == 0 })
	outIs("both replies' 22, nothing in flight", 22, false)
}
