package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPluginReplacementKeepsDirectProjectParts(t *testing.T) {
	for _, update := range []bool{false, true} {
		t.Run(map[bool]string{false: "import", true: "update"}[update], func(t *testing.T) {
			sandbox(t)
			src := filepath.Join(t.TempDir(), "kit")
			write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit","version":"1"}`)
			for _, name := range []string{"kept", "removed"} {
				skill(t, filepath.Join(src, "skills", name), name, "Old instructions")
			}
			write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"kept-server":{"command":"fixture-only"},"removed-server":{"command":"fixture-only"}}}`)
			ok(t)(InstallPlugins(src, nil, []string{}))
			ok(t)(GroupSkills("", "project-skills", []string{"kept", "removed"}))
			projects := []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")}
			filters := [][]string{{"codex"}, {"claude", "gemini"}}
			for i, dir := range projects {
				gitInit(t, dir)
				ok(t)(AddProject(dir))
				ok(t)(ProjectSkills(dir, []string{"kept", "removed"}, filters[i]))
				ok(t)(ProjectServer(dir, "kept-server", []string{"codex"}))
				ok(t)(ProjectServer(dir, "removed-server", []string{"codex"}))
			}
			ok(t)(ProjectPlugin(projects[0], "project-kit", []string{"claude"}))

			replacement := filepath.Join(t.TempDir(), "replacement")
			if update {
				replacement = src
				if err := os.RemoveAll(filepath.Join(src, "skills", "removed")); err != nil {
					t.Fatal(err)
				}
			}
			write(t, filepath.Join(replacement, ".claude-plugin/plugin.json"), `{"name":"project-kit","version":"2"}`)
			skill(t, filepath.Join(replacement, "skills", "kept"), "kept", "New instructions")
			skill(t, filepath.Join(replacement, "skills", "added"), "added", "New skill")
			write(t, filepath.Join(replacement, ".mcp.json"), `{"mcpServers":{"kept-server":{"command":"fixture-new"},"added-server":{"command":"fixture-new"}}}`)
			if update {
				ok(t)(UpdatePlugin("project-kit"))
			} else {
				ok(t)(InstallPlugins(replacement, nil, []string{}))
			}
			for _, syncAgain := range []bool{false, true} {
				if syncAgain {
					ok(t)(Sync())
				}
				l := loadT(t)
				if g := l.skillGroup("project-skills"); g == nil || !slices.Equal(g.Skills, []string{"kept"}) {
					t.Errorf("skill group after replacement (sync %v): %+v", syncAgain, g)
				}
				for i, dir := range projects {
					p := l.project(dir)
					if i == 0 {
						if !slices.Equal(p.Plugins["project-kit"], []string{"claude"}) {
							t.Errorf("whole plugin assignment changed: %+v", p.Plugins)
						}
						there(t, filepath.Join(dir, ".claude/skills/added/SKILL.md"))
					}
					if len(p.Skills) != 1 || !slices.Equal(p.Skills["kept"], filters[i]) {
						t.Errorf("%s direct skill assignments after replacement (sync %v): %+v", dir, syncAgain, p.Skills)
					}
					if len(p.Servers) != 1 || !slices.Equal(p.Servers["kept-server"], []string{"codex"}) {
						t.Errorf("%s direct server assignments after replacement (sync %v): %+v", dir, syncAgain, p.Servers)
					}
					for _, id := range filters[i] {
						path := filepath.Join(dir, ProjectSkillsDir(id), "kept", "SKILL.md")
						if got := read(t, path); !strings.Contains(got, "New instructions") {
							t.Errorf("%s does not have the replacement skill: %q", path, got)
						}
						gone(t, filepath.Join(dir, ProjectSkillsDir(id), "removed"))
						gone(t, filepath.Join(dir, ProjectSkillsDir(id), "added"))
					}
					cfg := read(t, filepath.Join(dir, ".codex/config.toml"))
					if !strings.Contains(cfg, "fixture-new") || strings.Contains(cfg, "removed-server") || strings.Contains(cfg, "added-server") {
						t.Errorf("%s project servers: %s", dir, cfg)
					}
				}
			}
			ok(t)(RemovePlugin("project-kit"))
			for _, p := range loadT(t).Projects {
				if len(p.Skills)+len(p.Servers) != 0 {
					t.Errorf("removed plugin kept direct assignments: %+v", p)
				}
			}
		})
	}
}

func TestPluginReplacementKeepsAliasedProjectSkill(t *testing.T) {
	sandbox(t)
	own := filepath.Join(t.TempDir(), "own")
	skill(t, filepath.Join(own, "kept"), "kept", "The user's own skill")
	ok(t)(InstallSkills(own, []string{"kept"}, []string{}))
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "Old plugin skill")
	ok(t)(InstallPlugins(src, nil, []string{}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "project-kit-kept", []string{"codex"}))
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "New plugin skill")
	ok(t)(InstallPlugins(src, nil, []string{}))
	p := loadT(t).project(proj)
	if !slices.Equal(p.Skills["project-kit-kept"], []string{"codex"}) || len(p.Skills) != 1 {
		t.Errorf("aliased direct skill assignment: %+v", p.Skills)
	}
	if got := read(t, filepath.Join(proj, ".agents/skills/project-kit-kept/SKILL.md")); !strings.Contains(got, "New plugin skill") {
		t.Errorf("aliased projection has not followed the replacement: %q", got)
	}
	if got := read(t, filepath.Join(skillDir("kept"), "SKILL.md")); !strings.Contains(got, "The user's own skill") {
		t.Errorf("the user's colliding skill changed: %q", got)
	}
}

func TestPluginReplacementKeepsNamesAfterClashLeaves(t *testing.T) {
	sandbox(t)
	own := filepath.Join(t.TempDir(), "own")
	skill(t, filepath.Join(own, "kept"), "kept", "The user's own skill")
	ok(t)(InstallSkills(own, []string{"kept"}, []string{}))
	ok(t)(SaveServer("", Server{Name: "kept-server", Transport: "stdio", Command: "user-fixture", Agents: []string{}}))
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "Plugin instructions")
	write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"kept-server":{"command":"plugin-fixture"}}}`)
	ok(t)(InstallPlugins(src, nil, []string{}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "project-kit-kept", []string{"codex"}))
	ok(t)(ProjectServer(proj, "project-kit-kept-server", []string{"codex"}))
	ok(t)(change(func(l *Library) error {
		p := l.plugin("project-kit")
		p.SkillNames, p.MCPNames = nil, nil
		return nil
	}))
	ok(t)(RemoveSkills([]string{"kept"}))
	ok(t)(RemoveServer("kept-server"))
	ok(t)(InstallPlugins(src, nil, []string{}))
	l := loadT(t)
	p := l.project(proj)
	if !slices.Equal(p.Skills["project-kit-kept"], []string{"codex"}) {
		t.Errorf("skill alias changed after its old clash left: %+v", p.Skills)
	}
	if !slices.Equal(p.Servers["project-kit-kept-server"], []string{"codex"}) {
		t.Errorf("server alias changed after its old clash left: %+v", p.Servers)
	}
	if l.skill("kept") != nil || l.server("kept-server") != nil {
		t.Error("replacement renamed the plugin's existing members")
	}
	there(t, filepath.Join(proj, ".agents/skills/project-kit-kept/SKILL.md"))
	if got := read(t, filepath.Join(proj, ".codex/config.toml")); !strings.Contains(got, "project-kit-kept-server") {
		t.Errorf("the project's aliased server was lost: %s", got)
	}
	ok(t)(InstallPlugins(src, nil, []string{}))
	if got := read(t, filepath.Join(proj, ".agents/skills/project-kit-kept/SKILL.md")); !strings.Contains(got, "Plugin instructions") {
		t.Errorf("migrated plugin lost its aliased skill on the next import: %q", got)
	}
}

