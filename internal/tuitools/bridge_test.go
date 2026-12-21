package tuitools

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// server is the tool server as an agent starts it, on the bridge's
// arguments: a process of its own, spoken to over stdio.
type server struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan map[string]any
}

func startServer(t *testing.T, b *Bridge) *server {
	t.Helper()
	args := b.Args()
	if args[0] != Command {
		t.Fatalf("args %v don't start with %s", args, Command)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), helperEnv+"=1", helperArgsEnv+"="+strings.Join(args[1:], "\n"))
	in, _ := cmd.StdinPipe()
	outR, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &server{cmd: cmd, in: in, lines: make(chan map[string]any, 16)}
	go func() {
		defer close(s.lines)
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var m map[string]any
			_ = json.Unmarshal(sc.Bytes(), &m)
			s.lines <- m
		}
	}()
	t.Cleanup(func() { in.Close(); cmd.Process.Kill(); cmd.Wait() })
	return s
}

func (s *server) send(t *testing.T, line string) {
	t.Helper()
	if _, err := s.in.Write([]byte(line + "\n")); err != nil {
		t.Fatal(err)
	}
}

func (s *server) next(t *testing.T) map[string]any {
	t.Helper()
	select {
	case m, ok := <-s.lines:
		if !ok {
			t.Fatal("the tool server ended")
		}
		return m
	case <-time.After(10 * time.Second):
		t.Fatal("no message from the tool server in 10s")
	}
	return nil
}

func wait[T any](t *testing.T, c <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: not in 10s", what)
	}
	var zero T
	return zero
}

