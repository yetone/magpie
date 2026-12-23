package library

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/tooldefaults"
)

// The fakes here speak MCP 2026-07-28, which has no initialize, in the
// spec's own message shapes (docs/specification/2026-07-28: server/
// discover.mdx, basic/patterns/mrtr.mdx, basic/patterns/subscriptions.mdx,
// basic/transports/streamable-http.mdx). Each request has to carry the
// version and the client's capabilities in its _meta, or it is refused as
// such a server refuses it.

const modernV = "2026-07-28"

// ngfxRefusal is NVIDIA Nsight Graphics 2026.4's ngfx-mcp answer to
// initialize at any version (#6137): the -32022 of the versions with no
// initialize, naming the one it takes.
const ngfxRefusal = `{"jsonrpc":"2.0","id":%s,"error":{"code":-32022,"message":"This MCP requires protocol 2026-07-28 and server/discover; initialize is unsupported.","data":{"requested":%q,"supported":["2026-07-28"]}}}`

// modernMsg is a message to a fake of the versions with no initialize.
type modernMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Name            string                     `json:"name"`
		Arguments       json.RawMessage            `json:"arguments"`
		ProtocolVersion string                     `json:"protocolVersion"`
		InputResponses  map[string]json.RawMessage `json:"inputResponses"`
		RequestState    *string                    `json:"requestState"`
		Notifications   json.RawMessage            `json:"notifications"`
		Meta            map[string]json.RawMessage `json:"_meta"`
	} `json:"params"`
}

func (m modernMsg) version() string {
	var v string
	_ = json.Unmarshal(m.Params.Meta[metaProtocolVersion], &v)
	return v
}

func modernText(id json.RawMessage, text string) string {
	t, _ := json.Marshal(text)
	// with the serverInfo each result carries in its _meta, as
	// @modelcontextprotocol/server-everything 2.4.0 sends it
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":%s}],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"ngfx-mcp","version":"2026.4.0"}}}}`, id, t)
}

func modernErr(id json.RawMessage, code int, msg string, data any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg, "data": data}})
	return string(b)
}

