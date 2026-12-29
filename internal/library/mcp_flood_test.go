package library

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// floodServer is an MCP server over streamable HTTP that is up to no good:
// flood writes on the event stream its tools/list is answered with, before
// the answer. answers is how many of magpie's answers to its requests it
// has, under way how many it was being sent at once at most, and it holds
// each until let is closed.
type floodServer struct {
	*httptest.Server
	flood        func(w io.Writer, flush func(), gone <-chan struct{})
	let          chan struct{}
	answers, now atomic.Int32
	mu           sync.Mutex
	most         int32
}

func newFloodServer(t *testing.T, flood func(io.Writer, func(), <-chan struct{})) *floodServer {
	t.Helper()
	f := &floodServer{flood: flood, let: make(chan struct{})}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() { f.CloseClientConnections(); f.Close() })
	return f
}

func (f *floodServer) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "no stream", http.StatusMethodNotAllowed)
		return
	}
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	json.NewDecoder(r.Body).Decode(&m)
	switch m.Method {
	case "initialize":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "s-1")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"flood","version":"1"}}}`, m.ID)
	case "tools/list":
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		f.flood(w, w.(http.Flusher).Flush, r.Context().Done())
		fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"tools\":[{\"name\":\"one\",\"inputSchema\":{\"type\":\"object\"}}]}}\n\n", m.ID)
	case "":
		// magpie's answer to a request of this server's
		n := f.now.Add(1)
		f.mu.Lock()
		f.most = max(f.most, n)
		f.mu.Unlock()
		select {
		case <-f.let:
		case <-r.Context().Done():
		}
		f.now.Add(-1)
		f.answers.Add(1)
		w.WriteHeader(202)
	default:
		w.WriteHeader(202)
	}
}

func (f *floodServer) atOnce() int32 { f.mu.Lock(); defer f.mu.Unlock(); return f.most }

// An event of an MCP server's stream that never ends was kept line by line
// until memory was gone, as only one line was bounded: it is given up on
// once it is as long as a message may be.
func TestAnMCPEventIsHeldInBounds(t *testing.T) {
	hubSandbox(t)
	const all = 256
	var sent atomic.Int32 // megabytes
	line := "data: " + strings.Repeat("x", 1<<20) + "\n"
	up := newFloodServer(t, func(w io.Writer, flush func(), gone <-chan struct{}) {
		for range all {
			if _, err := io.WriteString(w, line); err != nil {
				return
			}
			flush()
			sent.Add(1)
		}
		io.WriteString(w, "\n")
	})
	ok(t)(SaveServer("", Server{Name: "flood", Transport: "http", URL: up.URL, Agents: []string{"claude"}}))
	ok(t)(SetMCPHub(true))
	if got := hubToolsOf("flood"); len(got) != 0 {
		t.Errorf("a server whose event never ends gave %v", got)
	}
	// what the connection's own buffers take is beside the 16 MB
	if n := sent.Load(); n > 64 {
		t.Errorf("%d MB of one event were read", n)
	}
}

// Every request an MCP server sent magpie on a stream had a goroutine and a
// connection of its own answering it, with no bound: 2,000 pings had 2,000
// under way at once. So many are answered at a time; the call they came
// with still ends, and pings are answered again once those are.
func TestAnMCPServersRequestsAreAnsweredInBounds(t *testing.T) {
	up := pinged(t, 2000, 0)
	if n := up.atOnce(); n > 300 || n < 1 {
		t.Errorf("%d answers to the server's pings were under way at once", n)
	}
	close(up.let)
	for end := time.Now().Add(10 * time.Second); up.now.Load() > 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	before := up.answers.Load()
	hubPool.Lock()
	b := hubPool.m["flood"]
	hubPool.Unlock()
	b.changed()
	hubToolsOf("flood")
	for end := time.Now().Add(10 * time.Second); up.answers.Load() == before && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	if up.answers.Load() == before {
		t.Error("no ping was answered once the first ones were")
	}
}

// A request's id is the server's own words, given back with its answer:
// long ones are held to a total, not only to a number of requests.
func TestAnMCPServersLongRequestsAreHeldInBounds(t *testing.T) {
	up := pinged(t, 24, 8<<20)
	if n := up.atOnce(); n > 8 || n < 1 {
		t.Errorf("%d answers of 8 MB each were under way at once", n)
	}
	close(up.let)
}

// pinged is a server that sent n pings at once, their ids long bytes long
// at least, once the answers it was sent for them are with it.
func pinged(t *testing.T, n, long int) *floodServer {
	t.Helper()
	hubSandbox(t)
	pad := strings.Repeat("p", long)
	up := newFloodServer(t, func(w io.Writer, flush func(), gone <-chan struct{}) {
		for i := range n {
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":\"%s%d\",\"method\":\"ping\"}\n\n", pad, i)
		}
		flush()
	})
	ok(t)(SaveServer("", Server{Name: "flood", Transport: "http", URL: up.URL, Agents: []string{"claude"}}))
	ok(t)(SetMCPHub(true))
	if got := hubToolsOf("flood"); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("the hub gives flood %v", got)
	}
	steady, last := 0, int32(-1)
	for end := time.Now().Add(8 * time.Second); steady < 10 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if n := up.now.Load(); n == last && n > 0 {
			steady++
		} else {
			steady, last = 0, n
		}
	}
	return up
}

// Each notifications/tools/list_changed began a goroutine that waited up to
// 40 seconds for the list: a server saying it over and over while it holds
// its list had one waiting for each. One waits now, and the tools are the
// ones after the last of them.
func TestToolsChangedOverAndOverWaitsOnce(t *testing.T) {
	hubSandbox(t)
	gw := newFakeRouter(t, true, "one__a")
	ok(t)(SaveServer("", Server{Name: "gw", Transport: "http", URL: gw.url(), Agents: []string{"claude"}}))
	ok(t)(SetMCPHub(true))
	if got := hubToolsOf("gw"); !slices.Equal(got, []string{"one__a"}) {
		t.Fatalf("the hub gives gw %v", got)
	}
	hubPool.Lock()
	b := hubPool.m["gw"]
	hubPool.Unlock()
	// a list being asked for that isn't in yet: every other waits for it.
	// The backend isn't a router's here, as a router's last list is given
	// meanwhile
	held := make(chan struct{})
	b.mu.Lock()
	b.router, b.listed, b.listing = false, false, held
	b.mu.Unlock()
	was := waitingForTools()
	for range 5000 {
		b.changed()
	}
	time.Sleep(200 * time.Millisecond)
	if n := waitingForTools() - was; n > 2 {
		t.Errorf("%d goroutines wait for a list asked for once", n)
	}
	gw.set("one__a", "one__b")
	b.mu.Lock()
	b.router, b.listing, b.gaveUp = true, nil, true
	b.mu.Unlock()
	close(held)
	eventually(t, "gw", []string{"one__a", "one__b"})
}

// waitingForTools is how many goroutines are asking a backend for its
// tools now.
func waitingForTools() int {
	b := make([]byte, 64<<20)
	return strings.Count(string(b[:runtime.Stack(b, true)]), "(*backend).tools(")
}
