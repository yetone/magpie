package mcprelay

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gitdir"
)

// Where the gateway serves its own MCP servers, and the fields and keys
// their relays send. internal/gateway names each of them again beside the
// server it is of, from here.
const (
	BrowserPath   = "/mcp/magpie/browser"
	SearchPath    = "/mcp/magpie/web-search"
	VisionPath    = "/mcp/magpie/vision"
	MemoryPath    = "/mcp/magpie/memory"
	SessionsPath  = "/mcp/magpie/sessions"
	SettingsPath  = "/mcp/magpie/settings"
	MailboxPath   = "/mcp/magpie/mailbox"
	ArtifactsPath = "/mcp/magpie/artifacts"

	BrowserSessionHeader = "X-Magpie-Browser-Session"
	CwdHeader            = "X-Magpie-Cwd"
	ClientHeader         = "X-Magpie-Mcp-Client"
	ProjectKeyHeader     = "X-Magpie-Memory-Project-Key"
	ProjectNameHeader    = "X-Magpie-Memory-Project-Name"
	ProjectRootHeader    = "X-Magpie-Memory-Project-Root"

	// CallerSessionMeta is the _meta key a call carries its caller's
	// session in (gateway.HubSessionMeta).
	CallerSessionMeta = "magpie/session"
)

// With is what the program a relay runs in gives it: the gateway's
// address, the key it is sent, asked for each request, how a message is
// sent, an answer waited for no longer than timeout, and random bytes.
type With struct {
	Base   string
	Key    func(base string) string
	Ask    func(timeout time.Duration) Ask
	Random func(b []byte) error
}

func (w With) bridge(out io.Writer, path, title string, timeout time.Duration) *Bridge {
	return &Bridge{Base: w.Base, Path: path, Title: title, Key: w.Key, Ask: w.Ask(timeout), Out: out}
}

// Names are the servers Serve knows, as `magpie mcp <name>` takes them.
var Names = []string{"browser", "search", "vision", "memory", "sessions", "settings", "mailbox", "artifacts"}

// Serve is `magpie mcp <name>` without arguments, started in wd: it
// passes in's messages on until in ends. ok is false for a name it isn't.
func Serve(name string, in io.Reader, out io.Writer, wd string, w With) (ok bool, err error) {
	switch name {
	case "browser":
		return true, Browser(in, out, w)
	case "search":
		return true, Search(in, out, w)
	case "vision":
		return true, Vision(in, out, w, wd, wd, nil)
	case "memory":
		return true, Memory(in, out, w, wd)
	case "sessions":
		return true, Sessions(in, out, w)
	case "settings":
		return true, Settings(in, out, w)
	case "mailbox":
		return true, Mailbox(in, out, w, wd)
	case "artifacts":
		return true, Artifacts(in, out, w, wd, nil)
	}
	return false, nil
}

// Browser passes each line to the gateway's browser server, as one session
// of its own.
func Browser(in io.Reader, out io.Writer, w With) error {
	id := make([]byte, 8)
	if err := w.Random(id); err != nil {
		return err
	}
	b := w.bridge(out, BrowserPath, "Magpie Browser", 2*time.Minute)
	b.Session = "stdio-" + hex.EncodeToString(id)
	return Relay(in, b)
}

// Search passes each line to the gateway's web search server. A search
// that reads a page through a slow searcher model takes minutes.
func Search(in io.Reader, out io.Writer, w With) error {
	return Relay(in, w.bridge(out, SearchPath, "Magpie Web Search", 5*time.Minute))
}

// Vision passes each line to the gateway's image recognition server. A
// message may hold an image as a data URL, up to what the gateway takes
// (32 MiB), and a look by a slow model takes minutes. A relative path is
// in wd for analyze_image and in videos for read_video, "" where the
// caller's folder isn't known. A call its agent gives up on ends at the
// gateway too, with the program decoding its video.
func Vision(in io.Reader, out io.Writer, w With, wd, videos string, toLocal func(string) string) error {
	b := w.bridge(out, VisionPath, "Magpie Image Recognition", 5*time.Minute)
	b.Most, b.Cancel = 32<<20, true
	b.Fix = func(m []byte) []byte {
		return PathFrom(PathFrom(m, "analyze_image", "image", wd, toLocal), "read_video", "path", videos, toLocal)
	}
	return Relay(in, b)
}

