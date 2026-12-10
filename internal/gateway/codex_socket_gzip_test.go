package gateway

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// OpenCode sends every body to its gateway gzipped (opencode_gzip.go),
// including a Responses turn whose provider has socket=on. The socket's
// body reader must accept that encoding, or the turn silently goes over
// HTTP instead (#9501).
func TestOpenCodeGzipTurnGoesOverWebSocket(t *testing.T) {
	socketOn(t)
	f := &fakeSocketBackend{whole: true, path: "/v1/responses"}
	f.frames = keptReply(f)
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)

	zipped := gzipped(t, `{"model":"m1","stream":true,"input":"ping"}`)
	p := provider.Provider{ID: "relay", Key: "k", Responses: up.URL + "/v1", Socket: provider.SocketOn}
	req, err := http.NewRequestWithContext(p.Via(t.Context()), http.MethodPost, up.URL+"/v1/responses", bytes.NewReader(zipped))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Encoding", "gzip")
	res, err := codexSocket{next: http.DefaultTransport}.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || !strings.Contains(string(b), "response.completed") {
		t.Fatalf("reply %q, %v; want a complete turn", b, err)
	}
	if posts, sockets := f.counts(); posts != 0 || sockets != 1 {
		t.Fatalf("%d HTTP posts, %d socket turns; want the gzip turn on the socket", posts, sockets)
	}
	turn := f.turn(0)
	if got := turn.header.Get("Content-Encoding"); got != "" {
		t.Errorf("handshake carries Content-Encoding %q", got)
	}
	m := gjson.ParseBytes(turn.msg)
	if m.Get("type").String() != "response.create" || m.Get("model").String() != "m1" || m.Get("input").String() != "ping" {
		t.Errorf("message %s", turn.msg)
	}
}

// gzipped is b as OpenCode's gateway is sent it (provider.OpenCodeCompressed).
func gzipped(t *testing.T, b string) []byte {
	t.Helper()
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	if _, err := zw.Write([]byte(b)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return zipped.Bytes()
}

// A conversation's turns to OpenCode's gateway name its session in the
// headers magpie sends there (provider.OpenCodeClient), not in Codex's
// Session-Id or a prompt_cache_key: each turn opened a socket of its own
// and went whole (#9501). The next turn now goes on the kept socket as its
// delta. A subagent's turn names its parent in x-opencode-session, and
// goes on a socket of its own, so the parent's next turn is still a delta.
func TestOpenCodeTurnsKeepTheirSocket(t *testing.T) {
	socketOn(t)
	f := &fakeSocketBackend{keep: true, path: "/v1/responses"}
	f.frames = keptReply(f)
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "relay", Key: "k", Responses: up.URL + "/v1", Socket: provider.SocketOn}
	send := func(session, parent, body string) {
		t.Helper()
		req, err := http.NewRequestWithContext(p.Via(t.Context()), http.MethodPost, up.URL+"/v1/responses", bytes.NewReader(gzipped(t, body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer k")
		req.Header.Set("Content-Encoding", "gzip")
		provider.OpenCodeClient(req.Header, session, parent, "")
		res, err := codexSocket{next: http.DefaultTransport}.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || !strings.Contains(string(b), "response.completed") {
			t.Fatalf("reply %q, %v; want a complete turn", b, err)
		}
	}
	turn := func(items ...string) string {
		return `{"model":"m1","stream":true,"store":false,"instructions":"be brief","input":[` + strings.Join(items, ",") + `]}`
	}
	const childAsk = `{"type":"message","role":"user","content":[{"type":"input_text","text":"look"}]}`

	send("conv-1", "", turn(userPing))
	send("conv-1", "", turn(userPing, asstPong, userAgain))
	send("child-1", "conv-1", turn(childAsk))
	send("conv-1", "", turn(userPing, asstPong, userAgain, asstPong, userAgain))

	if posts, sockets := f.counts(); posts != 0 || sockets != 4 || f.opened() != 2 {
		t.Fatalf("%d posts, %d turns on %d sockets; want the parent's turns on one socket and the child's on another", posts, sockets, f.opened())
	}
	for i, want := range []string{"", "resp-1", "", "resp-2"} {
		m := gjson.ParseBytes(f.turn(i).msg)
		if got := m.Get("previous_response_id").String(); got != want {
			t.Errorf("turn %d carries on from %q, want %q: %s", i+1, got, want, f.turn(i).msg)
		}
		if want != "" && len(m.Get("input").Array()) != 1 {
			t.Errorf("turn %d went whole, want its new input alone: %s", i+1, f.turn(i).msg)
		}
	}
	if f.turn(1).socket != f.turn(0).socket || f.turn(3).socket != f.turn(0).socket || f.turn(2).socket == f.turn(0).socket {
		t.Errorf("sockets %d %d %d %d; want the parent's on one and the child's on another",
			f.turn(0).socket, f.turn(1).socket, f.turn(2).socket, f.turn(3).socket)
	}
}
