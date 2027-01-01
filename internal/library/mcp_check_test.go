package library

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fake stdio server is this test binary, started again with
// MAGPIE_FAKE_MCP saying how it behaves.
const fakeMode = "MAGPIE_FAKE_MCP"

func TestFakeMCPServer(t *testing.T) {
	if os.Getenv("MAGPIE_FAKE_RUN") != "" { // magpie's own, run for Codex (mcp_sent_test.go)
		TestFakeRunServer(t)
	}
	mode := os.Getenv(fakeMode)
	if mode == "" {
		t.Skip("run by the checker's tests")
	}
	if f := os.Getenv("MAGPIE_FAKE_MCP_LOG"); f != "" {
		l, _ := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		fmt.Fprintf(l, "%d\n", os.Getpid())
		l.Close()
	}
	if f := os.Getenv("MAGPIE_FAKE_MCP_CWD"); f != "" {
		wd, _ := os.Getwd()
		os.WriteFile(f, []byte(wd+"\n"+os.Getenv("PWD")), 0o644)
	}
	if mode == "needcwd" {
		// A server that writes into its working directory on start (the
		// doris-mcp-server shape in #1727). Fail loudly if "." is not writable.
		if err := os.MkdirAll(filepath.Join(".", "logs"), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(1)
		}
		mode = "ok"
	}
	if mode == "nohome" {
		// a server that indexes the folder it starts in and refuses home,
		// with fff-mcp 0.11.0's own words (math_milian on Discord)
		wd, _ := os.Getwd()
		h, _ := os.UserHomeDir()
		a, errA := os.Stat(wd)
		b, errB := os.Stat(h)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			fmt.Fprintln(os.Stderr, `Error: "Failed to init file picker: Can not run certain FFF features in a file system root or home directories. Consider smaller per-project directories."`)
			os.Exit(1)
		}
		mode = "ok"
	}
	switch mode {
	case "refuse":
		// a server that turns initialize down and exits at once, its
		// reply the last thing it writes
		sc := bufio.NewScanner(os.Stdin)
		sc.Scan()
		var m struct {
			ID json.RawMessage `json:"id"`
		}
		json.Unmarshal(sc.Bytes(), &m)
		fmt.Printf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"bad token"}}`+"\n", m.ID)
		fmt.Fprintln(os.Stderr, "giving up")
		os.Exit(4)
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "exit":
		fmt.Fprintln(os.Stderr, "starting…")
		fmt.Fprintln(os.Stderr, "Error: GITHUB_TOKEN is not set")
		os.Exit(3)
	case "hang":
		// a child of its own, which the check has to end too
		self, _ := os.Executable()
		c := exec.Command(self, "-test.run=^TestFakeMCPServer$")
		c.Env = append(os.Environ(), fakeMode+"=sleep")
		c.Start()
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	// a server that needs its token, as GitHub's does: it exits when the
	// token isn't the one MAGPIE_FAKE_MCP_WANT names
	if want, ok := os.LookupEnv("MAGPIE_FAKE_MCP_WANT"); ok && os.Getenv("MAGPIE_FAKE_MCP_TOKEN") != want {
		fmt.Fprintf(os.Stderr, "Error: bad token %q\n", os.Getenv("MAGPIE_FAKE_MCP_TOKEN"))
		os.Exit(4)
	}
	// MAGPIE_FAKE_MCP_STATELESS: one of MCP 2026-07-28 alone, which has
	// no initialize (mcp_modern_test.go)
	if os.Getenv("MAGPIE_FAKE_MCP_STATELESS") != "" {
		fakeModernStdio()
	}
	// ok: a log line on stdout first, as some servers write
	fmt.Println("server starting on stdio")
	sc := bufio.NewScanner(os.Stdin)
	// the calls to "together" waiting for a second one (mcp_hub_notes_test.go)
	type held struct {
		id       int
		tok, who json.RawMessage
	}
	var together []held
	for sc.Scan() {
		var m struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
				Meta      json.RawMessage `json:"_meta"`
				// initialize's
				ProtocolVersion string          `json:"protocolVersion"`
				Capabilities    json.RawMessage `json:"capabilities"`
			} `json:"params"`
		}
		json.Unmarshal(sc.Bytes(), &m)
		// the answer to a question "confirm" asked (mcp_hub_ask_test.go):
		// the call it was asked in is answered with it
		var answer struct {
			ID     string          `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &answer) == nil && answer.Method == "" && strings.HasPrefix(answer.ID, "ask-") {
			text, _ := json.Marshal("answered " + string(answer.Result) + string(answer.Error))
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":%s}]}}`+"\n", strings.TrimPrefix(answer.ID, "ask-"), text)
			continue
		}
		switch m.Method {
		case "tools/call":
			// the hub's: "die" ends the server mid-call, "slow" never
			// answers, any other tool says its name, its arguments and the
			// process it ran in, and the _meta it came with if any
			switch m.Params.Name {
			case "die":
				fmt.Fprintln(os.Stderr, "Error: lost the database")
				os.Exit(5)
			case "slow":
				continue
			case "confirm":
				fmt.Printf(`{"jsonrpc":"2.0","id":"ask-%d","method":"elicitation/create","params":{"message":"Go online?","requestedSchema":{"type":"object","properties":{"ok":{"type":"boolean"}}}}}`+"\n", *m.ID)
				continue
			case "logs", "together":
				// a log line and its progress under the call's token, the
				// one call waiting; "together" waits for a second call and
				// tells each its own progress, a log line while both wait
				var meta struct {
					Token json.RawMessage `json:"progressToken"`
				}
				json.Unmarshal(m.Params.Meta, &meta)
				var a struct {
					Who json.RawMessage `json:"who"`
				}
				json.Unmarshal(m.Params.Arguments, &a)
				if len(a.Who) == 0 {
					a.Who = json.RawMessage(`""`)
				}
				calls := []held{{*m.ID, meta.Token, a.Who}}
				if m.Params.Name == "together" {
					if together = append(together, calls[0]); len(together) < 2 {
						continue
					}
					calls, together = together, nil
				}
				fmt.Println(`{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"working"}}`)
				for _, c := range calls {
					if len(c.tok) > 0 {
						fmt.Printf(`{"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":%s,"progress":1,"total":2,"message":%s}}`+"\n", c.tok, c.who)
					}
				}
				for _, c := range calls {
					text, _ := json.Marshal("done " + string(c.who))
					fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":%s}]}}`+"\n", c.id, text)
				}
				continue
			}
			said := fmt.Sprintf("%s %s pid=%d", m.Params.Name, m.Params.Arguments, os.Getpid())
			if len(m.Params.Meta) > 0 {
				said += " meta=" + string(m.Params.Meta)
			}
			text, _ := json.Marshal(said)
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":%s}]}}`+"\n", *m.ID, text)
		case "initialize":
			if f := os.Getenv("MAGPIE_FAKE_MCP_CAPS"); f != "" {
				os.WriteFile(f, m.Params.Capabilities, 0o644)
			}
			// MAGPIE_FAKE_MCP_ONLY: the one version it takes, refusing the
			// others as cpp-mcp does (mcp_version_test.go)
			if only := os.Getenv("MAGPIE_FAKE_MCP_ONLY"); only != "" {
				if m.Params.ProtocolVersion != only {
					fmt.Printf(`{"jsonrpc":"2.0","id":%d,"error":{"code":-32602,"message":"Unsupported protocol version","data":{"supported":[%q],"requested":%q}}}`+"\n", *m.ID, only, m.Params.ProtocolVersion)
					continue
				}
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":%q,"capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1"}}}`+"\n", *m.ID, only)
				continue
			}
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1"}}}`+"\n", *m.ID)
		case "notifications/initialized":
			os.WriteFile(os.Getenv("MAGPIE_FAKE_MCP_INIT"), []byte("yes"), 0o644)
		case "tools/list":
			// file: the reply a real server gave, under this request's id
			if f := os.Getenv("MAGPIE_FAKE_MCP_TOOLS"); f != "" {
				var r map[string]any
				b, _ := os.ReadFile(f)
				json.Unmarshal(b, &r)
				r["id"] = *m.ID
				b, _ = json.Marshal(r)
				fmt.Println(string(b))
				continue
			}
			fmt.Printf(`{"jsonrpc":"2.0","method":"notifications/message","params":{}}`+"\n"+`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"a"},{"name":"b"},{"name":"c"}]}}`+"\n", *m.ID)
		}
	}
	os.Exit(0)
}

