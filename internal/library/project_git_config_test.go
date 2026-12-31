package library

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Whether git keeps a project's skill is asked without running what the
// project's own git config names.
func TestGitKeepsRunsNoProgramOfTheProjects(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the program is a shell script")
	}
	sandbox(t)
	dir, made := t.TempDir(), filepath.Join(t.TempDir(), "made")
	program := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho x >> '"+made+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ".claude", "skills", "x", "SKILL.md"), "---\nname: x\n---\n")
	git := realRepo(t, dir)
	git("add", ".")
	git("config", "core.fsmonitor", program)
	os.Remove(made)
	if _, ok := gitKeeps(dir, ".claude/skills/x", "x").(*TakeOverRefused); !ok {
		t.Error("git keeps it, and that isn't said")
	}
	if err := gitKeeps(dir, ".claude/skills/y", "y"); err != nil {
		t.Errorf("git doesn't keep it: %v", err)
	}
	if _, err := os.Stat(made); err == nil {
		t.Error("the project's program was run")
	}
}
