package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// jasonidae on X: a skill kept at project level was raised to every
// project once magpie had it. With skills put in ~/.agents/skills too
// (SkillsInShared), every library skill went there, ticked or not, so a
// skill installed into a project for its agents alone was linked into
// the folder Codex, Gemini CLI, OpenCode, Pi and the rest read
// user-wide. A skill kept for projects alone stays theirs: it isn't put
// there, a link an older magpie put there is taken out, and the hub's
// address for any app and another computer's agents aren't given it.
// A skill ticked for no agent and in no project still goes there, as
// before, and one ticked user-wide later does too.
func TestProjectOnlySkillStaysOutOfShared(t *testing.T) {
	h, proj := projectLib(t)
	shared := filepath.Join(h, ".agents", "skills")
	skill(t, filepath.Join(h, "src", "xlsx"), "xlsx", "Sheets")
	ok(t)(SetSkillsWhere(SkillsInShared))
	ok(t)(InstallSkillsInProjectCtx(t.Context(), filepath.Join(h, "src"), []string{"xlsx"}, proj, []string{"claude"}))

	if _, err := os.Lstat(filepath.Join(shared, "xlsx")); !os.IsNotExist(err) {
		t.Fatalf("the project's skill went into ~/.agents/skills: %v", err)
	}
	if !isLink(t, filepath.Join(proj, ".claude", "skills", "xlsx")) {
		t.Error("xlsx isn't placed in the project for Claude Code")
	}
	if a := alwaysOf(t, "xlsx"); len(a) != 0 {
		t.Errorf("the page says agents have xlsx user-wide: %v", a)
	}
	// the library's skills ticked for nobody and in no project still go
	if !ours(filepath.Join(shared, "pdf"), "pdf") {
		t.Error("pdf, in no project, isn't in ~/.agents/skills any more")
	}

	l, _ := load()
	s := l.skill("xlsx")
	key := projectKey(proj)
	if slices.Contains(l.givenSkills(""), s) {
		t.Error("the hub's address for any app is given the project's skill")
	}
	if !slices.Contains(l.givenSkills("claude"+gateway.HubProjectSep+key), s) {
		t.Error("Claude Code in the project isn't given its skill")
	}
	for _, id := range []string{"", "codex", "claude"} {
		if l.remoteSkill(s, id) {
			t.Errorf("another computer's %q is given the project's skill", id)
		}
	}
	if !l.remoteSkill(s, "claude"+gateway.HubProjectSep+key) || l.remoteSkill(s, "codex"+gateway.HubProjectSep+key) {
		t.Error("another computer's agents in the project aren't given what the project gives them")
	}

	// a link an older magpie put there is taken out at the next sync
	if err := link(filepath.Join(shared, "xlsx"), "xlsx"); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	if _, err := os.Lstat(filepath.Join(shared, "xlsx")); !os.IsNotExist(err) {
		t.Errorf("an older magpie's link to the project's skill stays: %v", err)
	}

	// ticked user-wide, it is every agent's again
	ok(t)(SkillAgents("xlsx", []string{"claude"}))
	if !ours(filepath.Join(shared, "xlsx"), "xlsx") {
		t.Error("xlsx ticked user-wide isn't in ~/.agents/skills")
	}
}