// An installed copy that can't be read is what importing again mends: the
// import goes on, and the names kept in the library still keep the
// project's uses (#8122)
func TestPluginReplacementMendsAnUnreadableCopy(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "Old instructions")
	ok(t)(InstallPlugins(src, nil, []string{}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "kept", []string{"codex"}))
	projected := filepath.Join(proj, ProjectSkillsDir("codex"), "kept", "SKILL.md")
	write(t, filepath.Join(pluginDir("project-kit"), ".claude-plugin/plugin.json"), "{")
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "New instructions")
	if _, err := InstallPlugins(src, nil, []string{}); err != nil {
		t.Fatalf("importing again refused to mend an unreadable copy: %v", err)
	}
	if got := read(t, projected); !strings.Contains(got, "New instructions") {
		t.Errorf("the project's skill after the import: %q", got)
	}
}

// A plugin installed before the names were kept, whose copy can't be
// read, is imported as it was before #8122: the import goes on, and only
// its parts' project uses are lost
func TestPluginReplacementOlderUnreadableCopyStillImports(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "Old instructions")
	ok(t)(InstallPlugins(src, nil, []string{}))
	var raw map[string]any
	if err := json.Unmarshal([]byte(read(t, path())), &raw); err != nil {
		t.Fatal(err)
	}
	for _, p := range raw["plugins"].([]any) {
		delete(p.(map[string]any), "skillNames")
		delete(p.(map[string]any), "mcpNames")
	}
	b, _ := json.Marshal(raw)
	write(t, path(), string(b))
	write(t, filepath.Join(pluginDir("project-kit"), ".claude-plugin/plugin.json"), "{")
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "New instructions")
	if _, err := InstallPlugins(src, nil, []string{}); err != nil {
		t.Fatalf("an older plugin with an unreadable copy can't be imported again: %v", err)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if b := l.plugin("project-kit"); b == nil || !slices.Contains(b.Skills, "kept") {
		t.Errorf("the plugin after the import: %+v", b)
	}
}

