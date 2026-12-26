package plugin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// restFor sets when a quiet host gives its memory back, for one test.
func restFor(t *testing.T, quiet, every time.Duration) {
	t.Helper()
	q, e := restQuiet, restEvery
	restQuiet, restEvery = quiet, every
	t.Cleanup(func() { restQuiet, restEvery = q, e })
}

// restco adds a plugin that writes down each rest of the host it is loaded
// in, and gives how many there were and a request through it to url.
func restco(t *testing.T, ctx context.Context) (rests func() int, ask func(url string) (*http.Response, error)) {
	t.Helper()
	dir := t.TempDir()
	logf := filepath.Join(dir, "rests")
	t.Setenv("RESTCO_LOG", logf)
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(`import { appendFileSync } from "node:fs"
const shrink = Bun.shrink
Bun.shrink = () => { appendFileSync(process.env.RESTCO_LOG, "rest\n"); return shrink() }
export const Restco = async () => ({
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.restco ??= { name: "Restco", npm: "@ai-sdk/openai-compatible", api: "http://127.0.0.1:9/v1", models: { "rest-1": { name: "Rest 1" } } }
  },
  auth: { provider: "restco", methods: [{ type: "api", label: "API key" }], loader: async () => ({ apiKey: "k", fetch: (u, init) => fetch(u, { ...init, headers: { "x-fake-run": process.env.FAKE_RUN } }) }) },
})
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	s, err := APIKey(ctx, "restco", 0, nil, "k1", NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	rests = func() int {
		b, _ := os.ReadFile(logf)
		return strings.Count(string(b), "rest")
	}
	return rests, func(url string) (*http.Response, error) {
		return Fetch(ctx, FetchRequest{Provider: "restco", Account: s.Account, Model: "rest-1", URL: url, Method: "GET"})
	}
}

// restsReach waits until the host has rested n times.
func restsReach(t *testing.T, rests func() int, n int, what string) {
	t.Helper()
	for until := time.Now().Add(30 * time.Second); rests() < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("%s: %d rests 30s on, want %d", what, rests(), n)
		}
	}
}

// A host asked nothing for restQuiet gives its memory back once: not while
// it answers a request, however long that takes, and not again until it
// was asked something more. It held what its busiest moment took for as
// long as it ran.
func TestQuietHostGivesItsMemoryBack(t *testing.T) {
	restFor(t, 50*time.Millisecond, 0)
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	came, let := make(chan struct{}, 1), make(chan struct{})
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/held" {
			came <- struct{}{}
			<-let
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	rests, ask := restco(t, ctx)
	res := make(chan error, 1)
	go func() {
		r, err := ask(srv.URL + "/held")
		if err == nil {
			var b []byte
			b, err = io.ReadAll(r.Body)
			r.Body.Close()
			if err == nil && string(b) != "ok" {
				err = fmt.Errorf("%s: %q", r.Status, b)
			}
		}
		res <- err
	}()
	select {
	case <-came:
	case err := <-res:
		close(let)
		t.Fatalf("the held request ended by itself: %v", err)
	}
	n := rests()
	time.Sleep(time.Second)
	if got := rests(); got != n {
		close(let)
		t.Fatalf("a host answering a request rested %d times", got-n)
	}
	close(let)
	if err := <-res; err != nil {
		t.Fatal(err)
	}
	restsReach(t, rests, n+1, "a host whose request ended")
	time.Sleep(time.Second)
	if got := rests(); got != n+1 {
		t.Fatalf("a host asked nothing since its rest rested %d times more", got-n-1)
	}
	r, err := ask(srv.URL + "/more")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(r.Body); err != nil || string(b) != "ok" {
		t.Fatalf("a request after the rest: %q, %v", b, err)
	}
	r.Body.Close()
	restsReach(t, rests, n+2, "a host asked again")
}

// A host asked something every now and then doesn't rest after each: what
// it uses is compiled again after a rest.
func TestHostRestsNoMoreOftenThanEvery(t *testing.T) {
	restFor(t, 50*time.Millisecond, time.Hour)
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer srv.Close()
	rests, ask := restco(t, ctx)
	get := func() {
		t.Helper()
		r, err := ask(srv.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil || string(b) != "ok" {
			t.Fatalf("%s: %q, %v", r.Status, b, err)
		}
	}
	get()
	restsReach(t, rests, 1, "a host gone quiet")
	time.Sleep(time.Second) // any other host's, on its way out
	n := rests()
	h := currentHost()
	for range 3 {
		get()
		time.Sleep(300 * time.Millisecond)
	}
	if got := rests(); got != n {
		t.Fatalf("%d rests more within restEvery of the last", got-n)
	}
	if currentHost() != h {
		t.Fatal("the host was replaced meanwhile: nothing was tested")
	}
}
