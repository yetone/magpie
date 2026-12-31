package library

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redirect"
	"github.com/yetone/magpie/internal/tooldefaults"
	"github.com/yetone/magpie/internal/wslrun"
)

// The Library page says of each server whether it works, found the only
// way that tells: by connecting to it as an agent would. A command is
// started, asked to initialize and to list its tools, and ended; a URL is
// asked the same over HTTP. Nothing is written anywhere: the check only
// reads the library, and what it found is kept in memory for the session.

// ServerHealth is what a check of one server found.
type ServerHealth struct {
	// State is ok (it answered, with Tools tools), auth (it asks for a
	// sign-in or a key) or error (Why says what went wrong)
	State string `json:"state"`
	Tools int    `json:"tools"`
	// ToolList is each tool's name and what it says it does, as tools/list
	// gave them, for the page to list (nf1qaz2w on Discord); at most
	// maxToolList, while Tools counts every one
	ToolList []Tool `json:"toolList,omitempty"`
	// Why is the kind of error, for the page to put in its own words:
	// notfound, start, exited, timeout, http, refused, unreachable,
	// protocol, home (exits in home, works in a project: Project),
	// novar (a ${NAME} magpie's environment hasn't: Detail names
	// them), wsldown (a command only agents in WSL start, whose distros,
	// Detail, aren't running: it wasn't checked), nobrowser (it listed its
	// Tools, and starts a Chrome the container it runs in hasn't: Detail
	// is its option for one it can reach, mcp_browser.go), version (it
	// takes only MCP versions with no initialize, statelessFrom: Detail
	// lists them; version-direct: the same, for a server no agent is
	// given through magpie, throughMagpie); with State auth, own: a
	// server that asked magpie's check for a sign-in while each agent
	// given it connects to it and signs in itself (ownSignIn), so the
	// refusal says nothing of the agents: those magpie found signed in
	// are AgentSignIn, and the rest it can't see
	Why    string `json:"why,omitempty"`
	Code   int    `json:"code,omitempty"`   // the exit code, or the HTTP status
	Detail string `json:"detail,omitempty"` // the last line it wrote to stderr, or the error's text
	// OAuth is a refusal that named a sign-in (WWW-Authenticate), which
	// magpie can do itself for a streamable HTTP server
	OAuth bool `json:"oauth,omitempty"`
	// SignIn is magpie's sign-in to a streamable HTTP server as the check
	// left it: one whose renewed token the server refused has run out
	// since, and the page's tag says so (新v学员 on Discord)
	SignIn *mcpauth.Status `json:"signIn,omitempty"`
	// AgentSignIn are the agents signed in to a server that refused
	// magpie's check on their own (Claude Code's /mcp, mcp_agent_signin.go),
	// by id: they use it, though the check, without their tokens, was asked
	// to sign in (CyberCaius on Discord)
	AgentSignIn []string `json:"agentSignIn,omitempty"`
	// CanLook is a Why own server whose agents' sign-ins a click can look
	// for in the keychain too (CheckServersLooking), and Looked a check
	// that did
	CanLook bool `json:"canLook,omitempty"`
	Looked  bool `json:"looked,omitempty"`
	// Step is what a server that timed out was asked and didn't answer
	// (initialize, notifications/initialized, tools/list, or connect: an
	// SSE server's stream), and Waited how long it was waited for, in ms
	Step   string `json:"step,omitempty"`
	Waited int64  `json:"waited,omitempty"`
	// Checked are where a command was started, in order, for one that agents
	// in WSL have (mcp_check_wsl.go): "" for this machine, a distro's name
	// for its agents there. A failure is the last one's; none for a
	// command only this machine's agents start.
	Checked []string `json:"checked,omitempty"`
	// Project is a command that exited in home and listed its tools in a
	// project folder, where the agents given it directly start it
	// (inProject); Detail is what it said in home. Why "home" is that
	// command run by magpie for its agents, in home (inHome).
	Project bool `json:"project,omitempty"`
	// Stateless is the MCP version with no initialize a server was opened
	// at, with server/discover (mcp_modern.go), when an agent given it
	// connects to it with its own client, which may not speak that
	// version (allThroughMagpie).
	Stateless string `json:"stateless,omitempty"`
	At        int64  `json:"at"` // when it was checked, unix ms
}

// Each step of a check (initialize, notifications/initialized, tools/list)
// has a budget of its own, not one for the whole check: a remote server
// that is slow but healthy took 0.6-12s to initialize and 38-53s to list
// its tools (#1467, xiaozhu1337), which a 15s budget for all of it always
// called "no answer". A command gets less: it runs on this machine, though
// npx fetching a package the first time can take a while.
var (
	stdioStep  = 30 * time.Second
	remoteStep = 60 * time.Second
)

// checkAtOnce is how many servers are checked together, each a process or
// a few requests.
const checkAtOnce = 4

const mcpProtocol = "2025-06-18"

// checkClient sends the requests to the servers with an address, the
// hub's too. One that carries the user's own headers, or magpie's token, is
// followed through a redirect at the server's own origin alone.
var checkClient = &http.Client{Transport: checkTransport(), CheckRedirect: redirect.Unless(ownHeaders)}

// ownHeaders says whether a request to a server holds more than what the
// protocol has every client send: a key, whatever its header's name.
func ownHeaders(h http.Header) bool {
	for k := range h {
		switch k = http.CanonicalHeaderKey(k); k {
		case "Accept", "Content-Type", "User-Agent",
			"Mcp-Session-Id", "Mcp-Protocol-Version", "Mcp-Method", "Mcp-Name":
		default:
			if !strings.HasPrefix(k, "Mcp-Param-") {
				return true
			}
		}
	}
	return false
}

// errEndpoint is an SSE server's stream naming another origin to post to.
var errEndpoint = errors.New("its event stream names another server to post to")

// sseEndpoint is where the event stream res of the server at at says to
// post to: at the server's own origin, or the one its stream was
// redirected to, as the MCP SDKs have it. The user's headers go there with
// each call, and so do the calls' arguments.
func sseEndpoint(at string, res *http.Response, said string) (*url.URL, error) {
	base, err := url.Parse(at)
	if err != nil {
		return nil, err
	}
	to, err := base.Parse(strings.TrimSpace(said))
	if err != nil {
		return nil, err
	}
	redirect.Secure(base, to)
	if redirect.SameOrigin(base.Scheme, base.Host, to.Scheme, to.Host) {
		return to, nil
	}
	if r := res.Request; r != nil && r.URL != nil {
		redirect.Secure(r.URL, to)
		if redirect.SameOrigin(r.URL.Scheme, r.URL.Host, to.Scheme, to.Host) {
			return to, nil
		}
	}
	return nil, fmt.Errorf("%w (%s://%s)", errEndpoint, to.Scheme, to.Host)
}

func checkTransport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = netproxy.Func
	return viaRemoteMagpie{netproxy.Dispatch(t)}
}

