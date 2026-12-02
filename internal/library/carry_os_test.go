package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// onOS has magpie write and read the library as on os (cmdOS).
func onOS(t *testing.T, os string) {
	t.Helper()
	was := cmdOS
	cmdOS = os
	t.Cleanup(func() { cmdOS = was })
}

// TestServersLinuxIntoWindows: GenevaVelm7852 on X, one library on Ubuntu
// and Windows 11. A backup or sync from Ubuntu brings /home/… paths and
// a bare npx; Windows keeps the starts it runs, and carries on what came
// in, so a sync doesn't go back and forth over them.
func TestServersLinuxIntoWindows(t *testing.T) {
	onOS(t, "linux")
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "notes", Transport: "stdio", Command: "/home/g/.local/bin/notes-mcp", Args: []string{"--db", "/home/g/notes.db"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "fetch", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fetch"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "git", Transport: "stdio", Command: "uvx", Args: []string{"mcp-server-git"}, Agents: []string{"claude"}}))
	ubuntu := carry(t)

	onOS(t, "windows")
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "notes", Transport: "stdio", Command: `C:\Users\g\notes\notes-mcp.exe`, Args: []string{"--db", `C:\Users\g\notes.db`}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "fetch", Transport: "stdio", Command: "cmd", Args: []string{"/c", "npx", "-y", "@mcp/fetch"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "git", Transport: "stdio", Command: "uvx", Args: []string{"mcp-server-git", "--old"}, Agents: []string{"claude"}}))
	in := ubuntu
	ok(t)(Put(&in))

	if s := serverIn(t, "notes"); s.Command != `C:\Users\g\notes\notes-mcp.exe` || strings.Join(s.Args, " ") != `--db C:\Users\g\notes.db` || s.Shared == nil || s.Shared.Command != "/home/g/.local/bin/notes-mcp" {
		t.Errorf("Ubuntu's path took the place of Windows' own: %+v %+v", s, s.Shared)
	}
	if s := serverIn(t, "fetch"); s.Command != "cmd" || s.Shared == nil || s.Shared.Command != "npx" {
		t.Errorf("npx took the place of cmd /c npx: %+v %+v", s, s.Shared)
	}
	// a start both systems run is the other computer's change, as before
	if s := serverIn(t, "git"); strings.Join(s.Args, " ") != "mcp-server-git" || s.Shared != nil {
		t.Errorf("a change both can run didn't come in: %+v", s)
	}
	if got, want := mustJSON(t, carry(t)), mustJSON(t, ubuntu); got != want {
		t.Errorf("Windows carries other than what came in:\n%s\n%s", got, want)
	}
	// putting it again changes nothing
	again := ubuntu
	if r := ok(t)(Put(&again)); len(r.Changed) != 0 {
		t.Errorf("the same bundle again wrote %v", r.Changed)
	}
}

