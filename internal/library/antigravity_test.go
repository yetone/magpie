package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// antigravity is a sandbox home where Antigravity's CLI is set up, its
// ~/.gemini/config the folder it keeps its customizations in.
func antigravity(t *testing.T) (home, cfg string) {
	t.Helper()
	h := sandbox(t)
	agyHere(t, h)
	return h, filepath.Join(h, ".gemini", "config")
}

// #277: Antigravity is a target, reading its servers and skills from
// ~/.gemini/config, and its instructions from the ~/.gemini/GEMINI.md that
// Gemini CLI reads too (MEGA_COOKING on X).
func TestAntigravityTarget(t *testing.T) {
	h, cfg := antigravity(t)
	tg := targetByID("agy")
	if tg == nil {
		t.Fatalf("agy isn't a target: %v", ids(Targets()))
	}
	if tg.Instructions != filepath.Join(h, ".gemini", "GEMINI.md") || tg.MCP == nil ||
		tg.MCP.Path != filepath.Join(cfg, "mcp_config.json") || tg.Skills != filepath.Join(cfg, "skills") {
		t.Errorf("target: %+v %+v", tg, tg.MCP)
	}
	for _, kind := range []string{"instructions", "mcp", "skills"} {
		if id, err := Takes("antigravity-cli", kind); id != "agy" || err != nil {
			t.Errorf("%s: %q %v", kind, id, err)
		}
	}
	if ProjectSkillsDir("agy") != ".agents/skills" {
		t.Errorf("project skills: %q", ProjectSkillsDir("agy"))
	}
}

// Servers are written as agy's own `mcp add` writes them — a remote one's
// serverUrl, never url or httpUrl — into the empty file Antigravity leaves,
// keeping what the user added to an entry and their own servers.
func TestAntigravityMCP(t *testing.T) {
	_, cfg := antigravity(t)
	p := filepath.Join(cfg, "mcp_config.json")
	write(t, p, "")
	agents := []string{"agy"}
	stdio := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"K": "V"}, Agents: agents}
	web := Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer x"}, Agents: agents}
	sse := Server{Name: "old", Transport: "sse", URL: "https://example.com/sse", Agents: agents}
	for _, s := range []Server{stdio, web, sse} {
		ok(t)(SaveServer("", s))
	}

	var f struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatalf("%v:\n%s", err, read(t, p))
	}
	w := f.MCPServers["web"]
	if w["serverUrl"] != "https://example.com/mcp" || w["url"] != nil || w["httpUrl"] != nil || w["type"] != nil {
		t.Errorf("web: %v", w)
	}
	if h, _ := w["headers"].(map[string]any); h["Authorization"] != "Bearer x" {
		t.Errorf("web headers: %v", w)
	}
	if o := f.MCPServers["old"]; o["serverUrl"] != "https://example.com/sse" || o["type"] != "sse" {
		t.Errorf("sse: %v", o)
	}
	if fs := f.MCPServers["fs"]; fs["command"] != "npx" || fs["serverUrl"] != nil {
		t.Errorf("fs: %v", fs)
	}
	got, err := targetByID("agy").MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{stdio, web, sse} {
		if s := got[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}

	// agy's own rewrite (`agy mcp disable`) adds "disabled" and drops an
	// empty args or env; the server is still the library's, as it was
	write(t, p, `{"mcpServers": {"mine": {"url": "https://mine.example/mcp"},
		"web": {"disabled": true, "headers": {"Authorization": "Bearer x"}, "serverUrl": "https://example.com/mcp"},
		"fs": {"args": ["-y", "@mcp/fs"], "command": "npx", "env": {"K": "V"}},
		"old": {"serverUrl": "https://example.com/sse", "type": "sse"}}}`)
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote servers that are as the library has them:\n%s", read(t, p))
	}
	ok(t)(SaveServer("web", Server{Name: "web", Transport: "http", URL: "https://example.com/v2", Agents: agents}))
	json.Unmarshal([]byte(read(t, p)), &f)
	if w := f.MCPServers["web"]; w["disabled"] != true || w["serverUrl"] != "https://example.com/v2" {
		t.Errorf("web after edit: %v", w)
	}

	for _, s := range []string{"fs", "web", "old"} {
		ok(t)(RemoveServer(s))
	}
	got, _ = targetByID("agy").MCP.read()
	if len(got) != 1 || got["mine"] == nil || got["mine"].URL != "https://mine.example/mcp" {
		t.Errorf("after: %+v\n%s", got, read(t, p))
	}
}

