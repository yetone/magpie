package davsync

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A cloud drive's WebDAV answers a read with its own signed address: it is
// read there, with nothing of the sign-in and nothing of where it came
// from. A write is never sent on, nor taken for done because the address
// answered 200.
func TestDAVSignInStaysAtItsServer(t *testing.T) {
	var reads atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("a %s reached the other host", r.Method)
		}
		for _, k := range []string{"Authorization", "Referer", "X-Own", "Cookie"} {
			if v := r.Header.Get(k); v != "" {
				t.Errorf("%s: %q reached the other host", k, v)
			}
		}
		if r.URL.Query().Get("sig") != "1" {
			t.Errorf("query %q", r.URL.RawQuery)
		}
		reads.Add(1)
		io.WriteString(w, "the file")
	}))
	defer cdn.Close()
	for _, code := range []int{301, 302, 303, 307, 308} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u, p, _ := r.BasicAuth(); u != "me" || p != "pw" {
				t.Errorf("signed in as %q %q", u, p)
			}
			http.Redirect(w, r, cdn.URL+"/f?sig=1", code)
		}))
		d, err := newDAV(Config{URL: srv.URL + "/dav?token=QUERYSECRET", User: "me", Password: "pw"})
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		reads.Store(0)
		res, err := d.send(ctx, http.MethodGet, srv.URL+"/dav/f", nil, map[string]string{"X-Own": "k"})
		if err != nil {
			t.Fatalf("%d: a read: %v", code, err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != "the file" || reads.Load() != 1 {
			t.Errorf("%d: read %q in %d requests", code, b, reads.Load())
		}
		for _, method := range []string{http.MethodPut, http.MethodDelete, "MKCOL", "PROPFIND"} {
			_, err := d.send(ctx, method, srv.URL+"/dav/f", []byte("sealed"), nil)
			if err == nil || !strings.Contains(err.Error(), "the WebDAV server redirects to "+cdn.URL+"/f (HTTP ") {
				t.Errorf("%d: a %s: %v", code, method, err)
			}
		}
		if !d.there(ctx, srv.URL+"/dav/") {
			t.Errorf("%d: a folder that is redirected reads as not there", code)
		}
		srv.Close()
	}
}
