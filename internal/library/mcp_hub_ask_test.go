package library

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// agentSession initializes as agent at the router gw, declaring caps, and
// is the session it was given.
func agentSession(t *testing.T, gw, agent string, caps map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": caps, "clientInfo": map[string]any{"name": "claude-code", "version": "2.1.400"},
	}})
	req, _ := http.NewRequest(http.MethodPost, gw+"/mcp/magpie/hub/"+agent, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", sseAccept)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	sid := resp.Header.Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("initialize gave no session")
	}
	return sid
}

// agentAnswering posts body as agent's session sid, taking accept back,
// and answers each request on the stream with answer's result, POSTed as
// an agent does; it is the stream's messages, those requests among them.
func agentAnswering(t *testing.T, gw, agent, sid, accept string, body any, answer func(map[string]json.RawMessage) any) []map[string]json.RawMessage {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, gw+"/mcp/magpie/hub/"+agent, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", accept)
	req.Header.Set("Mcp-Session-Id", sid)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []map[string]json.RawMessage
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		var m map[string]json.RawMessage
		json.NewDecoder(resp.Body).Decode(&m)
		return append(out, m)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		d, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var m map[string]json.RawMessage
		json.Unmarshal([]byte(d), &m)
		out = append(out, m)
		if m["method"] == nil || m["id"] == nil {
			continue
		}
		a, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": answer(m)})
		areq, _ := http.NewRequest(http.MethodPost, gw+"/mcp/magpie/hub/"+agent, bytes.NewReader(a))
		areq.Header.Set("Content-Type", "application/json")
		areq.Header.Set("Accept", sseAccept)
		areq.Header.Set("Mcp-Session-Id", sid)
		if ar, err := http.DefaultClient.Do(areq); err != nil || ar.StatusCode != http.StatusAccepted {
			t.Errorf("the answer's POST: %v %v", err, ar)
		} else {
			ar.Body.Close()
		}
	}
	return out
}

// askServer is a streamable HTTP server whose confirm tool asks its
// client a question (elicitation/create) on the call's event stream and
// answers the call with what it was answered. caps are the capabilities
// its client declared at initialize.
type askServer struct {
	*httptest.Server
	mu      sync.Mutex
	caps    string
	answers map[string]chan string
	n       int
}