func TestPluginReplacementNewMemberDoesNotInheritAlias(t *testing.T) {
	sandbox(t)
	own := filepath.Join(t.TempDir(), "own")
	skill(t, filepath.Join(own, "kept"), "kept", "The user's own skill")
	ok(t)(InstallSkills(own, []string{"kept"}, []string{}))
	ok(t)(SaveServer("", Server{Name: "kept-server", Transport: "stdio", Command: "user-fixture", Agents: []string{}}))
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "kept"), "kept", "Old plugin skill")
	write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"kept-server":{"command":"old-fixture"}}}`)
	ok(t)(InstallPlugins(src, nil, []string{}))
	ok(t)(GroupSkills("", "project-skills", []string{"kept", "project-kit-kept"}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "project-kit-kept", []string{"codex"}))
	ok(t)(ProjectServer(proj, "project-kit-kept-server", []string{"codex"}))
	replacement := filepath.Join(t.TempDir(), "replacement")
	write(t, filepath.Join(replacement, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(replacement, "skills", "project-kit-kept"), "project-kit-kept", "Unrelated new skill")
	write(t, filepath.Join(replacement, ".mcp.json"), `{"mcpServers":{"project-kit-kept-server":{"command":"new-fixture"}}}`)
	ok(t)(InstallPlugins(replacement, nil, []string{}))
	for _, syncAgain := range []bool{false, true} {
		if syncAgain {
			ok(t)(Sync())
		}
		l := loadT(t)
		p := l.project(proj)
		if len(p.Skills)+len(p.Servers) != 0 {
			t.Errorf("new members inherited the deleted members' direct assignments (sync %v): %+v", syncAgain, p)
		}
		if g := l.skillGroup("project-skills"); g == nil || !slices.Equal(g.Skills, []string{"kept"}) {
			t.Errorf("new skill inherited the deleted skill's group (sync %v): %+v", syncAgain, g)
		}
		if l.skill("project-kit-kept") == nil || l.server("project-kit-kept-server") == nil {
			t.Fatal("replacement did not install the new members")
		}
		gone(t, filepath.Join(proj, ".agents/skills/project-kit-kept"))
		if got := read(t, filepath.Join(proj, ".codex/config.toml")); strings.Contains(got, "new-fixture") || strings.Contains(got, "old-fixture") {
			t.Errorf("unassigned replacement server was projected: %s", got)
		}
	}
}

func TestPluginReplacementNewMemberCannotTakeSurvivingAlias(t *testing.T) {
	sandbox(t)
	own := filepath.Join(t.TempDir(), "own")
	skill(t, filepath.Join(own, "z"), "z", "The user's own skill")
	ok(t)(InstallSkills(own, []string{"z"}, []string{}))
	ok(t)(SaveServer("", Server{Name: "z-server", Transport: "stdio", Command: "user-fixture", Agents: []string{}}))
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "z"), "z", "Old plugin skill")
	write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"z-server":{"command":"old-fixture"}}}`)
	ok(t)(InstallPlugins(src, nil, []string{}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "project-kit-z", []string{"codex"}))
	ok(t)(ProjectServer(proj, "project-kit-z-server", []string{"codex"}))
	skill(t, filepath.Join(src, "skills", "project-kit-z"), "project-kit-z", "Unrelated new skill")
	skill(t, filepath.Join(src, "skills", "z"), "z", "Updated surviving skill")
	write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"project-kit-z-server":{"command":"new-fixture"},"z-server":{"command":"updated-fixture"}}}`)
	for round := range 2 {
		ok(t)(InstallPlugins(src, nil, []string{}))
		l := loadT(t)
		p := l.project(proj)
		if !slices.Equal(p.Skills["project-kit-z"], []string{"codex"}) || !slices.Equal(p.Servers["project-kit-z-server"], []string{"codex"}) {
			t.Errorf("new members displaced the surviving members' direct assignments (round %d): %+v", round, p)
		}
		if got := read(t, filepath.Join(proj, ".agents/skills/project-kit-z/SKILL.md")); !strings.Contains(got, "Updated surviving skill") {
			t.Errorf("the old alias no longer projects its original member (round %d): %q", round, got)
		}
		if got := read(t, filepath.Join(proj, ".codex/config.toml")); !strings.Contains(got, "updated-fixture") || strings.Contains(got, "new-fixture") {
			t.Errorf("the old server alias no longer projects its original member (round %d): %s", round, got)
		}
		if l.skill("project-kit-project-kit-z") == nil || l.server("project-kit-project-kit-z-server") == nil {
			t.Errorf("new members did not receive their own free aliases (round %d)", round)
		}
	}
}

func TestPluginReplacementKeepsDuplicateDeclaredNames(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "a"), "shared", "First member")
	skill(t, filepath.Join(src, "skills", "b"), "shared", "Second member")
	ok(t)(InstallPlugins(src, nil, []string{}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "project-kit-shared", []string{"codex"}))
	for round := range 2 {
		ok(t)(InstallPlugins(src, nil, []string{}))
		l := loadT(t)
		p := l.plugin("project-kit")
		if !slices.Equal(p.SkillNames["skills/a:shared"], []string{"shared"}) || !slices.Equal(p.SkillNames["skills/b:shared"], []string{"project-kit-shared"}) {
			t.Errorf("duplicate declaration identities (round %d): %+v", round, p.SkillNames)
		}
		if got := l.project(proj).Skills; len(got) != 1 || !slices.Equal(got["project-kit-shared"], []string{"codex"}) {
			t.Errorf("duplicate member assignment (round %d): %+v", round, got)
		}
		if got := read(t, filepath.Join(proj, ".agents/skills/project-kit-shared/SKILL.md")); !strings.Contains(got, "Second member") {
			t.Errorf("the second declared member changed identity (round %d): %q", round, got)
		}
	}
}

func TestPluginReplacementRemovedDuplicateDoesNotPassAssignment(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "a"), "shared", "First member")
	skill(t, filepath.Join(src, "skills", "b"), "shared", "Second member")
	ok(t)(InstallPlugins(src, nil, []string{}))
	ok(t)(GroupSkills("", "project-skills", []string{"shared"}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "shared", []string{"codex"}))
	if err := os.RemoveAll(filepath.Join(src, "skills", "a")); err != nil {
		t.Fatal(err)
	}
	ok(t)(InstallPlugins(src, nil, []string{}))
	l := loadT(t)
	if p := l.project(proj); len(p.Skills) != 0 {
		t.Errorf("remaining duplicate inherited the removed member's direct assignment: %+v", p.Skills)
	}
	if l.skillGroup("project-skills") != nil {
		t.Error("remaining duplicate inherited the removed member's group")
	}
	gone(t, filepath.Join(proj, ".agents/skills/shared"))
	if l.skill("shared") != nil || l.skill("project-kit-shared") == nil {
		t.Error("remaining duplicate lost its own installed name")
	}
}

func TestPluginReplacementLegacyPartialDuplicateKeepsNoAssignment(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "kit")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"project-kit"}`)
	skill(t, filepath.Join(src, "skills", "a"), "shared", "First member")
	skill(t, filepath.Join(src, "skills", "b"), "shared", "Second member")
	ok(t)(InstallPlugins(src, nil, []string{}))
	proj := filepath.Join(t.TempDir(), "project")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	ok(t)(ProjectSkill(proj, "project-kit-shared", []string{"codex"}))
	ok(t)(RemoveSkills([]string{"shared"}))
	ok(t)(change(func(l *Library) error {
		l.plugin("project-kit").SkillNames = nil
		return nil
	}))
	ok(t)(InstallPlugins(src, nil, []string{}))
	if p := loadT(t).project(proj); len(p.Skills) != 0 {
		t.Errorf("legacy duplicate of unknown source inherited a direct assignment: %+v", p.Skills)
	}
	gone(t, filepath.Join(proj, ".agents/skills/project-kit-shared"))
}
