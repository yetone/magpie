package library

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// Which servers a run a comment on a page started may call (#12171).
func TestOpenToSent(t *testing.T) {
	const url = "http://127.0.0.1:3425"
	for _, c := range []struct {
		s    Server
		want bool
	}{
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "artifacts"}}, true},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "search"}}, true},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "memory"}}, false},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "sessions"}}, false},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "settings"}}, false},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "image"}}, false},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "image", "--x"}}, false},
		{Server{Command: `C:\Apps\magpie.exe`, Args: []string{"mcp", "browser"}}, false},
		{Server{Command: "/opt/magpie", Args: []string{"mcp", "hub"}}, false},
		{Server{Command: "/opt/magpie", Args: []string{"mcp"}}, false},
		{Server{Command: "npx", Args: []string{"-y", "@scope/memory"}}, true},
		{Server{Command: "other", Args: []string{"mcp", "serve"}}, true},
		{Server{Transport: "http", URL: "https://mcp.example.com/mcp"}, true},
		{Server{Transport: "http", URL: url + gateway.SearchMCPPath}, true},
		{Server{Transport: "http", URL: url + gateway.MemoryMCPPath}, false},
		{Server{Transport: "http", URL: url + gateway.ArtifactsMCPPath}, false}, // it wouldn't say whose call it is
		{Server{Transport: "http", URL: "https://magpie.example.com" + gateway.HubMCPAll}, false},
		{Server{Transport: "http", URL: "https://magpie.example.com/x", Bridge: "b"}, false},
	} {
		if got := openToSent(&c.s); got != c.want {
			t.Errorf("%s %v %s: %v, want %v", c.s.Command, c.s.Args, c.s.URL, got, c.want)
		}
	}
}

func TestHubHoldsACommentsRun(t *testing.T) {
	h := hubSandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers": {}}`)
	mem := fakeStdio(t, "ok", nil)
	mem.Name, mem.Args, mem.Agents = "notes", []string{"mcp", "memory"}, []string{"claude"}
	ok(t)(SaveServer("", *mem))
	ok(t)(SetMCPHub(true))
	ctx := context.Background()
	sent := gateway.WithHubCaller(ctx, gateway.HubCaller{Sent: "run"})
	if _, err := (theHub{}).Call(sent, "claude", "notes", "a", json.RawMessage(`{}`)); err == nil || err.Error() != gateway.SentClosed {
		t.Errorf("a comment's run called memory: %v", err)
	}
	if _, err := (theHub{}).Call(ctx, "claude", "notes", "a", json.RawMessage(`{}`)); err != nil {
		t.Errorf("the user's own agent: %v", err)
	}
}

// A server magpie runs for Codex is magpie's process, so the gateway can't
// tell a run by it: who it calls for is judged, and for the artifacts
// named, before the call reaches the server.
func TestRunHoldsACommentsRun(t *testing.T) {
	srv, _, spec := runFixture(t)
	given := func(kind string) {
		runGiven(map[string]runSpec{"fake": {Command: spec.Command, Args: []string{"mcp", kind}, Env: spec.Env}})
	}
	was, run := sentRun, "run"
	t.Cleanup(func() { sentRun = was })
	sentRun = func(*http.Request) string { return run }
	// the call the server was sent, or what was said in its place
	say := func(meta string) string {
		t.Helper()
		_, sid := call(t, srv, "", runInit)
		got, _ := call(t, srv, sid, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"said","arguments":{"a":1}`+meta+`}}`)
		var m struct {
			Result struct{ Content []struct{ Text string } }
		}
		if json.Unmarshal([]byte(got), &m) != nil || len(m.Result.Content) != 1 {
			t.Fatalf("%s", got)
		}
		return m.Result.Content[0].Text
	}
	paramsOf := func(said string) string {
		t.Helper()
		var m struct{ Params json.RawMessage }
		if err := json.Unmarshal([]byte(said), &m); err != nil {
			t.Fatalf("%v: %s", err, said)
		}
		return string(m.Params)
	}
	given("memory")
	if got := say(""); got != gateway.SentClosed {
		t.Errorf("memory said %q", got)
	}
	given("artifacts")
	// the name it gives itself isn't taken, however it is written
	for _, meta := range []string{"", `,"_meta":{"magpie/sent":""}`, `,"_meta":{"magpie/\u017fent":""}`, `,"_META":{"magpie/sent":""}`, `,"_meta":null`, `,"_meta":{"magpie/sent":"other"},"_Meta":1`} {
		if got := paramsOf(say(meta)); got != `{"_meta":{"magpie/sent":"run"},"arguments":{"a":1},"name":"said"}` {
			t.Errorf("with %s the artifacts were called as %s", meta, got)
		}
	}
	if got := paramsOf(say(`,"_meta":{"threadId":"t1"}`)); got != `{"_meta":{"magpie/sent":"run","threadId":"t1"},"arguments":{"a":1},"name":"said"}` {
		t.Errorf("the client's own _meta: %s", got)
	}
	// with nothing to name it in, the call isn't passed on
	_, sid := call(t, srv, "", runInit)
	for _, params := range []string{"", `,"params":null`, `,"params":[]`} {
		req, _ := http.NewRequest("POST", srv.URL+RunPath+"fake", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"`+params+`}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Mcp-Session-Id", sid)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("with %q: %s", params, resp.Status)
		}
	}
	run = ""
	if got := say(""); strings.Contains(got, "_meta") {
		t.Errorf("the user's own call went on as %s", got)
	}
	given("memory")
	if got := say(""); got == gateway.SentClosed {
		t.Error("memory is closed to the user's own agent")
	}
}
