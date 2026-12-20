package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// magpie's own `magpie mcp <name>` servers run in the hub's process: no
// program is started for them (the command named is no file at all
// here), and the calls still reach this computer's gateway, from the
// home folder the hub starts every server in.
func TestHubServesOwnServersInProcess(t *testing.T) {
	h := hubSandbox(t)
	was := selfExe
	selfExe = func() (string, error) { return stableMagpie, nil }
	t.Cleanup(func() { selfExe = was })
	var seen http.Header
	var mu sync.Mutex
	// the gateway's memory server: what the relay passes on, answered
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		result := `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"m","version":"1"}}`
		switch m.Method {
		case "initialize":
		case "tools/list":
			if r.URL.Path != gateway.MemoryMCPPath {
				t.Errorf("tools/list went to %s", r.URL.Path)
			}
			mu.Lock()
			seen = r.Header.Clone()
			mu.Unlock()
			result = `{"tools":[{"name":"a","inputSchema":{"type":"object"}},{"name":"b","inputSchema":{"type":"object"}}]}`
		default:
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"no such method"}}`, m.ID)
			return
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, m.ID, result)
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_GATEWAY", srv.URL)
	s := &Server{Name: "magpie-memory", Transport: "stdio", Command: stableMagpie, Args: []string{"mcp", "memory"}}
	c, err := dialHub(context.Background(), s, func() {})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	m, err := c.ask(context.Background(), "tools/list", map[string]any{})
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	var r struct{ Tools []struct{ Name string } }
	if json.Unmarshal(m.Result, &r) != nil || len(r.Tools) != 2 {
		t.Fatalf("tools/list gave %s", m.Result)
	}
	mu.Lock()
	got := seen.Get(gateway.MemoryCwdHeader)
	mu.Unlock()
	if got != h {
		t.Errorf("the gateway was told the folder %q, want the home folder %q", got, h)
	}
	start := time.Now()
	c.close()
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("stopping took %v: the server didn't end when its input closed", d)
	}
	if c.alive() {
		t.Error("alive after close")
	}
}

// Only magpie's own server, as magpie adds it, runs in the process: one
// given another program, arguments or env is started as it says.
func TestHubStartsOtherServers(t *testing.T) {
	was := selfExe
	selfExe = func() (string, error) { return stableMagpie, nil }
	t.Cleanup(func() { selfExe = was })
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3425")
	own := Server{Name: "m", Transport: "stdio", Command: stableMagpie, Args: []string{"mcp", "memory"}, Env: map[string]string{"MAGPIE_ADDR": "127.0.0.1:3425"}}
	if inProcess(&own) == nil {
		t.Fatal("magpie's own memory server is started as a program")
	}
	for name, edit := range map[string]func(*Server){
		"another magpie":  func(s *Server) { s.Command = "/usr/local/bin/magpie" },
		"an option":       func(s *Server) { s.Args = append(s.Args, "--wsl") },
		"another address": func(s *Server) { s.Env = map[string]string{"MAGPIE_ADDR": "127.0.0.1:9"} },
		"an env var":      func(s *Server) { s.Env = map[string]string{"HTTPS_PROXY": "http://p"} },
		"a plugin's":      func(s *Server) { s.Plugin = "p" },
		"no such server":  func(s *Server) { s.Args = []string{"mcp", "nope"} },
	} {
		s := own
		s.Env = map[string]string{"MAGPIE_ADDR": "127.0.0.1:3425"}
		edit(&s)
		if inProcess(&s) != nil {
			t.Errorf("%s: run in the process", name)
		}
	}
}

// A server that panics, or ends, ends its connection with the reason;
// the hub's process goes on.
func TestInProcessServerEnds(t *testing.T) {
	for name, run := range map[string]func(io.Reader, io.Writer, string) error{
		"panics": func(io.Reader, io.Writer, string) error { panic("boom") },
		"fails":  func(io.Reader, io.Writer, string) error { return errors.New("broke") },
	} {
		c := dialInProcess(run, func() {})
		deadline := time.Now().Add(5 * time.Second)
		for c.alive() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if c.alive() {
			t.Fatalf("%s: still alive", name)
		}
		if _, err := c.ask(context.Background(), "tools/list", nil); err == nil {
			t.Fatalf("%s: a call was answered", name)
		}
		c.close()
	}
}