// viaRemoteMagpie sends a request to a Remote magpie's MCP router through
// that provider's own transport (provider.Via): its proxy, its client
// certificate and the server certificate it trusts, as its model calls go.
// Only the router's path is looked up, so no other server's request reads
// providers.json.
type viaRemoteMagpie struct{ next http.RoundTripper }

func (t viaRemoteMagpie) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), gateway.HubMCPAll) {
		r = r.WithContext(provider.ViaRemoteMagpieAt(r.Context(), r.URL))
	}
	return t.next.RoundTrip(r)
}

// checked is the last check of each server, by name, with what the
// server was then: an edited server, or one signed in to since, is checked
// again.
var checked = struct {
	sync.Mutex
	m map[string]checkedServer
}{m: map[string]checkedServer{}}

type checkedServer struct {
	key string
	h   ServerHealth
	// fails is how many checks in a row found it not working, as it is now
	fails int
}

// A check that found a server not working is kept only a while: a local
// server another app starts after magpie (李飞 on Discord: a login item's
// HTTP server, up three minutes after magpie) was "connection refused"
// until magpie restarted, while every call through the router worked. It
// is checked again once failRetry has passed, twice that after a second
// failure, and so on up to failRetryMax; at once when the router
// connected to it since (backend.start), or it was saved or turned on
// (SaveServer, ServerOn): forgetFailed.
var (
	failRetry    = 15 * time.Second
	failRetryMax = 5 * time.Minute
)

// due is a failed check whose wait is over.
func (c checkedServer) due(now time.Time) bool {
	if c.h.State != "error" {
		return false
	}
	wait := failRetryMax
	if c.fails >= 1 && c.fails <= 8 {
		wait = min(failRetry<<(c.fails-1), failRetryMax)
	}
	return now.Sub(time.UnixMilli(c.h.At)) >= wait
}

// forgetFailed drops a failed check of the server called name, for the
// next to connect to it again; a working one's is kept.
func forgetFailed(name string) {
	checked.Lock()
	if c, ok := checked.m[name]; ok && c.h.State == "error" {
		delete(checked.m, name)
	}
	checked.Unlock()
}

func healthKey(s *Server, own ownSignIns) string {
	c := *s
	c.Name, c.Agents, c.ShownTools, c.ToolDefaults = "", nil, nil, nil
	b, _ := json.Marshal(c)
	st := mcpauth.StatusOf(s.Name, s.URL)
	// and where a command is started, which its agents decide, and the
	// router for those it gives it to (checkSides: on and off, kept direct)
	// and whether magpie runs it in home (inProject)
	var sides []string
	if s.Transport == "stdio" {
		sides = checkSides(s)
		if inHome(s) {
			sides = append(sides, "hub")
		}
	}
	// and the agents signed in to it themselves: one signed in since
	// isn't left as "needs sign-in"
	// and the renewal wait: checked again once it is over
	return fmt.Sprintf("%s|%v|%v|%d|%d|%v|%q|%q", b, st.SignedIn, st.Dead, st.At, st.RetryAt, st.RetryUnavailable, sides, own.of(s))
}

// CheckServers checks the library's servers called names (every one when
// there are none). One checked already this session, as it is now, isn't
// started again unless fresh, or it failed and its wait is over (due).
func CheckServers(ctx context.Context, names []string, fresh bool) (map[string]ServerHealth, error) {
	return checkServers(ctx, names, fresh, false)
}

// CheckServersLooking checks the servers called names again, with the
// agents' sign-ins this computer's keychain holds read too: on the user's
// click alone, since reading Claude Code's item can ask them first.
func CheckServersLooking(ctx context.Context, names []string) (map[string]ServerHealth, error) {
	return checkServers(ctx, names, true, true)
}

func checkServers(ctx context.Context, names []string, fresh, look bool) (map[string]ServerHealth, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	var list []*Server
	if len(names) == 0 {
		list = l.MCP
	} else {
		for _, n := range names {
			if s := l.server(n); s != nil {
				list = append(list, s)
			}
		}
	}
	if look {
		readKeychains(ctx, list)
	}
	own := readOwnSignIns()
	lookedAt := own.lookedAt(list)
	out := map[string]ServerHealth{}
	var outMu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, checkAtOnce)
	for _, s := range list {
		key := healthKey(s, own)
		checked.Lock()
		c, ok := checked.m[s.Name]
		checked.Unlock()
		if ok && c.key == key && !fresh && !c.due(time.Now()) {
			outMu.Lock()
			out[s.Name] = c.h
			outMu.Unlock()
			continue
		}
		wg.Add(1)
		go func(s *Server) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			h := checkServer(ctx, s, own)
			// the agents connect to it themselves, each with its own
			// sign-in: magpie's refused check isn't theirs
			// (qingnianxiaozhe on X: Figma kept direct, signed in to in
			// Claude Code, Codex and agy, said "needs sign-in")
			if h.State == "auth" && h.OAuth && ownSignIn(s) {
				h.Why, h.CanLook, h.Looked = "own", keychainHere, lookedAt[s.Name]
			}
			// as the server is now: a sign-in the check found run out
			// isn't one to check it again for
			key := healthKey(s, own)
			// a check cut short by the page going away isn't one, and a
			// server that didn't answer in time is asked again next time:
			// a slow server may answer then (#1467)
			if ctx.Err() == nil {
				checked.Lock()
				if h.Why == "timeout" {
					// nor is an answer from before kept in its place
					delete(checked.m, s.Name)
				} else {
					fails := 0
					if h.State == "error" {
						fails = 1
						if was, ok := checked.m[s.Name]; ok && was.key == key && was.h.State == "error" {
							fails = was.fails + 1
						}
					}
					checked.m[s.Name] = checkedServer{key, h, fails}
				}
				checked.Unlock()
				if h.State == "ok" {
					relayForget(s.Name)
				}
			}
			outMu.Lock()
			out[s.Name] = h
			outMu.Unlock()
		}(s)
	}
	wg.Wait()
	return out, nil
}

// CheckServer connects to one server and asks it for its tools.
func CheckServer(ctx context.Context, s *Server) ServerHealth {
	return checkServer(ctx, s, nil)
}

