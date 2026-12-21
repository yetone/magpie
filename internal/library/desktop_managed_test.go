package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
)

// desktopOnMagpie puts the sandbox's Claude Desktop on magpie's gateway as
// agent.desktopOn leaves it: _meta.json applying magpie's profile, the
// profile holding what's given (prof). It returns the profile's path.
func desktopOnMagpie(t *testing.T, h, prof string) string {
	t.Helper()
	p, p3 := desktopFiles(t, h)
	write(t, p, `{"deploymentMode": "3p"}`)
	write(t, p3, `{"deploymentMode": "3p"}`)
	const id = "00000000-0000-4000-8000-6d6167706965"
	lib := filepath.Join(filepath.Dir(p3), "configLibrary")
	write(t, filepath.Join(lib, "_meta.json"), `{"appliedId": "`+id+`", "entries": [{"id": "`+id+`", "name": "magpie"}]}`)
	pf := filepath.Join(lib, id+".json")
	write(t, pf, prof)
	return pf
}

// managedOf is the profile's managedMcpServers, in order.
func managedOf(t *testing.T, pf string) []map[string]any {
	t.Helper()
	var doc struct {
		Managed []map[string]any `json:"managedMcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, pf)), &doc); err != nil {
		t.Fatalf("%s: %v", pf, err)
	}
	return doc.Managed
}

func managedNames(m []map[string]any) []string {
	var out []string
	for _, e := range m {
		n, _ := e["name"].(string)
		out = append(out, n)
	}
	return out
}

func problemOf(r *Result, what string) string {
	for _, p := range r.Problems {
		if p.Agent == "claude-desktop" && p.What == what {
			return p.Error
		}
	}
	return ""
}

// Claude Desktop on magpie's gateway takes a remote server in its
// profile's managedMcpServers: the library's goes there, a command still
// into its claude_desktop_config.json, and the user's own entries in the
// list stay as they are, where they are, one by a server's name too.
func TestClaudeDesktopManagedMCP(t *testing.T) {
	h := sandbox(t)
	pf := desktopOnMagpie(t, h, `{
	"inferenceProvider": "gateway",
	"inferenceGatewayBaseUrl": "http://127.0.0.1:3425",
	"managedMcpServers": [
		{"name": "mine", "transport": "http", "url": "https://mine.example/mcp", "headers": {"X-Team": "a"}},
		{"name": "clash", "transport": "sse", "url": "https://clash.example/sse", "toolPolicy": {"*": "ask"}}
	]
}`)
	p, p3 := desktopFiles(t, h)
	users := managedOf(t, pf)

	r, err := SaveServer("", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"X-Key": "k"}, Agents: []string{"claude-desktop"}})
	if err != nil || len(r.Problems) > 0 {
		t.Fatalf("remote server on Claude Desktop on magpie: %+v %v", r, err)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude-desktop"}}))
	m := managedOf(t, pf)
	if !slices.Equal(managedNames(m), []string{"mine", "clash", "web"}) {
		t.Fatalf("managedMcpServers: %v", m)
	}
	if web := m[2]; web["transport"] != "http" || web["url"] != "https://example.com/mcp" || web["headers"].(map[string]any)["X-Key"] != "k" || len(web) != 4 {
		t.Errorf("web written as %v", web)
	}
	for _, f := range []string{p, p3} {
		if s := desktopServers(t, f); s["web"] != nil || s["fs"]["command"] != "npx" {
			t.Errorf("%s: %v", f, s)
		}
	}
	if fs := slices.Index(managedNames(m), "fs"); fs >= 0 {
		t.Errorf("a command in managedMcpServers: %v", m)
	}
	// the user's entry by a server's name is theirs: not written over,
	// and not taken out with the server
	r, err = SaveServer("", Server{Name: "clash", Transport: "http", URL: "https://other.example/mcp", Agents: []string{"claude-desktop"}})
	if err != nil || !strings.Contains(problemOf(r, "mcp:clash"), "of its own") {
		t.Fatalf("a server by the name of the user's entry: %+v %v", r, err)
	}
	// Desktop takes https, or http on this computer alone
	r, err = SaveServer("", Server{Name: "lan", Transport: "http", URL: "http://192.168.1.20:8080/mcp", Agents: []string{"claude-desktop"}})
	if err != nil || problemOf(r, "mcp:lan") == "" {
		t.Fatalf("an http server on the LAN: %+v %v", r, err)
	}
	m = managedOf(t, pf)
	if !slices.Equal(managedNames(m), []string{"mine", "clash", "web"}) {
		t.Fatalf("managedMcpServers: %v", m)
	}
	if !jsonEqual(m[:2], users) {
		t.Errorf("the user's entries changed: %v, were %v", m[:2], users)
	}

	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.ID == "claude-desktop" && a.NoRemote {
			t.Error("claude-desktop on magpie said to take no remote server")
		}
	}
	for _, s := range v.Servers {
		if s.Name == "web" && s.Problems["claude-desktop"] != "" {
			t.Errorf("web problems: %v", s.Problems)
		}
	}

	// switched off for Desktop, removed from the library: only magpie's
	// entry goes
	for _, n := range []string{"clash", "lan"} {
		if _, err := RemoveServer(n); err != nil {
			t.Fatal(err)
		}
	}
	ok(t)(SaveServer("web", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{}}))
	if m := managedOf(t, pf); !jsonEqual(m, users) {
		t.Errorf("after web is off: %v, the user's were %v", m, users)
	}
	if s := read(t, pf); !strings.Contains(s, `"inferenceGatewayBaseUrl": "http://127.0.0.1:3425"`) {
		t.Errorf("profile: %s", s)
	}
}

// The list magpie made is taken out with magpie's last entry, and an
// entry magpie wrote keeps what the user added to it since.
func TestClaudeDesktopManagedOwnList(t *testing.T) {
	h := sandbox(t)
	pf := desktopOnMagpie(t, h, `{"inferenceProvider": "gateway"}`)
	ok(t)(SaveServer("", Server{Name: "web", Transport: "sse", URL: "https://example.com/sse", Agents: []string{"claude-desktop"}}))
	m := managedOf(t, pf)
	if len(m) != 1 || m[0]["transport"] != "sse" {
		t.Fatalf("managedMcpServers: %v", m)
	}
	// the user sets a tool policy on it in Desktop
	write(t, pf, `{"inferenceProvider": "gateway", "managedMcpServers": [{"name": "web", "transport": "sse", "url": "https://example.com/sse", "toolPolicy": {"*": "ask"}}]}`)
	ok(t)(SaveServer("web", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{"claude-desktop"}}))
	if m := managedOf(t, pf); len(m) != 1 || m[0]["url"] != "https://example.com/mcp" || m[0]["toolPolicy"] == nil {
		t.Fatalf("after the url changed: %v", m)
	}
	ok(t)(SaveServer("web", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{}}))
	if s := read(t, pf); strings.Contains(s, "managedMcpServers") || !strings.Contains(s, `"inferenceProvider"`) {
		t.Errorf("profile: %s", s)
	}
}

// A server magpie is signed in to reaches Desktop through the gateway on
// this computer, as it reaches every other agent: its address, with no
// token of the server's in the entry.
func TestClaudeDesktopManagedSignedIn(t *testing.T) {
	h := sandbox(t)
	pf := desktopOnMagpie(t, h, `{"inferenceProvider": "gateway"}`)
	f := mcpauthtest.New(t)
	ok(t)(SaveServer("", Server{Name: "signed", Transport: "http", URL: f.URL, Headers: map[string]string{"Authorization": "Bearer old", "X-Team": "a"}, Agents: []string{"claude-desktop"}}))
	f.SignIn(t, "signed")
	ok(t)(Sync())
	m := managedOf(t, pf)
	if len(m) != 1 || m[0]["url"] != strings.TrimRight(gateway.URL(), "/")+"/mcp/signed" {
		t.Fatalf("managedMcpServers: %v", m)
	}
	hd, _ := m[0]["headers"].(map[string]any)
	if hd["Authorization"] != nil || hd["X-Team"] != "a" {
		t.Errorf("headers: %v", hd)
	}
}

// Off magpie's gateway Desktop reaches no remote server, and what magpie
// wrote stays recorded: the profile comes back with it (desktopOff keeps
// it), and once Desktop is on again a server switched off meanwhile goes.
func TestClaudeDesktopManagedOffAndOn(t *testing.T) {
	h := sandbox(t)
	pf := desktopOnMagpie(t, h, `{"inferenceProvider": "gateway", "managedMcpServers": [{"name": "mine", "transport": "http", "url": "https://mine.example/mcp"}]}`)
	ok(t)(SaveServer("", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{"claude-desktop"}}))
	kept, err := os.ReadFile(pf)
	if err != nil {
		t.Fatal(err)
	}
	// off: the profile kept away, as desktopOff does
	if err := os.Remove(pf); err != nil {
		t.Fatal(err)
	}
	r, err := Sync()
	if err != nil || problemOf(r, "mcp:web") != "no-remote" {
		t.Fatalf("off magpie: %+v %v", r, err)
	}
	// what Desktop can't take off the gateway isn't a write that failed
	if f := Failed(r.Problems); len(f) > 0 {
		t.Errorf("off magpie, counted as failed: %+v", f)
	}
	ok(t)(SaveServer("web", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{}}))
	if a := mustLoad(t).Applied["claude-desktop"]; a == nil || !slices.Contains(a.Managed, "web") {
		t.Fatalf("web no longer recorded: %+v", a)
	}
	// on again, its profile back: KeepLinked's look takes web out
	write(t, pf, string(kept))
	keepDesktopManaged()
	if m := managedOf(t, pf); !slices.Equal(managedNames(m), []string{"mine"}) {
		t.Errorf("on again: %v", m)
	}
	if a := mustLoad(t).Applied["claude-desktop"]; a != nil && len(a.Managed) > 0 {
		t.Errorf("still recorded: %v", a.Managed)
	}
}