// TestServersWindowsIntoLinux is the other way: Windows' C:\ paths and
// cmd /c never take the place of what Ubuntu runs, and a server new here
// written cmd.exe's way comes in as the command inside it.
func TestServersWindowsIntoLinux(t *testing.T) {
	onOS(t, "windows")
	sandbox(t)
	ok(t)(SaveServer("", Server{Name: "notes", Transport: "stdio", Command: `C:\Users\g\notes\notes-mcp.exe`, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "fetch", Transport: "stdio", Command: "npx.cmd", Args: []string{"-y", "@mcp/fetch"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "search", Transport: "stdio", Command: "cmd", Args: []string{"/c", "npx", "-y", "@mcp/search"}, Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "paint", Transport: "stdio", Command: `C:\Tools\paint-mcp.exe`, Agents: []string{"claude"}}))
	windows := carry(t)

	onOS(t, "linux")
	h := sandbox(t)
	ok(t)(SaveServer("", Server{Name: "notes", Transport: "stdio", Command: "/home/g/.local/bin/notes-mcp", Agents: []string{"claude"}}))
	ok(t)(SaveServer("", Server{Name: "fetch", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fetch"}, Agents: []string{"claude"}}))
	in := windows
	ok(t)(Put(&in))

	if s := serverIn(t, "notes"); s.Command != "/home/g/.local/bin/notes-mcp" || s.Shared == nil || s.Shared.Command != `C:\Users\g\notes\notes-mcp.exe` {
		t.Errorf("Windows' path took the place of Ubuntu's own: %+v", s)
	}
	if s := serverIn(t, "fetch"); s.Command != "npx" || s.Shared == nil || s.Shared.Command != "npx.cmd" {
		t.Errorf("npx.cmd took the place of npx: %+v", s)
	}
	if s := serverIn(t, "search"); s.Command != "npx" || strings.Join(s.Args, " ") != "-y @mcp/search" || s.Shared == nil || s.Shared.Command != "cmd" {
		t.Errorf("a new cmd /c server came in as %+v", s)
	}
	// nothing here to start instead: it comes in as it is
	if s := serverIn(t, "paint"); s.Command != `C:\Tools\paint-mcp.exe` || s.Shared != nil {
		t.Errorf("a Windows-only server came in as %+v", s)
	}
	c := read(t, filepath.Join(h, ".claude.json"))
	if strings.Contains(c, `C:\\Users\\g\\notes`) || strings.Contains(c, "npx.cmd") || strings.Contains(c, `"cmd"`) {
		t.Errorf("Claude Code was given Windows' starts: %s", c)
	}
	if got, want := mustJSON(t, carry(t)), mustJSON(t, windows); got != want {
		t.Errorf("Ubuntu carries other than what came in:\n%s\n%s", got, want)
	}
}

// TestServerPathInOtherHome: a Mac's /Users/me/mcp/x.js is the same file
// in this computer's home when it is there.
func TestServerPathInOtherHome(t *testing.T) {
	onOS(t, "linux")
	h := sandbox(t)
	write(t, filepath.Join(h, "mcp/tasks.js"), "")
	b := Bundle{MCP: []*Server{{Name: "nope", Transport: "stdio", Command: "node", Args: []string{"/Users/magpie-test-other/mcp/nope.js"}, Agents: []string{"claude"}},
		{Name: "tasks", Transport: "stdio", Command: "node", Args: []string{"/Users/magpie-test-other/mcp/tasks.js"}, Agents: []string{"claude"}}}}
	sent := mustJSON(t, b.MCP)
	ok(t)(Put(&b))
	if s := serverIn(t, "tasks"); len(s.Args) != 1 || s.Args[0] != filepath.Join(h, "mcp/tasks.js") || s.Shared == nil || s.Shared.Args[0] != "/Users/magpie-test-other/mcp/tasks.js" {
		t.Errorf("tasks: %+v", s)
	}
	// with no file here there is nothing to point it at
	if s := serverIn(t, "nope"); s.Args[0] != "/Users/magpie-test-other/mcp/nope.js" || s.Shared != nil {
		t.Errorf("nope: %+v", s)
	}
	if got := mustJSON(t, carry(t).MCP); got != sent {
		t.Errorf("carried\n%s\nnot what came in\n%s", got, sent)
	}
}

// TestSkillFolderBetweenSystems: a skill each computer has from its own
// folder keeps this computer's folder when the other's comes in: a link
// to it stays, a copy of it takes the files that came in. What this
// computer carries is the other's folder, so a sync doesn't go back and
// forth over it.
func TestSkillFolderBetweenSystems(t *testing.T) {
	for _, c := range []struct{ os, theirs string }{
		{"linux", `C:\Users\g\skills\notes`},
		{"windows", "/home/g/skills/notes"},
	} {
		for _, linked := range []bool{false, true} {
			t.Run(c.os+map[bool]string{false: "/copy", true: "/link"}[linked], func(t *testing.T) {
				onOS(t, c.os)
				h := sandbox(t)
				mine := filepath.Join(h, "myskills")
				skill(t, filepath.Join(mine, "notes"), "notes", "Mine")
				ok(t)(InstallSkills(mine, []string{"notes"}, []string{"claude"}))
				if !linked { // a copy, as where no link can be made
					if err := os.Remove(SkillPath("notes")); err != nil {
						t.Fatal(err)
					}
					if err := copyDir(filepath.Join(mine, "notes"), SkillPath("notes")); err != nil {
						t.Fatal(err)
					}
				}
				theirs := carry(t)
				theirs.Skills[0].Source = &Source{Kind: "folder", Dir: c.theirs}
				theirs.Skills[0].Files = map[string][]byte{"SKILL.md": []byte("---\nname: notes\ndescription: Theirs\n---\n")}
				theirs.Skills[0].Exec = nil
				sent := mustJSON(t, theirs.Skills)
				in := theirs
				ok(t)(Put(&in))

				if linksTo(SkillPath("notes"), filepath.Join(mine, "notes")) != linked {
					t.Errorf("linked to this computer's folder: %v, want %v", !linked, linked)
				}
				if s := read(t, filepath.Join(mine, "notes/SKILL.md")); !strings.Contains(s, "Mine") {
					t.Errorf("this computer's folder was written: %s", s)
				}
				want := "Theirs"
				if linked {
					want = "Mine"
				}
				if s := read(t, filepath.Join(SkillPath("notes"), "SKILL.md")); !strings.Contains(s, want) {
					t.Errorf("the library's notes: %s, want %s", s, want)
				}
				l, _ := load()
				if s := l.skill("notes"); s.Source.Dir != filepath.Join(mine, "notes") || s.Shared == nil || s.Shared.Dir != c.theirs {
					t.Errorf("notes: %+v %+v", s.Source, s.Shared)
				}
				if got := carry(t); got.Skills[0].Source.Dir != c.theirs || !linked && mustJSON(t, got.Skills) != sent {
					t.Errorf("carried\n%s\nnot what came in\n%s", mustJSON(t, got.Skills), sent)
				}
				again := theirs
				if r := ok(t)(Put(&again)); len(r.Changed) != 0 {
					t.Errorf("the same bundle again wrote %v", r.Changed)
				}
			})
		}
	}
}

// TestSkillFolderInOtherHome: a skill linked from a folder in another
// computer's home is linked from the same folder in this one's.
func TestSkillFolderInOtherHome(t *testing.T) {
	onOS(t, "linux")
	h := sandbox(t)
	skill(t, filepath.Join(h, "skills/pdf"), "pdf", "Here")
	b := Bundle{Skills: []*CarriedSkill{{Name: "pdf", Source: &Source{Kind: "folder", Dir: "/Users/magpie-test-other/skills/pdf"},
		Files: map[string][]byte{"SKILL.md": []byte("---\nname: pdf\ndescription: There\n---\n")}, Agents: []string{"claude"}}}}
	ok(t)(Put(&b))
	if to, err := os.Readlink(SkillPath("pdf")); err != nil || filepath.Clean(to) != filepath.Join(h, "skills/pdf") {
		t.Errorf("pdf: %q %v", to, err)
	}
	if got := carry(t); got.Skills[0].Source.Dir != "/Users/magpie-test-other/skills/pdf" {
		t.Errorf("carried %+v", got.Skills[0].Source)
	}
}

// TestBundleWithout: a bundle that leaves the skills or the servers out
// keeps this computer's, as JSON from another magpie says it.
func TestBundleWithout(t *testing.T) {
	h := sandbox(t)
	skill(t, filepath.Join(h, "src/pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"pdf"}, []string{"claude"}))
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{"claude"}}))
	note := "From the other computer."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &note, Agents: []string{"claude"}}))
	here := carry(t)

	var b Bundle
	if err := json.Unmarshal([]byte(`{"instructions":{"agents":["claude"]},"texts":{"default":"Theirs."},"mcp":[],"skills":[],"without":["mcp","skills"]}`), &b); err != nil {
		t.Fatal(err)
	}
	ok(t)(Put(&b))
	got := carry(t)
	if len(got.Skills) != 1 || len(got.MCP) != 1 || got.Texts["default"] != "Theirs." {
		t.Fatalf("after a bundle without skills and servers: %s", mustJSON(t, got))
	}
	if _, err := os.Stat(filepath.Join(h, ".claude/skills/pdf/SKILL.md")); err != nil {
		t.Errorf("pdf left claude: %v", err)
	}

	// Leaving one carries the other
	theirs := here
	theirs.MCP = []*Server{{Name: "web", Transport: "http", URL: "https://example.com/mcp", Agents: []string{"claude"}}}
	theirs.Skills = nil
	ok(t)(Put(theirs.Leaving(PartSkills)))
	got = carry(t)
	if len(got.Skills) != 1 || len(got.MCP) != 1 || got.MCP[0].Name != "web" {
		t.Fatalf("after one without skills: %s", mustJSON(t, got))
	}
	if l := here.Leaving(PartSkills, PartMCP); !slices.Equal(l.Without, []string{"mcp", "skills"}) || len(l.Skills) != 0 || len(l.MCP) != 0 || len(here.Skills) != 1 {
		t.Errorf("Leaving: %+v, and the bundle it was made from %d skills", l.Without, len(here.Skills))
	}
	if l := here.Leaving(); l != &here {
		t.Error("Leaving nothing made a copy")
	}
}

