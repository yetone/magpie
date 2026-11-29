package library

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// Machine-generated suffixes must not carry the source owner's capitals
// into dsh's lowercase-only skill names (#6737, rodrigueez).
func TestSkillAliasLowercasesSourceSuffix(t *testing.T) {
	h := sandbox(t)
	const name = "anti-defensive-writing"
	const first, second = "First/skills", "Kiterlin/skills"
	var updated atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		description := "First source"
		switch {
		case strings.HasPrefix(r.URL.Path, "/"+first+"/"):
		case strings.HasPrefix(r.URL.Path, "/"+second+"/"):
			description = "Second source"
			if updated.Load() {
				description += " updated"
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.Write(tarball(t, map[string]string{name + "/SKILL.md": "---\nname: " + name + "\ndescription: " + description + "\n---\n"}))
	}))
	t.Cleanup(srv.Close)
	was := tarballURL
	tarballURL = func(repo, ref string) string { return srv.URL + "/" + repo + "/" + ref }
	t.Cleanup(func() { tarballURL = was })
	ok(t)(InstallSkills(first, []string{name}, []string{"dsh"}))
	r := ok(t)(InstallSkills(second, []string{name}, []string{"dsh"}))
	const alias = "anti-defensive-writing-kiterlin"
	if !slices.Equal(r.Installed, []string{alias}) {
		t.Fatalf("installed %v, want the lowercase alias %s", r.Installed, alias)
	}
	check := func() {
		t.Helper()
		for _, dir := range []string{skillDir(alias), filepath.Join(h, ".dsh", "skills", alias)} {
			if got := read(t, filepath.Join(dir, "SKILL.md")); !strings.Contains(got, "\nname: "+alias+"\n") {
				t.Errorf("the skill at %s has no matching lowercase name:\n%s", dir, got)
			}
		}
		l, _ := load()
		s := l.skill(alias)
		if s == nil || s.Called != name || s.Source == nil || s.Source.Repo != second {
			t.Fatalf("the alias lost its original name or source: %+v", s)
		}
	}
	check()
	r = ok(t)(InstallSkills(second, []string{name}, []string{"dsh"}))
	if len(r.Installed) != 0 || !slices.Equal(r.Had, []string{alias}) {
		t.Fatalf("reinstall changed the alias: installed %v, had %v", r.Installed, r.Had)
	}
	updated.Store(true)
	ok(t)(UpdateSkill(alias, false))
	ok(t)(Sync())
	check()
	if got := read(t, filepath.Join(skillDir(alias), "SKILL.md")); !strings.Contains(got, "Second source updated") {
		t.Fatalf("the aliased skill was not updated: %s", got)
	}
}

func TestSkillAliasLowercaseCollision(t *testing.T) {
	sandbox(t)
	l := &Library{Skills: []*Skill{
		{Name: "pdf"}, {Name: "pdf-kiterlin"}, {Name: "pdf-kiterlin-tools"}, {Name: "pdf-tools"},
	}}
	src := Source{Kind: "github", Repo: "Kiterlin/Tools"}
	if got := l.freeSkillName("pdf", src); got != "pdf-kiterlin-2" {
		t.Fatalf("lowercase collisions produced %q, want pdf-kiterlin-2", got)
	}
	// An occupied folder not recorded in library.json is protected as well
	write(t, filepath.Join(skillDir("pdf-kiterlin-2"), "SKILL.md"), "mine")
	if got := l.freeSkillName("pdf", src); got != "pdf-kiterlin-3" {
		t.Fatalf("the existing lowercase folder was reused: %q", got)
	}
	// A grouped skill uses the same suffix rule as a source owner
	l.Skills[0].Source = &src
	if got := l.besideName("pdf", src, "Writing/pdf"); got != "pdf-writing" {
		t.Fatalf("the group suffix kept capitals: %q", got)
	}
	if got := l.freeSkillName("OwnName", src); got != "OwnName" {
		t.Fatalf("a name without a generated suffix changed: %q", got)
	}
	if got := withSuffix("OwnName", "Kiterlin"); got != "OwnName-kiterlin" {
		t.Fatalf("the user's original name changed with its suffix: %q", got)
	}
	// Persisted aliases are identified by source, not regenerated on import
	legacy := &Skill{Name: "pdf-Kiterlin", Called: "pdf", Source: &Source{Kind: "github", Repo: "Kiterlin/Tools", Path: "pdf"}}
	l.Skills = append(l.Skills, legacy)
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	saved, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.hadSkill(src, Candidate{Name: "pdf", Path: "pdf"}, ""); got == nil || got.Name != legacy.Name {
		t.Fatalf("the saved alias was regenerated: %+v", got)
	}
}
