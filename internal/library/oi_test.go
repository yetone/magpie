package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// oi reads AGENTS.md, skills and mcp.json in its config folder, and
// ~/.agents/skills (egoist/oi src/agent.zig, src/skills.zig,
// src/plane/mcp.zig), but the Library gave it none of them (@zty012x on
// X, #5897).
func TestOiTarget(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "oi")
	d := filepath.Join(h, ".config", "oi")
	write(t, filepath.Join(d, "config.json"), `{"model": "anthropic/claude-opus-5-5"}`)
	tg := targetByID("oi")
	if tg == nil {
		t.Fatalf("oi is not a target: %v", ids(Targets()))
	}
	if tg.Instructions != filepath.Join(d, "AGENTS.md") {
		t.Errorf("instructions: %q", tg.Instructions)
	}
	if tg.Skills != filepath.Join(d, "skills") {
		t.Errorf("skills: %q", tg.Skills)
	}
	if tg.MCP == nil || tg.MCP.Path != filepath.Join(d, "mcp.json") || tg.MCP.Format != fmtOi {
		t.Errorf("mcp: %+v", tg.MCP)
	}
	for _, kind := range []string{"instructions", "mcp", "skills"} {
		if id, err := Takes("oi", kind); id != "oi" || err != nil {
			t.Errorf("Takes(oi, %s): %q %v", kind, id, err)
		}
	}

	shared := "Be brief."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"oi"}}))
	if got := read(t, filepath.Join(d, "AGENTS.md")); !strings.Contains(got, "Be brief.") {
		t.Errorf("oi's AGENTS.md has no instructions:\n%s", got)
	}
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	if _, err := ProbeSkills(src); err != nil {
		t.Fatal(err)
	}
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"oi"}))
	// one of the folders oi reads skills from
	found := false
	for _, root := range []string{filepath.Join(h, ".agents", "skills"), filepath.Join(d, "skills")} {
		if _, err := os.Stat(filepath.Join(root, "pdf", "SKILL.md")); err == nil {
			found = true
		}
	}
	if !found {
		t.Error("oi reaches no pdf skill")
	}
}

// The mcp.json magpie writes is one oi takes: servers of command/args/env
// or url/headers, no type, a reference as {"env": NAME} with its prefix,
// and the user's own entries and fields kept, a keychain item among them.
func TestOiMCP(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "oi")
	p := filepath.Join(h, ".config", "oi", "mcp.json")
	write(t, p, `{
  "servers": {
    "mine": {"command": "uvx", "args": ["mine-mcp"], "description": "my own"},
    "vault": {"url": "https://vault.example.com/mcp", "headers": {"X-Api-Key": {"keychain": "vault"}}}
  }
}`)
	tg := targetByID("oi")
	if tg == nil || tg.MCP == nil {
		t.Fatalf("oi has no MCP target: %+v", tg)
	}

	agents := []string{"oi"}
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"MODE": "fast", "API_KEY": "${FS_KEY}"}, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}", "X-Tenant": "acme"}, Agents: agents}
	for _, s := range []Server{stdio, web} {
		ok(t)(SaveServer("", s))
	}
	t.Logf("mcp.json:\n%s", read(t, p))

	var f struct {
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatalf("%v:\n%s", err, read(t, p))
	}
	for name, s := range f.Servers {
		for _, k := range []string{"type", "transport"} {
			if _, ok := s[k]; ok {
				t.Errorf("%s has %q, which oi reads only to refuse SSE:\n%s", name, k, read(t, p))
			}
		}
	}
	fs := f.Servers["fs"]
	env, _ := fs["env"].(map[string]any)
	if fs["command"] != "npx" || env["MODE"] != "fast" {
		t.Errorf("fs: %v", fs)
	}
	if r, _ := env["API_KEY"].(map[string]any); r["env"] != "FS_KEY" || r["prefix"] != nil {
		t.Errorf("fs's API_KEY as oi's reference: %v", env["API_KEY"])
	}
	w := f.Servers["web"]
	hd, _ := w["headers"].(map[string]any)
	if w["url"] != "https://example.com/mcp" || hd["X-Tenant"] != "acme" {
		t.Errorf("web: %v", w)
	}
	if r, _ := hd["Authorization"].(map[string]any); r["env"] != "TOKEN" || r["prefix"] != "Bearer " {
		t.Errorf("web's Authorization as oi's reference: %v", hd["Authorization"])
	}
	if m := f.Servers["mine"]; m["command"] != "uvx" || m["description"] != "my own" {
		t.Errorf("the user's server and its fields kept: %v", m)
	}
	if v := f.Servers["vault"]; v["url"] != "https://vault.example.com/mcp" {
		t.Errorf("the user's keychain server kept: %v", v)
	}

	// read back as the library has them, and left as they are by a sync
	// that changes nothing
	got, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{stdio, web} {
		if s := got[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote servers that are as the library has them:\n%s", read(t, p))
	}

	for _, s := range []string{"fs", "web"} {
		ok(t)(RemoveServer(s))
	}
	after := read(t, p)
	for _, want := range []string{`"mine"`, `"my own"`, `"vault"`, `"keychain"`} {
		if !strings.Contains(after, want) {
			t.Errorf("lost the user's %s:\n%s", want, after)
		}
	}
	if strings.Contains(after, `"fs"`) || strings.Contains(after, `"web"`) {
		t.Errorf("magpie's servers left behind:\n%s", after)
	}
}

