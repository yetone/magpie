package gateway

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #1421 (LoneFireBlossom): an agent that retries and fails over by itself
// wants the last one left's 429, busy moment or dropped connection at
// once. With RetryInPlaceOff the provider isn't asked again in place
// (passing), nor in its patience's rounds; without it, as before, the
// same failures are asked again and answered.
func TestRetryInPlaceOffTellsTheAgentAtOnce(t *testing.T) {
	limited := reply{429, "", `{"error":{"message":"Rate limit exceeded, please try again later"}}`}
	busy := reply{503, "", `{"error":{"message":"upstream connect error"}}`}
	for _, x := range []struct {
		name  string
		first reply
	}{{"429", limited}, {"busy", busy}} {
		for _, off := range []bool{false, true} {
			fresh(t)
			a := &scripted{replies: []reply{x.first, x.first, {200, "", chatOK}}}
			up := httptest.NewServer(a)
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", RetryInPlaceOff: off}); err != nil {
				t.Fatal(err)
			}
			code, body := postAs(t, New(), "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
			if off && (code != x.first.code || a.n != 1) {
				t.Errorf("%s, off: %d after %d tries, want the vendor's %d at once: %s", x.name, code, a.n, x.first.code, body)
			}
			if !off && (code != 200 || a.n != 3) {
				t.Errorf("%s, on: %d after %d tries, want it asked again and answered: %s", x.name, code, a.n, body)
			}
		}
	}

	// a connection the vendor drops before it answers
	for _, off := range []bool{false, true} {
		fresh(t)
		var n atomic.Int32
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// the whole request read first: dropped before the body went
			// out, the try is resent as never sent (replayable, #5519),
			// whatever RetryInPlaceOff says, and counted twice (#9903)
			io.Copy(io.Discard, r.Body)
			if n.Add(1) == 1 {
				c, _, _ := w.(http.Hijacker).Hijack()
				c.(*net.TCPConn).SetLinger(0)
				c.Close()
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(chatOK))
		}))
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", RetryInPlaceOff: off}); err != nil {
			t.Fatal(err)
		}
		code, body := postAs(t, New(), "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
		if off && (code == 200 || n.Load() != 1) {
			t.Errorf("dropped, off: %d after %d tries, want the failure at once: %s", code, n.Load(), body)
		}
		if !off && (code != 200 || !strings.Contains(body, "hello") || n.Load() != 2) {
			t.Errorf("dropped, on: %d after %d tries: %s", code, n.Load(), body)
		}
	}
}

// In a group the member set never to be asked again isn't, while the
// other members' rounds go on: the one that answers on its second ask
// still does.
func TestRetryInPlaceOffInAGroup(t *testing.T) {
	fresh(t)
	limited := reply{429, "", `{"error":{"message":"Rate limit exceeded, please try again later"}}`}
	a := &scripted{replies: []reply{limited}}
	b := &scripted{replies: []reply{limited, {200, "", chatOK}}}
	for id, s := range map[string]*scripted{"a": a, "b": b} {
		up := httptest.NewServer(s)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", RetryInPlaceOff: id == "a"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || a.n != 1 || b.n != 2 {
		t.Fatalf("%d (a asked %d times, b %d): %s", code, a.n, b.n, body)
	}
}