// checkServer is CheckServer with the agents' own sign-ins read already,
// once for every server checked together; nil reads them when a server
// asks for a sign-in.
func checkServer(ctx context.Context, s *Server, own ownSignIns) ServerHealth {
	each := remoteStep
	if s.Transport == "stdio" {
		each = stdioStep
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	st := &checkSteps{step: "initialize", each: each, timer: time.AfterFunc(each, cancel)}
	defer st.timer.Stop()
	ctx = context.WithValue(ctx, stepsKey{}, st)
	var h ServerHealth
	switch s.Transport {
	case "stdio":
		h = checkStdio(ctx, s)
	case "sse":
		h = checkSSE(ctx, s)
	default:
		h = checkHTTP(ctx, s)
	}
	if h.State == "ok" && s.Transport == "stdio" {
		// it lists its tools, and every one fails for want of a Chrome
		if opt := noBrowser(s); opt != "" {
			h.State, h.Why, h.Detail = "error", "nobrowser", opt
		}
	}
	// one of the stateless versions only (#6137) that no agent is given
	// through magpie: each connects to it with its own client, which
	// magpie's check can't stand for
	if h.Why == "version" && !throughMagpie(s) {
		h.Why = "version-direct"
	}
	// one magpie opened at a stateless version: its router and its run
	// proxy speak it for the agents given it through magpie; the others'
	// own clients may not
	if h.Stateless != "" && allThroughMagpie(s) {
		h.Stateless = ""
	}
	h.At = time.Now().UnixMilli()
	if s.Transport == "http" {
		// only a server magpie is signed in to has one to report
		if st := mcpauth.StatusOf(s.Name, s.URL); st.SignedIn || st.Dead {
			h.SignIn = &st
		}
	}
	if h.State == "auth" && s.Transport != "stdio" {
		if own == nil {
			own = readOwnSignIns()
		}
		h.AgentSignIn = own.of(s)
	}
	return h
}

// detailMost is how much of what went wrong is kept and shown: it may be
// the server's own words, and those as long as a message.
const detailMost = 4 << 10

func failed(why, detail string) ServerHealth {
	if len(detail) > detailMost {
		detail = strings.ToValidUTF8(detail[:detailMost], "") + "…"
	}
	return ServerHealth{State: "error", Why: why, Detail: detail}
}

// checkSteps is the step a check is at, and the timer that ends the check
// when the step takes longer than each.
type checkSteps struct {
	mu    sync.Mutex
	step  string
	each  time.Duration
	timer *time.Timer
}

type stepsKey struct{}

// stepTo starts the check's next step, with a budget of its own.
func stepTo(ctx context.Context, step string) {
	st, _ := ctx.Value(stepsKey{}).(*checkSteps)
	if st == nil || ctx.Err() != nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.step = step
	st.timer.Reset(st.each)
}

// timedOut is a server that didn't answer a step in time; the page says
// which step, and how long it waited.
func timedOut(ctx context.Context) ServerHealth {
	h := failed("timeout", "")
	if st, _ := ctx.Value(stepsKey{}).(*checkSteps); st != nil {
		st.mu.Lock()
		h.Step, h.Waited = st.step, st.each.Milliseconds()
		st.mu.Unlock()
	}
	return h
}

// rpcMsg is a JSON-RPC message from the server: a reply has an id.
type rpcMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	} `json:"error"`
}

func (m *rpcMsg) is(id int) bool { return string(bytes.TrimSpace(m.ID)) == fmt.Sprint(id) }

func request(id int, method string, params any) []byte {
	m := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		m["params"] = params
	}
	b, _ := json.Marshal(m)
	return b
}

func initializeReq() []byte { return initializeAt(1, mcpProtocol) }

// initializeAt is initialize under id, asking for protocol version v.
func initializeAt(id int, v string) []byte { return request(id, "initialize", initParamsAt(v)) }

func initParams() map[string]any { return initParamsAt(mcpProtocol) }

// initializeAt is initialize under id at version v, as the session's
// client asks it.
func (c *httpSession) initializeAt(id int, v string) []byte {
	if c.hub {
		return request(id, "initialize", hubInitParamsAt(v))
	}
	return initializeAt(id, v)
}

// hubInitParamsAt is initialize's params from the hub: it answers a
// server's questions for the user, asked of the agent of the call
// (gateway.HubAsked; form mode alone, as an empty elicitation says).
func hubInitParamsAt(v string) map[string]any {
	p := initParamsAt(v)
	p["capabilities"] = map[string]any{"elicitation": map[string]any{}}
	return p
}

func initParamsAt(v string) map[string]any {
	return map[string]any{
		"protocolVersion": v,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "magpie", "version": gateway.Version},
	}
}

// initAgainID is the id initialize is asked again under, at the version
// the server named (versionAsked): an id is used once in a session.
const initAgainID = 1000

// versionAsked is the protocol version to ask initialize again with, when
// the server refused the one sent: the spec's error for that ("Unsupported
// protocol version") names the versions it supports in data.supported.
// Affinity's server (cpp-mcp) takes its one version alone, 2025-11-25,
// and refuses every other with that error (Vokeeeeee on X). The newest
// version named that opens with initialize (before statelessFrom), other
// than sent; "" when the error names none.
func versionAsked(m *rpcMsg, sent string) string {
	best := ""
	for _, v := range versionsNamed(m) {
		// a version is a date, YYYY-MM-DD, so the newest sorts last
		if v != sent && v < statelessFrom && v > best {
			best = v
		}
	}
	return best
}

// statelessFrom is the first MCP version with no initialize: from
// 2026-07-28 each request carries its version and the client's
// capabilities in _meta, server/discover stands for the handshake, and a
// server asks for input in its result (input_required) where it used to
// send a request. Every client here opens a session with initialize, so a
// server that names only such versions can't be asked again at one
// (#6137: NVIDIA Nsight Graphics 2026.4's ngfx-mcp answers -32022 "This
// MCP requires protocol 2026-07-28 and server/discover; initialize is
// unsupported").
const statelessFrom = "2026-07-28"

// versionsNamed are the protocol versions a refused initialize names as
// the server's (data.supported: a list, or one), well-formed ones only.
func versionsNamed(m *rpcMsg) []string {
	if m == nil || m.Error == nil || len(m.Error.Data) == 0 {
		return nil
	}
	var d struct {
		Supported json.RawMessage `json:"supported"`
	}
	if json.Unmarshal(m.Error.Data, &d) != nil {
		return nil
	}
	var named []string
	if json.Unmarshal(d.Supported, &named) != nil {
		var one string
		if json.Unmarshal(d.Supported, &one) != nil {
			return nil
		}
		named = []string{one}
	}
	return slices.DeleteFunc(named, func(v string) bool { return !isProtocolVersion(v) })
}

// statelessOnly are the versions a refused initialize names when each is
// one with no initialize (statelessFrom); nil when it names none, or any
// version magpie can open a session at.
func statelessOnly(m *rpcMsg) []string {
	named := versionsNamed(m)
	if len(named) == 0 || slices.ContainsFunc(named, func(v string) bool { return v < statelessFrom }) {
		return nil
	}
	return named
}

