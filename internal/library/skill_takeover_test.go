package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// qingnianxiaozhe on X: with the skills brought into the library, new
// ones keep turning up in ~/.agents/skills and the agents' own folders.
// The view names them as new, with the router way most of the library's
// skills have; Not now leaves one out of that; Take over brings each in,
// hands one in ~/.agents/skills over, and keeps it out of the router as
// most are. Each stays with the agents that had it (jasonidae on X): the
// agents most skills are ticked for aren't given it too.
func TestTakeOverNewSkills(t *testing.T) {
	h := sandbox(t)
	noGoose(t, h)
	mine := filepath.Join(h, ".claude/skills")
	for _, n := range []string{"pdf", "docx", "xlsx"} {
		skill(t, filepath.Join(mine, n), n, "Mine")
		ok(t)(ImportSkill(n))
	}
	ok(t)(SkillAgents("pdf", []string{"claude", "pi"}))
	ok(t)(SkillAgents("docx", []string{"claude", "pi"}))
	ok(t)(SkillAgents("xlsx", []string{"claude"}))
	ok(t)(SkillRouterHow("pdf", true))
	ok(t)(SkillRouterHow("docx", true))

	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.NewFoundSkills) != 0 {
		t.Fatalf("new before any turned up: %v", v.NewFoundSkills)
	}
	if !v.TakeOverDirect {
		t.Fatalf("direct: %v", v.TakeOverDirect)
	}

	// npx skills puts one in ~/.agents/skills; an agent's skill-creator
	// makes one in pi's own folder
	shared := filepath.Join(h, ".agents/skills")
	skill(t, filepath.Join(shared, "grilling"), "grilling", "Grill a plan")
	skill(t, filepath.Join(h, ".pi/agent/skills/notes"), "notes", "Notes")
	if v, err = Read(nil); err != nil || !slices.Equal(v.NewFoundSkills, []string{"grilling", "notes"}) {
		t.Fatalf("new: %v %v", v.NewFoundSkills, err)
	}

	if err := LeaveFoundSkills([]string{"notes"}); err != nil {
		t.Fatal(err)
	}
	if v, err = Read(nil); err != nil || !slices.Equal(v.NewFoundSkills, []string{"grilling"}) {
		t.Fatalf("left notes: %v %v", v.NewFoundSkills, err)
	}
	if !slices.ContainsFunc(v.FoundSkills, func(f FoundSkill) bool { return f.Name == "notes" }) {
		t.Fatal("a skill left is no longer listed under the agents' own")
	}

	ok(t)(TakeOverSkills([]string{"grilling"}))
	if _, err := os.Lstat(filepath.Join(shared, "grilling")); !os.IsNotExist(err) {
		t.Fatalf("still in ~/.agents/skills: %v", err)
	}
	if lib := skillDir("grilling"); linked(lib) || !realFolder(lib) {
		t.Fatal("the library's isn't a folder of its own")
	}
	g := offView(t, "grilling")
	// the agents that read ~/.agents/skills had it, and keep it from the
	// library; Claude Code, which reads only its own folder, didn't
	readers := slices.Sorted(slices.Values(readsSharedHere(Targets())))
	if len(readers) == 0 || !slices.Contains(readers, "codex") {
		t.Fatalf("no agent here reads ~/.agents/skills: %v", readers)
	}
	if !slices.Equal(g.Agents, readers) || g.Router != SkillDirect {
		t.Fatalf("taken over: agents %v (had it: %v) router %q", g.Agents, readers, g.Router)
	}
	if given(h, ".claude", "grilling") {
		t.Error("Claude Code, which didn't have it, was given it")
	}

	// one left can still be taken over, and keeps its agent alone
	ok(t)(TakeOverSkills([]string{"notes"}))
	if n := offView(t, "notes"); !slices.Equal(n.Agents, []string{"pi"}) || n.Router != SkillDirect {
		t.Fatalf("notes: agents %v router %q", n.Agents, n.Router)
	}
	if !given(h, ".pi/agent", "notes") || given(h, ".claude", "notes") {
		t.Error("notes isn't Pi's alone")
	}
	if v, err = Read(nil); err != nil || len(v.NewFoundSkills) != 0 || len(v.FoundSkills) != 0 {
		t.Fatalf("after: new %v found %d %v", v.NewFoundSkills, len(v.FoundSkills), err)
	}
	l, err := load()
	if err != nil || len(l.FoundLeft) != 0 {
		t.Fatalf("left: %v %v", l.FoundLeft, err)
	}
}

