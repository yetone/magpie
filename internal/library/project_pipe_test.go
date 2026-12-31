//go:build !windows

package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A folder unpacked from an archive can hold a named pipe where an agent
// keeps a file, and opening one never returns. The library's page, and a
// change in the folder, are answered all the same, and the project's other
// files are listed.
func TestProjectPipesAreNotOpened(t *testing.T) {
	_, proj := projectLib(t)
	write(t, filepath.Join(proj, ".claude", "agents", "tester.md"), "---\nname: tester\ndescription: Runs the tests\n---\nRun them.\n")
	skill(t, filepath.Join(proj, ".claude", "skills", "deploy"), "deploy", "Deploys")
	var pipes []string
	for _, rel := range []string{
		".mcp.json", "CLAUDE.md", "AGENTS.md",
		".claude/settings.json", ".claude/settings.local.json",
		".claude/agents/pipe.md", ".claude/skills/pipe/SKILL.md",
		".codex/config.toml", ".pi/settings.json",
	} {
		p := filepath.Join(proj, filepath.FromSlash(rel))
		repotest.Pipe(t, p)
		pipes = append(pipes, p)
	}
	repotest.Answers(t, func() {
		if _, err := Read(nil); err != nil {
			t.Error(err)
		}
	}, pipes...)
	repotest.Answers(t, func() {
		if got := ownNames(t, proj); got != "deploy tester" {
			t.Errorf("the project's own: %q, want deploy and tester", got)
		}
	}, pipes...)
	repotest.Answers(t, func() {
		if _, err := ProjectSkill(proj, "pdf", []string{"claude"}); err != nil {
			t.Error(err)
		}
	}, pipes...)
	there(t, filepath.Join(proj, ".claude", "skills", "pdf", "SKILL.md"))
}

// A file that is nothing but holes takes no room in an archive and as much as
// it says once read: one over the limit isn't.
func TestProjectFileWithoutEndIsNotRead(t *testing.T) {
	_, proj := projectLib(t)
	big := filepath.Join(proj, ".claude", "agents", "big.md")
	write(t, big, "---\nname: big\ndescription: Big\n---\n")
	if got := ownNames(t, proj); got != "big" {
		t.Fatalf("the project's own: %q, want big", got)
	}
	if err := os.Truncate(big, projectFileMost+1); err != nil {
		t.Fatal(err)
	}
	if got := ownNames(t, proj); got != "" {
		t.Errorf("the project's own: %q, want none", got)
	}
}
