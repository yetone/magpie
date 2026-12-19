package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// xvusrmqj on X (Windows 10): Zed was on the Agents page, and its MCP
// servers were given, but no skill could be given to it. Zed's agent reads
// skills from ~/.agents/skills, the home folder's on every system
// (paths::home_dir, %USERPROFILE% on Windows), wherever its settings
// folder is, and a trusted worktree's .agents/skills (global_skills_dir in
// crates/agent_skills/agent_skills.rs, docs/src/ai/skills.md "Where
// Skills Live", zed-industries/zed v1.33.0). Each place magpie finds Zed's
// settings on this system gives the same skills folder.
func TestZedSkillsShared(t *testing.T) {
	type place struct {
		name string
		dir  func(h string) string // Zed's settings folder
		env  map[string]func(h string) string
	}
	var cases []place
	switch runtime.GOOS {
	case "windows":
		cases = []place{
			{name: "home's AppData", dir: func(h string) string { return filepath.Join(h, "AppData", "Roaming", "Zed") }},
			{name: "APPDATA", dir: func(h string) string { return filepath.Join(h, "Roam", "Zed") },
				env: map[string]func(string) string{"APPDATA": func(h string) string { return filepath.Join(h, "Roam") }}},
		}
	case "darwin":
		cases = []place{{name: "~/.config/zed", dir: func(h string) string { return filepath.Join(h, ".config", "zed") }}}
	default:
		cases = []place{
			{name: "XDG_CONFIG_HOME", dir: func(h string) string { return filepath.Join(h, "xdg", "zed") },
				env: map[string]func(string) string{"XDG_CONFIG_HOME": func(h string) string { return filepath.Join(h, "xdg") }}},
			{name: "~/.config/zed", dir: func(h string) string { return filepath.Join(h, ".config", "zed") }},
		}
	}
	cases = append(cases, place{name: "MAGPIE_ZED_CONFIG_DIR", dir: func(h string) string { return filepath.Join(h, "zedg") },
		env: map[string]func(string) string{"MAGPIE_ZED_CONFIG_DIR": func(h string) string { return filepath.Join(h, "zedg") }}})

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			t.Setenv("MAGPIE_ZED_CONFIG_DIR", "")
			for k, v := range c.env {
				t.Setenv(k, v(h))
			}
			write(t, filepath.Join(c.dir(h), "settings.json"), "{}\n")

			shared := filepath.Join(h, ".agents", "skills")
			tg := targetByID("zed")
			if tg == nil || tg.Skills != shared {
				t.Fatalf("zed's skills folder isn't %s: %+v", shared, tg)
			}
			if tg.MCP == nil || tg.MCP.Path != filepath.Join(c.dir(h), "settings.json") {
				t.Errorf("zed's MCP file: %+v", tg.MCP)
			}
			// the same folder as Goose's
			if !slices.Contains(tg.SkillsAlso, "goose") {
				t.Errorf("zed shares ~/.agents/skills with goose: %v", tg.SkillsAlso)
			}

			// the page offers Zed for a skill, and for a project's
			v, err := Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(v.Agents, func(a AgentView) bool { return a.ID == "zed" })
			if i < 0 {
				t.Fatal("Zed isn't on the page")
			}
			if a := v.Agents[i]; a.Skills != shared || a.ProjectSkills != ".agents/skills" {
				t.Errorf("Zed on the page: skills %q, a project's %q", a.Skills, a.ProjectSkills)
			}

			src := filepath.Join(h, "src", "skills")
			skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
			ok(t)(InstallSkills(src, []string{"pdf"}, []string{"zed"}))
			if !ours(filepath.Join(shared, "pdf"), "pdf") {
				t.Fatal("~/.agents/skills/pdf isn't the library's")
			}
			if _, err := os.Stat(filepath.Join(shared, "pdf", "SKILL.md")); err != nil {
				t.Errorf("Zed can't read the skill: %v", err)
			}
			ok(t)(SkillAgents("pdf", nil))
			if _, err := os.Lstat(filepath.Join(shared, "pdf")); !os.IsNotExist(err) {
				t.Errorf("~/.agents/skills still has it once Zed is unticked: %v", err)
			}

			proj := filepath.Join(t.TempDir(), "app")
			write(t, filepath.Join(proj, "README"), "app\n")
			ok(t)(AddProject(proj))
			ok(t)(ProjectSkill(proj, "pdf", []string{"zed"}))
			if !ours(filepath.Join(proj, ".agents", "skills", "pdf"), "pdf") {
				t.Error("the project's .agents/skills/pdf isn't the library's")
			}
		})
	}
}
