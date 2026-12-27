// Package browsermcp is `magpie mcp browser`: the browser MCP server
// (gateway.BrowserMCPPath) over stdio, for an agent that starts its MCP
// servers as commands. Each message is passed to the running gateway and
// its answer back; the process is one agent session, which goes on in the
// tab it was working in.
//
// `magpie mcp search` is the web search MCP server (gateway.SearchMCPPath)
// passed on the same way, with no session: the Library's Magpie Web
// Search, which an agent is given as a command as it is Magpie Browser
// (lutra_fs on Discord: the search was an address in Settings alone).
// `magpie mcp vision` is image recognition's (gateway.VisionMCPPath), the
// Library's Magpie Image Recognition (matrix0487 on Discord, #4653), with
// read_video beside it.
// `magpie mcp memory` is memory's (gateway.MemoryMCPPath), sent with the
// folder the agent started it in, for the project its memories are kept
// for, and the client name the agent gave at initialize, for which agent
// it is.
// `magpie mcp sessions` is the sessions' (gateway.SessionsMCPPath): what
// was said in every agent's sessions on this computer.
// `magpie mcp settings` is the settings' (gateway.SettingsMCPPath): how
// magpie is set up, and its models' and routing settings changed.
// `magpie mcp mailbox` is the mailbox's (gateway.MailboxMCPPath), sent
// as memory's is, with the folder the agent started it in and its client
// name, which a message it posts is kept with.
// `magpie mcp artifacts` is the artifacts' (gateway.ArtifactsMCPPath),
// sent as memory's is, with the folder the agent started it in, which a
// page's relative file_path is read from, and the agent's client name,
// which its versions are recorded under.
// `magpie mcp hub <agent>` is the MCP router's (gateway.HubMCPPath), for
// an agent whose own client can't reach 127.0.0.1 (hub.go).
package browsermcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/imagemcp"
	"github.com/yetone/magpie/internal/memory"
)

// Run serves stdin and stdout until stdin ends.
func Run(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("magpie mcp browser takes no arguments")
	}
	return serve(os.Stdin, os.Stdout, gatewayBase())
}

// RunSearch serves the web search MCP server on stdin and stdout until
// stdin ends.
func RunSearch(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("magpie mcp search takes no arguments")
	}
	return serveSearch(os.Stdin, os.Stdout, gatewayBase())
}

// RunVision serves the image recognition MCP server on stdin and stdout
// until stdin ends.
func RunVision(args []string) error {
	toLocal, err := imagemcp.WSLPathMapper("vision", args)
	if err != nil {
		return err
	}
	wd, _ := os.Getwd()
	return serveVision(os.Stdin, os.Stdout, gatewayBase(), wd, wd, toLocal)
}

// RunMemory serves the memory MCP server on stdin and stdout until stdin
// ends.
func RunMemory(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("magpie mcp memory takes no arguments")
	}
	wd, _ := os.Getwd()
	return serveMemory(os.Stdin, os.Stdout, gatewayBase(), wd)
}

// RunSessions serves the sessions MCP server on stdin and stdout until
// stdin ends.
func RunSessions(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("magpie mcp sessions takes no arguments")
	}
	return serveSessions(os.Stdin, os.Stdout, gatewayBase())
}

// RunSettings serves the settings MCP server on stdin and stdout until
// stdin ends.
func RunSettings(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("magpie mcp settings takes no arguments")
	}
	return serveSettings(os.Stdin, os.Stdout, gatewayBase())
}

// serveSettings passes each line to the gateway's settings server.
func serveSettings(in io.Reader, out io.Writer, base string) error {
	return relay(in, &bridge{base: base, path: gateway.SettingsMCPPath, title: "Magpie Settings", client: &http.Client{Timeout: time.Minute}, out: out})
}

// RunMailbox serves the mailbox MCP server on stdin and stdout until
// stdin ends.
func RunMailbox(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("magpie mcp mailbox takes no arguments")
	}
	wd, _ := os.Getwd()
	return serveMailbox(os.Stdin, os.Stdout, gatewayBase(), wd)
}

// serveMailbox passes each line to the gateway's mailbox server, with wd
// and the client name its initialize gave. A wait can run up to five
// minutes with Streamable HTTP SSE progress heartbeats forwarded to stdout.
func serveMailbox(in io.Reader, out io.Writer, base, wd string) error {
	return relay(in, withFolder(&bridge{base: base, path: gateway.MailboxMCPPath, title: "Magpie Mailbox", stream: true, client: &http.Client{Timeout: 10 * time.Minute}, out: out}, wd))
}

