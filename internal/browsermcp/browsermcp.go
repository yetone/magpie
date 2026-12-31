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
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/imagemcp"
	"github.com/yetone/magpie/internal/mcprelay"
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
	return mcprelay.Settings(in, out, with(base))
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
	return mcprelay.Mailbox(in, out, with(base), wd)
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
	var fix func([]byte) []byte
	if toLocal != nil {
		fix = func(b []byte) []byte { return artifactPaths(b, toLocal) }
	}
	return mcprelay.Artifacts(in, out, with(base), wd, fix)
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
	return mcprelay.Sessions(in, out, with(base))
}

func gatewayBase() string {
	base := strings.TrimRight(os.Getenv("MAGPIE_GATEWAY"), "/")
	if base == "" {
		base = gateway.URL()
	}
	return base
}

func serve(in io.Reader, out io.Writer, base string) error {
	return mcprelay.Browser(in, out, with(base))
}

// serveSearch passes each line to the gateway's web search server. A
// search that reads a page through a slow searcher model takes minutes.
func serveSearch(in io.Reader, out io.Writer, base string) error {
	return mcprelay.Search(in, out, with(base))
}

// serveVision maps a path of a WSL agent through toLocal, nil for another.
func serveVision(in io.Reader, out io.Writer, base, wd, videos string, toLocal func(string) string) error {
	var fix func(string) string
	if toLocal != nil {
		fix = func(p string) string { return wslFilePath(p, toLocal) }
	}
	return mcprelay.Vision(in, out, with(base), wd, videos, fix)
}

// serveMemory passes each line to the gateway's memory server, with wd,
// the folder the agent started this in, the client name its initialize
// gave, and wd's project as found here: a gateway on another computer
// can't look in wd, and takes the project from these (#8880).
func serveMemory(in io.Reader, out io.Writer, base, wd string) error {
	return mcprelay.Memory(in, out, with(base), wd)
}
