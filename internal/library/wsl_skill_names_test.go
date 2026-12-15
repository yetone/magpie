package library

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// An agent in a WSL distro takes the skill names its kind does: Alma,
// Gemini CLI and Qwen Code there leave out a skill whose SKILL.md has no
// name as they do on Windows (#9119), and DeepSeek Harness and Droid one
// by a name the spec doesn't take, so each is given a copy naming it, not
// a link to the library's (only Crush's twin was before).
func TestWSLTwinsGetSkillNames(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	h := filepath.Join(root, "home", "me")
	write(t, filepath.Join(h, ".config", "alma", "mcp.json"), "{}\n")
	write(t, filepath.Join(h, ".qwen", "settings.json"), "{}\n")
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu": "home:/home/me\nbin:gemini /usr/bin/gemini\ndir:.qwen\nbin:qwen /usr/bin/qwen\ndir:.config/alma\n" +
			"dir:.dsh\nbin:dsh /usr/bin/dsh\ndir:.factory\nbin:droid /usr/bin/droid\n",
	}, map[string]string{"Ubuntu": root}))
	src := filepath.Join(home(), "src")
	const name, odd = "Tidy-Notes", "PDF_Tools"
	write(t, filepath.Join(src, name, "SKILL.md"), "---\ndescription: Tidy notes\n---\n\n# Notes\n")
	skill(t, filepath.Join(src, odd), odd, "Read PDFs")
	named := []string{"alma@wsl:Ubuntu", "gemini@wsl:Ubuntu", "qwen@wsl:Ubuntu"}
	spec := []string{"dsh@wsl:Ubuntu", "droid@wsl:Ubuntu"}
	ok(t)(InstallSkills(src, []string{name}, named))
	ok(t)(InstallSkills(src, []string{odd}, spec))
	for _, id := range append(named, spec...) {
		tg := targetByID(id)
		if tg == nil || tg.Skills == "" {
			t.Fatalf("%s has no skills: %v", id, ids(Targets()))
		}
		s, want := name, func(n string) bool { return n == name }
		if !slices.Contains(named, id) {
			s, want = odd, specOK
		}
		p := filepath.Join(tg.Skills, s)
		if m, _ := readMeta(p); linked(p) || !ours(p, s) || !want(m.Name) {
			t.Errorf("%s's %s: linked %v, name %q", id, s, linked(p), m.Name)
		}
	}
}
