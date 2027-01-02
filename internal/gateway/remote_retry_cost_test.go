package gateway

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// TestRemoteRetryCost counts what one request through a remote magpie costs
// its vendor: run it before and after a change to the retries, and compare
// the answers first, then the calls. It takes about 70s, so it runs with
// MAGPIE_RETRY_COST=1 only (-run '^TestRemoteRetryCost$' -v -count=1).
// One client request per fresh pair. Keep the real waits: a keepalive can
// commit HTTP 200 before the remote has an answer (#12065).
func TestRemoteRetryCost(t *testing.T) {
	if os.Getenv("MAGPIE_RETRY_COST") == "" {
		t.Skip("MAGPIE_RETRY_COST=1 counts the vendor calls a retried request costs")
	}
	// retry_test.go shortens this for the ordinary suite.
	old := retryPause
	retryPause = time.Second
	t.Cleanup(func() { retryPause = old })
	busy := busyReply{503, "", `{"error":{"type":"server_error","message":"temporary overload"}}`}
	for _, stream := range []bool{false, true} {
		ok := busyReply{200, "", `{"id":"ok","choices":[{"index":0,"message":{"role":"assistant","content":"from b"},"finish_reason":"stop"}]}`}
		if stream {
			ok.body = chatFromB
		}
		for _, tc := range []struct {
			name      string
			replies   []busyReply
			wantCalls int // zero for persistent failure: measure the retry budget
		}{
			{"healthy", []busyReply{ok}, 1},
			{"recover", []busyReply{busy, ok}, 2},
			{"persistent", []busyReply{busy}, 0},
		} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				measureRemoteRetryCost(t, stream, tc.replies, tc.wantCalls)
			})
		}
	}
}

func measureRemoteRetryCost(t *testing.T, stream bool, replies []busyReply, wantCalls int) {
	fresh(t)
	u := &busyUpstream{replies: replies}
	var uploaded, remoteCalls atomic.Int64
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		uploaded.Add(int64(len(data)))
		r.Body = io.NopCloser(bytes.NewReader(data))
		u.ServeHTTP(w, r)
	}))
	defer vendor.Close()
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: vendor.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/v1/chat/completions" {
			remoteCalls.Add(1)
		}
		h.ServeHTTP(w, r)
	}))
	defer remote.Close()
	saveRemoteStream(t, remote.URL)
	local := New()
	req := fmt.Sprintf(`{"model":"office/fake/m","stream":%t,"messages":[{"role":"user","content":"hi"}]}`, stream)
	start := time.Now()
	code, body := postAs(t, local, "", req)
	elapsed := time.Since(start)
	answer := strings.Contains(body, "from b")
	failed := strings.Contains(body, "temporary overload")
	calls := u.asked()
	t.Logf("http=%d answer=%t remote_calls=%d vendor_calls=%d vendor_body_bytes=%d elapsed=%s", code, answer, remoteCalls.Load(), calls, uploaded.Load(), elapsed)
	if remoteCalls.Load() != 1 || uploaded.Load() == 0 {
		t.Error("expected one remote call and a nonempty vendor request")
	}
	if wantCalls > 0 {
		if code != 200 || !answer || failed || calls != wantCalls {
			t.Fatalf("want an answer after %d calls, got %d %s", wantCalls, code, body)
		}
	} else if answer || !failed || calls < 2 || (stream && code != 200) || (!stream && code != 503) {
		t.Fatalf("want overload after retries, got %d %s", code, body)
	}
}