func fakeStdio(t *testing.T, mode string, env map[string]string) *Server {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e := map[string]string{fakeMode: mode}
	for k, v := range env {
		e[k] = v
	}
	return &Server{Name: "fake", Transport: "stdio", Command: self, Args: []string{"-test.run=^TestFakeMCPServer$"}, Env: e}
}

// short gives each step of a check d, a command's and a URL's alike.
func short(t *testing.T, d time.Duration) {
	ws, wr := stdioStep, remoteStep
	stdioStep, remoteStep = d, d
	t.Cleanup(func() { stdioStep, remoteStep = ws, wr })
}

func TestCheckStdio(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		initFile := filepath.Join(t.TempDir(), "init")
		h := CheckServer(context.Background(), fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_INIT": initFile}))
		if h.State != "ok" || h.Tools != 3 {
			t.Fatalf("got %+v, want ok with 3 tools", h)
		}
		if b, _ := os.ReadFile(initFile); string(b) != "yes" {
			t.Error("notifications/initialized wasn't sent before tools/list")
		}
	})
	t.Run("exited", func(t *testing.T) {
		h := CheckServer(context.Background(), fakeStdio(t, "exit", nil))
		if h.State != "error" || h.Why != "exited" || h.Code != 3 || h.Detail != "Error: GITHUB_TOKEN is not set" {
			t.Fatalf("got %+v, want exited 3 with the last stderr line", h)
		}
	})
	t.Run("not found", func(t *testing.T) {
		h := CheckServer(context.Background(), &Server{Name: "x", Transport: "stdio", Command: "magpie-no-such-mcp-server"})
		if h.State != "error" || h.Why != "notfound" || h.Detail != "magpie-no-such-mcp-server" {
			t.Fatalf("got %+v, want notfound", h)
		}
	})
	// a home of the subtest's own, so what a server writes there goes with
	// it, and a process cwd that isn't home (#1727)
	ownHome := func(t *testing.T, cwd string) string {
		h := t.TempDir()
		t.Setenv("HOME", h)
		t.Setenv("USERPROFILE", h)
		t.Chdir(cwd)
		return h
	}
	t.Run("starts in the home directory", func(t *testing.T) {
		// Without cmd.Dir=home, the check inherits whatever cwd the process
		// has (on Windows Start-menu launches, often an unwritable system
		// dir); the child must report home instead.
		work := t.TempDir()
		h := ownHome(t, work)
		cwdFile := filepath.Join(t.TempDir(), "cwd")
		got := CheckServer(context.Background(), fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_CWD": cwdFile}))
		if got.State != "ok" {
			t.Fatalf("got %+v, want ok", got)
		}
		b, _ := os.ReadFile(cwdFile)
		wd, pwd, _ := strings.Cut(string(b), "\n")
		// the same folder, however it is spelled (/var is /private/var on macOS)
		a, errA := os.Stat(wd)
		hi, errH := os.Stat(h)
		if errA != nil || errH != nil || !os.SameFile(a, hi) {
			t.Fatalf("check started the server in %q, want home %q (process cwd was %q)", wd, h, work)
		}
		// and PWD says so, as it would for a server an agent starts there
		if runtime.GOOS != "windows" && pwd != h {
			t.Fatalf("the server's PWD is %q, want home %q", pwd, h)
		}
	})
	t.Run("writable home when process cwd is not", func(t *testing.T) {
		// Read-only process cwd: a server that makes ./logs fails unless
		// the check pins Dir to home (#1727). Windows doesn't enforce a
		// folder's read-only bit, so there it is ./logs landing in home that
		// shows where the server ran.
		ro := filepath.Join(t.TempDir(), "ro")
		if err := os.Mkdir(ro, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(ro, 0o755) })
		h := ownHome(t, ro)
		got := CheckServer(context.Background(), fakeStdio(t, "needcwd", nil))
		if got.State != "ok" || got.Tools != 3 {
			t.Fatalf("got %+v, want ok with 3 tools (server must not inherit the read-only cwd)", got)
		}
		if _, err := os.Stat(filepath.Join(h, "logs")); err != nil {
			t.Fatalf("the server's ./logs isn't in home: %v", err)
		}
	})
	t.Run("timeout ends the tree", func(t *testing.T) {
		short(t, 1500*time.Millisecond)
		pids := filepath.Join(t.TempDir(), "pids")
		start := time.Now()
		h := CheckServer(context.Background(), fakeStdio(t, "hang", map[string]string{"MAGPIE_FAKE_MCP_LOG": pids}))
		if h.State != "error" || h.Why != "timeout" {
			t.Fatalf("got %+v, want timeout", h)
		}
		if d := time.Since(start); d > 6*time.Second {
			t.Errorf("took %s", d)
		}
		if runtime.GOOS == "windows" {
			return
		}
		b, _ := os.ReadFile(pids)
		list := strings.Fields(string(b))
		if len(list) != 2 {
			t.Fatalf("pids %q: the server and its child should both have started", list)
		}
		for _, p := range list {
			pid, _ := strconv.Atoi(p)
			// the child may stay a zombie a moment, reaped by init
			gone := false
			for i := 0; i < 50 && !gone; i++ {
				out, _ := exec.Command("ps", "-o", "stat=", "-p", p).Output()
				s := strings.TrimSpace(string(out))
				gone = s == "" || strings.HasPrefix(s, "Z")
				if !gone {
					time.Sleep(100 * time.Millisecond)
				}
			}
			if !gone {
				if p, err := os.FindProcess(pid); err == nil {
					p.Kill()
				}
				t.Errorf("process %d still runs after the check", pid)
			}
		}
	})
}