// With no skill in the library yet nothing is "new": the list under the
// agents' own and its Bring in all are the way in. One that can't be taken
// over is said, and the others are taken over all the same.
func TestTakeOverNothingNewAtFirst(t *testing.T) {
	h := sandbox(t)
	noGoose(t, h)
	skill(t, filepath.Join(h, ".agents/skills/grilling"), "grilling", "Grill a plan")
	v, err := Read(nil)
	if err != nil || len(v.NewFoundSkills) != 0 || v.TakeOverDirect {
		t.Fatalf("empty library: %v %v %v", v.NewFoundSkills, v.TakeOverDirect, err)
	}
	res, err := TakeOverSkills([]string{"grilling", "nope"})
	if err != nil || len(res.Unimported) != 1 || res.Unimported[0].What != "skill:nope" {
		t.Fatalf("take over: %+v %v", res, err)
	}
	// no defaults to follow: it keeps the agents that had it
	if g := offView(t, "grilling"); len(g.Agents) == 0 || g.Router != "" {
		t.Fatalf("grilling: %+v", g)
	}
	if _, err := TakeOverSkills([]string{"nope"}); err == nil {
		t.Fatal("none taken over, and no error")
	}
}

// jasonidae on X: "这里的接管仍然会提升到全局". Skills found in one agent's
// own folder, taken over from the "{n} new skills in your agents" line,
// went to every agent most of the library's skills are ticked for, so a
// skill of Pi's alone reached Claude Code and Codex in every project.
// Taken over, each stays with the agents that had it; a skill taken over
// before keeps the agents it has, and the user's own ticks are theirs.
func TestTakeOverKeepsWhereItWasFound(t *testing.T) {
	h := sandbox(t)
	noGoose(t, h)
	mine := filepath.Join(h, ".claude/skills")
	for _, n := range []string{"pdf", "docx", "xlsx"} {
		skill(t, filepath.Join(mine, n), n, "Mine")
		ok(t)(ImportSkill(n))
		ok(t)(SkillAgents(n, []string{"claude", "codex"}))
	}
	// taken over before this, and then ticked by the user: left as it is
	skill(t, filepath.Join(h, ".pi/agent/skills/before"), "before", "Before")
	ok(t)(ImportSkill("before"))
	ok(t)(SkillAgents("before", []string{"claude", "codex", "pi"}))

	// one Pi made itself, and one in Codex's own folder that Claude Code
	// has a copy of (CC Switch copies a skill into each agent)
	skill(t, filepath.Join(h, ".pi/agent/skills/grill-me"), "grill-me", "Grill me")
	skill(t, filepath.Join(h, ".codex/skills/aside-memory"), "aside-memory", "Aside")
	skill(t, filepath.Join(mine, "aside-memory"), "aside-memory", "Aside")
	v, err := Read(nil)
	if err != nil || !slices.Equal(v.NewFoundSkills, []string{"aside-memory", "grill-me"}) {
		t.Fatalf("new: %v %v", v.NewFoundSkills, err)
	}
	ok(t)(TakeOverSkills(v.NewFoundSkills))

	if g := offView(t, "grill-me"); !slices.Equal(g.Agents, []string{"pi"}) {
		t.Fatalf("grill-me went to %v, not Pi's alone", g.Agents)
	}
	if !given(h, ".pi/agent", "grill-me") || given(h, ".claude", "grill-me") || given(h, ".codex", "grill-me") {
		t.Error("grill-me isn't given to Pi alone")
	}
	if a := offView(t, "aside-memory"); !slices.Equal(a.Agents, []string{"claude", "codex"}) {
		t.Fatalf("aside-memory went to %v, not the two that had it", a.Agents)
	}
	if b := offView(t, "before"); !slices.Equal(b.Agents, []string{"claude", "codex", "pi"}) {
		t.Fatalf("one taken over before lost the user's ticks: %v", b.Agents)
	}
	// nothing went to ~/.agents/skills, which every agent reading it has
	for _, n := range []string{"grill-me", "aside-memory"} {
		if _, err := os.Lstat(filepath.Join(h, ".agents/skills", n)); !os.IsNotExist(err) {
			t.Errorf("%s is in ~/.agents/skills: %v", n, err)
		}
	}

	// giving it to more agents is the user's, on its row
	ok(t)(SkillAgents("grill-me", []string{"claude", "codex", "pi"}))
	if !given(h, ".claude", "grill-me") || !given(h, ".codex", "grill-me") {
		t.Error("ticked by the user, grill-me isn't given")
	}
}
