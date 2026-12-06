package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/testenv"
)

// scienceHome is Claude Science installed in the sandbox as its installer
// leaves it on Linux (~/.local/bin/claude-science, agent.findScience),
// with its folder; it gives back the folder.
func scienceHome(t *testing.T, h string) string {
	t.Helper()
	bin := filepath.Join(h, ".local", "bin", "claude-science")
	testenv.Program(t, bin, "#!/bin/sh\n")
	write(t, bin+".exe", "")
	d := filepath.Join(h, ".claude-science")
	if err := os.MkdirAll(filepath.Join(d, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

type scienceFile struct {
	Servers []map[string]any `json:"servers"`
}

func readScience(t *testing.T, p string) scienceFile {
	t.Helper()
	var f scienceFile
	if err := json.Unmarshal([]byte(read(t, p)), &f); err != nil {
		t.Fatalf("%v:\n%s", err, read(t, p))
	}
	return f
}

func scienceServer(f scienceFile, name string) map[string]any {
	for _, s := range f.Servers {
		if s["name"] == name {
			return s
		}
	}
	return nil
}

func scienceProblem(r *Result, what string) string {
	for _, p := range r.Problems {
		if p.Agent == "claude-science" && p.What == what {
			return p.Error
		}
	}
	return ""
}

// Claude Science had no place in the Library (xxxh155279 on X): its
// daemon finds its skills in ~/.claude-science/skills, or its org's
// folder once it is signed in to one, and runs the servers of
// mcp/local-mcp.json, both moved by its config.toml (claude-science
// 0.1.72).
func TestScienceTarget(t *testing.T) {
	h := sandbox(t)
	d := scienceHome(t, h)
	tg := targetByID("claude-science")
	if tg == nil {
		t.Fatalf("claude-science is not a target: %v", ids(Targets()))
	}
	if tg.MCP == nil || tg.MCP.Path != filepath.Join(d, "mcp", "local-mcp.json") || tg.MCP.Format != fmtScience {
		t.Errorf("mcp: %+v", tg.MCP)
	}
	if tg.Skills != filepath.Join(d, "skills") || !tg.Copy || tg.Instructions != "" {
		t.Errorf("skills: %q copy %v instructions %q", tg.Skills, tg.Copy, tg.Instructions)
	}
	for _, kind := range []string{"mcp", "skills"} {
		if id, err := Takes("Claude Science", kind); id != "claude-science" || err != nil {
			t.Errorf("Takes(Claude Science, %s): %q %v", kind, id, err)
		}
	}

	// signed in to an org: its skills are that org's; the servers stay
	org := "0b8e7a52-3d4f-4c1a-9e2b-5f6a7b8c9d0e"
	write(t, filepath.Join(d, "active-org.json"), `{"org_uuid":"`+org+`","org_name":"Lab"}`)
	if tg := targetByID("claude-science"); tg.Skills != filepath.Join(d, "orgs", org, "skills") || tg.MCP.Path != filepath.Join(d, "mcp", "local-mcp.json") {
		t.Errorf("org: %q %q", tg.Skills, tg.MCP.Path)
	}
	// one it doesn't take for an org is none (HJ)
	for _, bad := range []string{`{"org_uuid":"../x"}`, `{"org_uuid":42}`, `not json`} {
		write(t, filepath.Join(d, "active-org.json"), bad)
		if tg := targetByID("claude-science"); tg.Skills != filepath.Join(d, "skills") {
			t.Errorf("%s: %q", bad, tg.Skills)
		}
	}

	// config.toml moves its data, the servers' folder, and where it
	// keeps its sign-in, each ~ the home folder
	data := filepath.Join(h, "sci-data")
	write(t, filepath.Join(d, "config.toml"), "data_dir = \"~/sci-data\"\n\n[paths]\nauth_dir = \"~/sci-auth\"\n")
	write(t, filepath.Join(h, "sci-auth", "active-org.json"), `{"org_uuid":"`+org+`"}`)
	if tg := targetByID("claude-science"); tg.Skills != filepath.Join(data, "orgs", org, "skills") || tg.MCP.Path != filepath.Join(data, "mcp", "local-mcp.json") {
		t.Errorf("config.toml: %q %q", tg.Skills, tg.MCP.Path)
	}
	abs := filepath.Join(h, "servers-here")
	write(t, filepath.Join(d, "config.toml"), "[paths]\nlocal_mcp_root = '"+abs+"'\n")
	if tg := targetByID("claude-science"); tg.Skills != filepath.Join(d, "skills") || tg.MCP.Path != filepath.Join(abs, "local-mcp.json") {
		t.Errorf("local_mcp_root: %q %q", tg.Skills, tg.MCP.Path)
	}

	// one magpie can't read, or a path relative to wherever the daemon
	// was started: nothing is written, and it says why
	for _, bad := range []string{"data_dir = \n", "data_dir = \"sci\"\n"} {
		write(t, filepath.Join(d, "config.toml"), bad)
		tg := targetByID("claude-science")
		if tg == nil || tg.Unreached == nil {
			t.Errorf("%q: %+v", bad, tg)
		}
	}
	os.Remove(filepath.Join(d, "config.toml"))
	write(t, filepath.Join(d, "mcp", "local-mcp.json"), `{"servers":[]}`)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"claude-science"}}))
	write(t, filepath.Join(d, "config.toml"), "data_dir = \n")
	r, _ := SaveServer("", Server{Name: "git", Transport: "stdio", Command: "uvx", Agents: []string{"claude-science"}})
	if r == nil || !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Agent == "claude-science" }) {
		t.Errorf("an unreadable config.toml said nothing: %+v", r)
	}
	if strings.Contains(read(t, filepath.Join(d, "mcp", "local-mcp.json")), "git") {
		t.Errorf("written with config.toml unreadable:\n%s", read(t, filepath.Join(d, "mcp", "local-mcp.json")))
	}
}

