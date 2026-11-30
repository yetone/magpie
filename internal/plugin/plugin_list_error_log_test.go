package plugin

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// syncBuf is a log's output read while the host's reader writes to it.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) count(sub string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Count(s.b.String(), sub)
}

// plugins#1712: a plugin whose models hook threw the same error on every
// refresh (magpie-gemini-web with every account turned off) logged it
// every half hour, 210 lines in four days. It is logged once while it
// stays the same, and again once a list came in and it failed anew;
// the editor is told it every time.
func TestSameListErrorLoggedOnce(t *testing.T) {
	sandbox(t)
	t.Setenv("FAKE_MODELS_THROW", "1")
	Restart()
	provMu.Lock()
	provCache = nil
	provMu.Unlock()
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		w.Write([]byte("extra"))
	}))
	defer srv.Close()
	t.Setenv("FAKE_MODELS", srv.URL+"/models")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old) })
	const said = "provider.models: "
	list := func(fellBack bool) {
		t.Helper()
		ps, err := Providers(ctx)
		if err != nil || len(ps) != 1 || ps[0].FellBack != fellBack || fellBack != (ps[0].ListError != "") {
			t.Fatalf("Providers = %+v, %v; want fellBack %v with its error", ps, err, fellBack)
		}
	}
	// the host's log event is read beside the answer: wait for the first
	until := func(n int) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); logs.count(said) < n && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
	}
	for range 4 {
		list(true)
	}
	until(1)
	list(true) // and its answer behind every log event before it
	if n := logs.count(said); n != 1 {
		t.Fatalf("the same list error was logged %d times in five listings:\n%s", n, logs.b.String())
	}
	up.Store(true)
	list(false)
	// failing again, it is logged again: the list told before is kept
	// for the provider (keepListed), so only the log says it
	up.Store(false)
	relist := func() {
		t.Helper()
		if _, err := Providers(ctx); err != nil {
			t.Fatal(err)
		}
	}
	relist()
	until(2)
	relist()
	if n := logs.count(said); n != 2 {
		t.Fatalf("after a list came in, a new failure was logged %d times in all, want 2:\n%s", n, logs.b.String())
	}
}
