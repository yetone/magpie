package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// miniMaxUserMCP is a server of the user's own in MiniMax Code's mcp.json,
// as its desktop app writes one (@minimax-ai/code 0.8.8: type, enabled,
// configured and builtin, a timeout in ms, then the command), turned off
// in the app.
const miniMaxUserMCP = `{
  "mcpServers": {
    "mine": {
      "type": "stdio",
      "enabled": false,
      "configured": true,
      "builtin": false,
      "timeout": 30000,
      "command": "uvx",
      "args": [
        "mine"
      ]
    }
  }
}
`

func miniMaxHome(t *testing.T) string {
	t.Helper()
	h := sandbox(t)
	t.Setenv("MINIMAX_DATA_DIR", "")
	t.Setenv("MAVIS_DATA_DIR", "")
	write(t, filepath.Join(h, ".minimax/config.yaml"), "")
	return h
}

// MilkDragon_00 on X: MiniMax Code got the Library's skills but none of
// its MCP servers. They go to mcp.json in its data folder, which the CLI
// and the desktop app both read. Once the app has rewritten the file
// (every entry given enabled, configured and builtin, as its own add and
// toggle do) magpie's entries are still magpie's: a sync leaves them, a
// server the user turned off in the app stays off, and switching a server
// off for MiniMax Code takes out magpie's entries alone.
func TestMiniMaxCodeMCPAfterItsApp(t *testing.T) {
	h := miniMaxHome(t)
	p := filepath.Join(h, ".minimax/mcp.json")
	write(t, p, miniMaxUserMCP)
	tg := targetByID("minimax-code")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != p {
		t.Fatalf("no MCP target at %s: %+v", p, tg)
	}

	agents := []string{"minimax-code"}
	fs := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"K": "V"}, CallTimeout: 90, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer x"}, Agents: agents}
	ok(t)(SaveServer("", fs))
	ok(t)(SaveServer("", web))

	type entry = map[string]any
	parse := func() map[string]entry {
		t.Helper()
		var doc struct {
			MCPServers map[string]entry `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
			t.Fatalf("%v:\n%s", err, read(t, p))
		}
		return doc.MCPServers
	}
	got := parse()
	// the tool call's timeout in ms, mcode's timeout
	if got["fs"]["timeout"] != float64(90000) || got["fs"]["command"] != "npx" {
		t.Errorf("fs: %v", got["fs"])
	}

	// the app rewrites every entry as its M5 does, and the user turns
	// magpie's fs off in it
	for name, e := range got {
		for k, v := range map[string]any{"enabled": true, "configured": true, "builtin": false} {
			if _, set := e[k]; !set {
				e[k] = v
			}
		}
		if name == "fs" {
			e["enabled"] = false
		}
	}
	b, _ := json.MarshalIndent(map[string]any{"mcpServers": got}, "", "  ")
	write(t, p, string(b)+"\n")
	before := read(t, p)
	if r, err := Sync(); err != nil || len(r.Changed) != 0 {
		t.Errorf("sync: %+v %v", r, err)
	}
	if read(t, p) != before {
		t.Errorf("a sync rewrote the app's entries:\n%s", read(t, p))
	}
	back, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{fs, web} {
		if s := back[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}

	// switched off for MiniMax Code, one by its agents, one whole
	fs.Agents = nil
	ok(t)(SaveServer("fs", fs))
	ok(t)(ServerOn("web", false))
	got = parse()
	if len(got) != 1 || got["mine"] == nil {
		t.Fatalf("after switching off:\n%s", read(t, p))
	}
	mine, _ := json.Marshal(got["mine"])
	if string(mine) != `{"args":["mine"],"builtin":false,"command":"uvx","configured":true,"enabled":false,"timeout":30000,"type":"stdio"}` {
		t.Errorf("the user's server: %s", mine)
	}
}

// MiniMax Code reads no ${NAME} in mcp.json (0.8.8 passes env, headers,
// command and args on as written), so a server with one isn't given to it
// and the page says why.
func TestMiniMaxCodeMCPNoEnvRefs(t *testing.T) {
	h := miniMaxHome(t)
	p := filepath.Join(h, ".minimax/mcp.json")
	s := Server{Name: "docs", Transport: "http", URL: "https://example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer ${DOCS_TOKEN}"}, Agents: []string{"minimax-code"}}
	r, err := SaveServer("", s)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != "minimax-code" || r.Problems[0].Error != errNoEnvRef.Error() {
		t.Errorf("problems: %+v", r.Problems)
	}
	if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "docs") {
		t.Errorf("given a reference it can't read:\n%s", b)
	}
	// a command's ${HOME} it starts as written, so magpie puts the home in
	cmd := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"${HOME}/x"}, Agents: []string{"minimax-code"}}
	r, err = SaveServer("", cmd)
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range r.Problems {
		if pr.What == "mcp:fs" {
			t.Errorf("fs: %+v", pr)
		}
	}
	var doc struct {
		MCPServers map[string]struct{ Args []string } `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	if a := doc.MCPServers["fs"].Args; len(a) != 1 || !strings.HasPrefix(a[0], h) || strings.Contains(a[0], "${") {
		t.Errorf("fs's args: %q", a)
	}
}

// The desktop app's Settings can move the data folder; the servers go to
// mcp.json in the moved folder, as the skills and config.yaml do.
func TestMiniMaxCodeMCPMovedFolder(t *testing.T) {
	var base string
	h := miniMaxHome(t)
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(h, "Library", "Application Support")
	case "windows":
		base = filepath.Join(h, "AppData", "Roaming")
		t.Setenv("APPDATA", base)
	default:
		t.Skip("the desktop app ships for macOS and Windows only")
	}
	parent := filepath.Join(h, "moved")
	b, _ := json.Marshal(map[string]any{"config": map[string]any{"localRuntimeDataParentDir": parent}})
	write(t, filepath.Join(base, "MiniMax", "minimax-agent-cn-config.json"), string(b))
	write(t, filepath.Join(parent, ".minimax/config.yaml"), "")
	tg := targetByID("minimax-code")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != filepath.Join(parent, ".minimax/mcp.json") {
		t.Fatalf("%+v", tg)
	}
	if tg.Skills != filepath.Join(parent, ".minimax/skills") {
		t.Errorf("skills: %s", tg.Skills)
	}
}
