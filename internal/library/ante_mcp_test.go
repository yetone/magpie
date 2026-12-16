package library

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
)

// Library → MCP reaches Ante (taktoshilite on X): its servers go into
// ~/.ante/mcp.json under mcpServers, the file every profile shares and
// Ante never writes, in its own shape: command/args/env or url/headers,
// no type or transport, ${NAME} kept as written, a call's timeout in
// milliseconds, no SSE, and the user's own entries and fields kept
// (docs.antigma.ai, extend/mcp).
func TestAnteMCP(t *testing.T) {
	h := sandbox(t)
	t.Setenv("ANTE_HOME", "")
	holdCLI(t, h, "ante")
	settings := filepath.Join(h, ".ante", "settings.json")
	write(t, settings, `{"channel":"stable","mcp_servers":{"theirs":{"url":"https://theirs.example/mcp"}}}`)
	p := filepath.Join(h, ".ante", "mcp.json")
	write(t, p, `{
  "mcpServers": {
    "mine": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"],
      "enabled_tools": ["read_text_file"],
      "timeout": 120000
    }
  }
}`)
	tg := targetByID("ante")
	if tg == nil || tg.MCP == nil {
		t.Fatalf("ante has no MCP target: %+v", tg)
	}
	if tg.MCP.Path != p || tg.MCP.Format != fmtAnte {
		t.Errorf("mcp: %+v", tg.MCP)
	}
	if id, err := Takes("ante", "mcp"); id != "ante" || err != nil {
		t.Errorf("Takes(ante, mcp): %q %v", id, err)
	}

	agents := []string{"ante"}
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"GITHUB_TOKEN": "${GITHUB_TOKEN}"}, CallTimeout: 300, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}, Agents: agents}
	for _, s := range []Server{stdio, web} {
		ok(t)(SaveServer("", s))
	}

	var f struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatalf("%v:\n%s", err, read(t, p))
	}
	for name, s := range f.Servers {
		for _, k := range []string{"type", "transport"} {
			if _, ok := s[k]; ok {
				t.Errorf("%s has %q, which Ante ignores and its v0.4 notes say to remove:\n%s", name, k, read(t, p))
			}
		}
	}
	if fs := f.Servers["fs"]; fs["command"] != "npx" || fs["timeout"] != float64(300000) {
		t.Errorf("fs: %v", fs)
	} else if e, _ := fs["env"].(map[string]any); e["GITHUB_TOKEN"] != "${GITHUB_TOKEN}" {
		t.Errorf("fs env, ${NAME} as written: %v", fs)
	}
	if w := f.Servers["web"]; w["url"] != "https://example.com/mcp" {
		t.Errorf("web: %v", w)
	} else if hd, _ := w["headers"].(map[string]any); hd["Authorization"] != "Bearer ${TOKEN}" {
		t.Errorf("web headers, ${NAME} as written: %v", w)
	}
	if m := f.Servers["mine"]; m["command"] != "npx" || m["enabled_tools"] == nil || m["timeout"] != float64(120000) {
		t.Errorf("the user's entry kept: %v", m)
	}
	if got := read(t, settings); got != `{"channel":"stable","mcp_servers":{"theirs":{"url":"https://theirs.example/mcp"}}}` {
		t.Errorf("settings.json, the file ante mcp add writes, was changed:\n%s", got)
	}

	// read back, and left as they are by a sync that changes nothing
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

	// legacy HTTP+SSE is unsupported; a url is streamable HTTP
	if err := tg.MCP.supports(&Server{Transport: "sse"}); !errors.Is(err, errNoSSE) {
		t.Errorf("sse: %v", err)
	}
	if err := tg.MCP.supports(&Server{Transport: "http"}); err != nil {
		t.Errorf("http: %v", err)
	}
	u, _ := tg.MCP.decode("by-url", map[string]any{"url": "https://example.com/mcp", "type": "sse"})
	if u == nil || u.Transport != "http" {
		t.Errorf("a url reads as streamable HTTP, got %+v", u)
	}

	for _, s := range []string{"fs", "web"} {
		ok(t)(RemoveServer(s))
	}
	after, _ := tg.MCP.read()
	if len(after) != 1 || after["mine"] == nil {
		t.Errorf("after: %+v\n%s", after, read(t, p))
	}
	if got := read(t, p); !strings.Contains(got, `"enabled_tools"`) || !strings.Contains(got, "120000") {
		t.Errorf("lost the user's fields:\n%s", got)
	}
}