// A server goes into local-mcp.json as Claude Science's own add writes
// one: by its name, its command, args and env; the user's servers and
// what they hold that magpie doesn't (description, origin) are kept, and
// taking magpie's out leaves them.
func TestScienceMCP(t *testing.T) {
	h := sandbox(t)
	d := scienceHome(t, h)
	p := filepath.Join(d, "mcp", "local-mcp.json")
	write(t, p, `{
  "servers": [
    {
      "name": "mine",
      "command": "uvx",
      "args": ["mine-mcp"],
      "env": {},
      "description": "my own",
      "origin": "user",
      "registered_at": "2026-11-30T10:00:00.000Z"
    }
  ]
}
`)
	agents := []string{"claude-science"}
	fs := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Env: map[string]string{"ROOT": "/work"}, Agents: agents}
	bare := Server{Name: "bare", Transport: "stdio", Command: "bare-mcp", Agents: agents}
	for _, s := range []Server{fs, bare} {
		ok(t)(SaveServer("", s))
	}
	f := readScience(t, p)
	if len(f.Servers) != 3 || f.Servers[0]["name"] != "mine" {
		t.Fatalf("servers, the user's first:\n%s", read(t, p))
	}
	got := scienceServer(f, "fs")
	if got["command"] != "npx" {
		t.Errorf("fs: %v", got)
	} else if a, _ := got["args"].([]any); len(a) != 2 || a[1] != "@mcp/fs" {
		t.Errorf("fs args: %v", got)
	} else if e, _ := got["env"].(map[string]any); e["ROOT"] != "/work" {
		t.Errorf("fs env: %v", got)
	}
	for _, k := range []string{"type", "transport", "url", "mcpServers"} {
		if _, ok := got[k]; ok {
			t.Errorf("fs has %s, which Claude Science's entries never have: %v", k, got)
		}
	}
	// as its own add writes it, args and env there even when empty
	if b := scienceServer(f, "bare"); b["args"] == nil || b["env"] == nil {
		t.Errorf("bare: %v", b)
	}
	if !strings.HasPrefix(read(t, p), "{\n  \"servers\": [\n    {\n      \"name\": \"mine\"") {
		t.Errorf("not written as its own save writes it:\n%s", read(t, p))
	}
	mine := scienceServer(f, "mine")
	if mine["description"] != "my own" || mine["origin"] != "user" || mine["registered_at"] == nil {
		t.Errorf("the user's server changed: %v", mine)
	}

	// read back, and left as they are by a sync that changes nothing
	tg := targetByID("claude-science")
	back, err := tg.MCP.read()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Server{fs, bare} {
		if s := back[want.Name]; s == nil || !s.same(&want) {
			t.Errorf("%s read back as %+v", want.Name, s)
		}
	}
	if back["mine"] == nil || back["mine"].Command != "uvx" {
		t.Errorf("mine read back as %+v", back["mine"])
	}
	before := read(t, p)
	ok(t)(Sync())
	if read(t, p) != before {
		t.Errorf("a sync rewrote servers that are as the library has them:\n%s", read(t, p))
	}

	// a description Claude Science's agent gave magpie's server stays
	var raw map[string]any
	json.Unmarshal([]byte(read(t, p)), &raw)
	for _, s := range raw["servers"].([]any) {
		if m := s.(map[string]any); m["name"] == "fs" {
			m["description"] = "files"
		}
	}
	b, _ := json.MarshalIndent(raw, "", "  ")
	write(t, p, string(b))
	fs.Args = []string{"-y", "@mcp/fs", "/data"}
	ok(t)(SaveServer("fs", fs))
	if s := scienceServer(readScience(t, p), "fs"); s["description"] != "files" || len(s["args"].([]any)) != 3 {
		t.Errorf("fs changed: %v", s)
	}

	for _, s := range []string{"fs", "bare"} {
		ok(t)(RemoveServer(s))
	}
	f = readScience(t, p)
	if len(f.Servers) != 1 || f.Servers[0]["name"] != "mine" || f.Servers[0]["description"] != "my own" {
		t.Errorf("after:\n%s", read(t, p))
	}
}

