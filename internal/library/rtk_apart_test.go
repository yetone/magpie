package library

import (
	"path/filepath"
	"strings"
	"testing"
)

// Moving an agent's own text into the shared text leaves what rtk wrote in
// the file where it is, in each form rtk writes it (AXmake110 on X).
func TestImportInstructionsLeavesRTKs(t *testing.T) {
	block := "<!-- rtk-instructions v2 -->\n# RTK\n\nAlways prefix shell commands with `rtk`.\n<!-- /rtk-instructions -->"
	for _, c := range []struct {
		name, agent, file string
		text, shared, rtk string
	}{
		{"claude's line", "claude", ".claude/CLAUDE.md", "Be brief.\n\n@RTK.md\n", "Be brief.", "@RTK.md"},
		{"codex's whole path", "codex", ".codex/AGENTS.md", "Be brief.\n\n@/home/me/.codex/RTK.md\n\nUse tabs.\n", "Be brief.\n\nUse tabs.", "@/home/me/.codex/RTK.md"},
		{"copilot's block", "copilot", ".copilot/copilot-instructions.md", "Be brief.\n\n" + block + "\n\nUse tabs.\n", "Be brief.\n\nUse tabs.", block},
		{"a line and a block", "claude", ".claude/CLAUDE.md", "@RTK.md\n\nBe brief.\n\n" + block + "\n", "Be brief.", "@RTK.md\n\n" + block},
		{"a sentence about it", "claude", ".claude/CLAUDE.md", "Read @RTK.md first.\n", "Read @RTK.md first.", ""},
		{"a block with no end", "claude", ".claude/CLAUDE.md", "<!-- rtk-instructions v2 -->\nBe brief.\n", "<!-- rtk-instructions v2 -->\nBe brief.", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			f := filepath.Join(h, c.file)
			write(t, f, c.text)
			ok(t)(ImportInstructions(c.agent))
			iv, err := ReadInstructions()
			if err != nil {
				t.Fatal(err)
			}
			if iv.Shared != c.shared {
				t.Errorf("shared:\n%q\nwant\n%q", iv.Shared, c.shared)
			}
			want := blockBegin + "\n" + c.shared + "\n" + blockEnd + "\n"
			if c.rtk != "" {
				want = c.rtk + "\n\n" + want
			}
			if s := read(t, f); s != want {
				t.Errorf("%s:\n%q\nwant\n%q", c.file, s, want)
			}
			if n := ownLines(t, c.agent); n != 0 {
				t.Errorf("%d lines of its own after the move", n)
			}
		})
	}
}

// A file with only rtk's text in it has nothing of the user's to move.
func TestImportInstructionsOnlyRTKs(t *testing.T) {
	h := sandbox(t)
	f := filepath.Join(h, ".claude/CLAUDE.md")
	write(t, f, "@RTK.md\n")
	if n := ownLines(t, "claude"); n != 0 {
		t.Errorf("%d lines of its own", n)
	}
	if _, err := ImportInstructions("claude"); err == nil || !strings.Contains(err.Error(), "only what RTK wrote") {
		t.Errorf("err: %v", err)
	}
	if s := read(t, f); s != "@RTK.md\n" {
		t.Errorf("CLAUDE.md: %q", s)
	}
	if iv, _ := ReadInstructions(); iv.Shared != "" {
		t.Errorf("shared: %q", iv.Shared)
	}
	write(t, f, "One.\nTwo.\n\n@RTK.md\n")
	if n := ownLines(t, "claude"); n != 2 {
		t.Errorf("%d lines of its own, want 2", n)
	}
}

func ownLines(t *testing.T, id string) int {
	t.Helper()
	iv, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range iv.Agents {
		if a.Agent == id {
			return a.Own
		}
	}
	t.Fatalf("no %s in the instructions' agents", id)
	return 0
}