func isProtocolVersion(v string) bool {
	if len(v) != 10 || v[4] != '-' || v[7] != '-' {
		return false
	}
	for i, c := range v {
		if i != 4 && i != 7 && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

var initializedNote = []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

// Tool is one tool a server listed: its name, and the first paragraph of
// its description, cut short.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Takes are its arguments, for the defaults the user gives them
	// (mcp_tool_defaults.go)
	Takes tooldefaults.Args `json:"takes,omitzero"`
}

// What of the tools a check keeps: every tool's name up to maxToolList,
// a description up to maxToolDesc runes, and up to maxToolPages pages of
// tools/list, each with a step's budget of its own.
const (
	maxToolList  = 500
	maxToolName  = 128
	maxToolDesc  = 500
	maxToolPages = 10
)

// clip is s with its whitespace runs made one space, cut at n runes.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// toolDesc is the first paragraph of a tool's description: the rest is
// usually how to call it, which the agent reads, not the person.
func toolDesc(d string) string {
	d = strings.TrimSpace(strings.ReplaceAll(d, "\r\n", "\n"))
	if i := strings.Index(d, "\n\n"); i >= 0 {
		d = d[:i]
	}
	return clip(d, maxToolDesc)
}

// toolsOf is the health one reply to tools/list says, and the cursor of
// the page after it: a server with no tools may not know the method at all.
func toolsOf(m *rpcMsg) (ServerHealth, string) {
	if m.Error != nil {
		if m.Error.Code == -32601 {
			return ServerHealth{State: "ok"}, ""
		}
		return failed("protocol", "tools/list: "+m.Error.Message), ""
	}
	tools, next, err := toolsPageOf(m.Result)
	if err != nil {
		return failed("protocol", "tools/list: "+err.Error()), ""
	}
	h := ServerHealth{State: "ok", Tools: len(tools)}
	for _, raw := range tools {
		if len(h.ToolList) == maxToolList {
			break
		}
		var t struct {
			Name        string          `json:"name"`
			Title       string          `json:"title"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			return failed("protocol", "tools/list: "+err.Error()), ""
		}
		d := toolDesc(t.Description)
		if d == "" {
			d = clip(t.Title, maxToolDesc)
		}
		h.ToolList = append(h.ToolList, Tool{Name: clip(t.Name, maxToolName), Description: d, Takes: tooldefaults.Parse(t.InputSchema)})
	}
	return h, next
}

// listTools asks for the server's tools, a page at a time while it names
// a next one, up to maxToolPages. ask sends a request and reads the reply
// to its id. A page after the first that is refused ends the list there.
func listTools(ctx context.Context, ask func(id int, req []byte) (*rpcMsg, *ServerHealth)) ServerHealth {
	var all ServerHealth
	cursor, read := "", 0
	for page := 0; page < maxToolPages; page++ {
		stepTo(ctx, "tools/list")
		var params any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		id := 2 + page
		m, bad := ask(id, request(id, "tools/list", params))
		if bad != nil {
			return *bad
		}
		h, next := toolsOf(m)
		if h.State != "ok" {
			if page == 0 {
				return h
			}
			break
		}
		all.State = "ok"
		all.Tools += h.Tools
		for _, t := range h.ToolList {
			if len(all.ToolList) < maxToolList {
				all.ToolList = append(all.ToolList, t)
			}
		}
		read += len(m.Result)
		if next == "" || next == cursor || read >= toolsMostHeld || all.Tools >= toolsMost {
			break
		}
		cursor = next
	}
	return all
}

// initError is what an error reply to initialize says.
func initError(m *rpcMsg) *ServerHealth {
	if m.Error == nil {
		return nil
	}
	// a server of the stateless versions only: the row says which, and
	// that it works direct, where each agent's own client connects
	if v := statelessOnly(m); v != nil {
		h := failed("version", strings.Join(v, ", "))
		return &h
	}
	h := failed("protocol", "initialize: "+m.Error.Message)
	return &h
}

// ---- a command ---------------------------------------------------------------

// tail keeps the end of what a server writes to stderr: its last line is
// usually why it stopped.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 8192 {
		t.buf = t.buf[len(t.buf)-8192:]
	}
	return len(p), nil
}

// text is all of the end kept.
func (t *tail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func (t *tail) last() string {
	lines := strings.Split(strings.TrimSpace(t.text()), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if len(l) > 300 {
		l = l[:300] + "…"
	}
	return l
}

// checkStdio starts the command where the agents given it start it
// (checkSides), each place in turn; the first failure is the answer.
func checkStdio(ctx context.Context, s *Server) ServerHealth {
	sides := checkSides(s)
	if len(sides) == 1 && sides[0] == "" {
		return checkStdioAt(ctx, s, "")
	}
	var done, down []string
	var first *ServerHealth
	for _, d := range sides {
		if len(done) > 0 {
			stepTo(ctx, "initialize")
		}
		h := checkStdioAt(ctx, s, d)
		if h.Why == "wsldown" {
			down = append(down, d)
			continue
		}
		done = append(done, d)
		h.Checked = slices.Clone(done)
		if h.State != "ok" {
			return h
		}
		if first == nil {
			first = &h
		}
	}
	if first == nil {
		return failed("wsldown", strings.Join(down, ", "))
	}
	first.Checked = done
	return *first
}

// stdioProgram is the program checkStdio starts for a server's command,
// and the folder it was found in when magpie's PATH lacks it. A bare name
// PATH doesn't have is looked for as a terminal would find it
// (proc.FindTool: the folders a user's tools are installed in, fnm's Nodes
// among them, #2685), and that folder goes on the child's PATH, as it is
// on a terminal's: npx's package runs the node beside it by name. A path
// is taken as it is. Claude Desktop's claude.exe on PATH isn't Claude
// Code's claude (proc.ClaudeDesktop): Claude Code is looked for past it.
func stdioProgram(name string) (prog, found string) {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return name, ""
	}
	if p, err := exec.LookPath(name); err == nil && !proc.ClaudeDesktop(p) {
		return name, ""
	}
	if p := proc.FindTool(name); p != "" {
		return p, filepath.Dir(p)
	}
	return name, ""
}

// withPath is env with dir after the folders its PATH has (Path, as
// Windows spells it, too).
func withPath(env []string, dir string) []string {
	out := slices.Clone(env)
	for i := len(out) - 1; i >= 0; i-- {
		k, v, ok := strings.Cut(out[i], "=")
		if ok && (k == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(k, "PATH")) {
			if v != "" {
				v += string(os.PathListSeparator)
			}
			out[i] = k + "=" + v + dir
			return out
		}
	}
	return append(out, "PATH="+dir)
}

// startServer starts the command s runs as the agents start it, on this
// machine or in WSL distro: in the environment magpie has, with the
// server's own variables over it, in home. Its stdin and stdout are the
// MCP connection, and its caller closes stdout once the server has been
// waited for (closeOut); what it writes to stderr is kept in errs; stop
// ends a run in a distro (call it beside tree.Kill). The check starts it so, and
// so does the hub (mcp_hub.go), on this machine.
func startServer(ctx context.Context, s *Server, distro, dir string) (tree *proc.Tree, stdin io.WriteCloser, stdout io.ReadCloser, errs *tail, stop func(), bad *ServerHealth) {
	fail := func(h ServerHealth) (*proc.Tree, io.WriteCloser, io.ReadCloser, *tail, func(), *ServerHealth) {
		return nil, nil, nil, nil, nil, &h
	}
	command, args, own := launchCmd(s, distro)
	env, unset := expandAll(own)
	if len(unset) > 0 {
		return fail(failed("novar", strings.Join(unset, ", ")))
	}
	var cmd *exec.Cmd
	var t wslrun.Tool
	stop = func() {}
	found := ""
	if distro == "" {
		var prog string
		prog, found = stdioProgram(command)
		cmd = proc.Command(prog, args...)
	} else {
		var err error
		t, err = wslrun.In(distro, command)
		switch {
		case errors.Is(err, wslrun.ErrDown):
			return fail(failed("wsldown", distro))
		case errors.Is(err, wslrun.ErrNotFound):
			return fail(failed("notfound", command))
		case err != nil:
			return fail(failed("start", "wsl.exe -d "+distro+": "+err.Error()))
		}
		// its own context, ended with the check, which ends the run inside
		// the distro too (killing wsl.exe alone leaves it there); not the
		// check's, whose timeout is told as one rather than as an exit
		var rctx context.Context
		rctx, stop = context.WithCancel(context.WithoutCancel(ctx))
		cmd = wslCommand(rctx, t, args...)
	}
	// Agents start MCP servers from a project or home directory. A magpie
	// launched from a shortcut (Windows Start menu) often has C:\Windows\system32
	// as its own cwd, which is not writable; inherit that and a server that
	// writes into "." dies as "exited (1)" with no log. Pin the check to HOME.
	cmd.Env = os.Environ()
	d := dir
	if d == "" || distro != "" {
		d = home()
	}
	if d != "" {
		cmd.Dir = d
		// and PWD with it, as exec does itself only when Env is nil: a
		// shell-script server that reads $PWD would otherwise see magpie's
		// own folder while it runs in home (Windows doesn't use PWD)
		if runtime.GOOS != "windows" && distro == "" {
			cmd.Env = append(cmd.Env, "PWD="+d)
		}
	}
	if found != "" {
		cmd.Env = withPath(cmd.Env, found)
	}
	if distro == "" {
		cmd.Env = npxEnv(command, cmd.Env, env)
	}
	var names []string
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
		names = append(names, k)
	}
	if distro != "" {
		// a run in the distro is given the server's own variables, by
		// WSLENV, and none of Windows' others
		slices.Sort(names)
		cmd.Env = t.Env(cmd.Env, names...)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return fail(failed("start", err.Error()))
	}
	// its stdout is a pipe of magpie's own, not cmd.StdoutPipe's, which
	// Wait closes as the server exits: a reply it wrote just before it
	// exited was lost with the pipe (#5652). Its reader closes it
	// (closeOut).
	out, w, err := os.Pipe()
	if err != nil {
		in.Close()
		stop()
		return fail(failed("start", err.Error()))
	}
	cmd.Stdout = w
	errs = &tail{}
	cmd.Stderr = errs
	tree, err = proc.StartTree(cmd)
	w.Close() // the server has its own copy
	if err != nil {
		out.Close()
		h := failed("start", err.Error())
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			h = failed("notfound", command)
		}
		stop()
		return fail(h)
	}
	return tree, in, out, errs, stop, nil
}

// closeOut closes out, a command server's stdout, after the server has
// been waited for: once read, its reader done, or else after grace
// (proc.OutputGrace, taken by the caller as it starts the server). What
// the server started (a daemon in a session of its own, which the tree's
// sweep misses) can hold a copy of it, and the reader would never see
// its end; Wait closing it was what ended that reader before. A daemon
// that holds its stderr too keeps Wait itself from returning (exec
// copies stderr into a tail and waits for the copy), as it did before.
func closeOut(out io.Closer, read <-chan struct{}, grace time.Duration) {
	t := time.NewTimer(grace)
	defer t.Stop()
	select {
	case <-read:
	case <-t.C:
	}
	out.Close()
}

// beforeServerRead runs as a command server's stdout starts to be read,
// given what closes once the server has been waited for: for a test to
// read only after it has exited (TestServerReplyReadAfterExit,
// TestRunReplyReadAfterExit). Taken before the reader's goroutine
// starts, so a test can put it back as the readers of servers it
// started still run.
var beforeServerRead = func(waited <-chan struct{}) {}

// checkStdioAt starts the command on this machine, or in WSL distro, and
// asks it for its tools.
func checkStdioAt(ctx context.Context, s *Server, distro string) ServerHealth {
	h := checkStdioIn(ctx, s, distro, "")
	if distro == "" && h.Why == "exited" {
		return inProject(ctx, s, h)
	}
	return h
}

// inProject is the health of a command that exited when started in home
// (h): it is started again in an empty folder of its own, as an agent
// starts it in its project. A server that indexes the folder it starts in
// refuses home (fff-mcp: "Can not run certain FFF features in a file
// system root or home directories", math_milian on Discord), and works
// for every agent that starts it itself. Run by magpie, in home (the MCP
// router, or Codex on magpie: mcp_run.go), it doesn't, and the page says
// to keep it direct. A server that exits in the project folder too is h.
func inProject(ctx context.Context, s *Server, h ServerHealth) ServerHealth {
	dir, err := appdir.MkdirTemp("", "magpie-mcp-project-")
	if err != nil {
		return h
	}
	defer os.RemoveAll(dir)
	stepTo(ctx, "initialize")
	p := checkStdioIn(ctx, s, "", dir)
	if p.State != "ok" {
		return h
	}
	if inHome(s) {
		h.Why = "home"
		return h
	}
	p.Project = true
	p.Detail = h.Detail
	return p
}

// inHome is whether magpie runs s, in home, for agents given it: the MCP
// router, or Codex on magpie (sync gives it a command as RunPath unless the
// user keeps it direct), rather than each agent starting it itself.
func inHome(s *Server) bool {
	if s.Hub == HubDirect {
		return false
	}
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err == nil && l.MCPHub && inHub(s, "") {
		return true
	}
	runs.Lock()
	codex := runs.wired["codex"]
	runs.Unlock()
	return codex && slices.Contains(s.Agents, "codex")
}

// throughMagpie is whether magpie's own client connects to s for agents
// given it: the router, or (a command) Codex on magpie (inHome).
func throughMagpie(s *Server) bool {
	if s.Transport == "stdio" {
		return inHome(s)
	}
	mu.Lock()
	l, err := load()
	mu.Unlock()
	return err == nil && l.MCPHub && inHub(s, "")
}

// allThroughMagpie is whether every agent given s reaches it through
// magpie's own client: the router, or Codex on magpie for a command that
// is Codex's alone.
func allThroughMagpie(s *Server) bool {
	if s.Hub != HubDirect {
		mu.Lock()
		l, err := load()
		mu.Unlock()
		if err == nil && l.MCPHub && inHub(s, "") {
			return true
		}
	}
	if s.Transport != "stdio" || len(s.Agents) == 0 || slices.ContainsFunc(s.Agents, func(a string) bool { return a != "codex" }) {
		return false
	}
	runs.Lock()
	defer runs.Unlock()
	return runs.wired["codex"]
}

// checkStdioIn is checkStdioAt with the command started in dir ("" for
// home).
func checkStdioIn(ctx context.Context, s *Server, distro, dir string) ServerHealth {
	tree, stdin, stdout, errs, stop, bad := startServer(ctx, s, distro, dir)
	if bad != nil {
		return *bad
	}
	var exitErr error
	exited, read := make(chan struct{}), make(chan struct{})
	before, grace := beforeServerRead, proc.OutputGrace
	go func() {
		exitErr = tree.Wait()
		close(exited)
		closeOut(stdout, read, grace)
	}()
	// the server ends with the check, and whatever it started with it
	defer func() {
		stdin.Close()
		stop()
		tree.Kill()
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
		}
	}()

	msgs := make(chan *rpcMsg, 16)
	go func() {
		defer close(msgs)
		defer close(read)
		before(exited)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), messageMost)
		for sc.Scan() {
			var m rpcMsg
			// a line that isn't JSON-RPC is a server logging to the wrong
			// stream; agents pass over it too
			if m.read(sc.Bytes()) != nil {
				continue
			}
			select {
			case msgs <- &m:
			case <-ctx.Done():
				return
			}
		}
	}()
	send := func(b []byte) error {
		_, err := stdin.Write(append(b, '\n'))
		return err
	}
	// a reply, or why there is none: the process ended or time ran out. A
	// process that ended may still have lines to read, the reply among
	// them, so its output is read to the end first.
	out, gone, ended := msgs, exited, false
	await := func(ctx context.Context, id int) (*rpcMsg, *ServerHealth) {
		for {
			select {
			case m, ok := <-out:
				if !ok {
					out = nil
					if ended {
						h := exitHealth(exitErr, errs)
						return nil, &h
					}
					continue
				}
				if m.is(id) {
					return m, nil
				}
			case <-gone:
				gone, ended = nil, true
				if out == nil {
					h := exitHealth(exitErr, errs)
					return nil, &h
				}
			case <-ctx.Done():
				h := timedOut(ctx)
				h.Detail = errs.last()
				return nil, &h
			}
		}
	}
	ask := func(ctx context.Context, id int, method string, params any) (*rpcMsg, *ServerHealth) {
		if err := send(request(id, method, params)); err != nil {
			if _, h := await(ctx, id); h != nil {
				return nil, h
			}
			h := failed("start", err.Error())
			return nil, &h
		}
		return await(ctx, id)
	}
	op, bad := openServer(ctx, checkOpening(stdioKey(s, distro), map[string]any{}), ask)
	if bad != nil {
		return *bad
	}
	if op.md == nil {
		_ = send(initializedNote)
	}
	h := listTools(ctx, func(id int, req []byte) (*rpcMsg, *ServerHealth) {
		if op.md != nil {
			req = op.md.body(req)
		}
		_ = send(req)
		return await(ctx, id)
	})
	if op.md != nil {
		h.Stateless = op.md.version
	}
	return h
}

// checkOpening is how a check, or the hub (caps), opens the server of key.
func checkOpening(key string, caps map[string]any) opening {
	return opening{key: key, again: true, caps: caps, client: clientInfo(), initAt: func(v string) any {
		p := initParamsAt(v)
		p["capabilities"] = caps
		return p
	}}
}

func exitHealth(err error, errs *tail) ServerHealth {
	h := failed("exited", errs.last())
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		h.Code = ee.ExitCode()
	}
	return h
}

// ---- a URL -------------------------------------------------------------------

// remoteHeaders are the server's own headers, with magpie's token when it
// is signed in to it: the agents reach it with that too.
func remoteHeaders(ctx context.Context, s *Server) (http.Header, *ServerHealth) {
	s = s.live()
	h := http.Header{}
	headers, unset := expandAll(s.Headers)
	if len(unset) > 0 {
		f := failed("novar", strings.Join(unset, ", "))
		return nil, &f
	}
	for k, v := range headers {
		h.Set(k, v)
	}
	// another magpie's router is told the call is a router's, for it not
	// to ask this one's back (bridge_mcp.go), and which routers it came
	// through: a router that finds itself among them, this one at its own
	// address included, gives nothing (gateway.RouterVia); a request of a
	// session sends the routers of its own call (httpSession.post)
	if u, err := url.Parse(s.URL); err == nil && strings.HasPrefix(u.Path, gateway.HubMCPAll) {
		h.Set(gateway.RouterHeader, gateway.RouterVia(ctx))
	}
	if s.Transport == "http" && mcpauth.SignedIn(s.Name, s.URL) {
		tok, err := mcpauth.Token(ctx, s.Name)
		if err != nil {
			return nil, renewHealth(err, 0)
		}
		h.Set("Authorization", "Bearer "+tok)
	}
	// a server this magpie's gateway serves (a plugin's tools,
	// pluginURL) is asked with the key while one is asked of this
	// computer's apps too, or it answers 401 (mrchi110108 on X, #10253)
	if h.Get("Authorization") == "" && h.Get("x-api-key") == "" && gateway.OwnURL(s.URL) {
		if k := gateway.OwnKey(); k != gateway.Token {
			h.Set("Authorization", "Bearer "+k)
		}
	}
	return h, nil
}

// renewHealth distinguishes a renewal waiting to retry from a sign-in
// that needs the user to act.
func renewHealth(err error, code int) *ServerHealth {
	if errors.Is(err, mcpauth.ErrRateLimited) {
		h := failed("ratelimited", err.Error())
		return &h
	}
	if errors.Is(err, mcpauth.ErrRenewalUnavailable) {
		h := failed("renewal-unavailable", err.Error())
		return &h
	}
	return &ServerHealth{State: "auth", Code: code, OAuth: true, Detail: err.Error()}
}

// netHealth puts a failed request in the page's words.
func netHealth(ctx context.Context, err error) ServerHealth {
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return timedOut(ctx)
	}
	if errors.Is(err, connectionRefused) {
		return failed("refused", err.Error())
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return failed("unreachable", "can't find "+dns.Name)
	}
	return failed("unreachable", err.Error())
}

// refused is the health of a 401 or 403: the server wants a sign-in, or a
// key it wasn't given.
func refused(res *http.Response) ServerHealth {
	return ServerHealth{State: "auth", Code: res.StatusCode, OAuth: res.Header.Get("WWW-Authenticate") != ""}
}

func statusHealth(res *http.Response) ServerHealth {
	h := failed("http", res.Status+pointsTo(res))
	h.Code = res.StatusCode
	return h
}

// pointsTo is what an answer's status is told with when it is a redirect
// that wasn't followed: the address the server may have moved to.
func pointsTo(res *http.Response) string {
	if to := redirect.Where(res); to != "" {
		return ": it redirects to " + to + ", where its headers and sign-in aren't sent"
	}
	return ""
}

// httpSession is a connection to a streamable HTTP server: its headers,
// with magpie's token when it is signed in to it, and the session the
// server gave. A check holds one for its few requests, the hub for as long
// as the server is used (mcp_hub.go).
type httpSession struct {
	s *Server

	mu  sync.Mutex
	hdr http.Header
	// tok is magpie's own token, when it is signed in: one the server
	// refuses is renewed once and asked again with, as the gateway's
	// relay does, and one refused just after it was renewed is a sign-in
	// that has run out
	tok              string
	renewed          bool
	session, version string
	// init is initialize's result
	init json.RawMessage
	// hub: the session is the hub's, which says it answers what it asks
	// of the agents (hubInitParamsAt)
	hub bool
	// asked is what the server asks of magpie, being answered
	asked serverAsks
	// md: the server speaks only versions with no initialize, and has no
	// session (mcp_modern.go); params are its tools' arguments it takes
	// as headers too, by tool (x-mcp-header)
	md     *modern
	params map[string][]headerParam
}

func newHTTPSession(ctx context.Context, s *Server) (*httpSession, *ServerHealth) {
	hdr, bad := remoteHeaders(ctx, s)
	if bad != nil {
		return nil, bad
	}
	c := &httpSession{s: s, hdr: hdr, version: mcpProtocol}
	if s.Transport == "http" && mcpauth.SignedIn(s.Name, s.URL) {
		c.tok = strings.TrimPrefix(hdr.Get("Authorization"), "Bearer ")
	}
	return c, nil
}

func (c *httpSession) post(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.s.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	for k, v := range c.hdr {
		req.Header[k] = slices.Clone(v)
	}
	session, version, params := c.session, c.version, c.params
	c.mu.Unlock()
	if req.Header.Get(gateway.RouterHeader) != "" {
		// the routers this request's call came through, not the dial's: a
		// session is held for every agent (remoteHeaders)
		req.Header.Set(gateway.RouterHeader, gateway.RouterVia(ctx))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if hs := modernHeaders(body, params); hs != nil {
		// a request of a version with no initialize says its version,
		// method and name in headers, and no session
		for k, v := range hs {
			req.Header.Set(k, v)
		}
	} else if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
		req.Header.Set("MCP-Protocol-Version", version)
	}
	return checkClient.Do(req)
}

// answerer POSTs magpie's answer to a request the server made, for the
// call ctx is of (its routers).
func (c *httpSession) answerer(ctx context.Context) func(context.Context, []byte) error {
	call := context.WithoutCancel(ctx)
	return func(sent context.Context, b []byte) error {
		dl, _ := sent.Deadline()
		ctx, cancel := context.WithDeadline(call, dl)
		defer cancel()
		res, err := c.post(ctx, b)
		if err != nil {
			return err
		}
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		return res.Body.Close()
	}
}

// call posts a request and reads its reply, as JSON or from an event
// stream; what else the stream says about it goes to ctx's call
// (mcp_hub_notes.go).
func (c *httpSession) call(ctx context.Context, id int, body []byte) (*rpcMsg, *ServerHealth) {
	c.mu.Lock()
	md := c.md
	c.mu.Unlock()
	if md != nil {
		body = md.body(body)
	}
	res, err := c.post(ctx, body)
	if err != nil {
		h := netHealth(ctx, err)
		return nil, &h
	}
	defer res.Body.Close()
	c.mu.Lock()
	tok, renewed := c.tok, c.renewed
	c.mu.Unlock()
	if res.StatusCode == 401 && tok != "" {
		if renewed {
			mcpauth.Rejected(c.s.Name, tok)
		} else {
			io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
			fresh, err := mcpauth.Renew(ctx, c.s.Name, tok)
			if err != nil {
				return nil, renewHealth(err, 401)
			}
			c.mu.Lock()
			c.renewed, c.tok = true, fresh
			c.hdr.Set("Authorization", "Bearer "+fresh)
			c.mu.Unlock()
			return c.call(ctx, id, body)
		}
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		h := refused(res)
		return nil, &h
	}
	if res.StatusCode/100 != 2 {
		// a server of the versions with no initialize refuses a request
		// with a 4xx whose body is the JSON-RPC error
		// (streamable-http.mdx): m, beside the status
		h := statusHealth(res)
		m := errorBody(res)
		if m != nil && md != nil {
			return m, nil
		}
		return m, &h
	}
	if sid := res.Header.Get("Mcp-Session-Id"); sid != "" && md == nil {
		c.mu.Lock()
		c.session = sid
		c.mu.Unlock()
	}
	m, err := replyOf(res, id, notesOf(ctx), &c.asked, c.answerer(ctx))
	if err != nil {
		if ctx.Err() != nil {
			h := timedOut(ctx)
			return nil, &h
		}
		h := failed("protocol", err.Error())
		return nil, &h
	}
	if md != nil && m.Error == nil && methodOf(body) == "tools/list" {
		m.Result = c.headerTools(body, m.Result)
	}
	return m, nil
}

// errorBody is the JSON-RPC error a refused request's body is, nil for
// one that isn't.
func errorBody(res *http.Response) *rpcMsg {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var m rpcMsg
	if json.Unmarshal(b, &m) != nil || m.Error == nil {
		return nil
	}
	return &m
}

// headerTools is a page of tools/list from a server with no session, with
// each tool whose x-mcp-header annotations are invalid left out, as an
// HTTP client of its versions must; the others' are kept, for a call's
// headers (streamable-http.mdx, "Custom Headers from Tool Parameters").
func (c *httpSession) headerTools(body []byte, result json.RawMessage) json.RawMessage {
	tools, next, err := toolsPageOf(result)
	if err != nil {
		return result
	}
	r := membersOf(result, toolMembersMost)
	if r == nil {
		// as many members as no page has: the ones that are read
		r = map[string]json.RawMessage{}
		if next != "" {
			r["nextCursor"], _ = json.Marshal(next)
		}
	}
	var asked struct {
		Params struct {
			Cursor string `json:"cursor"`
		} `json:"params"`
	}
	_ = json.Unmarshal(body, &asked)
	c.mu.Lock()
	defer c.mu.Unlock()
	// a map of its own, as a call on its way reads the one before (post)
	params, held := map[string][]headerParam{}, 0
	if asked.Params.Cursor != "" {
		for name, hp := range c.params {
			params[name] = hp
			held += headersSize(name, hp)
		}
	}
	left := toolsLeft{server: c.s.Name}
	kept := make([]json.RawMessage, 0, len(tools))
	for _, t := range tools {
		var tool struct {
			Name   string          `json:"name"`
			Schema json.RawMessage `json:"inputSchema"`
		}
		_ = json.Unmarshal(t, &tool)
		hp, err := headerParamsOf(tool.Schema)
		size := headersSize(tool.Name, hp)
		if err == nil && held+size > headersMostHeld {
			err = errors.New("the tools before it take as many arguments as headers as are kept")
		}
		if err != nil {
			left.out(tool.Name, err)
			continue
		}
		if len(hp) > 0 {
			params[tool.Name] = hp
			held += size
		}
		kept = append(kept, t)
	}
	c.params = params
	r["tools"], _ = json.Marshal(kept)
	out, err := json.Marshal(r)
	if err != nil {
		return result
	}
	return out
}

// initialize opens the session: initialize, and the note that it is; or,
// for a server of the versions with no initialize, server/discover
// (openServer).
func (c *httpSession) initialize(ctx context.Context) *ServerHealth {
	caps := map[string]any{}
	if c.hub {
		caps = map[string]any{"elicitation": map[string]any{}}
	}
	op, h := openServer(ctx, checkOpening("http "+c.s.URL, caps), func(ctx context.Context, id int, method string, params any) (*rpcMsg, *ServerHealth) {
		return c.call(ctx, id, request(id, method, params))
	})
	if h != nil {
		return h
	}
	if op.md != nil {
		c.mu.Lock()
		c.md, c.init, c.version, c.session = op.md, op.md.result, op.md.version, ""
		c.mu.Unlock()
		return nil
	}
	m, asked := op.init, op.asked
	var r struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	c.mu.Lock()
	c.init = m.Result
	c.version = asked
	if json.Unmarshal(m.Result, &r) == nil && r.ProtocolVersion != "" {
		c.version = r.ProtocolVersion
	}
	c.mu.Unlock()
	stepTo(ctx, "notifications/initialized")
	if res, err := c.post(ctx, initializedNote); err == nil {
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		res.Body.Close()
	} else if ctx.Err() != nil {
		h := timedOut(ctx)
		return &h
	}
	return nil
}

// end tells the server the session is done with, when it gave one.
func (c *httpSession) end() {
	c.mu.Lock()
	hdr, session := c.hdr.Clone(), c.session
	c.mu.Unlock()
	if session != "" {
		endSession(c.s.URL, hdr, session)
	}
}

func checkHTTP(ctx context.Context, s *Server) ServerHealth {
	c, bad := newHTTPSession(ctx, s)
	if bad != nil {
		return *bad
	}
	if h := c.initialize(ctx); h != nil {
		return *h
	}
	defer c.end()
	h := listTools(ctx, func(id int, body []byte) (*rpcMsg, *ServerHealth) { return c.call(ctx, id, body) })
	if c.md != nil {
		h.Stateless = c.md.version
	}
	return h
}

// endSession tells the server the check is done with its session, as a
// client leaving should; one that doesn't take it is no matter.
func endSession(u string, hdr http.Header, session string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Mcp-Session-Id", session)
	if res, err := checkClient.Do(req); err == nil {
		res.Body.Close()
	}
}

// replyOf is the reply to id in a response: its JSON body, or the event
// stream's message that carries it.
func replyOf(res *http.Response, id int, notes *callNotes, asked *serverAsks, answer func(context.Context, []byte) error) (*rpcMsg, error) {
	ct := res.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "text/event-stream") {
		done := make(chan struct{})
		defer close(done)
		for e := range sseEvents(res.Body, done) {
			if e.name != "" && e.name != "message" {
				continue
			}
			var m rpcMsg
			if m.view([]byte(e.data)) != nil {
				continue
			}
			if m.is(id) {
				return &m, nil
			}
			if m.Method != "" && len(m.ID) == 0 {
				// sent on this request's stream: about it
				notes.take(&m)
			}
			if m.Method != "" && len(m.ID) > 0 && string(m.ID) != "null" {
				// a question on this request's stream: of its call, POSTed
				// back (mcp_hub_notes.go)
				asked.answer(&m, func() *callNotes { return notes }, answer)
			}
		}
		return nil, errors.New("the event stream ended without a reply")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, messageMost))
	if err != nil {
		return nil, err
	}
	var m rpcMsg
	if err := m.view(b); err != nil {
		return nil, fmt.Errorf("not an MCP reply (%s): %s", ct, snippet(b))
	}
	return &m, nil
}

func snippet(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}

type sseEvent struct{ name, data string }

// messageMost is how long one message of a server's may be: a line of a
// command's output, a reply's body, an event of a stream.
const messageMost = 16 << 20

// sseEvents reads an event stream's events until it ends, or one is longer
// than messageMost over all its lines: a server could send the lines of one
// without end. done ends the reading once the events are no longer wanted.
func sseEvents(r io.Reader, done <-chan struct{}) <-chan sseEvent {
	out := make(chan sseEvent)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), messageMost)
		var e sseEvent
		// data is the event's data lines, each ended with a \n
		var data []byte
		for sc.Scan() {
			l := strings.TrimSuffix(sc.Text(), "\r")
			switch {
			case l == "":
				if len(data) > 0 {
					e.data = string(data[:len(data)-1])
					select {
					case out <- e:
					case <-done:
						return
					}
				}
				e, data = sseEvent{}, nil
			case strings.HasPrefix(l, "event:"):
				e.name = strings.TrimSpace(l[6:])
			case strings.HasPrefix(l, "data:"):
				l = strings.TrimPrefix(l[5:], " ")
				if len(data)+len(l) > messageMost {
					return
				}
				data = append(append(data, l...), '\n')
			}
		}
	}()
	return out
}

// checkSSE checks a server on the older SSE transport: its stream names
// where to post, and the replies come back on the stream.
func checkSSE(ctx context.Context, s *Server) ServerHealth {
	hdr, bad := remoteHeaders(ctx, s)
	if bad != nil {
		return *bad
	}
	stepTo(ctx, "connect")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return failed("unreachable", err.Error())
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := checkClient.Do(req)
	if err != nil {
		return netHealth(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return refused(res)
	}
	if res.StatusCode/100 != 2 {
		return statusHealth(res)
	}
	events := sseEvents(res.Body, ctx.Done())
	next := func() (sseEvent, *ServerHealth) {
		select {
		case e, ok := <-events:
			if !ok {
				h := timedOut(ctx)
				if ctx.Err() == nil {
					h = failed("protocol", "the event stream ended")
				}
				return e, &h
			}
			return e, nil
		case <-ctx.Done():
			h := timedOut(ctx)
			return sseEvent{}, &h
		}
	}
	var endpoint *url.URL
	for endpoint == nil {
		e, h := next()
		if h != nil {
			return *h
		}
		if e.name == "endpoint" {
			endpoint, err = sseEndpoint(s.URL, res, e.data)
			if err != nil {
				return failed("protocol", "endpoint: "+err.Error())
			}
		}
	}
	post := func(body []byte) *ServerHealth {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
		if err != nil {
			h := failed("protocol", err.Error())
			return &h
		}
		for k, v := range hdr {
			req.Header[k] = v
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := checkClient.Do(req)
		if err != nil {
			h := netHealth(ctx, err)
			return &h
		}
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		res.Body.Close()
		if res.StatusCode == 401 || res.StatusCode == 403 {
			h := refused(res)
			return &h
		}
		if res.StatusCode/100 != 2 {
			h := statusHealth(res)
			return &h
		}
		return nil
	}
	await := func(id int) (*rpcMsg, *ServerHealth) {
		for {
			e, h := next()
			if h != nil {
				return nil, h
			}
			var m rpcMsg
			if m.view([]byte(e.data)) == nil && m.is(id) {
				return &m, nil
			}
		}
	}
	stepTo(ctx, "initialize")
	if h := post(initializeReq()); h != nil {
		return *h
	}
	m, h := await(1)
	if h != nil {
		return *h
	}
	if v := versionAsked(m, mcpProtocol); v != "" {
		if h := post(initializeAt(initAgainID, v)); h != nil {
			return *h
		}
		if m, h = await(initAgainID); h != nil {
			return *h
		}
	}
	if h := initError(m); h != nil {
		return *h
	}
	stepTo(ctx, "notifications/initialized")
	if h := post(initializedNote); h != nil && h.Why == "timeout" {
		return *h
	}
	return listTools(ctx, func(id int, req []byte) (*rpcMsg, *ServerHealth) {
		if h := post(req); h != nil {
			return nil, h
		}
		return await(id)
	})
}