// Instructions go into ~/.gemini/GEMINI.md, which Antigravity reads (and
// Gemini CLI, and the Antigravity IDE, which reads no ~/.gemini/config/
// GEMINI.md), not into ~/.gemini/config/GEMINI.md, where they were read a
// second time beside it (MEGA_COOKING on X); skills into its skills.
func TestAntigravityInstructionsAndSkills(t *testing.T) {
	h, cfg := antigravity(t)
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"agy"}}))
	if s := read(t, filepath.Join(h, ".gemini", "GEMINI.md")); s != blockBegin+"\nUse tabs.\n"+blockEnd+"\n" {
		t.Errorf("~/.gemini/GEMINI.md:\n%q", s)
	}
	if _, err := os.Stat(filepath.Join(cfg, "GEMINI.md")); !os.IsNotExist(err) {
		t.Errorf("~/.gemini/config/GEMINI.md was written: %v", err)
	}

	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"agy"}))
	if _, err := os.Stat(filepath.Join(cfg, "skills", "pdf", "SKILL.md")); err != nil {
		t.Error(err)
	}
	ok(t)(RemoveSkill("pdf"))
	if _, err := os.Lstat(filepath.Join(cfg, "skills", "pdf")); !os.IsNotExist(err) {
		t.Error("the skill is still there")
	}
}

// xuanwo on X: the Antigravity app, an agent of its own beside agy, is a
// target too, reading the same ~/.gemini/config (antigravity.google/docs/
// skills, /mcp: the App and the CLI share it).
func TestAntigravityAppTarget(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	cfg := filepath.Join(h, ".gemini", "config")
	a, err := agent.Find("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	tg := targetOf(a)
	if tg == nil || tg.MCP == nil || tg.MCP.Path != filepath.Join(cfg, "mcp_config.json") ||
		tg.Skills != filepath.Join(cfg, "skills") || tg.Instructions != filepath.Join(h, ".gemini", "GEMINI.md") {
		t.Fatalf("target: %+v", tg)
	}
	if ProjectSkillsDir("antigravity") != ".agents/skills" {
		t.Errorf("project skills: %q", ProjectSkillsDir("antigravity"))
	}
}

// #8390: agy reads ~/.agents/skills from 1.5.16 (its CHANGELOG), and the
// Antigravity app from 2.36.0 at the latest (the reporter's). A skill kept
// there is theirs whatever is ticked, and no second link is made in
// ~/.gemini/config/skills; an older or unknown one is given its own as
// before.
func TestAntigravityReadsSharedSkillsFromItsVersion(t *testing.T) {
	h, cfg := antigravity(t)
	os.RemoveAll(filepath.Join(h, ".config/goose"))
	os.Remove(filepath.Join(h, "bin/goose"))
	os.Remove(filepath.Join(h, "bin/goose.exe"))
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	if targetByID("antigravity") == nil {
		t.Fatalf("the Antigravity app isn't a target: %v", ids(Targets()))
	}
	versions := map[string]string{"agy": "1.5.15", "antigravity": "2.35.9"}
	was := agyVersion
	agyVersion = func(a *agent.Agent) string { return versions[a.ID] }
	t.Cleanup(func() { agyVersion = was })
	skill(t, filepath.Join(h, ".agents/skills", "orch"), "orch", "Orchestrate")
	own := filepath.Join(cfg, "skills", "orch")

	ok(t)(ImportSkill("orch"))
	ok(t)(SkillAgents("orch", []string{"claude", "agy", "antigravity"}))
	if !ours(own, "orch") {
		t.Error("agy before it read ~/.agents/skills hasn't its own link")
	}
	if a := alwaysOf(t, "orch"); slices.Contains(a, "agy") || slices.Contains(a, "antigravity") {
		t.Errorf("always before: %v", a)
	}

	// the app alone at its version keeps the link an older agy reads in
	// the same folder
	versions["antigravity"] = "2.36.0"
	ok(t)(Sync())
	if !ours(own, "orch") {
		t.Error("an older agy lost its link to the app's version")
	}
	if a := alwaysOf(t, "orch"); slices.Contains(a, "agy") || slices.Contains(a, "antigravity") {
		t.Errorf("always with only the app at its version: %v", a)
	}

	versions["agy"] = "1.5.16"
	ok(t)(Sync())
	if _, err := os.Lstat(own); !os.IsNotExist(err) {
		t.Errorf("agy reads ~/.agents/skills now, yet keeps a second link: %v", err)
	}
	if a := alwaysOf(t, "orch"); !slices.Contains(a, "agy") || !slices.Contains(a, "antigravity") || slices.Contains(a, "claude") {
		t.Errorf("always: %v", a)
	}

	// a version not known is taken as an older one, as before
	versions["agy"], versions["antigravity"] = "", ""
	ok(t)(Sync())
	if !ours(own, "orch") || slices.Contains(alwaysOf(t, "orch"), "agy") {
		t.Error("an agy of no known version isn't as before")
	}
}

// vizmoe42 on X: agy switched on in Instructions, and no GEMINI.md of
// its. The Antigravity app, here too and switched off, reads
// the same file, and its write took agy's part out again at once. One
// switched on keeps the file it shares with one switched off, whichever
// comes first; the one off doesn't call the part "edited"; and a file the
// old write left empty is written again by the next sync, the switch left
// as it was.
func TestAntigravitySharedInstructionsFile(t *testing.T) {
	for _, on := range []string{"agy", "antigravity"} {
		t.Run(on, func(t *testing.T) {
			h, _ := antigravity(t)
			write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
			p := filepath.Join(h, ".gemini", "GEMINI.md")
			for _, id := range []string{"agy", "antigravity"} {
				if tg := targetByID(id); tg == nil || tg.Instructions != p {
					t.Fatalf("%s: %+v", id, tg)
				}
			}
			want := blockBegin + "\nUse tabs.\n" + blockEnd + "\n"
			shared := "Use tabs."
			ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{on}}))
			if s := read(t, p); s != want {
				t.Fatalf("after the switch:\n%q", s)
			}
			ok(t)(Sync())
			if s := read(t, p); s != want {
				t.Fatalf("after a sync:\n%q", s)
			}
			v, err := ReadInstructions()
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range v.Agents {
				if (a.Agent == "agy" || a.Agent == "antigravity") && (a.Edited || a.On != (a.Agent == on)) {
					t.Errorf("row %+v", a)
				}
			}

			// as the old write left it: the part taken out, the file empty
			write(t, p, "")
			ok(t)(Sync())
			if s := read(t, p); s != want {
				t.Fatalf("a sync didn't write the emptied file again:\n%q", s)
			}

			// both off: the part goes
			ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
			if s := read(t, p); s != "" {
				t.Errorf("both off:\n%q", s)
			}
		})
	}
}