// A call the agent makes through the tool server reaches the bridge's
// caller, the server's answer waits for the caller's, and the agent gets
// that answer; a string is one text block. Listed is told once the agent
// listed the tools, not before.
func TestBridgeCallAnswered(t *testing.T) {
	calls := make(chan Call, 4)
	b, err := NewBridge(json.RawMessage(`[{"name":"read","description":"Read a file","inputSchema":{"type":"object"}}]`),
		func(c Call) { calls <- c }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := startServer(t, b)
	s.send(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	s.next(t)
	select {
	case <-b.Listed():
		t.Fatal("listed before tools/list")
	case <-time.After(100 * time.Millisecond):
	}
	s.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	list := s.next(t)
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "read" {
		t.Fatalf("tools/list = %v", list)
	}
	wait(t, b.Listed(), "listed")

	s.send(t, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read","arguments":{"path":"a.txt"}}}`)
	c := wait(t, calls, "the call")
	if c.Name != "read" || string(c.Arguments) != `{"path":"a.txt"}` || c.ID == "" {
		t.Fatalf("call %+v", c)
	}
	select {
	case m := <-s.lines:
		t.Fatalf("answered before the caller did: %v", m)
	case <-time.After(150 * time.Millisecond):
	}
	if err := b.Answer(Result{ID: c.ID, Content: json.RawMessage(`"file body"`)}); err != nil {
		t.Fatal(err)
	}
	m := s.next(t)
	res, _ := m["result"].(map[string]any)
	content, _ := res["content"].([]any)
	if m["id"] != float64(3) || len(content) != 1 || content[0].(map[string]any)["text"] != "file body" || res["isError"] != false {
		t.Fatalf("answer = %v", m)
	}
	if err := b.Answer(Result{ID: c.ID, Content: json.RawMessage(`"again"`)}); err == nil {
		t.Error("a call answered twice was taken")
	}
}

// Content given as MCP blocks goes as given, an error is one, and new
// tools are listed to the agent before the result reaches it.
func TestBridgeBlocksErrorsAndNewTools(t *testing.T) {
	calls := make(chan Call, 4)
	b, err := NewBridge(json.RawMessage(`[{"name":"ToolSearch","inputSchema":{"type":"object"}}]`), func(c Call) { calls <- c }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := startServer(t, b)
	s.send(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ToolSearch","arguments":{}}}`)
	c := wait(t, calls, "the call")
	err = b.Answer(Result{ID: c.ID, IsError: true,
		Content: json.RawMessage(`[{"type":"text","text":"one"},{"type":"text","text":"two"}]`),
		Tools:   json.RawMessage(`[{"name":"ToolSearch","inputSchema":{"type":"object"}},{"name":"WebFetch","inputSchema":{"type":"object"}}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if m := s.next(t); m["method"] != "notifications/tools/list_changed" {
		t.Fatalf("first = %v, not list_changed", m)
	}
	s.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if tools := s.next(t)["result"].(map[string]any)["tools"].([]any); len(tools) != 2 {
		t.Fatalf("tools = %v", tools)
	}
	m := s.next(t)
	res := m["result"].(map[string]any)
	if m["id"] != float64(1) || res["isError"] != true || len(res["content"].([]any)) != 2 {
		t.Fatalf("answer = %v", m)
	}
	// a tool server started later reads the new tools too
	if b2, _ := os.ReadFile(b.toolsFile()); !strings.Contains(string(b2), "WebFetch") {
		t.Errorf("tools file = %s", b2)
	}
}

// A call whose tool server is gone is told dropped; one held when the
// bridge closes is refused; the bridge's files go with it.
func TestBridgeDroppedAndClosed(t *testing.T) {
	calls := make(chan Call, 4)
	dropped := make(chan string, 4)
	b, err := NewBridge(json.RawMessage(`[{"name":"read","inputSchema":{"type":"object"}}]`),
		func(c Call) { calls <- c }, func(id string) { dropped <- id })
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := startServer(t, b)
	s.send(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read","arguments":{}}}`)
	c := wait(t, calls, "the call")
	s.cmd.Process.Kill()
	if id := wait(t, dropped, "dropped"); id != c.ID {
		t.Fatalf("dropped %q, want %q", id, c.ID)
	}

	s2 := startServer(t, b)
	s2.send(t, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"read","arguments":{}}}`)
	wait(t, calls, "the second call")
	dir := b.dir
	b.Close()
	if m := s2.next(t); m["id"] != float64(7) || m["error"] == nil {
		t.Fatalf("held call after close = %v", m)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the bridge's folder is still there: %v", err)
	}
}

// Only the token's path, by POST, reaches the bridge, and tools without a
// name are refused at the start.
func TestBridgeGuarded(t *testing.T) {
	if _, err := NewBridge(json.RawMessage(`[{"inputSchema":{}}]`), func(Call) {}, nil); err == nil {
		t.Error("a nameless tool was taken")
	}
	b, err := NewBridge(json.RawMessage(`[]`), func(Call) { t.Error("a call got through") }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	url, _ := os.ReadFile(b.callbackFile())
	if info, _ := os.Stat(b.callbackFile()); info.Mode().Perm() != 0o600 {
		t.Errorf("callback file mode %v", info.Mode().Perm())
	}
	u := strings.TrimSpace(string(url))
	other := u[:len(u)-1] + "0"
	if strings.HasSuffix(u, "0") {
		other = u[:len(u)-1] + "1"
	}
	for _, try := range []struct{ method, url string }{
		{"POST", u[:strings.LastIndex(u, "/")] + "/wrong"},
		{"POST", other}, // one character off
		{"POST", u[:len(u)-1]},
		{"POST", u + "0"},
		{"GET", u},
	} {
		req, _ := http.NewRequest(try.method, try.url, strings.NewReader(`{"name":"read"}`))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s = %d", try.method, try.url, res.StatusCode)
		}
	}
	// a request to another path is turned away on its header: a body it
	// says is coming, and never sends, is not waited for, nor read
	parsed, err := neturl.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := io.WriteString(c, "POST /wrong HTTP/1.1\r\nHost: "+parsed.Host+"\r\nContent-Length: 33554432\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if line, err := bufio.NewReader(c).ReadString('\n'); err != nil || !strings.Contains(line, " 404 ") {
		t.Errorf("a wrong path with a body to come: %q, %v", line, err)
	}
	// the token is 24 random bytes, a new one each bridge
	b2, err := NewBridge(json.RawMessage(`[]`), func(Call) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	if len(b.token) != 48 || b.token == b2.token || b.token == strings.Repeat("0", 48) {
		t.Errorf("tokens %q and %q", b.token, b2.token)
	}
	if a, c := newCallID(), newCallID(); a == c || len(a) != len("call_")+24 {
		t.Errorf("call ids %q and %q", a, c)
	}
}
