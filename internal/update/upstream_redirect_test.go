package update

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// The magpie an update is taken from is asked with its key: one that
// redirects to another origin, another port of the same host as here, is an
// answer without the file. The key isn't sent on, and the release's own
// address gives the file.
func TestUpstreamsKeyStaysAtIt(t *testing.T) {
	g := newUpstreamRig(t)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s reached the other host with %q", r.URL, r.Header.Get("Authorization"))
		w.Write(g.body)
	}))
	defer other.Close()
	g.mu.Lock()
	g.serve = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}
	g.mu.Unlock()
	if err := download(context.Background(), g.asset, g.path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(g.path); !bytes.Equal(b, g.body) {
		t.Fatalf("downloaded %q", b)
	}
	if normal, asked, _ := g.counts(); normal != 1 || len(asked) != 1 {
		t.Fatalf("the release's address was asked %d times, the upstream %v", normal, asked)
	}
}