// ggbr on Discord: the Antigravity app and agy read one skills folder and
// one MCP file, ~/.gemini/config's, so they are one choice. Giving a
// skill or server to one gives it to both, switching it from one to the
// other keeps it for both, and taking it from one takes it from both; the
// file never loses the entry the other reads, not for a moment.
func TestAntigravityTwinsAreOneChoice(t *testing.T) {
	h, cfg := antigravity(t)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	if targetByID("antigravity") == nil || targetByID("agy") == nil {
		t.Fatalf("both aren't targets: %v", ids(Targets()))
	}
	both := []string{"agy", "antigravity"}
	agentsOf := func(kind, name string) []string {
		t.Helper()
		v, err := Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		if kind == "skill" {
			for _, s := range v.Skills {
				if s.Name == name {
					return slices.Sorted(slices.Values(s.Agents))
				}
			}
		} else {
			for _, s := range v.Servers {
				if s.Name == name {
					return slices.Sorted(slices.Values(s.Agents))
				}
			}
		}
		t.Fatalf("no %s %s", kind, name)
		return nil
	}
	mcp := filepath.Join(cfg, "mcp_config.json")
	inFile := func() bool {
		t.Helper()
		var f struct {
			MCPServers map[string]any `json:"mcpServers"`
		}
		if b, err := os.ReadFile(mcp); err == nil && len(b) > 0 {
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}
		}
		return f.MCPServers["fs"] != nil
	}

	// the page draws them as one: each names the other
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		switch a.ID {
		case "agy", "antigravity":
			other := "agy"
			if a.ID == "agy" {
				other = "antigravity"
			}
			if !slices.Equal(a.SameSkills, []string{other}) || !slices.Equal(a.SameMCP, []string{other}) {
				t.Errorf("%s: same skills %v, same MCP %v", a.ID, a.SameSkills, a.SameMCP)
			}
		case "goose":
			// ~/.agents/skills, which other agents read too, is no twin's
			if len(a.SameSkills) > 0 {
				t.Errorf("goose has twins: %v", a.SameSkills)
			}
		}
	}

	// skills
	skill(t, filepath.Join(h, "src", "pdf"), "pdf", "PDFs")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"pdf"}, []string{"antigravity"}))
	if a := agentsOf("skill", "pdf"); !slices.Equal(a, both) {
		t.Errorf("given to the app: %v, want both", a)
	}
	ok(t)(SkillAgents("pdf", []string{"agy"}))
	if a := agentsOf("skill", "pdf"); !slices.Equal(a, both) {
		t.Errorf("switched to agy: %v, want both", a)
	}
	ok(t)(SkillAgents("pdf", []string{"antigravity", "claude"}))
	if a := agentsOf("skill", "pdf"); !slices.Equal(a, []string{"agy", "antigravity", "claude"}) {
		t.Errorf("one of the two named: %v, want both and claude", a)
	}
	ok(t)(EverySkillAgents([]string{"agy"}, false))
	if a := agentsOf("skill", "pdf"); !slices.Equal(a, []string{"claude"}) {
		t.Errorf("all off for agy: %v, want only claude", a)
	}
	if _, err := os.Lstat(filepath.Join(cfg, "skills", "pdf")); !os.IsNotExist(err) {
		t.Errorf("the folder both read keeps the skill: %v", err)
	}

	// MCP
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{"antigravity"}}))
	if a := agentsOf("server", "fs"); !slices.Equal(a, both) || !inFile() {
		t.Errorf("given to the app: %v, in the file %v", a, inFile())
	}
	ok(t)(ServerAgents("fs", []string{"agy"}))
	if a := agentsOf("server", "fs"); !slices.Equal(a, both) || !inFile() {
		t.Errorf("switched to agy: %v, in the file %v", a, inFile())
	}
	r, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.Changed, "agy") || slices.Contains(r.Changed, "antigravity") {
		t.Errorf("a sync with nothing changed wrote %v", r.Changed)
	}
	ok(t)(EveryServerAgents([]string{"antigravity"}, false))
	if a := agentsOf("server", "fs"); len(a) != 0 || inFile() {
		t.Errorf("all off for the app: %v, in the file %v", a, inFile())
	}
	ok(t)(EveryServerAgents([]string{"agy"}, true))
	if a := agentsOf("server", "fs"); !slices.Equal(a, both) || !inFile() {
		t.Errorf("Turn all on for agy: %v, in the file %v", a, inFile())
	}

	// a list from before, ticked for one, keeps the entry for both
	func() {
		mu.Lock()
		defer mu.Unlock()
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		l.server("fs").Agents = []string{"agy"}
		if err := l.save(); err != nil {
			t.Fatal(err)
		}
	}()
	for range 2 {
		ok(t)(Sync())
		if !inFile() {
			t.Fatal("a server ticked for agy alone left the file the app shares")
		}
	}
	r, err = Sync()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.Changed, "agy") || slices.Contains(r.Changed, "antigravity") {
		t.Errorf("one ticked for agy alone is written again on each sync: %v", r.Changed)
	}

	// a project's too
	proj := filepath.Join(h, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "pdf", []string{"antigravity"}))
	ok(t)(ProjectServer(proj, "fs", []string{"agy"}))
	func() {
		mu.Lock()
		defer mu.Unlock()
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		p := l.project(proj)
		if a := slices.Sorted(slices.Values(p.Skills["pdf"])); !slices.Equal(a, both) {
			t.Errorf("project skill: %v", a)
		}
		if a := slices.Sorted(slices.Values(p.Servers["fs"])); !slices.Equal(a, both) {
			t.Errorf("project server: %v", a)
		}
	}()
}

