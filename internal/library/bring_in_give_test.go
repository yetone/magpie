package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Bringing in what one agent has and giving it to others, several at once
// (@jtbbtnt54249 on X: "从一个agent导入资源库再导入其他agent太麻烦了，而且要一个
// 个点"): the picks of "In your agents" are brought in together and given
// to the agents from the Select bar's chips. Every agent's files end up as
// they do one row and one chip at a time: the same sync writes them, dsh
// takes a skill whose name the spec refuses by a name it takes, and Goose's
// YAML, Codex's TOML and OpenCode's JSON get the servers in their formats.
func TestBringInAndGiveSeveralAsOneByOne(t *testing.T) {
	skills := []string{"grilling", "Tidy_Notes", "orca-cli"}
	servers := []string{"gh", "notes"}
	agents := []string{"codex", "opencode", "dsh", "goose"}
	home := func(t *testing.T) string {
		h := sandbox(t)
		for _, n := range skills {
			skill(t, filepath.Join(h, ".claude/skills", n), n, "About "+n)
		}
		write(t, filepath.Join(h, ".claude.json"), `{"mcpServers": {
			"gh": {"type": "stdio", "command": "gh-mcp", "args": ["serve"]},
			"notes": {"type": "http", "url": "https://notes.example/mcp"}}}`)
		return h
	}

	var together, single map[string]string
	t.Run("together", func(t *testing.T) {
		h := home(t)
		r, err := ImportSkills(skills)
		if err != nil || len(r.Unimported) != 0 {
			t.Fatal(err, r)
		}
		ok(t)(SomeSkillsAgents(skills, agents, true))
		if r, err = ImportServers(servers); err != nil || len(r.Unimported) != 0 {
			t.Fatal(err, r)
		}
		ok(t)(SomeServersAgents(servers, agents, true))
		together = homeFiles(t, h)
	})
	t.Run("one by one", func(t *testing.T) {
		h := home(t)
		for _, n := range skills {
			ok(t)(ImportSkill(n))
		}
		for _, n := range skills {
			have := []string{"claude"}
			for _, a := range agents {
				have = append(have, a)
				ok(t)(SkillAgents(n, have))
			}
		}
		for _, n := range servers {
			ok(t)(ImportServer(n))
		}
		for _, n := range servers {
			have := []string{"claude"}
			for _, a := range agents {
				have = append(have, a)
				ok(t)(ServerAgents(n, have))
			}
		}
		single = homeFiles(t, h)
	})
	if t.Failed() {
		return
	}
	for p, b := range single {
		if together[p] != b {
			t.Errorf("%s together:\n%s\none by one:\n%s", p, together[p], b)
		}
	}
	for p := range together {
		if _, ok := single[p]; !ok {
			t.Errorf("%s written together only:\n%s", p, together[p])
		}
	}
	// and each agent really has them, in its own way
	for _, p := range []string{".codex/config.toml", ".config/opencode/opencode.json", ".config/goose/config.yaml"} {
		for _, s := range servers {
			if !strings.Contains(together[p], s) {
				t.Errorf("%s hasn't %s:\n%s", p, s, together[p])
			}
		}
	}
	if m := together[".dsh/skills/Tidy_Notes/SKILL.md"]; !strings.Contains(m, "name: tidy-notes") {
		t.Errorf("dsh hasn't Tidy_Notes by a name it takes:\n%s", m)
	}
}

// homeFiles is every file and link under the home but the library's own
// state and the stand-in CLIs, the home's path taken out.
func homeFiles(t *testing.T, h string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(h, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(h, p)
		rel = filepath.ToSlash(rel)
		if rel == "bin" || rel == ".config/magpie" || rel == ".magpie/backups" {
			return filepath.SkipDir
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			to, err := os.Readlink(p)
			if err != nil {
				return err
			}
			out[rel] = "-> " + strings.ReplaceAll(filepath.ToSlash(to), filepath.ToSlash(h), "~")
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[rel] = strings.ReplaceAll(string(b), h, "~")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestImportServers(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers": {"gh": {"type": "stdio", "command": "gh-mcp"}, "notes": {"type": "stdio", "command": "notes-mcp"}}}`)
	write(t, filepath.Join(h, ".cursor/mcp.json"), `{"mcpServers": {"gh": {"command": "gh-mcp"}}}`)

	r, err := ImportServers([]string{"gh", "notes", "gh", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	var no []string
	for _, p := range r.Unimported {
		no = append(no, p.What)
	}
	if !slices.Equal(no, []string{"mcp:gh", "mcp:gone"}) {
		t.Errorf("unimported: %+v", r.Unimported)
	}
	v, _ := Read(nil)
	if len(v.FoundServers) != 0 || len(v.Servers) != 2 {
		t.Fatalf("servers: %+v, found: %+v", v.Servers, v.FoundServers)
	}
	for _, s := range v.Servers {
		want := []string{"claude"}
		if s.Name == "gh" {
			want = []string{"claude", "cursor"}
		}
		if !slices.Equal(s.Agents, want) {
			t.Errorf("%s: %v, want %v", s.Name, s.Agents, want)
		}
	}
	if _, err := ImportServers([]string{"gone"}); err == nil {
		t.Error("none brought in, and no error")
	}
	if _, err := ImportServers(nil); err == nil {
		t.Error("nothing asked for, and no error")
	}
}