// RunArtifacts serves the artifacts MCP server on stdin and stdout until
// stdin ends.
func RunArtifacts(args []string) error {
	toLocal, err := imagemcp.WSLPathMapper("artifacts", args)
	if err != nil {
		return err
	}
	wd, _ := os.Getwd()
	return serveArtifacts(os.Stdin, os.Stdout, gatewayBase(), wd, toLocal)
}

// serveArtifacts passes each line to the gateway's artifacts server, as
// serveMemory does. A publish may carry a version's files inline, up to
// what the gateway takes.
func serveArtifacts(in io.Reader, out io.Writer, base, wd string, toLocal func(string) string) error {
	b := withFolder(&bridge{base: base, path: gateway.ArtifactsMCPPath, title: "Magpie Artifacts", client: &http.Client{Timeout: 3 * time.Minute}, out: out, most: 96 << 20}, wd)
	if toLocal != nil {
		rememberClient := b.fix
		b.fix = func(body []byte) []byte {
			return artifactPaths(rememberClient(body), toLocal)
		}
	}
	return relay(in, b)
}

// artifactPaths translates local file/directory arguments of artifacts MCP tools
// from WSL paths to Windows paths. Relative paths still use the bridge's cwd.
func artifactPaths(body []byte, toLocal func(string) string) []byte {
	var msg, params, args map[string]json.RawMessage
	if json.Unmarshal(body, &msg) != nil || string(msg["method"]) != `"tools/call"` ||
		json.Unmarshal(msg["params"], &params) != nil ||
		json.Unmarshal(params["arguments"], &args) != nil {
		return body
	}
	var tool string
	if json.Unmarshal(params["name"], &tool) != nil {
		return body
	}
	changed := false
	mapField := func(key string) {
		if p := artifactPath(args[key], toLocal); p != nil {
			args[key] = p
			changed = true
		}
	}
	switch tool {
	case "publish_artifact":
		mapField("file_path")
		mapField("root")
		var paths []string
		if json.Unmarshal(args["file_paths"], &paths) == nil && len(paths) > 0 {
			pChanged := false
			for i, p := range paths {
				if local := wslFilePath(p, toLocal); local != p {
					paths[i] = local
					pChanged = true
				}
			}
			if pChanged {
				args["file_paths"], _ = json.Marshal(paths)
				changed = true
			}
		}
		var files map[string]json.RawMessage
		filesChanged := false
		if json.Unmarshal(args["files"], &files) == nil {
			for name, raw := range files {
				if p := artifactPath(raw, toLocal); p != nil {
					files[name] = p
					filesChanged = true
					continue
				}
				var source map[string]json.RawMessage
				if json.Unmarshal(raw, &source) == nil {
					if p := artifactPath(source["from"], toLocal); p != nil {
						source["from"] = p
						files[name], _ = json.Marshal(source)
						filesChanged = true
					}
				}
			}
		}
		if filesChanged {
			args["files"], _ = json.Marshal(files)
			changed = true
		}
	case "read_artifact", "artifact_check":
		mapField("out_dir")
	case "artifact_data":
		mapField("file_path")
		mapField("out_dir")
	default:
		return body
	}
	if !changed {
		return body
	}
	params["arguments"], _ = json.Marshal(args)
	msg["params"], _ = json.Marshal(params)
	out, _ := json.Marshal(msg)
	return out
}

func artifactPath(raw json.RawMessage, toLocal func(string) string) json.RawMessage {
	var path string
	if json.Unmarshal(raw, &path) != nil {
		return nil
	}
	if local := wslFilePath(path, toLocal); local != path {
		out, _ := json.Marshal(local)
		return out
	}
	return nil
}

// wslFilePath maps a Linux path or local file URI for the distro named
// by the bridge. Native paths and other sources keep their spelling.
func wslFilePath(value string, toLocal func(string) string) string {
	p := strings.TrimSpace(value)
	if len(p) >= len("file://") && strings.EqualFold(p[:len("file://")], "file://") {
		u, err := url.Parse(p)
		if err != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) ||
			(len(u.Path) > 2 && u.Path[0] == '/' && u.Path[2] == ':') {
			return value
		}
		p = u.Path
	}
	if strings.HasPrefix(p, "//") {
		return value
	}
	if local := toLocal(p); local != p {
		return local
	}
	return value
}

