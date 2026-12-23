package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/tooldefaults"
)

// The arguments a call leaves out that the user keeps defaults for in the
// Library (tooldefaults) are filled in on every route a tool is reached
// by: the hub's in the library (theHub.Call) or, for a route of the
// gateway's own, in hubOwnRun; the plugin tools' in toolsMCPRun; and the
// relays', /mcp/<name> and /mcp/run/<name>, here.

// ServerToolDefaults are the defaults of the Library's server called
// name, PluginToolDefaults those of the server of the plugin of that name
// (plugin.Name); nil for none, and until the library sets them.
var (
	ServerToolDefaults func(name string) *tooldefaults.Server
	PluginToolDefaults func(plugin string) tooldefaults.Tools
)

// pluginDefaults are the defaults of t's plugin, checked against t.
func pluginDefaults(t mcpTool) *tooldefaults.Server {
	if PluginToolDefaults == nil {
		return nil
	}
	return &tooldefaults.Server{Defaults: PluginToolDefaults(plugin.Name(t.spec)), Args: func(context.Context, string) tooldefaults.Args {
		return tooldefaults.Parse(t.Schema)
	}}
}

// mcpFillDefaults is r, a request to the relayed server called name, with
// the arguments its tools/call leaves out filled in, and the writer to
// answer it through, which lets a tools/list's tools do without them
// (tooldefaults.Relax). end is called once the answer is written; ok is
// false when it answered r itself. A request to a server with no defaults
// is passed as it is, unread.
func mcpFillDefaults(w http.ResponseWriter, r *http.Request, name string) (_ http.ResponseWriter, _ *http.Request, end func(), ok bool) {
	var d *tooldefaults.Server
	if ServerToolDefaults != nil && r.Method == http.MethodPost {
		d = ServerToolDefaults(name)
	}
	if d == nil {
		return w, r, func() {}, true
	}
	body, ok := readMCPBody(w, r, 32<<20)
	if !ok {
		return nil, nil, nil, false
	}
	lists := false
	body = eachMessage(body, func(m map[string]json.RawMessage) bool {
		switch rawString(m["method"]) {
		case "tools/list":
			lists = true
		case "tools/call":
			return fillCall(r, d, m)
		}
		return false
	})
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	if !lists {
		return w, r, func() {}, true
	}
	f := &mcpToolsFilter{w: w, edit: func(b []byte) ([]byte, bool) { return relaxTools(b, d) }}
	return f, r, f.finish, true
}

// fillCall fills in the arguments the tools/call m leaves out, and is
// whether it changed. A client of the MCP versions with no initialize
// says some arguments in headers too (x-mcp-header), which the server
// holds to the body: r is given those of what was filled in.
func fillCall(r *http.Request, d *tooldefaults.Server, m map[string]json.RawMessage) bool {
	var p map[string]json.RawMessage
	if json.Unmarshal(m["params"], &p) != nil || p == nil {
		return false
	}
	args, headers := d.Fill(r.Context(), rawString(p["name"]), p["arguments"])
	if bytes.Equal(args, p["arguments"]) {
		return false
	}
	p["arguments"] = args
	b, err := json.Marshal(p)
	if err != nil {
		return false
	}
	m["params"] = b
	if r.Header.Get("Mcp-Method") != "" {
		for k, v := range headers {
			r.Header.Set("Mcp-Param-"+k, v)
		}
	}
	return true
}

// relaxTools is b, a JSON-RPC message or a batch of them, with a
// tools/list's tools as d relaxes them, and whether any changed.
func relaxTools(b []byte, d *tooldefaults.Server) ([]byte, bool) {
	return editListedTools(b, func(raw json.RawMessage) (json.RawMessage, bool) {
		var tools []json.RawMessage
		if json.Unmarshal(raw, &tools) != nil {
			return raw, false
		}
		changed := false
		for i, t := range tools {
			var spec map[string]json.RawMessage
			if json.Unmarshal(t, &spec) != nil {
				continue
			}
			tool := rawString(spec["name"])
			schema := spec["inputSchema"]
			spec = d.Relax(tool, spec)
			if bytes.Equal(spec["inputSchema"], schema) {
				continue
			}
			if out, err := json.Marshal(spec); err == nil {
				tools[i], changed = out, true
			}
		}
		if !changed {
			return raw, false
		}
		out, err := json.Marshal(tools)
		return out, err == nil
	})
}

// eachMessage is body, a JSON-RPC message or a batch of them, with each as
// edit leaves it; body itself when edit changed none, or it isn't one.
func eachMessage(body []byte, edit func(map[string]json.RawMessage) (changed bool)) []byte {
	one := func(b []byte) []byte {
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil || m == nil || !edit(m) {
			return b
		}
		out, err := json.Marshal(m)
		if err != nil {
			return b
		}
		return out
	}
	t := bytes.TrimSpace(body)
	if len(t) == 0 || t[0] != '[' {
		return one(body)
	}
	var msgs []json.RawMessage
	if json.Unmarshal(t, &msgs) != nil {
		return body
	}
	changed := false
	for i, m := range msgs {
		if out := one(m); !bytes.Equal(out, m) {
			msgs[i], changed = out, true
		}
	}
	if !changed {
		return body
	}
	out, err := json.Marshal(msgs)
	if err != nil {
		return body
	}
	return out
}

func rawString(b json.RawMessage) string {
	var s string
	json.Unmarshal(b, &s)
	return s
}
