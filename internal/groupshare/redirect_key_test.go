package groupshare

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The management token and what is shared go to the site alone: a redirect
// of its to another origin is an answer, not followed.
func TestTheTokenStaysAtTheSite(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s %s reached the other host with %q", r.Method, r.URL, r.Header.Get("Authorization"))
		w.Write([]byte("{}"))
	}))
	defer other.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer site.Close()
	status, err := ask(context.Background(), http.MethodPut, site.URL, "mgs_token", []byte("{}"), nil)
	if err == nil || status != http.StatusTemporaryRedirect {
		t.Fatalf("%d %v", status, err)
	}
}
