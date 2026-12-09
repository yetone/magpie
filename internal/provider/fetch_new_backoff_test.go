package provider

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A list its vendor keeps refusing is asked for in the background less
// and less often, up to newFetchMost, and its reason is logged once: a
// Gemini CLI sign-in Google no longer serves was asked every minute, 1,440
// requests and log lines a day. An ask that waits on the answer (a
// sign-in's, start-up's, the terminal's) still asks after newFetchRetry,
// and a list that comes resets the count.
func TestFetchNewBacksOffInBackground(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	newFetches.Lock()
	newFetches.m = map[string]time.Time{}
	clear(newFailed)
	clear(newFailWhy)
	newFetches.Unlock()

	var asked atomic.Int32
	var down atomic.Bool
	down.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			w.WriteHeader(404)
			return
		}
		asked.Add(1)
		if down.Load() {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":"this client is no longer supported"}`))
			return
		}
		w.Write(codexListOf("gpt-6-luna"))
	}))
	defer srv.Close()
	codexListedAt(t, srv.URL)
	codexSignedIn(t, home)

	var logged bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(old) })

	// ago moves the last try back by d, as if that much time had passed
	ago := func(d time.Duration) {
		newFetches.Lock()
		newFetches.m["codex"] = time.Now().Add(-d)
		newFetches.Unlock()
	}
	want := func(n int32, why string) {
		t.Helper()
		if got := asked.Load(); got != n {
			t.Fatalf("%s: asked %d times, want %d", why, got, n)
		}
	}

	fetchNew(time.Second, true)
	want(1, "first background try")
	ago(61 * time.Second)
	fetchNew(time.Second, true)
	want(2, "a minute after one failure")
	ago(61 * time.Second)
	fetchNew(time.Second, true)
	want(2, "a minute after two failures in a row")
	// a sign-in's wait, start-up and the terminal don't wait longer
	FetchNew(time.Second)
	want(3, "an ask that waits, a minute after")
	ago(3 * time.Minute)
	fetchNew(time.Second, true)
	want(3, "three minutes after three failures")
	ago(5 * time.Minute)
	fetchNew(time.Second, true)
	want(4, "five minutes after three failures")

	newFetches.Lock()
	newFailed["codex"] = 40
	w := newFetchWait("codex", true)
	newFetches.Unlock()
	if w != newFetchMost {
		t.Fatalf("after 40 failures: wait %s, want at most %s", w, newFetchMost)
	}
	if n := strings.Count(logged.String(), "codex: "); n != 1 {
		t.Fatalf("the same reason logged %d times, want once:\n%s", n, logged.String())
	}

	// the list comes: the count starts again
	down.Store(false)
	ago(newFetchMost + time.Second)
	fetchNew(time.Second, true)
	want(5, "after the longest wait")
	newFetches.Lock()
	n := newFailed["codex"]
	newFetches.Unlock()
	if n != 0 {
		t.Fatalf("a list that came left %d failures counted", n)
	}
}
