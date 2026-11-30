package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The update webhook's secrets: a redeploy webhook's path and query are its
// key, and the token is Watchtower's
const (
	hookPath  = "/api/deploy/s3cr3t-path"
	hookQuery = "key=s3cr3t-query"
	hookToken = "s3cr3t-token"
)

func secretIn(s string) string {
	for _, v := range []string{"s3cr3t-path", "s3cr3t-query", hookToken} {
		if strings.Contains(s, v) {
			return v
		}
	}
	return ""
}

// A magpie in a container asks the update webhook for the new version (the
// Docker page's Watchtower, Sunwuyuan on Discord): a POST of the version,
// the one running and the image, with the token as a Bearer token.
func TestCallHookPostsTheVersion(t *testing.T) {
	type got struct {
		method, path, query, auth, ctype string
		body                             map[string]string
	}
	seen := make(chan got, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		seen <- got{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), b}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	h := Hook{URL: srv.URL + hookPath + "?" + hookQuery, Token: hookToken}
	if err := CallHook(context.Background(), h, "v0.1.5001", "0.1.5000"); err != nil {
		t.Fatal(err)
	}
	g := <-seen
	want := map[string]string{"version": "0.1.5001", "current": "0.1.5000", "image": "ghcr.io/yetone/magpie:0.1.5001"}
	if g.method != http.MethodPost || g.path != hookPath || g.query != hookQuery || g.auth != "Bearer "+hookToken || g.ctype != "application/json" || !mapsEqual(g.body, want) {
		t.Fatalf("the webhook got %+v", g)
	}

	// no token, no Authorization
	if err := CallHook(context.Background(), Hook{URL: srv.URL + hookPath}, "0.1.5001", "0.1.5000"); err != nil {
		t.Fatal(err)
	}
	if g := <-seen; g.auth != "" {
		t.Fatalf("no token, yet Authorization %q", g.auth)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Only a 2xx answer is a success: one that isn't says its status, a
// redirect isn't followed (the token goes to the address given and nowhere
// else), and none of them names the path, the query or the token.
func TestCallHookFailuresSayWhyAndNoSecret(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a redirect was followed, Authorization %q", r.Header.Get("Authorization"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/401"):
			http.Error(w, "unauthorized "+hookToken, http.StatusUnauthorized)
		case strings.HasSuffix(r.URL.Path, "/moved"):
			http.Redirect(w, r, other.URL+"/v1/update", http.StatusFound)
		case strings.HasSuffix(r.URL.Path, "/hangup"):
			c, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				c.Close()
			}
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	for _, c := range []struct {
		end  string
		code int
	}{{"/500", 500}, {"/401", 401}, {"/moved", 302}, {"/hangup", 0}} {
		h := Hook{URL: srv.URL + hookPath + c.end + "?" + hookQuery, Token: hookToken}
		err := CallHook(context.Background(), h, "0.1.5001", "0.1.5000")
		var he *HookError
		if !errors.As(err, &he) || he.Code != c.code || he.Host != host || he.Timeout {
			t.Fatalf("%s: %#v", c.end, err)
		}
		if c.code == 0 && he.Detail == "" {
			t.Fatalf("%s: no reason given: %#v", c.end, he)
		}
		if s := secretIn(err.Error() + he.Detail); s != "" {
			t.Fatalf("%s: the error names %q: %v", c.end, s, err)
		}
		if !strings.Contains(err.Error(), host) {
			t.Fatalf("%s: the error doesn't say where: %v", c.end, err)
		}
	}
}

// Watchtower answers once it has recreated the containers, this one among
// them, so its answer may never come: past hookWait the call says so.
func TestCallHookTimesOut(t *testing.T) {
	was := hookWait
	hookWait = 200 * time.Millisecond
	t.Cleanup(func() { hookWait = was })
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	err := CallHook(context.Background(), Hook{URL: srv.URL + hookPath, Token: hookToken}, "0.1.5001", "0.1.5000")
	var he *HookError
	if !errors.As(err, &he) || !he.Timeout || he.Code != 0 {
		t.Fatalf("%#v", err)
	}
	if !strings.Contains(err.Error(), "didn't answer") || secretIn(err.Error()) != "" {
		t.Fatalf("%v", err)
	}
}

// An address the user typed that isn't one is refused before anything is
// sent, and the refusal doesn't repeat it.
func TestCallHookRefusesABadAddress(t *testing.T) {
	for _, u := range []string{"ftp://watchtower/s3cr3t-path", "watchtower:8080/s3cr3t-path", "http:///s3cr3t-path", "http://watchtower/s3cr3t-path#x"} {
		err := CallHook(context.Background(), Hook{URL: u, Token: hookToken}, "0.1.5001", "0.1.5000")
		if err == nil || secretIn(err.Error()) != "" {
			t.Fatalf("%s: %v", u, err)
		}
	}
	if err := CallHook(context.Background(), Hook{URL: "http://watchtower:8080/v1/update", Token: "a\nInjected: 1"}, "0.1.5001", "0.1.5000"); err == nil {
		t.Fatal("a token of two lines was sent")
	}
}

// FireHook asks once a version in the background, its log names the host
// and the version only, and a click asks again; one that failed is said in
// HookNow with its status.
func TestFireHookOncePerVersionAndLogsNoSecret(t *testing.T) {
	var mu sync.Mutex
	calls, code := 0, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		calls++
		c := code
		mu.Unlock()
		w.WriteHeader(c)
	}))
	defer srv.Close()
	var logged bytes.Buffer
	var logMu sync.Mutex
	wasLog := log.Writer()
	log.SetOutput(writerFunc(func(p []byte) (int, error) { logMu.Lock(); defer logMu.Unlock(); return logged.Write(p) }))
	t.Cleanup(func() { log.SetOutput(wasLog) })
	hookNow.Lock()
	hookNow.HookState = HookState{}
	hookNow.Unlock()
	h := Hook{URL: srv.URL + hookPath + "?" + hookQuery, Token: hookToken}
	settled := func() HookState {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if st := HookNow(); st.State != "sending" {
				return st
			}
		}
		t.Fatal("the webhook's call never ended")
		return HookState{}
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return calls }

	if !FireHook(h, "0.1.5001", "0.1.5000", false) {
		t.Fatal("not asked")
	}
	if st := settled(); st.State != "sent" || st.Version != "0.1.5001" {
		t.Fatalf("%+v", st)
	}
	// the clock's next tick: sent already
	if FireHook(h, "0.1.5001", "0.1.5000", false) || count() != 1 {
		t.Fatalf("asked again for a version sent: %d calls", count())
	}
	// a click asks again, and this time it fails
	mu.Lock()
	code = http.StatusBadGateway
	mu.Unlock()
	if !FireHook(h, "0.1.5001", "0.1.5000", true) {
		t.Fatal("a click didn't ask again")
	}
	st := settled()
	if st.State != "error" || st.Err == nil || st.Err.Code != http.StatusBadGateway || count() != 2 {
		t.Fatalf("%+v, %d calls", st, count())
	}
	// a failed one isn't asked again by the clock at once
	if FireHook(h, "0.1.5001", "0.1.5000", false) {
		t.Fatal("a failed version asked again at once")
	}
	// a newer version is
	if !FireHook(h, "0.1.5002", "0.1.5000", false) {
		t.Fatal("a newer version not asked")
	}
	settled()
	logMu.Lock()
	out := logged.String()
	logMu.Unlock()
	if s := secretIn(out); s != "" || !strings.Contains(out, strings.TrimPrefix(srv.URL, "http://")) {
		t.Fatalf("the log names %q or not the host:\n%s", s, out)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
