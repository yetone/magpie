package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/testenv"
)

// windy on Discord: `magpie library` listed, beside a skill or a server,
// agents not installed here. It lists those installed, as the page does;
// one not installed is kept ticked in the library for the day it is back,
// and named only while it still holds that kind, to be taken out.
func TestLibraryStatusLeavesOutAgentsNotHere(t *testing.T) {
	h := t.TempDir()
	for k, v := range map[string]string{"HOME": h, "USERPROFILE": h, "XDG_CONFIG_HOME": filepath.Join(h, ".config"), "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": "", "APPDATA": "", "LOCALAPPDATA": "", "PATH": filepath.Join(h, "bin")} {
		t.Setenv(k, v)
	}
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range []string{"claude", "codex"} {
		testenv.Program(t, filepath.Join(h, "bin", b), "#!/bin/sh\n")
		write(filepath.Join(h, "bin", b+".exe"), "")
	}
	write(filepath.Join(h, ".claude/settings.json"), "{}")
	write(filepath.Join(h, ".codex/config.toml"), "")
	write(filepath.Join(h, ".agents/skills/orca/SKILL.md"), "---\nname: orca\ndescription: Orca\n---\n")
	if _, err := library.ImportSkill("orca"); err != nil {
		t.Fatal(err)
	}
	// gemini was never installed here: ticked by another computer
	who := []string{"claude", "codex", "gemini"}
	if _, err := library.SkillAgents("orca", who); err != nil {
		t.Fatal(err)
	}
	if _, err := library.SaveServer("", library.Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: who}); err != nil {
		t.Fatal(err)
	}
	// codex uninstalled, its folder with it
	for _, n := range []string{"codex", "codex.exe"} {
		os.Remove(filepath.Join(h, "bin", n))
	}
	if err := os.RemoveAll(filepath.Join(h, ".codex")); err != nil {
		t.Fatal(err)
	}
	out, err := captureStdout(t, func() error { return libraryCmd([]string{"library"}) })
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orca", "fs"} {
		var line string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, name) && strings.Contains(l, "→") {
				line = l
			}
		}
		if !strings.Contains(line, "claude") || strings.Contains(line, "codex") || strings.Contains(line, "gemini") {
			t.Errorf("%s's agents should be claude alone: %q\n%s", name, line, out)
		}
	}
}