// A command server's reply written just before it exits is read, by the
// check and the hub, though the read starts only after the server has
// exited and been waited for: cmd.Wait closed a StdoutPipe under the read,
// and the reply was lost, told as "exited" (#5652).
func TestServerReplyReadAfterExit(t *testing.T) {
	old := beforeServerRead
	beforeServerRead = func(waited <-chan struct{}) { <-waited }
	t.Cleanup(func() { beforeServerRead = old })
	t.Run("check", func(t *testing.T) {
		h := CheckServer(context.Background(), fakeStdio(t, "refuse", nil))
		if h.Why != "protocol" || h.Detail != "initialize: bad token" {
			t.Fatalf("got %+v, want initialize's error, bad token", h)
		}
	})
	t.Run("hub", func(t *testing.T) {
		hubSandbox(t)
		c, err := dialHub(context.Background(), fakeStdio(t, "refuse", nil), func() {})
		if err == nil {
			c.close()
		}
		if err == nil || err.Error() != "initialize: bad token" {
			t.Fatalf("got %v, want initialize's error, bad token", err)
		}
	})
}

// mcpHandler is a streamable HTTP server: a session from initialize,
// which tools/list has to carry.
func mcpHandler(t *testing.T, sse bool, seen *http.Header) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(204)
			return
		}
		var m struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		reply := ""
		switch m.Method {
		case "initialize":
			if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") || !strings.Contains(r.Header.Get("Accept"), "application/json") {
				t.Errorf("Accept %q", r.Header.Get("Accept"))
			}
			w.Header().Set("Mcp-Session-Id", "s-1")
			reply = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, *m.ID)
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "s-1" {
				http.Error(w, "no session", 400)
				return
			}
			*seen = r.Header.Clone()
			reply = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"a"},{"name":"b"}]}}`, *m.ID)
		case "tools/call":
			// the hub's: the tool's name back, in the session it was sent in
			reply = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"remote %s"}]}}`, *m.ID, r.Header.Get("Mcp-Session-Id"))
		}
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\nevent: message\ndata: %s\n\n", reply)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, reply)
	}
}