// The daemon writes local-mcp.json 0600 in a folder of 0700: one magpie
// makes is the same.
func TestScienceMCPNewFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows")
	}
	h := sandbox(t)
	d := scienceHome(t, h)
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"claude-science"}}))
	p := filepath.Join(d, "mcp", "local-mcp.json")
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", st, err)
	}
	if st, err := os.Stat(filepath.Dir(p)); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("folder: %v %v", st, err)
	}
	if f := readScience(t, p); len(f.Servers) != 1 || f.Servers[0]["name"] != "fs" {
		t.Errorf("%s", read(t, p))
	}
}

// What Claude Science's own add refuses isn't given it: a remote server
// (kept in its database, operon-cli.db, which magpie doesn't write), a
// name it doesn't take or one of the servers it ships, an environment
// name it doesn't take, and a ${NAME} it would send as written.
func TestScienceMCPRefused(t *testing.T) {
	h := sandbox(t)
	d := scienceHome(t, h)
	p := filepath.Join(d, "mcp", "local-mcp.json")
	agents := []string{"claude-science"}
	for _, c := range []struct {
		s    Server
		want string
	}{
		{Server{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: agents}, "database"},
		{Server{Name: "old", Transport: "sse", URL: "https://example.com/sse", Agents: agents}, "database"},
		{Server{Name: "My_Server", Transport: "stdio", Command: "x", Agents: agents}, "lowercase"},
		{Server{Name: "x-", Transport: "stdio", Command: "x", Agents: agents}, "lowercase"},
		{Server{Name: "claude-tools", Transport: "stdio", Command: "x", Agents: agents}, "claude"},
		{Server{Name: "pubmed", Transport: "stdio", Command: "x", Agents: agents}, "of its own"},
		{Server{Name: "directory-0b8e7a52-3d4f-4c1a-9e2b-5f6a7b8c9d0e", Transport: "stdio", Command: "x", Agents: agents}, "directory-"},
		{Server{Name: "dashenv", Transport: "stdio", Command: "x", Env: map[string]string{"MY-KEY": "1"}, Agents: agents}, "MY-KEY"},
		{Server{Name: "refs", Transport: "stdio", Command: "x", Env: map[string]string{"TOKEN": "${TOKEN}"}, Agents: agents}, ""},
	} {
		r, err := SaveServer("", c.s)
		if err != nil {
			t.Errorf("%s: %v", c.s.Name, err)
			continue
		}
		if why := scienceProblem(r, "mcp:"+c.s.Name); why == "" || !strings.Contains(why, c.want) {
			t.Errorf("%s: %q", c.s.Name, why)
		}
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("written:\n%s", read(t, p))
	}
	tg := targetByID("claude-science")
	if err := tg.MCP.supports(&Server{Name: "fs", Transport: "stdio", Command: "npx"}); err != nil {
		t.Errorf("fs: %v", err)
	}
	// the router's entry is remote: each server keeps its own, said so
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.ID == "claude-science" && (!a.NoRemote || !a.CommandsOnly || !a.NoSSE || !a.NoEnvRefs) {
			t.Errorf("view: %+v", a)
		}
	}
}

// A local-mcp.json Claude Science can't parse is one it lists no server
// of and won't write ("would wipe your configured servers"): magpie
// neither writes over it nor takes it for none.
func TestScienceMCPUnreadable(t *testing.T) {
	h := sandbox(t)
	d := scienceHome(t, h)
	p := filepath.Join(d, "mcp", "local-mcp.json")
	for _, bad := range []string{
		`{"servers": [`,
		`{"servers": [{"name": "x"}]}`,
		`{"servers": [{"name": "x", "command": ""}]}`,
		`{"servers": [{"name": "x", "command": "y", "args": "z"}]}`,
		`{"servers": [{"name": "x", "command": "y", "env": {"A": 1}}]}`,
		`{"servers": {"x": {}}}`,
	} {
		write(t, p, bad)
		r, _ := SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"claude-science"}})
		if read(t, p) != bad {
			t.Errorf("%s written over:\n%s", bad, read(t, p))
		}
		if r == nil || len(r.Problems) == 0 {
			t.Errorf("%s: nothing said", bad)
		}
		ok(t)(RemoveServer("fs"))
	}
}

