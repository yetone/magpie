package library

import (
	"slices"
	"testing"
)

// The page's Update counts a changed skill and a folder taken whole's
// new one, and sends the new one by ID with the names (#9244): that one
// is taken in, and nothing else, not one from a folder picked in part.
func TestUpdateSomeTakesInTheNewGiven(t *testing.T) {
	sandbox(t)
	forgetFound()
	t.Cleanup(forgetFound)
	forgetProbes()
	t.Cleanup(forgetProbes)
	files := pstackFiles()
	_, fmu := fakeSkillRepo(t, files)
	ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena", "pstack/skills/no-comments"}, []string{"claude"}))
	fmu.Lock()
	files["pstack/skills/no-prose/SKILL.md"] = "---\nname: no-prose\n---\n"
	files["pstack/skills/later/SKILL.md"] = "---\nname: later\n---\n"
	fmu.Unlock()
	check(t)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, n := range v.NewSkills {
		if !n.Auto {
			t.Fatalf("new: %+v", v.NewSkills)
		}
		if n.Name == "no-prose" {
			id = n.ID
		}
	}
	res := ok(t)(UpdateSomeSkillsAdding([]string{"architect"}, []string{id}))
	if !slices.Equal(res.Installed, []string{"no-prose"}) || libSkill(t, "later") != nil {
		t.Errorf("installed by the update: %v", res.Installed)
	}
	if !slices.Equal(res.Updated, []string{"architect"}) {
		t.Errorf("updated: %v", res.Updated)
	}
}