// A part turned back on joins by name, this computer's staying on a name
// both have.
func TestBundleJoined(t *testing.T) {
	mine := &Bundle{MCP: []*Server{{Name: "a", Command: "mine"}, {Name: "b", Command: "b"}},
		Skills: []*CarriedSkill{{Name: "x"}}, Icons: map[string]string{"a": "mine"}}
	theirs := &Bundle{MCP: []*Server{{Name: "a", Command: "theirs"}, {Name: "c", Command: "c"}},
		Skills: []*CarriedSkill{{Name: "y"}}, Icons: map[string]string{"a": "theirs", "c": "c"}}
	j := Joined(PartMCP, mine, theirs)
	var got []string
	for _, s := range j.MCP {
		got = append(got, s.Name+"="+s.Command)
	}
	if !slices.Equal(got, []string{"a=mine", "b=b", "c=c"}) || j.Icons["a"] != "mine" || j.Icons["c"] != "c" {
		t.Fatalf("servers joined: %v, icons %v", got, j.Icons)
	}
	if s := Joined(PartSkills, mine, theirs).Skills; len(s) != 2 || s[0].Name != "x" || s[1].Name != "y" {
		t.Fatalf("skills joined: %+v", s)
	}
	if Joined(PartMCP, mine, theirs.Leaving(PartMCP)) != nil || Joined(PartMCP, nil, theirs) != nil {
		t.Fatal("joined with a side that leaves the part out")
	}
}
