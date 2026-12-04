package library

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// cc-haha, a fork of Claude Code, reads Claude Code's CLAUDE.md, skills and
// ~/.claude.json, so it is a target there and Claude Code's twin. The one
// router entry they share is Claude Code's, whose hub leaves out what Claude
// Code loads natively; Claude Code's settings.json stays Claude Code's.
func TestCcHahaTwinOfClaudeCode(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude", "cc-haha", "providers.json"), `{"schemaVersion": 11, "activeId": null, "providers": []}`)
	tg, cc := targetByID("cc-haha"), targetByID("claude")
	if tg == nil || cc == nil {
		t.Fatalf("not both targets: %v", ids(Targets()))
	}
	d := filepath.Join(h, ".claude")
	if tg.Instructions != filepath.Join(d, "CLAUDE.md") || tg.Skills != filepath.Join(d, "skills") ||
		tg.MCP == nil || tg.MCP.Path != filepath.Join(h, ".claude.json") || tg.Settings != "" {
		t.Fatalf("cc-haha's target: %+v", tg)
	}
	if !slices.Contains(tg.SameMCP, "claude") || !slices.Contains(tg.SameSkills, "claude") || !slices.Contains(cc.SameMCP, "cc-haha") {
		t.Fatalf("twins: %v %v %v", tg.SameMCP, tg.SameSkills, cc.SameMCP)
	}
	if hubID(tg) != "claude" || hubID(cc) != "claude" {
		t.Fatalf("hub: %s %s", hubID(tg), hubID(cc))
	}

	// a server given to cc-haha is in the one file Claude Code reads too,
	// once, and a second sync leaves it as it is
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "@mcp/fs"}, Agents: []string{"cc-haha"}}))
	p := filepath.Join(h, ".claude.json")
	if s := read(t, p); strings.Count(s, `"fs"`) != 1 {
		t.Fatalf("server not written once:\n%s", s)
	}
	r, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.Changed, "cc-haha") || slices.Contains(r.Changed, "claude") {
		t.Errorf("sync wrote the shared file again: %v", r.Changed)
	}
}