func TestCheckHTTP(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprintf("ok sse=%v", sse), func(t *testing.T) {
			var seen http.Header
			srv := httptest.NewServer(mcpHandler(t, sse, &seen))
			defer srv.Close()
			h := CheckServer(context.Background(), &Server{Name: "r", Transport: "http", URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer k"}})
			if h.State != "ok" || h.Tools != 2 {
				t.Fatalf("got %+v, want ok with 2 tools", h)
			}
			if seen.Get("Authorization") != "Bearer k" || seen.Get("MCP-Protocol-Version") != "2025-03-26" {
				t.Errorf("tools/list headers %v", seen)
			}
		})
	}
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    ServerHealth
	}{
		{"oauth", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="x"`)
			w.WriteHeader(401)
		}, ServerHealth{State: "auth", Code: 401, OAuth: true}},
		{"key", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }, ServerHealth{State: "auth", Code: 403}},
		{"404", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, ServerHealth{State: "error", Why: "http", Code: 404, Detail: "404 Not Found"}},
		{"broken json", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html>hello</html>")
		}, ServerHealth{State: "error", Why: "protocol", Detail: "not an MCP reply (text/html): <html>hello</html>"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(c.handler)
			defer srv.Close()
			h := CheckServer(context.Background(), &Server{Name: "r", Transport: "http", URL: srv.URL})
			h.At = 0
			if !reflect.DeepEqual(h, c.want) {
				t.Fatalf("got %+v, want %+v", h, c.want)
			}
		})
	}
	t.Run("timeout", func(t *testing.T) {
		short(t, time.Second)
		// the body read first: the server notices the client gone only then
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			<-r.Context().Done()
		}))
		defer srv.Close()
		h := CheckServer(context.Background(), &Server{Name: "r", Transport: "http", URL: srv.URL})
		if h.State != "error" || h.Why != "timeout" {
			t.Fatalf("got %+v, want timeout", h)
		}
	})
	t.Run("refused", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		h := CheckServer(context.Background(), &Server{Name: "r", Transport: "http", URL: "http://" + addr + "/mcp"})
		if h.State != "error" || h.Why != "refused" {
			t.Fatalf("got %+v, want refused", h)
		}
	})
}

// The older SSE transport: the stream names where to post, and the replies
// come on the stream.
func TestCheckSSE(t *testing.T) {
	var mu sync.Mutex
	streams := map[string]chan string{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sse", func(w http.ResponseWriter, r *http.Request) {
		ch := make(chan string, 8)
		mu.Lock()
		streams["1"] = ch
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: endpoint\ndata: /messages?session=1\n\n")
		w.(http.Flusher).Flush()
		for {
			select {
			case s := <-ch:
				fmt.Fprintf(w, "event: message\ndata: %s\n\n", s)
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
	mux.HandleFunc("POST /messages", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ch := streams[r.URL.Query().Get("session")]
		mu.Unlock()
		var m struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		switch m.Method {
		case "initialize":
			ch <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2024-11-05"}}`, *m.ID)
		case "tools/list":
			ch <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"only"}]}}`, *m.ID)
		}
		w.WriteHeader(202)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	h := CheckServer(context.Background(), &Server{Name: "s", Transport: "sse", URL: srv.URL + "/sse"})
	if h.State != "ok" || h.Tools != 1 {
		t.Fatalf("got %+v, want ok with 1 tool", h)
	}
}

// A server is started once a session; again when asked fresh, or when it
// was changed meanwhile. Nothing is written to the agents.
func TestCheckServersOnce(t *testing.T) {
	sandbox(t)
	checked.Lock()
	checked.m = map[string]checkedServer{}
	checked.Unlock()
	pids := filepath.Join(t.TempDir(), "pids")
	s := fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_LOG": pids})
	s.Agents = []string{}
	if _, err := SaveServer("", *s); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveServer("", Server{Name: "gone", Transport: "stdio", Command: "magpie-no-such-mcp-server", Agents: []string{}}); err != nil {
		t.Fatal(err)
	}
	starts := func() int {
		b, _ := os.ReadFile(pids)
		return len(strings.Fields(string(b)))
	}
	m, err := CheckServers(context.Background(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if m["fake"].State != "ok" || m["fake"].Tools != 3 || m["gone"].Why != "notfound" || starts() != 1 {
		t.Fatalf("first check %+v, %d starts", m, starts())
	}
	m, _ = CheckServers(context.Background(), []string{"fake"}, false)
	if len(m) != 1 || m["fake"].Tools != 3 || starts() != 1 {
		t.Fatalf("second check %+v started it again: %d starts", m, starts())
	}
	CheckServers(context.Background(), []string{"fake"}, true)
	if starts() != 2 {
		t.Fatalf("fresh check: %d starts, want 2", starts())
	}
	s.Env["EXTRA"] = "1"
	if _, err := SaveServer("fake", *s); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, os.Getenv("HOME"))
	CheckServers(context.Background(), nil, false)
	if starts() != 3 {
		t.Fatalf("changed server: %d starts, want 3", starts())
	}
	if after := snapshot(t, os.Getenv("HOME")); after != before {
		t.Errorf("the check wrote files:\n%s\n---\n%s", before, after)
	}
}

// snapshot is every file under dir with its size and time.
func snapshot(t *testing.T, dir string) string {
	var b strings.Builder
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		fmt.Fprintf(&b, "%s %d %d\n", p, fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	return b.String()
}

// A server that indexes the folder it starts in refuses home, where the
// check starts a command, while every agent starts it in its project
// (fff-mcp, math_milian on Discord: "fff exited (1)" in the Library while
// it worked in the agent). Given directly, it is ok, said to be so in a
// project; through the MCP router, which runs it in home, it is "home".
func TestCheckServerThatRefusesHome(t *testing.T) {
	hubSandbox(t)
	cwdFile := filepath.Join(t.TempDir(), "cwd")
	fake := fakeStdio(t, "nohome", map[string]string{"MAGPIE_FAKE_MCP_CWD": cwdFile})
	fake.Agents = []string{"claude"}
	ok(t)(SaveServer("", *fake))
	got := CheckServer(context.Background(), fake)
	if got.State != "ok" || got.Tools != 3 || !got.Project || !strings.Contains(got.Detail, "home directories") {
		t.Fatalf("given directly: got %+v, want ok with 3 tools, in a project, with what it said in home", got)
	}
	// an empty folder of its own, gone with the check
	b, _ := os.ReadFile(cwdFile)
	wd, _, _ := strings.Cut(string(b), "\n")
	if !strings.Contains(filepath.Base(wd), "magpie-mcp-project-") {
		t.Fatalf("it listed its tools in %q, want a project folder of the check's own", wd)
	}
	if _, err := os.Stat(wd); !os.IsNotExist(err) {
		t.Fatalf("the project folder %s is left: %v", wd, err)
	}
	ok(t)(SetMCPHub(true))
	got = CheckServer(context.Background(), fake)
	if got.State != "error" || got.Why != "home" || got.Code != 1 || !strings.Contains(got.Detail, "home directories") {
		t.Fatalf("through the router: got %+v, want error home, code 1, with what it said", got)
	}
	// kept direct, the router leaves it to the agents again
	ok(t)(ServerHub(fake.Name, true))
	fake.Hub = HubDirect
	if got = CheckServer(context.Background(), fake); got.State != "ok" || !got.Project {
		t.Fatalf("kept direct: got %+v, want ok in a project", got)
	}
	// Codex on magpie is given it as RunPath, which magpie runs in home too
	ok(t)(SetMCPHub(false))
	ok(t)(ServerHub(fake.Name, false))
	fake.Hub = ""
	fake.Agents = []string{"claude", "codex"}
	runs.Lock()
	was := runs.wired
	runs.wired = map[string]bool{"codex": true}
	runs.Unlock()
	t.Cleanup(func() { runs.Lock(); runs.wired = was; runs.Unlock() })
	if got = CheckServer(context.Background(), fake); got.Why != "home" {
		t.Fatalf("given to Codex on magpie: got %+v, want error home", got)
	}
	// a server that exits wherever it starts is told as before
	bad := fakeStdio(t, "exit", nil)
	if got = CheckServer(context.Background(), bad); got.Why != "exited" || got.Code != 3 || got.Project {
		t.Fatalf("one that exits anywhere: got %+v, want exited (3)", got)
	}
}
