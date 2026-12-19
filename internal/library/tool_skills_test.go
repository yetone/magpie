package library

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin tool that asks for skills:read is told the skills the calling
// agent is given, as the hub gives them (givenSkills): those ticked for it,
// none off on this computer, every one on for an app magpie can't tell
// (""), with each one's description, source and SKILL.md. Telling it
// writes nothing: the library and the agents' folders are as they were.
func TestToolSkillsAreTheAgents(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "theirs"), "theirs", "Codex's")
	skill(t, filepath.Join(src, "resting"), "resting", "Off here")
	ok(t)(InstallSkills(src, []string{"pdf", "resting"}, []string{"claude"}))
	ok(t)(InstallSkills(src, []string{"theirs"}, []string{"codex"}))
	ok(t)(SkillHere("resting", false))

	if plugin.ToolSkills == nil {
		t.Fatal("the library doesn't give plugin tools their skills")
	}
	names := func(ks []plugin.ToolSkill) []string {
		var out []string
		for _, k := range ks {
			out = append(out, k.Name)
		}
		return out
	}
	before := filesUnder(t, h)
	got, err := plugin.ToolSkills("claude")
	if err != nil || !slices.Equal(names(got), []string{"pdf"}) {
		t.Fatalf("claude's: %+v, %v", got, err)
	}
	pdf := got[0]
	if pdf.Description != "Read PDFs" || pdf.Source != filepath.Join(src, "pdf") {
		t.Errorf("pdf: %+v", pdf)
	}
	if b, err := os.ReadFile(pdf.File); err != nil || !strings.Contains(string(b), "description: Read PDFs") {
		t.Errorf("pdf's SKILL.md at %s: %q, %v", pdf.File, b, err)
	}
	if got, _ := plugin.ToolSkills("codex"); !slices.Equal(names(got), []string{"theirs"}) {
		t.Errorf("codex's: %v", names(got))
	}
	if got, _ := plugin.ToolSkills(""); !slices.Equal(names(got), []string{"pdf", "theirs"}) {
		t.Errorf("an app magpie can't tell: %v", names(got))
	}
	if got, err := plugin.ToolSkills("gemini"); err != nil || len(got) != 0 {
		t.Errorf("an agent given none: %v, %v", names(got), err)
	}
	if after := filesUnder(t, h); !slices.Equal(before, after) {
		t.Errorf("reading the skills wrote:\nbefore %v\nafter  %v", before, after)
	}
	// a library that can't be read is not known, never no skills
	if err := os.WriteFile(path(), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := plugin.ToolSkills("claude"); err == nil {
		t.Errorf("a corrupt library read as %v", names(got))
	}
}

// filesUnder is every file and folder under dir with its size and time, to tell
// whether anything was written.
func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			out = append(out, p+" "+fi.ModTime().String()+" "+fi.Mode().String()+" "+strconv.FormatInt(fi.Size(), 10))
		}
		return nil
	})
	return out
}
