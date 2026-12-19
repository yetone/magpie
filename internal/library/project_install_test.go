package library

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Kxsg79bEYFP4 on X: a skill installed into a project goes there for the
// agents picked, and to no agent user-wide; a skill the project had keeps
// the agents it had beside the new ones.
func TestInstallSkillsIntoProject(t *testing.T) {
	h, proj := projectLib(t)
	skill(t, filepath.Join(h, "src", "xlsx"), "xlsx", "Sheets")
	ok(t)(ProjectSkill(proj, "pdf", []string{"codex"}))

	r := ok(t)(InstallSkillsInProjectCtx(t.Context(), filepath.Join(h, "src"), []string{"xlsx", "pdf"}, proj, []string{"claude"}))
	if !slices.Equal(r.Installed, []string{"xlsx"}) || !slices.Equal(r.Had, []string{"pdf"}) {
		t.Errorf("installed %v had %v", r.Installed, r.Had)
	}
	l, _ := load()
	if s := l.skill("xlsx"); s == nil || len(s.Agents) != 0 {
		t.Errorf("xlsx in the library: %+v", s)
	}
	gone(t, filepath.Join(h, ".claude", "skills", "xlsx"))
	gone(t, filepath.Join(h, ".agents", "skills", "xlsx"))
	v, _ := Read(nil)
	got := v.Projects[0].Skills
	if !slices.Equal(got["xlsx"], []string{"claude"}) || !slices.Equal(got["pdf"], []string{"claude", "codex"}) {
		t.Errorf("project skills: %+v", got)
	}
	for _, e := range []string{".claude/skills/xlsx", ".claude/skills/pdf", ".agents/skills/pdf"} {
		if !isLink(t, filepath.Join(proj, e)) {
			t.Errorf("%s isn't placed", e)
		}
	}
	gone(t, filepath.Join(proj, ".agents", "skills", "xlsx"))

	// one from a repository, as the market installs it
	cavemanRepo(t)
	ok(t)(InstallMarketSkillInProjectCtx(t.Context(), "owner/caveman", "caveman", proj, []string{"codex"}))
	l, _ = load()
	if s := l.skill("caveman"); s == nil || len(s.Agents) != 0 {
		t.Errorf("caveman in the library: %+v", s)
	}
	v, _ = Read(nil)
	if got := v.Projects[0].Skills["caveman"]; !slices.Equal(got, []string{"codex"}) {
		t.Errorf("caveman in the project: %v", got)
	}
	if !isLink(t, filepath.Join(proj, ".agents", "skills", "caveman")) {
		t.Error("caveman isn't placed for codex")
	}
}

// What can't go into the project is refused before anything is installed.
func TestInstallSkillsIntoProjectRefused(t *testing.T) {
	h, proj := projectLib(t)
	skill(t, filepath.Join(h, "src", "xlsx"), "xlsx", "Sheets")
	src := filepath.Join(h, "src")
	for _, c := range []struct {
		dir    string
		agents []string
		says   string
	}{
		{filepath.Join(h, "elsewhere"), []string{"claude"}, "no project"},
		{proj, []string{"claude", "crush"}, "crush"},
		{proj, nil, "no agents"},
	} {
		if _, err := InstallSkillsInProjectCtx(t.Context(), src, []string{"xlsx"}, c.dir, c.agents); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s %v: %v", c.dir, c.agents, err)
		}
	}
	if l, _ := load(); l.skill("xlsx") != nil {
		t.Error("xlsx was installed")
	}
	if v, _ := Read(nil); len(v.Projects[0].Skills) != 0 {
		t.Errorf("project skills: %+v", v.Projects[0].Skills)
	}
}
