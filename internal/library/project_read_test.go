package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A project's own subagent and skill are listed by what their files say. One
// that leads out of the project isn't: the list, and what taking it over
// copies into the library, would be of a file the folder only points at.
func TestProjectOwnFilesAreReadInTheProject(t *testing.T) {
	_, proj := projectLib(t)
	out := t.TempDir()
	write(t, filepath.Join(out, "private.md"), "---\nname: private\ndescription: not the project's\n---\nkeep out\n")
	agents := filepath.Join(proj, ".claude", "agents")
	write(t, filepath.Join(agents, "tester.md"), "---\nname: tester\ndescription: Runs the tests\n---\nRun them.\n")
	symlinkAt(t, filepath.Join(out, "private.md"), filepath.Join(agents, "linked.md"))
	skill(t, filepath.Join(proj, ".claude", "skills", "deploy"), "deploy", "Deploys")
	linked := filepath.Join(proj, ".claude", "skills", "linked")
	if err := os.MkdirAll(linked, 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkAt(t, filepath.Join(out, "private.md"), filepath.Join(linked, "SKILL.md"))

	if got := ownNames(t, proj); got != "deploy tester" {
		t.Errorf("the project's own: %q, want deploy and tester alone", got)
	}
}

// ownNames are the skills and subagents of its own that proj is listed with.
func ownNames(t *testing.T, proj string) string {
	t.Helper()
	p := loadT(t).project(proj)
	if p == nil {
		t.Fatalf("%s isn't a project", proj)
	}
	var names []string
	own := p.ownResources()
	for _, kind := range []string{"skills", "subagents"} {
		for _, r := range own[kind] {
			names = append(names, r.Name)
		}
	}
	return strings.Join(names, " ")
}
