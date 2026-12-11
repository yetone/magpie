package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// jugglerHere points Juggler's config folder into the sandbox, as
// JUGGLER_CONFIG_DIR does, and makes it, which is Juggler being here.
func jugglerHere(t *testing.T, h string) string {
	t.Helper()
	d := filepath.Join(h, "jg")
	t.Setenv("JUGGLER_CONFIG_DIR", d)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

// Juggler keeps its MCP servers in mcp.json and its skills in skills, both
// in its config folder, but the Library gave it neither (#5897, iXerol on
// X): it is a target for both, and for no instructions.
func TestJugglerTarget(t *testing.T) {
	h := sandbox(t)
	d := jugglerHere(t, h)
	tg := targetByID("juggler")
	if tg == nil {
		t.Fatalf("juggler is not a target: %v", ids(Targets()))
	}
	if tg.MCP == nil || tg.MCP.Path != filepath.Join(d, "mcp.json") || tg.MCP.Format != fmtJuggler {
		t.Errorf("mcp: %+v", tg.MCP)
	}
	if tg.Skills != filepath.Join(d, "skills") || !tg.Copy {
		t.Errorf("skills: %q copies %v", tg.Skills, tg.Copy)
	}
	if tg.readsSharedDir() {
		t.Error("juggler is a reader of ~/.agents/skills, where magpie's entries are links it skips")
	}
	for _, kind := range []string{"mcp", "skills"} {
		if id, err := Takes("juggler", kind); id != "juggler" || err != nil {
			t.Errorf("Takes(juggler, %s): %q %v", kind, id, err)
		}
	}
}

// What Juggler's own settings put in magpie's entry (enabled, a tools
// filter, defaultArguments, autoApprove) stays when magpie writes the
// entry again, and so does the user's own server; taking magpie's server
// out leaves the user's. A file magpie makes is owner-only, as Juggler's
// own is.
func TestJugglerMCPKeepsWhatJugglerSets(t *testing.T) {
	h := sandbox(t)
	d := jugglerHere(t, h)
	p := filepath.Join(d, "mcp.json")
	agents := []string{"juggler"}
	fs := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: agents}
	ok(t)(SaveServer("", fs))
	if runtime.GOOS != "windows" {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("magpie made mcp.json %v, Juggler keeps it 0600", st.Mode().Perm())
		}
	}

	// as Juggler's settings write the file back: its own server, and its
	// keys in magpie's entry
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	e := doc["mcpServers"]["fs"]
	e["enabled"] = false
	e["tools"] = map[string]any{"deny": []any{"write_file"}}
	e["defaultArguments"] = map[string]any{"root": "/work"}
	e["autoApprove"] = true
	doc["mcpServers"]["mine"] = map[string]any{"command": "uvx", "args": []any{"mine"}, "autoApprove": true, "lazyTools": true}
	b, _ := json.MarshalIndent(doc, "", "  ")
	write(t, p, string(b))

	fs.Args = []string{"-y", "@mcp/fs", "/work"}
	ok(t)(SaveServer("fs", fs))
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(doc["mcpServers"]["fs"])
	want := `{"args":["-y","@mcp/fs","/work"],"autoApprove":true,"command":"npx","defaultArguments":{"root":"/work"},"enabled":false,"tools":{"deny":["write_file"]}}`
	if string(got) != want {
		t.Errorf("magpie's entry written again:\n got %s\nwant %s", got, want)
	}
	mine, _ := json.Marshal(doc["mcpServers"]["mine"])
	if string(mine) != `{"args":["mine"],"autoApprove":true,"command":"uvx","lazyTools":true}` {
		t.Errorf("the user's own server: %s", mine)
	}

	ok(t)(RemoveServer("fs"))
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc["mcpServers"]) != 1 || doc["mcpServers"]["mine"] == nil {
		t.Errorf("after removing magpie's:\n%s", read(t, p))
	}
}

// An entry is read back as Juggler reads it: transport, else type, says
// which, the spellings of streamable HTTP are one, and an entry naming
// neither is stdio, a url or not.
func TestJugglerMCPReadBack(t *testing.T) {
	f := &mcpFile{Format: fmtJuggler}
	for _, c := range []struct {
		entry string
		want  *Server
	}{
		{`{"command": "uvx", "args": ["a"], "env": {"K": "V"}}`, &Server{Transport: "stdio", Command: "uvx", Args: []string{"a"}, Env: map[string]string{"K": "V"}}},
		{`{"transport": "stdio", "command": "uvx"}`, &Server{Transport: "stdio", Command: "uvx"}},
		{`{"type": "streamable-http", "url": "https://x/mcp"}`, &Server{Transport: "http", URL: "https://x/mcp"}},
		{`{"transport": "Streamable", "url": "https://x/mcp", "headers": {"A": "b"}}`, &Server{Transport: "http", URL: "https://x/mcp", Headers: map[string]string{"A": "b"}}},
		{`{"transport": "sse", "type": "http", "url": "https://x/sse"}`, &Server{Transport: "sse", URL: "https://x/sse"}},
		// a url with no transport is a stdio entry with no command to
		// Juggler, which starts nothing
		{`{"url": "https://x/mcp"}`, nil},
		{`{"transport": "websocket", "url": "wss://x"}`, nil},
	} {
		var m map[string]any
		if err := json.Unmarshal([]byte(c.entry), &m); err != nil {
			t.Fatal(err)
		}
		s, ok := f.decode("x", m)
		if c.want == nil {
			if ok {
				t.Errorf("%s read as %+v", c.entry, s)
			}
			continue
		}
		c.want.Name = "x"
		if !ok || !s.same(c.want) {
			t.Errorf("%s read as %+v %v", c.entry, s, ok)
		}
	}
}

