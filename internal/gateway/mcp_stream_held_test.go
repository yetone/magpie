package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
)

// mcpStreams are the three event streams an MCP client holds open here: a
// signed-in remote server's, the hub's and that of a server magpie runs.
var mcpStreams = map[string]string{
	"remote": "/mcp/neon",
	"hub":    HubMCPPath + "claude",
	"run":    "/mcp/run/neon",
}

// mcpStreamGateway is a gateway with all of mcpStreams, none of which says
// anything or ends by itself, whose streams' callers are looked at often.
// A request with X-Far comes from another machine, and is lent neon until
// the Library is told to turn it off.
func mcpStreamGateway(t *testing.T) (srv *httptest.Server, library *atomic.Bool) {
	t.Helper()
	fresh(t)
	onlyShared(t)
	every, run, relay := mcpStreamCheck, RunMCP, MCPRelay
	mcpStreamCheck = 10 * time.Millisecond
	library = new(atomic.Bool)
	MCPRelay = func(string) (MCPRule, error) {
		if library.Load() {
			return MCPRule{}, errors.New("the MCP server neon is turned off in magpie's Library")
		}
		return MCPRule{}, nil
	}
	RunMCP = func(w http.ResponseWriter, r *http.Request, _ string) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}
	f := mcpauthtest.New(t)
	f.HoldGet = make(chan struct{}) // ends with its request
	f.SignIn(t, "neon")
	withHub(t, &fakeHub{on: true, version: "1"})
	h := lanGuard(New().Handler())
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Far") != "" {
			r.RemoteAddr, r.Host = "172.20.0.5:40000", "172.20.0.1:3425"
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		srv.Close() // waits for every stream, so nothing reads these after
		mcpStreamCheck, RunMCP, MCPRelay = every, run, relay
	})
	return srv, library
}

// mcpStreamOpen opens the event stream at path with key, from another
// machine when far, and is what is closed once the stream has ended.
func mcpStreamOpen(t *testing.T, srv *httptest.Server, path, key string, far bool) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Mcp-Session-Id", "sess-1")
	req.Header.Set("Authorization", "Bearer "+key)
	if far {
		req.Header.Set("X-Far", "1")
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		t.Fatalf("GET %s: %s %s", path, res.Status, b)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
	}()
	return ended
}

func mcpStreamGoesOn(t *testing.T, ended <-chan struct{}, when string) {
	t.Helper()
	select {
	case <-ended:
		t.Fatalf("the stream ended %s", when)
	case <-time.After(20 * mcpStreamCheck):
	}
}

// An MCP server's event stream goes on for as long as both sides like, and
// its caller's key was asked for only as it opened: with the key turned
// off, removed, given a new secret or held to other servers, or its
// machine one magpie no longer answers, the caller went on being told what
// the server says, signed in as the user.
func TestMCPStreamsEndWithWhatLetThemIn(t *testing.T) {
	key := func(action string, c access.Change) func(string, *atomic.Bool) error {
		return func(id string, _ *atomic.Bool) error {
			c.Key = id
			_, err := access.Update(action, c)
			return err
		}
	}
	gone := func(what string) func(string, *atomic.Bool) error {
		return func(string, *atomic.Bool) error { return takenNoMore[what]() }
	}
	for _, c := range []struct {
		name string
		far  bool
		do   func(id string, library *atomic.Bool) error
		on   []string
	}{
		{"its key is turned off", false, key("off-key", access.Change{}), []string{"remote", "hub", "run"}},
		{"its key is removed", false, key("remove-key", access.Change{}), []string{"remote", "hub", "run"}},
		{"its key has a new secret", false, key("rotate-key", access.Change{}), []string{"remote", "hub", "run"}},
		{"its key is held to another server", false, key("mcp-key", access.Change{MCP: []string{"github"}}), []string{"remote", "run"}},
		{"its key is held to a tool of the server", false, key("mcp-key", access.Change{MCP: []string{"neon/run_sql"}}), []string{"remote", "run"}},
		{"another machine's key is turned off", true, key("off-key", access.Change{}), []string{"remote", "hub"}},
		{"the gateway isn't shared", true, gone("magpie isn't shared"), []string{"remote", "hub"}},
		{"the allow list leaves its address out", true, gone("the allow list leaves its address out"), []string{"remote", "hub"}},
		{"a client certificate is asked for", true, gone("a client certificate is asked for"), []string{"remote", "hub"}},
		{"the Library turned the server off", true, func(_ string, off *atomic.Bool) error { off.Store(true); return nil }, []string{"remote"}},
	} {
		for _, stream := range c.on {
			t.Run(stream+", "+c.name, func(t *testing.T) {
				srv, library := mcpStreamGateway(t)
				keys, secrets := newCaller(t, "Laptop")
				ended := mcpStreamOpen(t, srv, mcpStreams[stream], secrets[0], c.far)
				mcpStreamGoesOn(t, ended, "before "+c.name)
				if err := c.do(keys[0].ID, library); err != nil {
					t.Fatal(err)
				}
				select {
				case <-ended:
				case <-time.After(10 * time.Second):
					t.Fatalf("the stream is still open after %s", c.name)
				}
			})
		}
	}
}

// What still lets a caller in leaves its stream alone: this computer's own
// agent, which has no gateway key, a key changed in what isn't about the
// server, and one held to a tool of it from the start.
func TestMCPStreamsGoOnWhileLetIn(t *testing.T) {
	for name, path := range mcpStreams {
		t.Run(name, func(t *testing.T) {
			srv, library := mcpStreamGateway(t)
			keys, secrets := newCaller(t, "Laptop", "Tool")
			if _, err := access.Update("mcp-key", access.Change{Key: keys[1].ID, MCP: []string{"neon/run_sql"}}); err != nil {
				t.Fatal(err)
			}
			own := mcpStreamOpen(t, srv, path, Token, false)
			keyed := mcpStreamOpen(t, srv, path, secrets[0], false)
			tool := mcpStreamOpen(t, srv, path, secrets[1], false)
			library.Store(true) // holds other machines alone
			if _, err := access.Update("rename-key", access.Change{Key: keys[0].ID, Name: "Desktop"}); err != nil {
				t.Fatal(err)
			}
			mcpStreamGoesOn(t, own, "of this computer's agent")
			mcpStreamGoesOn(t, keyed, "of a key given another name")
			mcpStreamGoesOn(t, tool, "of a key held to a tool from the start")
		})
	}
}

// The look at a stream's caller ends with its request: stopped in the
// middle of one, it is over before the request is, and reads nothing after.
func TestMCPStreamLookEndsWithItsRequest(t *testing.T) {
	fresh(t)
	onlyShared(t)
	newCaller(t) // shared, or the machine is refused before lent is asked
	every := mcpStreamCheck
	mcpStreamCheck = time.Millisecond
	r := httptest.NewRequest(http.MethodGet, "http://172.20.0.1:3425/mcp/neon", nil)
	r.RemoteAddr = "172.20.0.5:40000"
	looking, over := make(chan struct{}), new(atomic.Bool)
	_, stop := mcpStreamHeld(r, "neon", func(*http.Request) bool {
		close(looking) // once: false ends the look
		time.Sleep(100 * time.Millisecond)
		over.Store(true)
		return false
	})
	t.Cleanup(func() { stop(); mcpStreamCheck = every })
	select {
	case <-looking:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream's caller was never looked at")
	}
	stop()
	if !over.Load() {
		t.Fatal("the request ended with the look at its caller still under way")
	}
}