// serveSessions passes each line to the gateway's sessions server. A
// search while the index is first made reads for a few seconds.
func serveSessions(in io.Reader, out io.Writer, base string) error {
	return relay(in, &bridge{base: base, path: gateway.SessionsMCPPath, title: "Magpie Sessions", client: &http.Client{Timeout: time.Minute}, out: out})
}

func gatewayBase() string {
	base := strings.TrimRight(os.Getenv("MAGPIE_GATEWAY"), "/")
	if base == "" {
		base = gateway.URL()
	}
	return base
}

func session() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "stdio-" + hex.EncodeToString(b)
}

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

func serve(in io.Reader, out io.Writer, base string) error {
	return relay(in, &bridge{base: base, path: gateway.BrowserMCPPath, title: "Magpie Browser", session: session(), client: &http.Client{Timeout: 2 * time.Minute}, out: out})
}

// serveSearch passes each line to the gateway's web search server. A
// search that reads a page through a slow searcher model takes minutes.
func serveSearch(in io.Reader, out io.Writer, base string) error {
	return relay(in, &bridge{base: base, path: gateway.SearchMCPPath, title: "Magpie Web Search", client: &http.Client{Timeout: 5 * time.Minute}, out: out})
}

// serveVision passes each line to the gateway's image recognition server.
// A message may hold an image as a data URL, up to what the gateway takes
// (32 MiB), and a look by a slow model takes minutes. A relative path is
// in wd for analyze_image and in videos for read_video, "" where the
// caller's folder isn't known. A call its agent gives up on ends at the
// gateway too, with the program decoding its video.
func serveVision(in io.Reader, out io.Writer, base, wd, videos string, toLocal func(string) string) error {
	return relay(in, &bridge{base: base, path: gateway.VisionMCPPath, title: "Magpie Image Recognition", client: &http.Client{Timeout: 5 * time.Minute}, out: out,
		most: 32 << 20, cancel: true, fix: func(b []byte) []byte {
			return pathFrom(pathFrom(b, "analyze_image", "image", wd, toLocal), "read_video", "path", videos, toLocal)
		}})
}

// serveMemory passes each line to the gateway's memory server, with wd,
// the folder the agent started this in, the client name its initialize
// gave, and wd's project as found here: a gateway on another computer
// can't look in wd, and takes the project from these (#8880).
func serveMemory(in io.Reader, out io.Writer, base, wd string) error {
	b := withFolder(&bridge{base: base, path: gateway.MemoryMCPPath, title: "Magpie Memory", client: &http.Client{Timeout: time.Minute}, out: out}, wd)
	if p := memory.ProjectOf(wd); p != nil {
		folder := b.header
		b.header = func(h http.Header) {
			folder(h)
			h.Set(gateway.MemoryProjectKeyHeader, p.Key)
			h.Set(gateway.MemoryProjectNameHeader, p.Name)
			if len(p.Roots) > 0 {
				h.Set(gateway.MemoryProjectRootHeader, p.Roots[0])
			}
		}
	}
	return relay(in, b)
}

// withFolder sends b's messages with wd and the client name its
// initialize gave.
func withFolder(b *bridge, wd string) *bridge {
	var mu sync.Mutex
	client := ""
	b.fix = func(body []byte) []byte {
		// read in order, before the calls after it are passed on
		if name := clientName(body); name != "" {
			mu.Lock()
			client = name
			mu.Unlock()
		}
		return body
	}
	b.header = func(h http.Header) {
		if wd != "" {
			h.Set(gateway.MemoryCwdHeader, wd)
		}
		mu.Lock()
		defer mu.Unlock()
		if client != "" {
			h.Set(gateway.MemoryClientHeader, client)
		}
	}
	return b
}

// clientName is the client's name an initialize message gives, "" for
// any other message.
func clientName(b []byte) string {
	var m struct {
		Method string `json:"method"`
		Params struct {
			ClientInfo struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		} `json:"params"`
	}
	if json.Unmarshal(b, &m) != nil || m.Method != "initialize" {
		return ""
	}
	n := strings.TrimSpace(m.Params.ClientInfo.Name)
	if len(n) > 64 || strings.ContainsAny(n, "\r\n") {
		return ""
	}
	return n
}