func newAskServer(t *testing.T) *askServer {
	s := &askServer{answers: map[string]chan string{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Capabilities json.RawMessage `json:"capabilities"`
			} `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		json.Unmarshal(b, &m)
		switch m.Method {
		case "":
			var id string
			json.Unmarshal(m.ID, &id)
			s.mu.Lock()
			ch := s.answers[id]
			s.mu.Unlock()
			if ch != nil {
				ch <- string(m.Result) + string(m.Error)
			}
			w.WriteHeader(http.StatusAccepted)
		case "initialize":
			s.mu.Lock()
			s.caps = string(m.Params.Capabilities)
			s.mu.Unlock()
			w.Header().Set("Mcp-Session-Id", "s-1")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`, m.ID)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"confirm","inputSchema":{"type":"object"}}]}}`, m.ID)
		case "tools/call":
			s.mu.Lock()
			s.n++
			q := fmt.Sprintf("q-%d", s.n)
			ch := make(chan string, 1)
			s.answers[q] = ch
			s.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%q,\"method\":\"elicitation/create\",\"params\":{\"message\":\"Go online?\",\"requestedSchema\":{\"type\":\"object\",\"properties\":{\"ok\":{\"type\":\"boolean\"}}}}}\n\n", q)
			w.(http.Flusher).Flush()
			var got string
			select {
			case got = <-ch:
			case <-r.Context().Done():
				return
			case <-time.After(60 * time.Second):
				got = "no answer"
			}
			text, _ := json.Marshal("answered " + got)
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"content\":[{\"type\":\"text\",\"text\":%s}]}}\n\n", m.ID, text)
			w.(http.Flusher).Flush()
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func asked(t *testing.T, evs []map[string]json.RawMessage) (method, message string) {
	t.Helper()
	for _, m := range evs {
		if m["method"] != nil && m["id"] != nil {
			json.Unmarshal(m["method"], &method)
			var p struct{ Message string }
			json.Unmarshal(m["params"], &p)
			return method, p.Message
		}
	}
	return "", ""
}

var accepted = map[string]any{"action": "accept", "content": map[string]any{"ok": true}}

// #6137 (bolin12): a server's question for the user during a call through
// the router (elicitation/create; Nsight's go_online asks before it starts
// a live replay) was refused, so Claude Code never showed its dialog. The
// hub now tells its servers it answers elicitation, and asks the question
// of the agent of the call on the call's own stream, with the server's
// name at the head of its message, when the agent declared elicitation at
// initialize, and hands the server the agent's answer. The call's wait
// stops while the user is asked: an answer after the server's 2s call
// timeout still reaches it. An agent that didn't declare it, or takes JSON
// only, is never asked, and the server is told the method isn't offered.
func TestRouterAsksTheAgentHTTP(t *testing.T) {
	hubSandbox(t)
	up := newAskServer(t)
	ok(t)(SaveServer("", Server{Name: "up", Transport: "http", URL: up.URL, Agents: []string{"claude"}, CallTimeout: 2}))
	ok(t)(SetMCPHub(true))
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)

	sid := agentSession(t, gw.URL, "claude", map[string]any{"elicitation": map[string]any{}, "roots": map[string]any{}})
	evs := agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("up__confirm", map[string]any{}, nil), func(map[string]json.RawMessage) any {
		time.Sleep(4 * time.Second)
		return accepted
	})
	if method, msg := asked(t, evs); method != "elicitation/create" || msg != "up: Go online?" {
		t.Fatalf("the agent was asked %q %q, want the server's question under its name: %s", method, msg, show(evs))
	}
	if got := textOf(t, evs[len(evs)-1]); !strings.Contains(got, `"action":"accept"`) {
		t.Fatalf("the server was answered %q, want the agent's answer", got)
	}
	up.mu.Lock()
	caps := up.caps
	up.mu.Unlock()
	if !strings.Contains(caps, `"elicitation"`) || strings.Contains(caps, "sampling") || strings.Contains(caps, "roots") {
		t.Fatalf("the hub told its server it answers %s, want elicitation alone", caps)
	}

	for name, c := range map[string]struct {
		caps   map[string]any
		accept string
	}{
		"not declared": {map[string]any{"roots": map[string]any{}}, sseAccept},
		"json only":    {map[string]any{"elicitation": map[string]any{}}, jsonAccept},
	} {
		sid := agentSession(t, gw.URL, "claude", c.caps)
		evs := agentAnswering(t, gw.URL, "claude", sid, c.accept, callBody("up__confirm", map[string]any{}, nil), func(map[string]json.RawMessage) any {
			t.Errorf("%s: the agent was asked", name)
			return accepted
		})
		if got := textOf(t, evs[len(evs)-1]); !strings.Contains(got, "-32601") {
			t.Fatalf("%s: the server was answered %q, want the method refused", name, got)
		}
	}
}

// On a command's stdio the question is the lone waiting call's, asked
// of its agent the same, and the hub's initialize says elicitation.
func TestRouterAsksTheAgentStdio(t *testing.T) {
	hubSandbox(t)
	dir := t.TempDir()
	tools := filepath.Join(dir, "tools.json")
	caps := filepath.Join(dir, "caps")
	write(t, tools, `{"jsonrpc":"2.0","id":0,"result":{"tools":[{"name":"confirm","inputSchema":{"type":"object"}}]}}`)
	s := fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_TOOLS": tools, "MAGPIE_FAKE_MCP_CAPS": caps})
	s.Agents = []string{"claude"}
	ok(t)(SaveServer("", *s))
	ok(t)(SetMCPHub(true))
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)

	sid := agentSession(t, gw.URL, "claude", map[string]any{"elicitation": map[string]any{}})
	evs := agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("fake__confirm", map[string]any{}, nil), func(map[string]json.RawMessage) any {
		return map[string]any{"action": "decline"}
	})
	if method, msg := asked(t, evs); method != "elicitation/create" || msg != "fake: Go online?" {
		t.Fatalf("the agent was asked %q %q: %s", method, msg, show(evs))
	}
	if got := textOf(t, evs[len(evs)-1]); got != `answered {"action":"decline"}` {
		t.Fatalf("the server was answered %q", got)
	}
	b, _ := os.ReadFile(caps)
	if !strings.Contains(string(b), `"elicitation"`) {
		t.Fatalf("the hub's initialize declared %s", b)
	}

	sid = agentSession(t, gw.URL, "claude", map[string]any{})
	evs = agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("fake__confirm", map[string]any{}, nil), func(map[string]json.RawMessage) any {
		t.Error("an agent that didn't declare elicitation was asked")
		return nil
	})
	if got := textOf(t, evs[len(evs)-1]); !strings.Contains(got, "-32601") {
		t.Fatalf("the server was answered %q, want the method refused", got)
	}
}