// With the app alone here, agy is no twin of it: a skill given to the app
// is the app's alone, as before.
func TestAntigravityAloneHasNoTwin(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	if targetByID("agy") != nil {
		t.Skip("agy is found here")
	}
	skill(t, filepath.Join(h, "src", "pdf"), "pdf", "PDFs")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"pdf"}, []string{"antigravity"}))
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Skills {
		if s.Name == "pdf" && !slices.Equal(s.Agents, []string{"antigravity"}) {
			t.Errorf("agents: %v", s.Agents)
		}
	}
	for _, a := range v.Agents {
		if a.ID == "antigravity" && (len(a.SameSkills) > 0 || len(a.SameMCP) > 0) {
			t.Errorf("twins with the app alone: %v %v", a.SameSkills, a.SameMCP)
		}
	}
}

// With the MCP router on, the app and agy share one router entry in the
// file they both read: written once, not over again by each on every
// sync, and backed up each time.
func TestAntigravityTwinsShareOneRouterEntry(t *testing.T) {
	h, cfg := antigravity(t)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	t.Cleanup(hubStopAll)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{"antigravity"}}))
	ok(t)(SetMCPHub(true))
	p := filepath.Join(cfg, "mcp_config.json")
	if !strings.Contains(read(t, p), `"`+HubEntry+`"`) {
		t.Fatalf("no router entry:\n%s", read(t, p))
	}
	for i := range 2 {
		r, err := Sync()
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(r.Changed, "agy") || slices.Contains(r.Changed, "antigravity") {
			t.Errorf("sync %d wrote the shared file again: %v\n%s", i, r.Changed, read(t, p))
		}
	}
}