// A server oi would refuse stops every server of its mcp.json, the
// user's too, so magpie never writes one (src/plane/mcp.zig addServer,
// parseRefs).
func TestOiRefusesWhatOiRefuses(t *testing.T) {
	f := &mcpFile{Format: fmtOi}
	for _, c := range []struct {
		s    Server
		want string
	}{
		{Server{Name: "fs", Transport: "stdio", Command: "x", Env: map[string]string{"MODE": "fast"}}, ""},
		{Server{Name: "hub", Transport: "http", URL: "http://127.0.0.1:3425/mcp"}, ""},
		{Server{Name: "hub", Transport: "http", URL: "http://localhost:3425/mcp"}, ""},
		{Server{Name: "web", Transport: "http", URL: "https://x.test/mcp", Headers: map[string]string{"X-Tenant": "acme"}}, ""},
		{Server{Name: "sse", Transport: "sse", URL: "https://x.test/sse"}, "no-sse"},
		{Server{Name: "my_server", Transport: "stdio", Command: "x"}, "server name"},
		{Server{Name: "my.server", Transport: "stdio", Command: "x"}, "server name"},
		{Server{Name: "web", Transport: "http", URL: "http://x.test/mcp"}, "https"},
		{Server{Name: "fs", Transport: "stdio", Command: "x", Env: map[string]string{"API_KEY": "abc"}}, "credential"},
		{Server{Name: "fs", Transport: "stdio", Command: "x", Env: map[string]string{"X": "sk-abcdefghijklmnop"}}, "credential"},
		{Server{Name: "fs", Transport: "stdio", Command: "x", Env: map[string]string{"X": "Abcdefghijklmnopqrstuvwxyz012345"}}, "credential"},
		{Server{Name: "web", Transport: "http", URL: "https://x.test/mcp", Headers: map[string]string{"X-Thing": "Bearer abc"}}, "credential"},
		{Server{Name: "web", Transport: "http", URL: "https://x.test/mcp", Headers: map[string]string{"X-Thing": "${A}-${B}"}}, "at the end"},
		{Server{Name: "web", Transport: "http", URL: "https://x.test/mcp", Headers: map[string]string{"X-Thing": "${A}/x"}}, "at the end"},
	} {
		err := f.supports(&c.s)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%+v: %v", c.s, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%+v: %v, want %q", c.s, err, c.want)
		}
	}
	if err := f.supports(&Server{Transport: "sse", URL: "https://x.test"}); !errors.Is(err, errNoSSE) {
		t.Errorf("sse: %v", err)
	}

	// one it refuses isn't written there; the others still are
	h := sandbox(t)
	holdCLI(t, h, "oi")
	p := filepath.Join(h, ".config", "oi", "mcp.json")
	write(t, p, `{"servers": {}}`)
	ok(t)(SaveServer("", Server{Name: "ok", Transport: "stdio", Command: "x", Agents: []string{"oi"}}))
	r, err := SaveServer("", Server{Name: "plain", Transport: "stdio", Command: "x", Env: map[string]string{"API_KEY": "abc"}, Agents: []string{"oi"}})
	if err != nil || len(r.Problems) != 1 || r.Problems[0].What != "mcp:plain" || !strings.Contains(r.Problems[0].Error, "credential") {
		t.Errorf("the page says why oi isn't given it: %+v %v", r, err)
	}
	if got := read(t, p); strings.Contains(got, "plain") || strings.Contains(got, `"abc"`) || !strings.Contains(got, `"ok"`) {
		t.Errorf("mcp.json:\n%s", got)
	}
}