// ANTE_HOME moves Ante's folder, mcp.json with it.
func TestAnteMCPFollowsAnteHome(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, "elsewhere", "ante")
	t.Setenv("ANTE_HOME", dir)
	write(t, filepath.Join(dir, "settings.json"), "{}")
	holdCLI(t, h, "ante")
	tg := targetByID("ante")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != filepath.Join(dir, "mcp.json") {
		t.Fatalf("ante's mcp.json under ANTE_HOME: %+v", tg)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"@mcp/fs"}, Agents: []string{"ante"}}))
	if !strings.Contains(read(t, filepath.Join(dir, "mcp.json")), "@mcp/fs") {
		t.Errorf("not given under ANTE_HOME:\n%s", read(t, filepath.Join(dir, "mcp.json")))
	}
	if got := read(t, filepath.Join(h, ".ante", "mcp.json")); got != "" {
		t.Errorf("written to ~/.ante too:\n%s", got)
	}
}

// An Ante in a WSL distro is given its servers in the distro's
// ~/.ante/mcp.json, as any agent that keeps all it is given in its own
// folder (ownFolder).
func TestAnteMCPInWSL(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	home := filepath.Join(root, "home", "me")
	write(t, filepath.Join(home, ".ante", "settings.json"), "{}\n")
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu-24.04": "home:/home/me\ndir:.ante\n",
	}, map[string]string{"Ubuntu-24.04": root}))
	id := "ante@wsl:Ubuntu-24.04"
	tg := targetByID(id)
	if tg == nil || tg.MCP == nil {
		t.Fatalf("%s has no MCP target: %+v (targets %v)", id, tg, ids(Targets()))
	}
	if tg.MCP.Path != filepath.Join(home, ".ante", "mcp.json") || tg.MCP.Format != fmtAnte || !tg.MCP.WSL {
		t.Errorf("%s: %+v", id, tg.MCP)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"@mcp/fs"}, Agents: []string{id}}))
	if !strings.Contains(read(t, filepath.Join(home, ".ante", "mcp.json")), "@mcp/fs") {
		t.Errorf("not given in the distro:\n%s", read(t, filepath.Join(home, ".ante", "mcp.json")))
	}
}

// With the MCP router on, Ante is given the one magpie entry, a
// streamable-HTTP url to the hub's address for ante, and the Library's
// servers' own entries go; its own entries stay (taktoshilite on X asked
// for the router by name).
func TestAnteMCPRouter(t *testing.T) {
	h := hubSandbox(t)
	t.Setenv("ANTE_HOME", "")
	holdCLI(t, h, "ante")
	p := filepath.Join(h, ".ante", "mcp.json")
	write(t, p, `{"mcpServers": {"mine": {"command": "x", "enabled_tools": ["a"]}}}`)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"ante"}}))
	r, err := SetMCPHub(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range r.Problems {
		if pr.Agent == "ante" {
			t.Errorf("problem: %+v", pr)
		}
	}
	var f struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatalf("%v:\n%s", err, read(t, p))
	}
	m := f.Servers["magpie"]
	if u, _ := m["url"].(string); !strings.HasSuffix(u, gateway.HubMCPPath+"ante") || f.Servers["fs"] != nil || f.Servers["mine"] == nil {
		t.Fatalf("ante with the router on:\n%s", read(t, p))
	}
	if _, ok := m["type"]; ok {
		t.Errorf("the router's entry has a type Ante ignores: %v", m)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.ID == "ante" && a.Hub != "on" {
			t.Errorf("ante's hub %q, want on", a.Hub)
		}
	}
	ok(t)(SetMCPHub(false))
	if got := read(t, p); !strings.Contains(got, `"fs"`) || strings.Contains(got, `"magpie"`) || !strings.Contains(got, `"enabled_tools"`) {
		t.Errorf("ante with the router off again:\n%s", got)
	}
}
