// Package tuitools gives an agent run in its own terminal the caller's
// tools. RunMCP is the small stdio MCP server the agent starts (Claude
// Code's interactive mode and -p runs, Grok, and every agent a plugin
// drives through `magpie tui-helper`); it hands each tool call back to the
// one who started the run, over an HTTP callback, and holds the call until
// that one answers. Bridge is that callback for a run magpie's gateway
// doesn't hold itself: tui-helper's.
package tuitools

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"
)

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type callbackRequest struct {
	ToolCallID string          `json:"tool_call_id"`
	Name       string          `json:"name"`
	Arguments  json.RawMessage `json:"arguments"`
}

type callbackResponse struct {
	Content any  `json:"content"`
	IsError bool `json:"is_error,omitempty"`
	// Tools, when set, replace the tools offered: the client loaded one
	// mid-turn (Claude Code's ToolSearch)
	Tools []tool `json:"tools,omitempty"`
}

// listWait is how long a call's answer waits for Claude Code to list the
// tools again, once told they changed.
var listWait = 5 * time.Second

// Command is the hidden subcommand that runs RunMCP for any agent. Claude
// Code's runs name it by its first name, claudetui.MCPCommand.
const Command = "mcp-helper"

// RunMCP runs the hidden stdio MCP subprocess. args are callback URL and tools
// JSON path, and for Claude Code's interactive mode a file written once
// Claude Code has listed the tools, which its first message waits for
// (claudetui.MCPCommand); or, for an agent whose MCP servers are set once for every run
// (Grok), MAGPIE_MCP_CALLBACK and MAGPIE_MCP_TOOLS in the environment it
// hands down. It intentionally implements only the MCP methods Claude Code needs.
func RunMCP(args []string) error {
	// One P, as tui-helper's: the server answers one agent's tool calls a
	// line at a time, and each waits on magpie, not on a core. On a P a
	// core (GOMAXPROCS's default) its idle Ps kept threads of their own:
	// on a test Mac with 18 cores an idle server ran 7-12 threads and 16-18
	// MB of footprint, on one P 4 threads and 15 MB.
	runtime.GOMAXPROCS(1)
	if len(args) == 0 && os.Getenv("MAGPIE_MCP_CALLBACK") != "" {
		args = []string{os.Getenv("MAGPIE_MCP_CALLBACK"), os.Getenv("MAGPIE_MCP_TOOLS")}
	}
	if len(args) != 2 && len(args) != 3 {
		return errors.New("claude MCP helper expects callback URL and tools file")
	}
	callbackURL, toolsPath := args[0], args[1]
	var listedOnce sync.Once
	listedFile := func() {}
	if len(args) == 3 {
		listedFile = func() {
			listedOnce.Do(func() { _ = os.WriteFile(args[2], nil, 0o600) })
		}
	}
	if !strings.HasPrefix(callbackURL, "http://") && !strings.HasPrefix(callbackURL, "https://") {
		// the file magpie wrote it in, which keeps its token off the
		// command line
		b, err := os.ReadFile(callbackURL)
		if err != nil {
			return err
		}
		callbackURL = strings.TrimSpace(string(b))
	}
	b, err := os.ReadFile(toolsPath)
	if err != nil {
		return err
	}
	var tools []tool
	if err := json.Unmarshal(b, &tools); err != nil {
		return fmt.Errorf("read MCP tools: %w", err)
	}

	// a tools/call intentionally blocks until the agent returns its result.
	// The callback is magpie on this computer, never through a proxy: the
	// agent hands down the *_PROXY magpie gave it for its vendor, and a
	// gateway on a LAN or Tailscale address isn't in its NO_PROXY, so the
	// call went to the proxy, which reset it or couldn't reach back, and
	// the tool call never reached the run (#2440).
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.Proxy = nil
	client := &http.Client{Transport: direct}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<10), 16<<20)
	enc := json.NewEncoder(os.Stdout)
	var outMu sync.Mutex
	respond := func(v any) {
		outMu.Lock()
		_ = enc.Encode(v)
		outMu.Unlock()
	}
	// listed is closed by the next tools/list, once the tools changed
	var toolsMu sync.Mutex
	var listed chan struct{}
	retool := func(next []tool) {
		toolsMu.Lock()
		if reflect.DeepEqual(next, tools) {
			toolsMu.Unlock()
			return
		}
		tools = next
		done := make(chan struct{})
		listed = done
		toolsMu.Unlock()
		respond(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
		select {
		case <-done:
		case <-time.After(listWait):
		}
	}

	for in.Scan() {
		var req rpcRequest
		if json.Unmarshal(in.Bytes(), &req) != nil {
			continue
		}
		// Notifications have no id and must not receive a response.
		if len(req.ID) == 0 {
			continue
		}
		go func(req rpcRequest) {
			result := any(nil)
			var rpcErr any
			switch req.Method {
			case "initialize":
				result = map[string]any{
					"protocolVersion": "2025-06-18",
					"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
					"serverInfo":      map[string]any{"name": "tools", "version": "1"},
				}
			case "tools/list":
				toolsMu.Lock()
				result = map[string]any{"tools": tools}
				if listed != nil {
					// answered before the calls waiting on it go on
					defer close(listed)
					listed = nil
				}
				toolsMu.Unlock()
			case "tools/call":
				var p struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
					Meta      map[string]any  `json:"_meta"`
				}
				if err := json.Unmarshal(req.Params, &p); err != nil {
					rpcErr = map[string]any{"code": -32602, "message": err.Error()}
					break
				}
				// Claude Code names the call it is making; an agent that does
				// not (Cursor) gets an id of the helper's own.
				id, _ := p.Meta["claudecode/toolUseId"].(string)
				if id == "" {
					id = newCallID()
				}
				payload, _ := json.Marshal(callbackRequest{ToolCallID: id, Name: p.Name, Arguments: p.Arguments})
				httpReq, _ := http.NewRequest(http.MethodPost, callbackURL, bytes.NewReader(payload))
				httpReq.Header.Set("Content-Type", "application/json")
				res, err := client.Do(httpReq)
				if err != nil {
					rpcErr = map[string]any{"code": -32000, "message": err.Error()}
					break
				}
				body, _ := io.ReadAll(io.LimitReader(res.Body, 32<<20))
				res.Body.Close()
				if res.StatusCode != http.StatusOK {
					rpcErr = map[string]any{"code": -32000, "message": string(body)}
					break
				}
				var cb callbackResponse
				if err := json.Unmarshal(body, &cb); err != nil {
					rpcErr = map[string]any{"code": -32000, "message": err.Error()}
					break
				}
				if len(cb.Tools) > 0 {
					// Claude Code takes up the tools before the result: its
					// next request offers them
					retool(cb.Tools)
				}
				result = map[string]any{"content": cb.Content, "isError": cb.IsError}
			default:
				rpcErr = map[string]any{"code": -32601, "message": "method not found"}
			}
			response := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID)}
			if rpcErr != nil {
				response["error"] = rpcErr
			} else {
				response["result"] = result
			}
			respond(response)
			if req.Method == "tools/list" {
				// after the answer: Claude Code has the tools as the
				// interactive mode's first message is sent
				listedFile()
			}
		}(req)
	}
	return in.Err()
}

func newCallID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "call_" + hex.EncodeToString(b[:])
}
