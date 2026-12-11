package gateway

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// EKvan on Discord: a WorkBuddy model through a Remote magpie on a mini
// host failed with Go's words only, `远程迷你主机: Post
// "http://192.168.1.159:3425/v1/chat/completions": dial tcp
// 192.168.1.159:3425: i/o timeout`. The agent is now told what to check on
// that computer after them, and what reads Go's words (noReply, linkBroke,
// connFailed) still reads them. The remote here is at port 1 on loopback,
// which nothing takes and no test can listen on.
func TestRemoteMagpieUnreachedSaysWhatToCheck(t *testing.T) {
	fresh(t)
	t.Cleanup(provider.SeekHere(nil)) // no look around a real network
	if c, err := net.Dial("tcp", "127.0.0.1:1"); err == nil {
		c.Close()
		t.Skip("something listens on port 1 here")
	}
	if err := provider.Save(provider.Provider{ID: "mini", Name: "Mini", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-mini", Chat: "http://127.0.0.1:1", Models: []string{"auto/deepseek-v4.1-flash-max"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"mini/auto/deepseek-v4.1-flash-max","messages":[{"role":"user","content":"hi"}]}`)))
	body := rec.Body.String()
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
	// Go's own words for a refusal differ by system: "connection refused"
	// on macOS and Linux, "connectex: … actively refused it" on Windows
	// (#9781). The hint above it is what the agent acts on, and it is told
	// either way.
	for _, w := range []string{`Post \"http://127.0.0.1:1/v1/chat/completions\"`, "nothing on 127.0.0.1 takes connections on port 1", "Share on local network"} {
		if !strings.Contains(body, w) {
			t.Errorf("the agent isn't told %q: %s", w, body)
		}
	}
	if !unreachedRefused(body) {
		t.Errorf("the reply doesn't say the connection was refused: %s", body)
	}
	if !noReply(rec.Code, rec.Body.Bytes()) {
		t.Errorf("noReply no longer reads it: %s", body)
	}
}

// unreachedRefused is whether body carries a refused connection in either
// system's words, read as RemoteUnreach reads it: "connection refused" on
// macOS and Linux, "connectex: … actively refused it" on Windows (#9781).
func unreachedRefused(body string) bool {
	return provider.RemoteUnreach(errors.New(body)) == provider.UnreachRefused
}

// A connection that timed out, in Go's words with the hint after them, is
// still read as no reply and as a failed connection.
func TestRemoteReachHintKeepsGoWords(t *testing.T) {
	p := provider.Provider{ID: "mini", Name: "Mini", Preset: provider.RemoteMagpiePreset, Anthropic: "http://192.168.1.159:3425"}
	a, _ := net.ResolveTCPAddr("tcp", "192.168.1.159:3425")
	err := provider.WithRemoteReachHint(p, &url.Error{Op: "Post", URL: "http://192.168.1.159:3425/v1/chat/completions", Err: &net.OpError{Op: "dial", Net: "tcp", Addr: a, Err: errors.New("i/o timeout")}})
	if !strings.Contains(err.Error(), "didn't answer on port 3425") {
		t.Fatalf("no hint: %v", err)
	}
	if !connFailed.MatchString(err.Error()) {
		t.Error("connFailed no longer matches")
	}
	msg, _ := json.Marshal(nameOnce(p, err.Error()))
	body := []byte(`{"error":{"message":` + string(msg) + `}}`)
	if !noReply(http.StatusBadGateway, body) {
		t.Errorf("noReply no longer reads %s", body)
	}
}