// modernAnswer is a fake's answer to a request, and its HTTP status: tools
// are its tools/list; said is what a tool that says what it was called
// with adds. A notification, or an answer, has none.
func modernAnswer(m modernMsg, tools string, said string) (int, string) {
	if len(m.ID) == 0 || m.Method == "" {
		return 0, ""
	}
	if m.Method == "initialize" {
		return 400, fmt.Sprintf(ngfxRefusal, m.ID, m.Params.ProtocolVersion)
	}
	if v := m.version(); v != modernV {
		return 400, modernErr(m.ID, codeUnsupportedVersion, "Unsupported protocol version", map[string]any{"supported": []string{modernV}, "requested": v})
	}
	if len(m.Params.Meta[metaClientCapabilities]) == 0 {
		return 400, modernErr(m.ID, -32602, "Missing io.modelcontextprotocol/clientCapabilities", nil)
	}
	switch m.Method {
	case "server/discover":
		return 200, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"complete","supportedVersions":["2026-07-28"],"capabilities":{"tools":{"listChanged":true}},"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"ngfx-mcp","version":"2026.4.0"}},"instructions":"Captures and replays frames.","ttlMs":3600000,"cacheScope":"public"}}`, m.ID)
	case "tools/list":
		return 200, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"complete","tools":%s}}`, m.ID, tools)
	case "tools/call":
		switch m.Params.Name {
		case "confirm":
			// a question for the user, in the result (mrtr.mdx)
			if m.Params.InputResponses == nil {
				return 200, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"input_required","inputRequests":{"go_online":{"method":"elicitation/create","params":{"mode":"form","message":"Go online?","requestedSchema":{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}}}},"requestState":"st-1"}}`, m.ID)
			}
			state := "none"
			if m.Params.RequestState != nil {
				state = *m.Params.RequestState
			}
			return 200, modernText(m.ID, "answered "+string(m.Params.InputResponses["go_online"])+" state="+state)
		case "pages":
			// asks only to be asked again, with its state
			if m.Params.RequestState == nil {
				return 200, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"input_required","requestState":"page-2"}}`, m.ID)
			}
			return 200, modernText(m.ID, "pages "+*m.Params.RequestState)
		}
		return 200, modernText(m.ID, fmt.Sprintf("%s %s at %s%s", m.Params.Name, m.Params.Arguments, m.version(), said))
	}
	return 404, modernErr(m.ID, -32601, "Method not found", nil)
}

const modernStdioTools = `[{"name":"capture","inputSchema":{"type":"object","properties":{"frame":{"type":"integer"}}}},{"name":"confirm","inputSchema":{"type":"object"}},{"name":"pages","inputSchema":{"type":"object"}}]`

// fakeModernStdio is TestFakeMCPServer with MAGPIE_FAKE_MCP_STATELESS: a
// command of the versions with no initialize alone, on stdio. Each
// message's method and the version in its _meta go to
// MAGPIE_FAKE_MCP_ASKED, a line each.
func fakeModernStdio() {
	logf := os.Getenv("MAGPIE_FAKE_MCP_ASKED")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var m modernMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if logf != "" {
			f, _ := os.OpenFile(logf, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			line := m.Method
			if line == "" {
				line = "answer " + string(m.ID)
			}
			if m.Method == "initialize" {
				line += " " + m.Params.ProtocolVersion
			} else if v := m.version(); v != "" {
				line += " " + v
			}
			fmt.Fprintln(f, line)
			f.Close()
		}
		if m.Method == "subscriptions/listen" && len(m.ID) > 0 && m.version() == modernV {
			// acknowledged, and kept open (subscriptions.mdx)
			fmt.Printf(`{"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":%s},"notifications":%s}}`+"\n", m.ID, m.Params.Notifications)
			continue
		}
		if _, reply := modernAnswer(m, modernStdioTools, fmt.Sprintf(" pid=%d", os.Getpid())); reply != "" {
			fmt.Println(reply)
		}
	}
	os.Exit(0)
}

func resetEras(t *testing.T) {
	clear := func() {
		eras.Lock()
		eras.m = map[string]string{}
		eras.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

// askedLines are what a stdio fake was sent since the last call, and
// forgets them.
func askedLines(t *testing.T, f string) []string {
	t.Helper()
	b, _ := os.ReadFile(f)
	os.Remove(f)
	return strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(b)), " ", "_"))
}

// A command that speaks only MCP 2026-07-28 (LagunAPaTa on Discord:
// rackpad's server; #6137: NVIDIA Nsight Graphics 2026.4's ngfx-mcp)
// refuses initialize, and was "needs MCP 2026-07-28" in the Library and
// unusable through the router. magpie now turns to server/discover when
// initialize is refused, lists its tools with the version in each
// request's _meta, and remembers it: the next check asks server/discover
// first, with no initialize.
func TestServerOfStatelessVersion(t *testing.T) {
	hubSandbox(t)
	resetEras(t)
	askedF := filepath.Join(t.TempDir(), "asked")
	fake := fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_STATELESS": "1", "MAGPIE_FAKE_MCP_ASKED": askedF})
	fake.Agents = []string{"claude"}
	ok(t)(SaveServer("", *fake))

	got := CheckServer(context.Background(), fake)
	if got.State != "ok" || got.Tools != 3 || got.Stateless != modernV {
		t.Fatalf("given directly: got %+v, want ok with 3 tools at %s", got, modernV)
	}
	want := []string{"initialize_" + mcpProtocol, "server/discover_" + modernV, "tools/list_" + modernV}
	if l := askedLines(t, askedF); !slices.Equal(l, want) {
		t.Fatalf("the check sent %v, want %v", l, want)
	}
	got = CheckServer(context.Background(), fake)
	if got.State != "ok" || got.Tools != 3 {
		t.Fatalf("checked again: %+v", got)
	}
	if l := askedLines(t, askedF); !slices.Equal(l, want[1:]) {
		t.Fatalf("checked again, it was sent %v, want %v: no initialize", l, want[1:])
	}

	// Codex on magpie's proxy (mcp_run.go) is spoken for, so a server
	// given to Codex alone has nothing to warn of; one given to Claude
	// too still has
	runs.Lock()
	if runs.wired == nil {
		runs.wired = map[string]bool{}
	}
	wasWired := runs.wired["codex"]
	runs.wired["codex"] = true
	runs.Unlock()
	t.Cleanup(func() {
		runs.Lock()
		runs.wired["codex"] = wasWired
		runs.Unlock()
	})
	for _, c := range []struct {
		agents []string
		want   string
	}{{[]string{"codex"}, ""}, {[]string{"claude", "codex"}, modernV}} {
		s := *fake
		s.Agents = c.agents
		if got = CheckServer(context.Background(), &s); got.State != "ok" || got.Stateless != c.want {
			t.Fatalf("given to %v with Codex on magpie: got %+v, want ok, Stateless %q", c.agents, got, c.want)
		}
	}
	runs.Lock()
	runs.wired["codex"] = wasWired
	runs.Unlock()
	askedLines(t, askedF)

	// through the router: magpie speaks it for the agents, and the row
	// has nothing to warn of
	ok(t)(SetMCPHub(true))
	if got = CheckServer(context.Background(), fake); got.State != "ok" || got.Tools != 3 || got.Stateless != "" {
		t.Fatalf("through the router: got %+v, want ok and nothing to warn of", got)
	}
	askedLines(t, askedF)
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)
	sid := agentSession(t, gw.URL, "claude", map[string]any{"elicitation": map[string]any{}})
	none := func(map[string]json.RawMessage) any { t.Error("the agent was asked"); return nil }
	list := agentAnswering(t, gw.URL, "claude", sid, sseAccept, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"}, none)
	if s := show(list); !strings.Contains(s, "fake__capture") || !strings.Contains(s, "fake__confirm") {
		t.Fatalf("the router's tools: %s", s)
	}
	evs := agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("fake__capture", map[string]any{"frame": 7}, nil), none)
	if s := show(evs[len(evs)-1:]); strings.Contains(s, "resultType") || strings.Contains(s, "serverInfo") {
		t.Errorf("the agent of MCP 2025-06-18 was given the result as the server wrote it: %s", s)
	}
	if got := textOf(t, evs[len(evs)-1]); !strings.HasPrefix(got, `capture {"frame":7} at `+modernV) {
		t.Fatalf("the call through the router: %q", got)
	}
	// it asks the user, in its result; the agent is asked, and the call
	// asked again with the answer and its state
	evs = agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("fake__confirm", map[string]any{}, nil), func(map[string]json.RawMessage) any { return accepted })
	if method, msg := asked(t, evs); method != "elicitation/create" || msg != "fake: Go online?" {
		t.Fatalf("the agent was asked %q %q: %s", method, msg, show(evs))
	}
	if got := textOf(t, evs[len(evs)-1]); got != `answered {"action":"accept","content":{"ok":true}} state=st-1` {
		t.Fatalf("the server was answered %q", got)
	}
	evs = agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("fake__pages", map[string]any{}, nil), none)
	if got := textOf(t, evs[len(evs)-1]); got != "pages page-2" {
		t.Fatalf("a call asked again with its state alone: %q", got)
	}
	l := askedLines(t, askedF)
	for _, x := range l {
		if strings.HasPrefix(x, "initialize") || strings.HasPrefix(x, "notifications/initialized") || strings.HasPrefix(x, "answer") {
			t.Fatalf("the router sent it %v", l)
		}
		if !strings.HasSuffix(x, "_"+modernV) {
			t.Fatalf("a request with no version in its _meta: %v", l)
		}
	}
	if !slices.Contains(l, "subscriptions/listen_"+modernV) {
		t.Fatalf("the router didn't listen for its tools changing: %v", l)
	}
}

// One that speaks only a stateless version magpie doesn't speak yet is
// still told as one, through the router and given directly.
func TestServerOfNewerStatelessVersion(t *testing.T) {
	hubSandbox(t)
	resetEras(t)
	var asks []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m modernMsg
		json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		asks = append(asks, m.Method)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, modernErr(m.ID, codeUnsupportedVersion, "Unsupported protocol version", map[string]any{"supported": []string{"2027-03-01"}, "requested": m.version()}))
	}))
	defer srv.Close()
	web := &Server{Name: "next", Transport: "http", URL: srv.URL, Agents: []string{"claude"}}
	ok(t)(SaveServer("", *web))
	if got := CheckServer(context.Background(), web); got.Why != "version-direct" || got.Detail != "2027-03-01" {
		t.Fatalf("given directly: got %+v, want version-direct 2027-03-01", got)
	}
	ok(t)(SetMCPHub(true))
	if got := CheckServer(context.Background(), web); got.Why != "version" || got.Detail != "2027-03-01" {
		t.Fatalf("through the router: got %+v, want version 2027-03-01", got)
	}
	_, err := dialHub(context.Background(), web, nil)
	if err == nil || !strings.Contains(err.Error(), "only MCP 2027-03-01") || !strings.Contains(err.Error(), "router <name> direct") {
		t.Fatalf("the router's dial: %v, want it to say the version and how to keep it direct", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(asks, "server/discover") || slices.Contains(asks, "tools/list") {
		t.Fatalf("it was asked %v, want server/discover and nothing past it", asks)
	}
}

// modernWeb is a streamable HTTP server of the versions with no
// initialize. It refuses a request whose headers aren't its body's
// (streamable-http.mdx, "Server Validation"), has no session and no GET
// stream, and takes "query"'s region and greeting as headers too. "bad"
// has an x-mcp-header under items, which makes it invalid: a client must
// leave it out. "late" takes Late as a header only once lateHeader is
// set, so a client that listed the tools before is refused for the
// header, and lists them again.
type modernWeb struct {
	*httptest.Server
	mu      sync.Mutex
	methods []string
	headers []http.Header
	// lateHeader: late's region goes in a header from now on, which a
	// client that listed the tools before doesn't know
	lateHeader bool
}

func newModernWeb(t *testing.T) *modernWeb {
	s := &modernWeb{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.headers = append(s.headers, r.Header.Clone())
		s.mu.Unlock()
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m modernMsg
		json.Unmarshal(b, &m)
		s.mu.Lock()
		s.methods = append(s.methods, m.Method)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		refuse := func(why string) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, modernErr(m.ID, codeHeaderMismatch, why, nil))
		}
		decode := func(v string) string {
			if inner, ok := strings.CutPrefix(v, "=?base64?"); ok && strings.HasSuffix(inner, "?=") {
				d, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(inner, "?="))
				if err != nil {
					return "!bad base64"
				}
				return string(d)
			}
			return v
		}
		if m.Method != "initialize" && len(m.ID) > 0 {
			switch {
			case r.Header.Get("Mcp-Session-Id") != "":
				refuse("Mcp-Session-Id on a server with no sessions")
				return
			case r.Header.Get("MCP-Protocol-Version") != m.version():
				refuse("MCP-Protocol-Version header " + r.Header.Get("MCP-Protocol-Version") + " isn't the body's " + m.version())
				return
			case r.Header.Get("Mcp-Method") != m.Method:
				refuse("Mcp-Method header " + r.Header.Get("Mcp-Method") + " isn't " + m.Method)
				return
			case m.Method == "tools/call" && decode(r.Header.Get("Mcp-Name")) != m.Params.Name:
				refuse("Mcp-Name header " + r.Header.Get("Mcp-Name") + " isn't " + m.Params.Name)
				return
			}
		}
		said := ""
		if m.Method == "tools/call" {
			var a struct {
				Region *string `json:"region"`
				Opts   struct {
					Greeting *string `json:"greeting"`
				} `json:"opts"`
				Late *bool `json:"late"`
			}
			json.Unmarshal(m.Params.Arguments, &a)
			check := func(name string, want *string) bool {
				got, ok := r.Header["Mcp-Param-"+name]
				if want == nil {
					return !ok
				}
				return ok && len(got) == 1 && decode(got[0]) == *want
			}
			switch m.Params.Name {
			case "query":
				if !check("Region", a.Region) || !check("Greeting", a.Opts.Greeting) {
					refuse("Mcp-Param-* headers aren't the arguments'")
					return
				}
				said = fmt.Sprintf(" region=%s greeting=%s", r.Header.Get("Mcp-Param-Region"), r.Header.Get("Mcp-Param-Greeting"))
			case "late":
				if r.Header.Get("Mcp-Param-Late") != "true" {
					refuse("Mcp-Param-Late is missing")
					return
				}
			}
		}
		tools := `[{"name":"query","inputSchema":{"type":"object","properties":{"region":{"type":"string","x-mcp-header":"Region"},"opts":{"type":"object","properties":{"greeting":{"type":["string","null"],"x-mcp-header":"Greeting"}}},"sql":{"type":"string"}}}},` +
			`{"name":"bad","inputSchema":{"type":"object","properties":{"rows":{"type":"array","items":{"type":"string","x-mcp-header":"Row"}}}}},` +
			`{"name":"confirm","inputSchema":{"type":"object"}},`
		if m.Method == "tools/list" {
			s.mu.Lock()
			late := s.lateHeader
			s.mu.Unlock()
			if !late {
				tools += `{"name":"late","inputSchema":{"type":"object","properties":{"late":{"type":"boolean"}}}}]`
			} else {
				tools += `{"name":"late","inputSchema":{"type":"object","properties":{"late":{"type":"boolean","x-mcp-header":"Late"}}}}]`
			}
		}
		code, reply := modernAnswer(m, tools, said)
		if reply == "" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(code)
		fmt.Fprint(w, reply)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *modernWeb) sent() ([]string, []http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, h := s.methods, s.headers
	s.methods, s.headers = nil, nil
	return m, h
}

// The same server on streamable HTTP: initialize is refused with a 400,
// magpie asks server/discover, and every request after says its version,
// method and name in headers as its body does, with no session. A tool
// whose x-mcp-header is invalid is left out; the others' arguments go as
// headers too, a value that isn't plain ASCII in the Base64 sentinel.
func TestServerOfStatelessVersionHTTP(t *testing.T) {
	hubSandbox(t)
	resetEras(t)
	up := newModernWeb(t)
	web := &Server{Name: "web", Transport: "http", URL: up.URL, Agents: []string{"claude"}}
	ok(t)(SaveServer("", *web))
	got := CheckServer(context.Background(), web)
	if got.State != "ok" || got.Tools != 3 || got.Stateless != modernV {
		t.Fatalf("got %+v, want ok with 3 tools (bad left out) at %s", got, modernV)
	}
	methods, headers := up.sent()
	if want := []string{"initialize", "server/discover", "tools/list"}; !slices.Equal(methods, want) {
		t.Fatalf("the check sent %v, want %v", methods, want)
	}
	for i, h := range headers[1:] {
		if h.Get("MCP-Protocol-Version") != modernV || h.Get("Mcp-Method") != methods[i+1] || h.Get("Mcp-Session-Id") != "" {
			t.Fatalf("%s's headers: %v", methods[i+1], h)
		}
	}
	// checked again: server/discover first
	CheckServer(context.Background(), web)
	if methods, _ = up.sent(); len(methods) == 0 || methods[0] != "server/discover" || slices.Contains(methods, "initialize") {
		t.Fatalf("checked again, it was sent %v", methods)
	}

	ok(t)(SetMCPHub(true))
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)
	sid := agentSession(t, gw.URL, "claude", map[string]any{"elicitation": map[string]any{}})
	none := func(map[string]json.RawMessage) any { t.Error("the agent was asked"); return nil }
	list := agentAnswering(t, gw.URL, "claude", sid, sseAccept, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"}, none)
	if s := show(list); !strings.Contains(s, "web__query") || strings.Contains(s, "web__bad") {
		t.Fatalf("the router's tools, bad left out: %s", s)
	}
	evs := agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("web__query", map[string]any{"region": "us-west1", "opts": map[string]any{"greeting": "Hello, 世界"}, "sql": "select 1"}, nil), none)
	// streamable-http.mdx's own examples
	if got := textOf(t, evs[len(evs)-1]); !strings.HasSuffix(got, "region=us-west1 greeting==?base64?SGVsbG8sIOS4lueVjA==?=") {
		t.Fatalf("the call with headers: %q", got)
	}
	// late takes Late as a header now, which magpie didn't know: refused,
	// the tools listed again, the call asked again with it
	up.mu.Lock()
	up.lateHeader = true
	up.mu.Unlock()
	up.sent()
	evs = agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("web__late", map[string]any{"late": true}, nil), none)
	if got := textOf(t, evs[len(evs)-1]); !strings.HasPrefix(got, `late {"late":true} at `+modernV) {
		t.Fatalf("the call after its header changed: %q", got)
	}
	if methods, _ := up.sent(); !slices.Equal(methods, []string{"tools/call", "tools/list", "tools/call"}) {
		t.Fatalf("after its header changed, the server was sent %v, want the call, a list and the call again", methods)
	}
	evs = agentAnswering(t, gw.URL, "claude", sid, sseAccept, callBody("web__confirm", map[string]any{}, nil), func(map[string]json.RawMessage) any { return accepted })
	if method, msg := asked(t, evs); method != "elicitation/create" || msg != "web: Go online?" {
		t.Fatalf("the agent was asked %q %q: %s", method, msg, show(evs))
	}
	if got := textOf(t, evs[len(evs)-1]); got != `answered {"action":"accept","content":{"ok":true}} state=st-1` {
		t.Fatalf("the server was answered %q", got)
	}
	methods, headers = up.sent()
	if slices.Contains(methods, "initialize") {
		t.Fatalf("the router sent initialize to a server known to have none: %v", methods)
	}
	for i, h := range headers {
		if h.Get("Mcp-Session-Id") != "" || (methods[i] != "" && h.Get("MCP-Protocol-Version") != modernV) {
			t.Fatalf("%s's headers: %v", methods[i], h)
		}
	}
}

// Codex on magpie: magpie runs the command for it (ServeRun) and speaks
// MCP 2026-07-28 to it for Codex, which initializes as it always does.
// What the server asks for in a result is asked of Codex on the call's
// stream, and the call asked again with Codex's answer.
func TestRunServerOfStatelessVersion(t *testing.T) {
	sandbox(t)
	resetEras(t)
	asked := filepath.Join(t.TempDir(), "asked")
	fake := fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_STATELESS": "1", "MAGPIE_FAKE_MCP_ASKED": asked})
	resetRuns(t)
	runGiven(map[string]runSpec{"fake": {Command: fake.Command, Args: fake.Args, Env: fake.Env}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeRun(w, r, strings.TrimPrefix(r.URL.Path, RunPath))
	}))
	t.Cleanup(srv.Close)

	r, sid := call(t, srv, "", `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"elicitation":{}},"clientInfo":{"name":"codex-mcp-client","version":"0.130.0"}}}`)
	if sid == "" || !strings.Contains(r, `"protocolVersion":"2025-06-18"`) || !strings.Contains(r, `"ngfx-mcp"`) || !strings.Contains(r, `"id":0`) {
		t.Fatalf("initialize: %s (session %q)", r, sid)
	}
	call(t, srv, sid, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if got, _ := call(t, srv, sid, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); !strings.Contains(got, `"capture"`) || !strings.Contains(got, `"id":1`) {
		t.Fatalf("tools/list: %s", got)
	}
	if got, _ := call(t, srv, sid, `{"jsonrpc":"2.0","id":2,"method":"logging/setLevel","params":{"level":"info"}}`); !strings.Contains(got, `"result":{}`) {
		t.Fatalf("logging/setLevel: %s", got)
	}
	got, _ := call(t, srv, sid, `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"capture","arguments":{"frame":3}}}`)
	if strings.Contains(got, "resultType") || strings.Contains(got, "serverInfo") {
		t.Errorf("Codex was given the result as the server wrote it: %s", got)
	}
	if !strings.Contains(got, `"id":9`) || !strings.Contains(got, `capture {\"frame\":3} at `+modernV) {
		t.Fatalf("tools/call: %s", got)
	}
	if got, _ = call(t, srv, sid, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"pages","arguments":{}}}`); !strings.Contains(got, `"id":10`) || !strings.Contains(got, "pages page-2") {
		t.Fatalf("a call asked again with its state alone: %s", got)
	}

	// confirm: asked of Codex on the call's stream, answered as Codex
	// answers a server's request
	req, _ := http.NewRequest("POST", srv.URL+RunPath+"fake", strings.NewReader(`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"confirm","arguments":{}}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Session-Id", sid)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	next := func() string {
		for {
			l, err := rd.ReadString('\n')
			if err != nil {
				t.Fatalf("stream: %v", err)
			}
			if d, ok := strings.CutPrefix(strings.TrimSpace(l), "data: "); ok {
				return d
			}
		}
	}
	var q struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Message string `json:"message"`
		} `json:"params"`
	}
	d := next()
	if json.Unmarshal([]byte(d), &q); q.Method != "elicitation/create" || q.Params.Message != "Go online?" || len(q.ID) == 0 {
		t.Fatalf("Codex was asked %s, want the server's question", d)
	}
	call(t, srv, sid, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"action":"accept","content":{"ok":false}}}`, q.ID))
	if last := next(); !strings.Contains(last, `"id":11`) || !strings.Contains(last, `answered {\"action\":\"accept\",\"content\":{\"ok\":false}} state=st-1`) {
		t.Fatalf("confirm: %s", last)
	}

	b, _ := os.ReadFile(asked)
	l := strings.Split(strings.TrimSpace(string(b)), "\n")
	if l[0] != "initialize "+"2025-06-18" || l[1] != "server/discover "+modernV {
		t.Fatalf("the server was opened with %v", l)
	}
	for _, x := range l[2:] {
		if !strings.HasSuffix(x, " "+modernV) {
			t.Fatalf("it was sent %q, with no version, in %v", x, l)
		}
	}
	if !slices.Contains(l, "subscriptions/listen "+modernV) {
		t.Fatalf("magpie didn't listen for its tools changing: %v", l)
	}
}

