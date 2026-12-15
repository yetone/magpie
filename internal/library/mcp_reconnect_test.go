package library

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A server whose tools change without its saying so is listed as it was
// until Reconnect: then the router connects to it anew (a new process), its
// agents get the new list, and the hub's Version changes, which tells
// the agents holding its event stream (zhao_jiaxi_3261 on X).
func TestReconnectListsTheServerAgain(t *testing.T) {
	hubSandbox(t)
	list := filepath.Join(t.TempDir(), "tools.json")
	setTools := func(names ...string) {
		var ts []map[string]string
		for _, n := range names {
			ts = append(ts, map[string]string{"name": n})
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "result": map[string]any{"tools": ts}})
		if err := os.WriteFile(list, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setTools("a")
	fake := fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_TOOLS": list})
	fake.Agents = []string{"claude"}
	ok(t)(SaveServer("", *fake))
	ok(t)(SetMCPHub(true))
	h := theHub{}
	ctx := context.Background()
	pid := func() string {
		t.Helper()
		res, err := h.Call(ctx, "claude", "fake", "a", json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		return strings.SplitAfter(hubText(t, res), "pid=")[1]
	}
	if got := hubNames(h.Tools(ctx, "claude")); !slices.Equal(got, []string{"fake/a"}) {
		t.Fatalf("tools: %v", got)
	}
	p1 := pid()
	setTools("a", "b")
	if got := hubNames(h.Tools(ctx, "claude")); !slices.Equal(got, []string{"fake/a"}) {
		t.Fatalf("the list changed before Reconnect, so this test proves nothing: %v", got)
	}
	v := h.Version()
	if err := h.Reconnect(ctx, "fake"); err != nil {
		t.Fatal(err)
	}
	if got := hubNames(h.Tools(ctx, "claude")); !slices.Equal(got, []string{"fake/a", "fake/b"}) {
		t.Fatalf("tools after Reconnect: %v", got)
	}
	if h.Version() == v {
		t.Error("the Version didn't change with the list, so agents aren't told")
	}
	if p := pid(); p == p1 {
		t.Errorf("a call after Reconnect ran in the old server's pid %s", p)
	}
	// the same list again: the Version stays
	v = h.Version()
	if err := h.Reconnect(ctx, "fake"); err != nil {
		t.Fatal(err)
	}
	if h.Version() != v {
		t.Error("a Reconnect that listed the same tools changed the Version")
	}
	// one the router holds none of: nothing to do, no error
	if err := h.Reconnect(ctx, "nobody"); err != nil {
		t.Fatal(err)
	}
}

// Codex's sessions of a server magpie runs (/mcp/run) are reconnected
// too: the session's server ends, the session is told its lists changed,
// and its next tools/list is the new server's, not what the first said.
func TestReconnectRunSessions(t *testing.T) {
	srv, logf, _ := runFixture(t)
	_, a := call(t, srv, "", fmt.Sprintf(runInit, "a"))
	before, _ := call(t, srv, a, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	// another session's first list is answered from what the server said
	_, b := call(t, srv, "", fmt.Sprintf(runInit, "b"))
	if again, _ := call(t, srv, b, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); again != before {
		t.Fatalf("the second session's list wasn't the first's, so this test proves nothing: %s vs %s", again, before)
	}
	// b holds its event stream, as Codex does
	req, _ := http.NewRequest("GET", srv.URL+RunPath+"fake", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Mcp-Session-Id", b)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	runs.Lock()
	s := runs.sessions[a]
	runs.Unlock()
	c := s.running()
	if c == nil {
		t.Fatal("session a has no server running")
	}
	n := startCount(logf)
	if err := ReconnectServer(context.Background(), "fake"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.done:
	case <-time.After(30 * time.Second):
		t.Fatal("Reconnect left the session's server running")
	}
	told := make(chan string, 1)
	go func() {
		rd := bufio.NewReader(resp.Body)
		for {
			l, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			if d, ok := strings.CutPrefix(strings.TrimSpace(l), "data: "); ok && strings.Contains(d, "tools/list_changed") {
				told <- d
				return
			}
		}
	}()
	select {
	case <-told:
	case <-time.After(30 * time.Second):
		t.Fatal("the session holding its stream wasn't told its tools changed")
	}
	after, _ := call(t, srv, b, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if after == before {
		t.Fatalf("tools/list after Reconnect answered from before it: %s", after)
	}
	if startCount(logf) == n {
		t.Fatalf("no server started after Reconnect: %v", starts(t, logf))
	}
}