// pathFrom gives the gateway a path it can open in arg of a call of tool.
// An absolute Linux path is mapped first, and a relative path is in wd.
func pathFrom(b []byte, tool, arg, wd string, toLocal func(string) string) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || string(m["method"]) != `"tools/call"` {
		return b
	}
	var p map[string]json.RawMessage
	var a map[string]json.RawMessage
	var name, path string
	if json.Unmarshal(m["params"], &p) != nil || json.Unmarshal(p["name"], &name) != nil || name != tool ||
		json.Unmarshal(p["arguments"], &a) != nil || json.Unmarshal(a[arg], &path) != nil {
		return b
	}
	path = strings.TrimSpace(path)
	local := path
	if toLocal != nil {
		local = wslFilePath(path, toLocal)
	}
	if local == path {
		if wd == "" || path == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "~") || strings.Contains(path[:min(len(path), 12)], ":") {
			return b // absolute, the home's, or a URL (data:, http:, file:) or a drive (C:)
		}
		local = filepath.Join(wd, path)
	}
	a[arg], _ = json.Marshal(local)
	p["arguments"], _ = json.Marshal(a)
	m["params"], _ = json.Marshal(p)
	out, err := json.Marshal(m)
	if err != nil {
		return b
	}
	return out
}

// callerSession is the browser session a message goes on in: the hub's
// caller's, which magpie's MCP router names in a call's _meta
// (gateway.HubSessionMeta) since it runs this one process for every agent
// behind it, else this process's own. Two agents behind the router then
// work in tabs of their own, as two given this server directly do.
func callerSession(b []byte, own string) string {
	var m struct {
		Method string `json:"method"`
		Params struct {
			Meta map[string]json.RawMessage `json:"_meta"`
		} `json:"params"`
	}
	var v string
	if json.Unmarshal(b, &m) != nil || m.Method != "tools/call" || json.Unmarshal(m.Params.Meta[gateway.HubSessionMeta], &v) != nil {
		return own
	}
	if v = strings.TrimSpace(v); v == "" {
		return own
	}
	return "hub:" + v
}

func relay(in io.Reader, s *bridge) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), max(s.most, 16<<20))
	var wg sync.WaitGroup
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		body := append([]byte(nil), line...)
		if s.fix != nil {
			body = s.fix(body)
		}
		if (s.stream || s.cancel) && m.Method == "notifications/cancelled" {
			s.cancelNotification(m.Params)
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		untrack := func() {}
		if (s.stream || s.cancel) && len(m.ID) > 0 {
			untrack = s.track(m.ID, cancel)
		}
		wg.Add(1)
		// calls run side by side, as an agent may send the next before the
		// last is answered (a ping during a long wait)
		go func() {
			defer wg.Done()
			defer untrack()
			defer cancel()
			// a fault in one call answers that call, and ends neither the
			// relay nor the app it may run in (Serve)
			defer func() {
				if p := recover(); p != nil && len(m.ID) > 0 {
					s.fail(m.ID, fmt.Sprintf("magpie: %v", p))
				}
			}()
			s.pass(ctx, m, body)
		}()
	}
	wg.Wait()
	return sc.Err()
}

// bridge passes one stdio session's messages to the gateway's server at
// path, title naming it when the gateway can't be reached; a session ""
// sends no session header. most is the longest line it reads (16 MiB when
// 0), and fix, when set, makes each message what the gateway is sent;
// header, when set, adds to each request's headers. stream, when set, asks
// for Streamable HTTP SSE responses and writes each event (such as
// notifications/progress) to out as it arrives, cancelling in-flight HTTP
// calls on notifications/cancelled; cancel does only the cancelling.
// keepSession, when set, sends on every
// request the Mcp-Session-Id the server answered initialize with, and
// initialized, when set, is told it once initialize is answered.
type bridge struct {
	base, path, title, session string
	stream, cancel             bool
	keepSession                bool
	initialized                func(sid string)
	sidMu                      sync.Mutex
	sid                        string
	client                     *http.Client
	mu                         sync.Mutex
	out                        io.Writer
	most                       int
	fix                        func([]byte) []byte
	header                     func(http.Header)
	cancelMu                   sync.Mutex
	cancels                    map[string]context.CancelFunc
}