// Claude Science skips a skill that is a link (KUr), so it gets copies,
// made again when the library's changes and gone when it's taken away;
// one by the name of a skill it ships, which it puts back at each
// start, isn't given it, and its own aren't offered to bring in.
func TestScienceSkills(t *testing.T) {
	h := sandbox(t)
	d := scienceHome(t, h)
	sk := filepath.Join(d, "skills")
	// shipped (stamped), the user's draft, and a plugin's
	skill(t, filepath.Join(sk, "literature-review"), "literature-review", "shipped")
	write(t, filepath.Join(sk, "literature-review", ".catalog_stamp"), "abc\n")
	skill(t, filepath.Join(sk, "mine"), "mine", "My own")
	skill(t, filepath.Join(sk, "plug"), "plug", "a plugin's")
	write(t, filepath.Join(sk, "plug", ".plugin"), "{}")

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range foundSkills(l) {
		names = append(names, f.Name)
	}
	if slices.Contains(names, "literature-review") || slices.Contains(names, "plug") || !slices.Contains(names, "mine") {
		t.Errorf("found: %v", names)
	}

	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "literature-review"), "literature-review", "the library's")
	if _, err := ProbeSkills(src); err != nil {
		t.Fatal(err)
	}
	r, err := InstallSkills(src, []string{"pdf", "literature-review"}, []string{"claude-science"})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(sk, "pdf")
	if st, err := os.Lstat(p); err != nil || !st.IsDir() {
		t.Fatalf("pdf is no folder of its own (Claude Science skips a link): %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		t.Error("pdf has no SKILL.md")
	}
	if _, err := os.Stat(filepath.Join(p, ".catalog_stamp")); err == nil {
		t.Error("pdf has a catalog stamp: Claude Science would take it for one it ships")
	}
	if why := scienceProblem(r, "skill:literature-review"); !strings.Contains(why, "puts back") {
		t.Errorf("literature-review: %q (%+v)", why, r.Problems)
	}
	if !strings.Contains(read(t, filepath.Join(sk, "literature-review", "SKILL.md")), "shipped") {
		t.Error("the shipped literature-review was replaced")
	}
	if _, err := os.Stat(filepath.Join(sk, "literature-review", ".catalog_stamp")); err != nil {
		t.Error("the shipped literature-review lost its stamp")
	}

	// given to no one: nothing said, and the shipped one left alone
	ok(t)(SkillAgents("literature-review", []string{}))
	if _, err := os.Stat(filepath.Join(sk, "literature-review", ".catalog_stamp")); err != nil {
		t.Error("the shipped literature-review went")
	}

	// changed in the library: copied again
	write(t, filepath.Join(skillDir("pdf"), "notes.md"), "more")
	ok(t)(Sync())
	if read(t, filepath.Join(p, "notes.md")) != "more" {
		t.Error("pdf's copy wasn't made again")
	}
	// taken from Claude Science: its copy goes, the user's stay
	ok(t)(SkillAgents("pdf", []string{}))
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("pdf's copy is still there: %v", err)
	}
	for _, n := range []string{"mine", "plug", "literature-review"} {
		if _, err := os.Stat(filepath.Join(sk, n, "SKILL.md")); err != nil {
			t.Errorf("%s went", n)
		}
	}
}

// Claude Science in a WSL distro: its folder is the distro's
// ~/.claude-science, and a path its config.toml names is the distro's.
func TestScienceWSLTarget(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	home := filepath.Join(root, "home", "me")
	write(t, filepath.Join(home, ".claude-science", "skills", "x", "SKILL.md"), "---\nname: x\n---\n")
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu-24.04": "home:/home/me\ndir:.claude-science\nbin:claude-science\n",
	}, map[string]string{"Ubuntu-24.04": root}))
	id := "claude-science@wsl:Ubuntu-24.04"
	tg := targetByID(id)
	if tg == nil {
		t.Fatalf("%s isn't a target: %v", id, ids(Targets()))
	}
	d := filepath.Join(home, ".claude-science")
	if tg.Skills != filepath.Join(d, "skills") || !tg.Copy || tg.MCP == nil || tg.MCP.Path != filepath.Join(d, "mcp", "local-mcp.json") || !tg.MCP.WSL {
		t.Errorf("%+v %+v", tg, tg.MCP)
	}
	write(t, filepath.Join(d, "config.toml"), "data_dir = \"/srv/sci\"\n")
	if tg := targetByID(id); tg.Skills != filepath.Join(root, "srv", "sci", "skills") || tg.MCP.Path != filepath.Join(root, "srv", "sci", "mcp", "local-mcp.json") {
		t.Errorf("data_dir: %q %q", tg.Skills, tg.MCP.Path)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{id}}))
	if f := readScience(t, filepath.Join(root, "srv", "sci", "mcp", "local-mcp.json")); len(f.Servers) != 1 || f.Servers[0]["command"] != "npx" {
		t.Errorf("%+v", f)
	}
}