// oi reads servers, else mcpServers: a file of the user's with only
// mcpServers is given magpie's there, where oi reads them beside the
// user's; with servers, there.
func TestOiMCPKey(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "oi")
	p := filepath.Join(h, ".config", "oi", "mcp.json")
	write(t, p, `{"mcpServers": {"mine": {"command": "uvx"}}}`)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"oi"}}))
	var f map[string]map[string]any
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatal(err)
	}
	if _, ok := f["servers"]; ok || f["mcpServers"]["fs"] == nil || f["mcpServers"]["mine"] == nil {
		t.Errorf("mcpServers alone:\n%s", read(t, p))
	}

	write(t, p, `{"servers": {}, "mcpServers": {"old": {"command": "uvx"}}}`)
	ok(t)(Sync())
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatal(err)
	}
	if f["servers"]["fs"] == nil || f["mcpServers"]["fs"] != nil {
		t.Errorf("servers beside mcpServers:\n%s", read(t, p))
	}
}

// An https server switches on for oi. Whether an agent takes a remote
// server at all is asked with a server of no URL (the page's noRemote,
// the router's reach), and oi's own rule, https or plain http to this
// computer, read that as http elsewhere: every HTTP server was greyed for
// oi as one it takes "only while it is on magpie's gateway", stdio ones
// not (CNSA0422 on X).
func TestOiTakesRemoteServers(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "oi")
	p := filepath.Join(h, ".config", "oi", "mcp.json")
	web := Server{Name: "docs", Transport: "http", URL: "https://mcp.example.com/mcp", Headers: map[string]string{"X-Tenant": "acme"}, Agents: []string{"oi"}}
	if r, err := SaveServer("", web); err != nil || r != nil && len(r.Problems) > 0 {
		t.Fatalf("saving docs for oi: %+v %v", r, err)
	}
	page := func() (AgentView, ServerView) {
		t.Helper()
		v, err := Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(v.Agents, func(a AgentView) bool { return a.ID == "oi" })
		j := slices.IndexFunc(v.Servers, func(s ServerView) bool { return s.Name == "docs" })
		if i < 0 || j < 0 {
			t.Fatalf("oi or docs not on the page: %+v %+v", v.Agents, v.Servers)
		}
		return v.Agents[i], v.Servers[j]
	}
	a, s := page()
	if a.NoRemote || !a.NoSSE {
		t.Errorf("oi on the page: noRemote %v (want false), noSSE %v (want true)", a.NoRemote, a.NoSSE)
	}
	if why := s.Problems["oi"]; why != "" {
		t.Errorf("docs on oi: %q", why)
	}
	var f struct {
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil || f.Servers["docs"]["url"] != web.URL {
		t.Fatalf("docs not in oi's mcp.json (%v):\n%s", err, read(t, p))
	}
	t.Logf("mcp.json:\n%s", read(t, p))

	// through the router: oi is given its entry, http to this computer,
	// which oi takes
	ok(t)(SetMCPHub(true))
	if a, s = page(); a.Hub != "on" || s.Problems["oi"] != "" {
		t.Errorf("oi through the router: hub %q, docs %q", a.Hub, s.Problems["oi"])
	}
	f.Servers = nil
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatal(err)
	}
	t.Logf("mcp.json through the router:\n%s", read(t, p))
	hub := f.Servers[HubEntry]
	if u, _ := hub["url"].(string); !oiURL(u) || !strings.HasPrefix(u, "http") {
		t.Errorf("the router's entry in oi's mcp.json:\n%s", read(t, p))
	}
	if err := oiTakes(&Server{Name: HubEntry, Transport: "http", URL: hub["url"].(string)}); err != nil {
		t.Errorf("oi refuses the router's entry: %v", err)
	}
}

// The page asks whether an agent takes a remote server at all with a
// server of no URL; every agent answers it as it answers a plain https
// one, so a rule about the URL itself never greys every remote server
// for an agent (oi, CNSA0422 on X).
func TestRemoteProbeAsAnHTTPSServer(t *testing.T) {
	for f := range owned {
		file := &mcpFile{Format: f}
		probe := file.supports(&Server{Transport: "http"})
		https := file.supports(&Server{Name: "web", Transport: "http", URL: "https://mcp.example.com/mcp"})
		if (probe == nil) != (https == nil) {
			t.Errorf("format %d: the probe says %v, an https server %v", f, probe, https)
		}
	}
	if _, ok := owned[fmtOi]; !ok {
		t.Fatal("owned has no fmtOi: the formats aren't all ranged")
	}
}
