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

// The menu bar's bird is told when the gateway's first request goes in
// flight and when its last ends (OnBusyEdge), and on nothing between: a
// request starting or ending beside another, or a GET, costs it nothing.
func TestBusyEdgesTellTheTray(t *testing.T) {
	fresh(t)
	started := make(chan string, 2)
	release := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		which := "a"
		if strings.Contains(string(body), `"content":"b"`) {
			which = "b"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hel"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		started <- which
		<-release[which]
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	gw := httptest.NewServer(s.Handler())
	defer gw.Close()
	// deferred first, so it runs last: after the streams are let go, so a
	// test that fails with them held ends instead of waiting on them
	var wg sync.WaitGroup
	defer wg.Wait()
	letA := sync.OnceFunc(func() { close(release["a"]) })
	letB := sync.OnceFunc(func() { close(release["b"]) })
	defer letA()
	defer letB()

	// each edge says how many were in flight as it was told
	edges := make(chan int, 16)
	OnBusyEdge(func() {
		select {
		case edges <- s.Busy().Requests:
		default:
		}
	})
	defer OnBusyEdge(nil)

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
				t.Fatalf("never %s: %+v", what, s.Busy())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	nextEdge := func() int {
		t.Helper()
		select {
		case n := <-edges:
			return n
		case <-time.After(20 * time.Second):
			t.Fatalf("no edge told: %+v", s.Busy())
			return -1
		}
	}

	post("a")
	<-started
	if n := nextEdge(); n != 1 {
		t.Fatalf("the first request in flight told with %d in flight, want 1", n)
	}
	if res, err := http.Get(gw.URL + "/v1/models"); err == nil {
		res.Body.Close()
	}
	post("b")
	<-started
	waitFor("two in flight", func() bool { return s.Busy().Requests == 2 })
	letB()
	waitFor("b ended", func() bool { return s.Busy().Requests == 1 })
	if len(edges) != 0 {
		t.Fatalf("told %d edges for a GET and a request beside another, want none", len(edges))
	}
	letA()
	if n := nextEdge(); n != 0 {
		t.Fatalf("the last request ending told with %d in flight, want 0", n)
	}
	wg.Wait()
	if len(edges) != 0 {
		t.Fatalf("told %d more edges after the last ended", len(edges))
	}
}