func (s *bridge) track(id json.RawMessage, cancel context.CancelFunc) func() {
	key := string(bytes.TrimSpace(id))
	if key == "" || key == "null" {
		return func() {}
	}
	s.cancelMu.Lock()
	if s.cancels == nil {
		s.cancels = map[string]context.CancelFunc{}
	}
	s.cancels[key] = cancel
	s.cancelMu.Unlock()
	return func() {
		s.cancelMu.Lock()
		delete(s.cancels, key)
		s.cancelMu.Unlock()
	}
}

func (s *bridge) cancelNotification(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	key := string(bytes.TrimSpace(p.RequestID))
	if key == "" {
		return
	}
	s.cancelMu.Lock()
	cancel := s.cancels[key]
	s.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// mcpSession is the session the server gave, given is set when it is
// the first one.
func (s *bridge) mcpSession(given string) string {
	s.sidMu.Lock()
	defer s.sidMu.Unlock()
	if s.sid == "" {
		s.sid = strings.TrimSpace(given)
	}
	return s.sid
}

func (s *bridge) write(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.out.Write(append(bytes.TrimSpace(b), '\n'))
}

func (s *bridge) fail(id json.RawMessage, msg string) {
	if len(id) == 0 {
		return
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32603, "message": msg}})
	s.write(b)
}

func (s *bridge) readSSE(body io.Reader) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64<<10), max(s.most, 16<<20))
	var data bytes.Buffer
	flush := func() {
		if data.Len() == 0 {
			return
		}
		if b := bytes.TrimSpace(data.Bytes()); len(b) > 0 {
			s.write(b)
		}
		data.Reset()
	}
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if v, ok := strings.CutPrefix(line, "data:"); ok {
			v = strings.TrimPrefix(v, " ")
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(v)
		}
	}
	flush()
}

func (s *bridge) pass(ctx context.Context, m message, body []byte) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+s.path, bytes.NewReader(body))
	if err != nil {
		s.fail(m.ID, err.Error())
		return
	}
	r.Header.Set("Content-Type", "application/json")
	if s.stream {
		r.Header.Set("Accept", "application/json, text/event-stream")
	} else {
		r.Header.Set("Accept", "application/json")
	}
	// A non-loopback MAGPIE_ADDR requires the LAN sharing key, just like an
	// agent wired to that address. The built-in token is accepted only on
	// loopback and made every stdio MCP call fail with 401 otherwise. Only
	// this computer's own gateway gets the key: MAGPIE_GATEWAY naming
	// another computer is never handed it (agent.ClientKeyAt)
	r.Header.Set("Authorization", "Bearer "+agent.ClientKeyAt(s.base))
	if s.session != "" {
		r.Header.Set(gateway.BrowserSessionHeader, callerSession(body, s.session))
	}
	if s.header != nil {
		s.header(r.Header)
	}
	if s.keepSession {
		if sid := s.mcpSession(""); sid != "" {
			r.Header.Set("Mcp-Session-Id", sid)
		}
	}
	resp, err := s.client.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		s.fail(m.ID, "magpie isn't running, so "+s.title+" can't be reached: start magpie ("+err.Error()+")")
		return
	}
	defer resp.Body.Close()
	if s.keepSession && m.Method == "initialize" && resp.StatusCode == http.StatusOK {
		if sid := s.mcpSession(resp.Header.Get("Mcp-Session-Id")); sid != "" && s.initialized != nil {
			s.initialized(sid)
		}
	}
	if resp.StatusCode == http.StatusOK && s.stream && strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		s.readSSE(resp.Body)
		return
	}
	b := readReply(resp)
	if len(m.ID) == 0 || resp.StatusCode == http.StatusAccepted {
		return
	}
	if resp.StatusCode != http.StatusOK {
		s.fail(m.ID, fmt.Sprintf("magpie answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b))))
		return
	}
	s.write(b)
}

// replyMost is the most of an answer that is passed on.
const replyMost = 128 << 20

// readReply is resp's body as far as it came, read into a buffer of its
// length when the gateway says it: an answer with a picture in it is
// megabytes, and a buffer grown to that is written over several times.
func readReply(resp *http.Response) []byte {
	in := io.LimitReader(resp.Body, replyMost)
	if resp.ContentLength <= 0 || resp.ContentLength > replyMost {
		b, _ := io.ReadAll(in)
		return b
	}
	b := make([]byte, resp.ContentLength)
	n, _ := io.ReadFull(in, b)
	return b[:n]
}
