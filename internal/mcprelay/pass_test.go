package mcprelay

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// TestBridgePasses: a call goes on in the browser session of the agent the
// router names in it, else in this process's own; a request the gateway
// turned away is answered under its own id, and a message that asked for
// no answer gets none whatever the gateway said.
func TestBridgePasses(t *testing.T) {
	const own = "own session"
	for _, c := range []struct {
		name, line string
		status     int
		session    string
		want       string
	}{
		{"a call", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"x"}}`, 200, own, "answered\n"},
		{"a call the router passed on", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"x","_meta":{"magpie/session":"abc"}}}`, 200, "hub:abc", "answered\n"},
		{"turned away", `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`, 500, own,
			`{"error":{"code":-32603,"message":"magpie answered 500: answered"},"id":7,"jsonrpc":"2.0"}` + "\n"},
		{"asks for no answer", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 200, own, ""},
		{"asks for no answer, turned away", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 500, own, ""},
	} {
		var out bytes.Buffer
		var session string
		err := Relay(strings.NewReader(c.line+"\n"), &Bridge{
			Base: "http://127.0.0.1:1", Path: "/x", Title: "x", Session: own, Out: &out,
			Key: func(string) string { return "k" },
			Ask: func(_ context.Context, _ string, h map[string]string, _ []byte) (*Reply, error) {
				session = h[BrowserSessionHeader]
				return &Reply{Status: c.status, Type: "application/json", Body: io.NopCloser(strings.NewReader("answered"))}, nil
			},
		})
		if err != nil || session != c.session || out.String() != c.want {
			t.Errorf("%s: %v, session %q, want %q, said %q, want %q", c.name, err, session, c.session, out.String(), c.want)
		}
	}
}

// TestLongMessages: a picture or a page comes in one line, so the servers
// that take them read longer ones than the others do.
func TestLongMessages(t *testing.T) {
	for _, c := range []struct {
		name string
		size int
		ok   bool
	}{
		{"memory", 15 << 20, true},
		{"memory", 17 << 20, false},
		{"vision", 31 << 20, true},
		{"vision", 33 << 20, false},
		{"artifacts", 95 << 20, true},
		{"artifacts", 97 << 20, false},
	} {
		sent := 0
		w := With{
			Base:   "http://127.0.0.1:1",
			Key:    func(string) string { return "k" },
			Random: func(b []byte) error { return nil },
			Ask: func(time.Duration) Ask {
				return func(_ context.Context, _ string, _ map[string]string, body []byte) (*Reply, error) {
					sent = len(body)
					return &Reply{Status: 202, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
			},
		}
		line := io.MultiReader(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`),
			io.LimitReader(letters{}, int64(c.size)), strings.NewReader("\"}}\n"))
		_, err := Serve(c.name, line, io.Discard, t.TempDir(), w)
		if got := fmt.Sprint(err == nil, sent > c.size); got != fmt.Sprint(c.ok, c.ok) {
			t.Errorf("%s, a message of %d MB: %v, %d bytes passed on", c.name, c.size>>20, err, sent)
		}
	}
}

// letters reads as the letter a without end.
type letters struct{}

func (letters) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}