// A server of the versions before 2026-07-28 that refuses initialize is
// told as before, asked server/discover once over HTTP (it answers 404),
// and not taken for one with no initialize.
func TestOldServerRefusingInitialize(t *testing.T) {
	sandbox(t)
	resetEras(t)
	var methods []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m modernMsg
		json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		methods = append(methods, m.Method)
		mu.Unlock()
		if m.Method == "initialize" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32000,"message":"Bad Request: Server not initialized"}}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	got := CheckServer(context.Background(), &Server{Name: "old", Transport: "http", URL: srv.URL})
	if got.State != "error" || got.Why != "http" || got.Code != 400 {
		t.Fatalf("got %+v, want its HTTP 400 as before", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"initialize", "server/discover"}; !slices.Equal(methods, want) {
		t.Fatalf("it was sent %v, want %v", methods, want)
	}
	if eraOf("http "+srv.URL) != "" {
		t.Fatal("it was remembered as a server with no initialize")
	}
}

func TestHeaderValue(t *testing.T) {
	// streamable-http.mdx, "Value Encoding"'s table
	for in, want := range map[string]string{
		"us-west1":           "us-west1",
		"Hello, 世界":          "=?base64?SGVsbG8sIOS4lueVjA==?=",
		" padded ":           "=?base64?IHBhZGRlZCA=?=",
		"line1\nline2":       "=?base64?bGluZTEKbGluZTI=?=",
		"=?base64?literal?=": "=?base64?PT9iYXNlNjQ/bGl0ZXJhbD89?=",
		"":                   "",
		"tab\tinside":        "=?base64?dGFiCWluc2lkZQ==?=",
		"select * from t;--": "select * from t;--",
	} {
		if got := tooldefaults.HeaderText(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	for args, want := range map[string]string{
		`{"n":42}`:               "42",
		`{"n":-7}`:               "-7",
		`{"n":true}`:             "true",
		`{"n":false}`:            "false",
		`{"n":9007199254740992}`: "",
		`{"n":1.5}`:              "",
		`{"n":null}`:             "",
		`{"n":[1]}`:              "",
		`{}`:                     "",
	} {
		got, _ := argHeader(json.RawMessage(args), []string{"n"})
		if got != want {
			t.Errorf("%s: got %q, want %q", args, got, want)
		}
	}
}

func TestHeaderParamsOf(t *testing.T) {
	for schema, want := range map[string]string{
		// streamable-http.mdx's example tool
		`{"type":"object","properties":{"region":{"type":"string","description":"The region to execute the query in","x-mcp-header":"Region"},"query":{"type":"string"}},"required":["region","query"]}`: "Region:region",
		`{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"integer","x-mcp-header":"B"}}}}}`:                                                                                "B:a.b",
		`{"type":"object","properties":{"a":{"type":"string"}}}`: "",
	} {
		ps, err := headerParamsOf(json.RawMessage(schema))
		if err != nil {
			t.Errorf("%s: %v", schema, err)
			continue
		}
		var got []string
		for _, p := range ps {
			got = append(got, p.name+":"+strings.Join(p.path, "."))
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: got %v, want %s", schema, got, want)
		}
	}
	for _, schema := range []string{
		`{"type":"object","properties":{"n":{"type":"number","x-mcp-header":"N"}}}`,
		`{"type":"object","properties":{"n":{"type":"object","x-mcp-header":"N"}}}`,
		`{"type":"object","properties":{"n":{"type":"string","x-mcp-header":""}}}`,
		`{"type":"object","properties":{"n":{"type":"string","x-mcp-header":"Has Space"}}}`,
		`{"type":"object","properties":{"n":{"type":"string","x-mcp-header":"Line\r\nX"}}}`,
		`{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"Dup"},"b":{"type":"string","x-mcp-header":"dup"}}}`,
		`{"type":"object","properties":{"rows":{"type":"array","items":{"type":"string","x-mcp-header":"Row"}}}}`,
		`{"type":"object","properties":{"a":{"oneOf":[{"type":"string","x-mcp-header":"A"}]}}}`,
		`{"type":"object","$defs":{"r":{"type":"string","x-mcp-header":"R"}},"properties":{"a":{"$ref":"#/$defs/r"}}}`,
		`{"type":"object","if":{"properties":{"a":{"type":"string","x-mcp-header":"A"}}}}`,
		`{"type":"object","patternProperties":{"^x":{"type":"string","x-mcp-header":"X"}}}`,
		`{"type":"string","x-mcp-header":"Root"}`,
	} {
		if _, err := headerParamsOf(json.RawMessage(schema)); err == nil {
			t.Errorf("%s: taken, want refused", schema)
		}
	}
}

// A complete result goes to a client of the versions with initialize
// without what only the versions after have; the rest stays as written.
func TestAsBefore(t *testing.T) {
	for in, want := range map[string]string{
		`{"content":[],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"x"}}}`:       `{"content":[]}`,
		`{"content":[],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"x"},"k":1}}`: `{"_meta":{"k":1},"content":[]}`,
		`{"content":[{"type":"text","text":"resultType"}],"isError":true}`:                                         `{"content":[{"type":"text","text":"resultType"}],"isError":true}`,
		`{"content":[{"type":"text","text":"a"}]}`:                                                                 `{"content":[{"type":"text","text":"a"}]}`,
	} {
		if got := string(asBefore(json.RawMessage(in))); got != want {
			t.Errorf("asBefore(%s) = %s, want %s", in, got, want)
		}
	}
}
