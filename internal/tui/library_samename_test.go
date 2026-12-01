package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// 629911dw on X: Claude Code's own aside-browser, beside the library's
// aside-browser given to Codex alone, was in no list. The library page
// lists it as Claude Code's, and u gives Claude Code the library's in its
// place, its own kept with the backups.
func TestLibrarySameNameSkill(t *testing.T) {
	h := home(t)
	if _, err := library.CreateSkill("aside-browser", "The library's", []string{"codex"}); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(h, ".claude/skills/aside-browser")
	write(t, filepath.Join(own, "SKILL.md"), "---\nname: aside-browser\ndescription: Mine\n---\n")
	m := press(t, model{w: 120, h: 40}, "6")
	i := slices.IndexFunc(m.lib, func(r libRow) bool { return r.kind == "same-skill" && r.name == "aside-browser" })
	if i < 0 {
		t.Fatalf("claude's own isn't listed: %+v", m.lib)
	}
	if r := m.lib[i]; !slices.Equal(r.on, []string{"claude"}) || r.about != "Mine" {
		t.Errorf("row: %+v", r)
	}
	if v := m.viewLibrary(); !strings.Contains(v, "u uses the library's") {
		t.Errorf("no head for it:\n%s", v)
	}
	m.lrow = i
	m = press(t, m, "u")
	if !strings.Contains(m.flash, "its own is kept with the backups") {
		t.Fatalf("flash %q", m.flash)
	}
	if slices.ContainsFunc(m.lib, func(r libRow) bool { return r.kind == "same-skill" }) {
		t.Errorf("still listed after u: %+v", m.lib)
	}
	b, _ := filepath.Glob(filepath.Join(library.BackupDir(), "*", "claude", "skills", "aside-browser", "SKILL.md"))
	if len(b) != 1 {
		t.Fatalf("claude's own isn't with the backups: %v", b)
	}
	if kept, err := os.ReadFile(b[0]); err != nil || !strings.Contains(string(kept), "Mine") {
		t.Errorf("claude's own isn't with the backups: %v", b)
	}
}
