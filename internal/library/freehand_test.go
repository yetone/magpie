package library

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// FreeHand keeps its MCP servers under mcp_servers in the same config.json
// magpie sets its model in, and reads that file with json.loads
// (freehand/mcp.py, freehand/session.py). An agent plugin may name its
// format.
const freehandToy = `
export const agent = {
  id: "fh", name: "FH", dir: "~/.fh", config: "~/.fh/config.json", model: "model",
  library: { instructions: "~/.fh/AGENTS.md", mcp: "~/.fh/config.json", mcpFormat: "freehand", skills: "~/.fh/skills" },
};
`

func TestFreehandPluginMCP(t *testing.T) {
	h := sandbox(t)
	plugAgents(t, h, freehandToy)
	p := filepath.Join(h, ".fh", "config.json")
	write(t, p, `{"model":"m","gateway":{"api_base":"https://gw.example/v1","api_key_env":"K"},"theme":"dark","mcp_servers":{"mine":{"command":"uvx","args":["mine-mcp"],"note":"keep"}}}`)

	tg := targetByID("fh")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != p || tg.MCP.Format != fmtFreehand {
		t.Fatalf("target: %+v", tg)
	}

	agents := []string{"fh"}
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"K": "V", "TOKEN": "${FH_TOKEN}"}, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${FH_TOKEN}"}, Agents: agents}
	for _, s := range []Server{stdio, web} {
		ok(t)(SaveServer("", s))
	}

	raw := read(t, p)
	if !json.Valid([]byte(raw)) {
		t.Fatalf("FreeHand's file is not JSON:\n%s", raw)
	}
	var f struct {
		Model   string                    `json:"model"`
		Gateway map[string]any            `json:"gateway"`
		Theme   string                    `json:"theme"`
		Servers map[string]map[string]any `json:"mcp_servers"`
	}
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatal(err)
	}
	if f.Model != "m" || f.Theme != "dark" || f.Gateway["api_base"] != "https://gw.example/v1" || f.Gateway["api_key_env"] != "K" {
		t.Errorf("keys FreeHand already had changed: %+v\n%s", f, raw)
	}
	for name, s := range f.Servers {
		for _, k := range []string{"type", "transport"} {
			if _, ok := s[k]; ok {
				t.Errorf("%s names %q, which FreeHand reads in no entry:\n%s", name, k, raw)
			}
		}
	}
	if fs := f.Servers["fs"]; fs["command"] != "npx" {
		t.Errorf("fs: %v", fs)
	} else if env, _ := fs["env"].(map[string]any); env["K"] != "V" || env["TOKEN"] != "${FH_TOKEN}" {
		t.Errorf("fs env, the reference as written: %v", fs)
	}
	if w := f.Servers["web"]; w["url"] != "https://example.com/mcp" {
		t.Errorf("web: %v", w)
	} else if hd, _ := w["headers"].(map[string]any); hd["Authorization"] != "Bearer ${FH_TOKEN}" {
		t.Errorf("web headers, the reference as written: %v", w)
	}
	if mine := f.Servers["mine"]; mine["command"] != "uvx" || mine["note"] != "keep" {
		t.Errorf("the user's server: %v", mine)
	}

	read1, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{stdio, web} {
		if s := read1[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote servers that are as the library has them:\n%s", read(t, p))
	}

	// FreeHand speaks streamable HTTP to a url and names no SSE
	if err := tg.MCP.supports(&Server{Transport: "sse"}); !errors.Is(err, errNoSSE) {
		t.Errorf("sse: %v", err)
	}
	u, _ := tg.MCP.decode("by-url", map[string]any{"url": "https://example.com/mcp"})
	if u == nil || u.Transport != "http" {
		t.Errorf("a url reads as streamable HTTP, got %+v", u)
	}

	for _, s := range []string{"fs", "web"} {
		ok(t)(RemoveServer(s))
	}
	after, _ := tg.MCP.read()
	if len(after) != 1 || after["mine"] == nil {
		t.Errorf("after removing magpie's servers: %+v", after)
	}
	raw = read(t, p)
	if !json.Valid([]byte(raw)) {
		t.Fatalf("FreeHand's file after removal is not JSON:\n%s", raw)
	}
	for _, want := range []string{`"model"`, `"gateway"`, `"api_base"`, `"theme"`, `"note"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("lost %s:\n%s", want, raw)
		}
	}
}

// A key the user adds to an entry magpie wrote, FreeHand's own
// "persistent" or a "cwd", stays when magpie writes the entry again.
func TestFreehandKeepsUsersKeysOnItsEntry(t *testing.T) {
	h := sandbox(t)
	plugAgents(t, h, freehandToy)
	p := filepath.Join(h, ".fh", "config.json")
	write(t, p, `{"model":"m"}`)
	s := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"a"}, Agents: []string{"fh"}}
	ok(t)(SaveServer("", s))

	var doc map[string]any
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	fs := doc["mcp_servers"].(map[string]any)["fs"].(map[string]any)
	fs["persistent"], fs["cwd"] = true, "/w"
	b, _ := json.Marshal(doc)
	write(t, p, string(b))

	s.Args = []string{"b"}
	ok(t)(SaveServer("fs", s))
	ok(t)(Sync())
	var got struct {
		Model   string                    `json:"model"`
		Servers map[string]map[string]any `json:"mcp_servers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &got); err != nil {
		t.Fatal(err)
	}
	e := got.Servers["fs"]
	if e["persistent"] != true || e["cwd"] != "/w" || got.Model != "m" {
		t.Errorf("the user's keys:\n%s", read(t, p))
	}
	if a, _ := e["args"].([]any); len(a) != 1 || a[0] != "b" {
		t.Errorf("args not rewritten:\n%s", read(t, p))
	}
}
