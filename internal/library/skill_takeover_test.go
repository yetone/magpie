package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// qingnianxiaozhe on X: with the skills brought into the library, new
// ones keep turning up in ~/.agents/skills and the agents' own folders.
// The view names them as new, with the agents and the router way most of
// the library's skills have; Not now leaves one out of that; Take over
// brings each in, hands one in ~/.agents/skills over, and gives it the
// agents most skills are ticked for, out of the router as most are.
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
	if !slices.Equal(v.TakeOverAgents, []string{"claude", "pi"}) || !v.TakeOverDirect {
		t.Fatalf("defaults: %v direct %v", v.TakeOverAgents, v.TakeOverDirect)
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
	// codex and gemini had it only by reading ~/.agents/skills
	if !slices.Equal(g.Agents, []string{"claude", "pi"}) || g.Router != SkillDirect {
		t.Fatalf("taken over: agents %v router %q", g.Agents, g.Router)
	}
	if !given(h, ".claude", "grilling") || !given(h, ".pi/agent", "grilling") || given(h, ".codex", "grilling") {
		t.Error("not given as ticked")
	}

	// one left can still be taken over, and keeps its agent
	ok(t)(TakeOverSkills([]string{"notes"}))
	if n := offView(t, "notes"); !slices.Equal(n.Agents, []string{"claude", "pi"}) || n.Router != SkillDirect {
		t.Fatalf("notes: agents %v router %q", n.Agents, n.Router)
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
	if err != nil || len(v.NewFoundSkills) != 0 || len(v.TakeOverAgents) != 0 || v.TakeOverDirect {
		t.Fatalf("empty library: %v %v %v %v", v.NewFoundSkills, v.TakeOverAgents, v.TakeOverDirect, err)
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