// Juggler's scan of its skills folder skips a link (discoverSkills keeps
// an entry only when os.ReadDir says it is a folder), so each skill is a
// copy there, with the skill router on too; a library name the spec
// doesn't take, which Juggler would list with an error, gets a folder and
// a name line it does.
func TestJugglerSkillsAreCopies(t *testing.T) {
	h := sandbox(t)
	d := jugglerHere(t, h)
	ok(t)(SetSkillRouter(true))
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "Neat_Freak"), "Neat_Freak", "Tidy up")
	if _, err := ProbeSkills(src); err != nil {
		t.Fatal(err)
	}
	ok(t)(InstallSkills(src, []string{"pdf", "Neat_Freak"}, []string{"juggler"}))

	skills := filepath.Join(d, "skills")
	es, err := os.ReadDir(skills)
	if err != nil {
		t.Fatal(err)
	}
	// as Juggler's discoverSkills reads the folder
	found := map[string]string{}
	for _, e := range es {
		if !e.IsDir() {
			t.Errorf("%s is no folder to Juggler, which skips it", e.Name())
			continue
		}
		b, err := os.ReadFile(filepath.Join(skills, e.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		found[e.Name()] = string(b)
	}
	if !strings.Contains(found["pdf"], "name: pdf\n") {
		t.Errorf("pdf: %v", found)
	}
	neat := jugglerFolder("Neat_Freak")
	if !specOK(neat) || !strings.HasPrefix(neat, "neat-freak-") {
		t.Errorf("Neat_Freak's folder: %q", neat)
	}
	if !strings.Contains(found[neat], "name: "+neat+"\n") {
		t.Errorf("%s's SKILL.md names it otherwise: %q", neat, found[neat])
	}
	if len(found) != 2 {
		t.Errorf("juggler's skills: %v", found)
	}
	if a := agentView(t, routerView(t), "juggler"); a.SkillRouter != routerCopies || a.How != HowCopy {
		t.Errorf("router %q how %q", a.SkillRouter, a.How)
	}

	// unticked, magpie's copies go; a skill of the user's own stays
	skill(t, filepath.Join(skills, "mine"), "mine", "Mine")
	ok(t)(SkillAgents("pdf", nil))
	ok(t)(SkillAgents("Neat_Freak", nil))
	es, _ = os.ReadDir(skills)
	if len(es) != 1 || es[0].Name() != "mine" {
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		t.Errorf("after unticking: %v", names)
	}
}

// A project's skills and servers go where Juggler reads them:
// .juggler/skills, as copies, and .juggler/mcp.json (SkillRoots and
// projectConfigPath, v0.8.5), whose servers of the team's own stay.
func TestJugglerProject(t *testing.T) {
	h, proj := mcpProject(t)
	jugglerHere(t, h)
	if d := ProjectSkillsDir("juggler"); d != ".juggler/skills" {
		t.Errorf("project skills: %q", d)
	}
	if f := ProjectMCPFile("juggler"); f != ".juggler/mcp.json" {
		t.Errorf("project mcp: %q", f)
	}
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, nil))
	ok(t)(ProjectSkill(proj, "pdf", []string{"juggler"}))
	p := filepath.Join(proj, ".juggler", "skills", "pdf")
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		t.Fatal("the project has no .juggler/skills/pdf")
	}
	if isLink(t, p) {
		t.Error(".juggler/skills/pdf is a link, which Juggler skips")
	}

	mcp := filepath.Join(proj, ".juggler", "mcp.json")
	write(t, mcp, `{"mcpServers": {"team": {"transport": "http", "url": "https://team/mcp"}}}`)
	ok(t)(ProjectServer(proj, "fs", []string{"juggler"}))
	s := servers(t, mcp, "mcpServers")
	if s["team"] == nil || s["fs"] == nil {
		t.Fatalf(".juggler/mcp.json: %s", read(t, mcp))
	}
	if fs := s["fs"].(map[string]any); fs["command"] != "npx" || fs["transport"] != nil {
		t.Errorf("fs: %v", fs)
	}
	ok(t)(ProjectServer(proj, "fs", nil))
	if s := servers(t, mcp, "mcpServers"); s["fs"] != nil || s["team"] == nil {
		t.Errorf("after taking fs out: %s", read(t, mcp))
	}
}
