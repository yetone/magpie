package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// requiredObjects are tools' schemas whose required holds what isn't a
// name.
var requiredObjects = []string{
	`{"anyOf":[{"type":"object","properties":{},"required":["a"]},{"type":"object","properties":{},"required":[{}]}]}`,
	`{"anyOf":[{"type":"object","properties":{},"required":[[1]]},{"type":"object","properties":{},"required":["a"]}]}`,
}

// A tool whose schema requires something that isn't a name is that tool's
// mistake: the turn that offers it is asked of the vendor as any other. A
// socket's turn has no net/http to recover its panic, so one such message
// ended the whole of magpie.
func TestSocketTurnWithARequiredObject(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	asked := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		asked++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"no such field"}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Anthropic: up.URL, Models: []string{"claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	_, ts := sockServer(t)
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, schema := range requiredObjects {
		got := c.turn(`{"type":"response.create","model":"acme/claude-opus-5-5","input":"hi","tools":[{"type":"function","name":"f","parameters":` + schema + `}]}`)
		if e := last(got); e.Get("type").String() != "error" || e.Get("status").Int() != 400 {
			t.Fatalf("%s: %v", schema, got)
		}
		mu.Lock()
		if asked <= i {
			t.Errorf("%s: the vendor wasn't asked", schema)
		}
		mu.Unlock()
	}
}

// A loop of $refs is broken where a property is required by name; what
// else required holds is left alone.
func TestRefLoopWithARequiredObject(t *testing.T) {
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"next": map[string]any{"$ref": "#"}, "a": map[string]any{"type": "string"}},
		"required":   []any{map[string]any{}, []any{}, "next"},
	}
	refSteps(schema, schema, newRefWork())
}

// A turn that panics ends alone, as a request does over HTTP: the client
// is told, or a reply that had begun is cut, and magpie goes on.
func TestSocketTurnPanicEndsThatTurn(t *testing.T) {
	fresh(t)
	u := &respUp{}
	sockUp(t, u)
	s := New()
	front := s.Front()
	ts := httptest.NewServer(socketEntry(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			switch {
			case bytes.Contains(b, []byte("break at once")):
				panic("broken at once")
			case bytes.Contains(b, []byte("break midway")):
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, `data: {"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","output":[]}}`+"\n\n")
				panic("broken midway")
			}
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		front.ServeHTTP(w, r)
	})))
	t.Cleanup(ts.Close)
	said := keepLog(t)

	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := last(c.turn(create("", `{"type":"message","role":"user","content":"break at once"}`)))
	if e.Get("type").String() != "error" || e.Get("status").Int() != 500 || e.Get("error.type").String() != "server_error" {
		t.Fatalf("the client was told %s", e.Raw)
	}
	if e := last(c.turn(create("", userHi))); e.Get("type").String() != "response.completed" {
		t.Fatalf("the socket's next turn: %s", e.Raw)
	}
	c.send(create("", `{"type":"message","role":"user","content":"break midway"}`))
	got, err := c.until("response.completed", "error")
	if err == nil || len(got) != 1 {
		t.Fatalf("a reply that broke midway went on: %v", got)
	}

	// outside the handler: the turn's body as it is written
	socketTurnBody = func([]byte) { panic("broken outside") }
	t.Cleanup(func() { socketTurnBody = nil })
	if c, _, err = dialSock(t, ts, "/v1/responses", nil); err != nil {
		t.Fatal(err)
	}
	c.send(create("", userHi))
	if got, err := c.until("response.completed", "error"); err == nil {
		t.Fatalf("%v", got)
	}
	for _, what := range []string{"broken at once", "broken midway", "broken outside"} {
		if !strings.Contains(said.String(), what) {
			t.Errorf("the log doesn't say %q", what)
		}
	}
}