// Memory passes each line to the gateway's memory server, with wd, the
// folder the agent started this in, the client name its initialize gave,
// and wd's project as found here: a gateway on another computer can't look
// in wd, and takes the project from these (#8880).
func Memory(in io.Reader, out io.Writer, w With, wd string) error {
	b := withFolder(w.bridge(out, MemoryPath, "Magpie Memory", time.Minute), wd)
	if p := gitdir.ProjectOf(wd); p != nil {
		folder := b.Header
		b.Header = func(set func(name, value string)) {
			folder(set)
			set(ProjectKeyHeader, p.Key)
			set(ProjectNameHeader, p.Name)
			if len(p.Roots) > 0 {
				set(ProjectRootHeader, p.Roots[0])
			}
		}
	}
	return Relay(in, b)
}

// Sessions passes each line to the gateway's sessions server.
func Sessions(in io.Reader, out io.Writer, w With) error {
	return Relay(in, w.bridge(out, SessionsPath, "Magpie Sessions", time.Minute))
}

// Settings passes each line to the gateway's settings server.
func Settings(in io.Reader, out io.Writer, w With) error {
	return Relay(in, w.bridge(out, SettingsPath, "Magpie Settings", time.Minute))
}

// Mailbox passes each line to the gateway's mailbox server, with wd and
// the client's name.
func Mailbox(in io.Reader, out io.Writer, w With, wd string) error {
	b := withFolder(w.bridge(out, MailboxPath, "Magpie Mailbox", 10*time.Minute), wd)
	b.Stream = true
	return Relay(in, b)
}

// Artifacts passes each line to the gateway's artifacts server, with wd
// and the client's name. fix, when set, makes each message what the
// gateway is sent.
func Artifacts(in io.Reader, out io.Writer, w With, wd string, fix func([]byte) []byte) error {
	b := withFolder(w.bridge(out, ArtifactsPath, "Magpie Artifacts", 3*time.Minute), wd)
	b.Most = 96 << 20
	if fix != nil {
		rememberClient := b.Fix
		b.Fix = func(m []byte) []byte { return fix(rememberClient(m)) }
	}
	return Relay(in, b)
}

// withFolder sends b's messages with wd and the client name its
// initialize gave.
func withFolder(b *Bridge, wd string) *Bridge {
	var mu sync.Mutex
	client := ""
	b.Fix = func(body []byte) []byte {
		// read in order, before the calls after it are passed on
		if name := ClientName(body); name != "" {
			mu.Lock()
			client = name
			mu.Unlock()
		}
		return body
	}
	b.Header = func(set func(name, value string)) {
		if wd != "" {
			set(CwdHeader, wd)
		}
		mu.Lock()
		defer mu.Unlock()
		if client != "" {
			set(ClientHeader, client)
		}
	}
	return b
}

// ClientName is the client's name an initialize message gives, "" for
// any other message.
func ClientName(b []byte) string {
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

// PathFrom gives the gateway a path it can open in arg of a call of tool.
// toLocal, when set, maps the path first (a WSL agent's absolute Linux
// path), and a relative path is in wd.
func PathFrom(b []byte, tool, arg, wd string, toLocal func(string) string) []byte {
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
		local = toLocal(path)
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

// CallerSession is the browser session a message goes on in: the hub's
// caller's, which magpie's MCP router names in a call's _meta
// (CallerSessionMeta) since it runs this one process for every agent
// behind it, else this process's own. Two agents behind the router then
// work in tabs of their own, as two given this server directly do.
func CallerSession(b []byte, own string) string {
	var m struct {
		Method string `json:"method"`
		Params struct {
			Meta map[string]json.RawMessage `json:"_meta"`
		} `json:"params"`
	}
	var v string
	if json.Unmarshal(b, &m) != nil || m.Method != "tools/call" || json.Unmarshal(m.Params.Meta[CallerSessionMeta], &v) != nil {
		return own
	}
	if v = strings.TrimSpace(v); v == "" {
		return own
	}
	return "hub:" + v
}
