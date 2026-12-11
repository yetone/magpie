package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// asideHolds is what each of the agent's skill folders kept with the
// backups holds in file.
func asideHolds(t *testing.T, agent, name, file string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(BackupDir(), "*", agent, "skills", name, file))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range m {
		out = append(out, read(t, p))
	}
	slices.Sort(out)
	return out
}

func ownSaid(r *Result, agent, name string) bool {
	return r != nil && slices.ContainsFunc(r.Problems, func(p Problem) bool {
		return p.Own && p.Agent == agent && p.What == "skill:"+name
	})
}

// #9872 (IceCodeNew): an agent with a skill of its own by the name of a
// library skill that updates, by hand or by itself. The user edits the
// agent's own, then the library's is updated, for each way:
//   - keep: the agent's own stays with the edit, the library's isn't put
//     over it, and no update says so again;
//   - library: the agent gets the library's new files, its own with the
//     edit kept with the backups, every time it has one again;
//   - ask: as before, the agent's own stays and each update asks.
func TestOwnWayOnUpdate(t *testing.T) {
	for _, way := range []string{OwnKeep, OwnLibrary, OwnAsk} {
		t.Run(way, func(t *testing.T) {
			h := sandbox(t)
			autoUpdate.Lock()
			autoUpdate.at = time.Time{}
			autoUpdate.Unlock()
			addr, commit := gitRepo(t, map[string]string{
				"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: PDFs\n---\n",
				"skills/pdf/notes.md": "one",
			})
			ok(t)(InstallSkills(addr, []string{"skills/pdf"}, []string{"codex"}))
			ok(t)(SetSkillOwnWay(way))
			if v, err := Read(nil); err != nil || v.SkillOwnWay != way {
				t.Fatalf("the view's way: %v", err)
			}
			claude := filepath.Join(h, ".claude/skills/pdf")
			notes := filepath.Join(claude, "notes.md")
			// the user's own in Claude Code, edited
			write(t, filepath.Join(claude, "SKILL.md"), "---\nname: pdf\ndescription: Mine\n---\n")
			write(t, notes, "mine")

			// Claude Code ticked for the library's
			res, err := SkillAgents("pdf", []string{"codex", "claude"})
			if err != nil {
				t.Fatal(err)
			}
			check := func(when string, res *Result, edit, lib string, kept []string) {
				t.Helper()
				if got := ownSaid(res, "claude", "pdf"); got != (way == OwnAsk) {
					t.Errorf("%s: said to be in the way %v: %+v", when, got, res.Problems)
				}
				switch way {
				case OwnLibrary:
					if !ours(claude, "pdf") || read(t, notes) != lib {
						t.Errorf("%s: claude hasn't the library's: %q", when, read(t, notes))
					}
				default:
					if ours(claude, "pdf") || read(t, notes) != edit {
						t.Errorf("%s: claude's own was put over: %q", when, read(t, notes))
					}
				}
				if got := asideHolds(t, "claude", "pdf", "notes.md"); !slices.Equal(got, kept) {
					t.Errorf("%s: backups hold %q, want %q", when, got, kept)
				}
				if got := read(t, filepath.Join(h, ".codex/skills/pdf/notes.md")); got != lib {
					t.Errorf("%s: codex has %q", when, got)
				}
			}
			var none []string
			lost := map[bool][]string{true: {"mine"}, false: none}
			check("ticked", res, "mine", "one", lost[way == OwnLibrary])

			// updated by hand
			commit(map[string]string{"skills/pdf/notes.md": "two"})
			res, err = UpdateSkill("pdf", false)
			if err != nil {
				t.Fatal(err)
			}
			check("updated by hand", res, "mine", "two", lost[way == OwnLibrary])

			// the user edits the agent's own again (with the library's
			// way: the agent made one of its own again), and it is
			// updated by itself
			if way == OwnLibrary {
				os.Remove(claude)
				write(t, filepath.Join(claude, "SKILL.md"), "---\nname: pdf\ndescription: Mine\n---\n")
			}
			write(t, notes, "mine 2")
			commit(map[string]string{"skills/pdf/notes.md": "three"})
			res, err = SetAutoUpdateSkills(true)
			if err != nil || res == nil || !slices.Equal(res.Updated, []string{"pdf"}) {
				t.Fatalf("by itself: %+v %v", res, err)
			}
			if way == OwnLibrary {
				check("updated by itself", res, "", "three", []string{"mine", "mine 2"})
			} else {
				check("updated by itself", res, "mine 2", "three", none)
			}
		})
	}
}

// With no way chosen the warning asks, as before #9872; a way that isn't
// one is refused, and changes nothing.
func TestOwnWayDefaultAndRefused(t *testing.T) {
	h := sandbox(t)
	ok(t)(CreateSkill("notes", "The library's", []string{"codex"}))
	skill(t, filepath.Join(h, ".claude/skills/notes"), "notes", "Mine")
	res, err := SkillAgents("notes", []string{"codex", "claude"})
	if err != nil || !ownSaid(res, "claude", "notes") {
		t.Fatalf("no way chosen: %+v %v", res, err)
	}
	if _, err := SetSkillOwnWay("--help"); err == nil {
		t.Fatal("a way that isn't one was taken")
	}
	if v, err := Read(nil); err != nil || v.SkillOwnWay != "" {
		t.Fatalf("the way: %q %v", v.SkillOwnWay, err)
	}
}

// The same-name list gives each copy that differs from the library's its
// time and the library's, for the page to show both sources.
func TestSameNameSkillDated(t *testing.T) {
	h := sandbox(t)
	ok(t)(CreateSkill("notes", "The library's", []string{"codex"}))
	claude := filepath.Join(h, ".claude/skills/notes")
	skill(t, claude, "notes", "Mine")
	old := time.Now().Add(-48 * time.Hour)
	for _, f := range []string{"SKILL.md", "scripts/run.sh", "scripts", ""} {
		if err := os.Chtimes(filepath.Join(claude, f), old, old); err != nil {
			t.Fatal(err)
		}
	}
	v, err := Read(nil)
	if err != nil || len(v.SameNameSkills) != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	f := v.SameNameSkills[0]
	if f.LibPath != skillDir("notes") || f.Changed == "" || f.LibChanged == "" || f.Changed >= f.LibChanged {
		t.Errorf("dates: %+v", f)
	}
	if at, err := time.Parse(time.RFC3339, f.Changed); err != nil || at.Sub(old).Abs() > time.Second {
		t.Errorf("claude's changed at %q, want %v", f.Changed, old)
	}
}

// #9872: several agents' copies that differ. The diff says what differs
// from the library's; a copy picked becomes the library's (the library's
// as it was kept with the backups) and every agent with one of its own
// gets it, theirs kept with the backups; the library's picked keeps the
// library's. A path that isn't an agent's own copy is refused.
func TestPickSkillCopy(t *testing.T) {
	h := sandbox(t)
	ok(t)(CreateSkill("notes", "The library's", []string{"codex"}))
	write(t, filepath.Join(skillDir("notes"), "steps.md"), "a\nb\nc\nd\ne\nf\ng\nh\n")
	claude := filepath.Join(h, ".claude/skills/notes")
	gemini := filepath.Join(h, ".gemini/skills/notes")
	skill(t, claude, "notes", "Claude's")
	write(t, filepath.Join(claude, "steps.md"), "a\nb\nc\nd\nE\nf\ng\nh\n")
	skill(t, gemini, "notes", "Gemini's")

	d, err := SkillCopyDiff("notes", claude)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]FileDiff{}
	for _, f := range d {
		byPath[f.Path] = f
	}
	steps := byPath["steps.md"].Lines
	want := []DiffLine{{" ", "b"}, {" ", "c"}, {" ", "d"}, {"-", "e"}, {"+", "E"}, {" ", "f"}, {" ", "g"}, {" ", "h"}}
	if !slices.Equal(steps, want) {
		t.Errorf("steps.md: %+v", steps)
	}
	if _, ok := byPath["SKILL.md"]; !ok {
		t.Errorf("SKILL.md isn't said to differ: %+v", d)
	}
	if _, ok := byPath["scripts/run.sh"]; !ok {
		t.Errorf("scripts/run.sh, the copy's only, isn't said: %+v", d)
	}
	if _, err := SkillCopyDiff("notes", skillDir("notes")); err == nil {
		t.Error("the library's own folder was diffed as an agent's copy")
	}
	if _, err := PickSkillCopy("notes", filepath.Join(h, "elsewhere")); err == nil {
		t.Error("a path that isn't an agent's copy was picked")
	}

	res, err := PickSkillCopy("notes", claude)
	if err != nil {
		t.Fatal(err)
	}
	if ownSaid(res, "claude", "notes") || ownSaid(res, "gemini", "notes") {
		t.Errorf("still in the way: %+v", res.Problems)
	}
	if !strings.Contains(read(t, filepath.Join(skillDir("notes"), "SKILL.md")), "Claude's") || read(t, filepath.Join(skillDir("notes"), "steps.md")) != "a\nb\nc\nd\nE\nf\ng\nh\n" {
		t.Error("the library hasn't claude's copy")
	}
	m, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "library", "skills", "notes", "SKILL.md"))
	if len(m) != 1 || !strings.Contains(read(t, m[0]), "The library's") {
		t.Errorf("the library's isn't kept with the backups: %v", m)
	}
	for _, a := range []struct{ id, p, desc string }{{"claude", claude, "Claude's"}, {"gemini", gemini, "Gemini's"}} {
		if !ours(a.p, "notes") {
			t.Errorf("%s hasn't the library's", a.id)
		}
		if got := asideHolds(t, a.id, "notes", "SKILL.md"); len(got) != 1 || !strings.Contains(got[0], a.desc) {
			t.Errorf("%s's own isn't kept with the backups: %q", a.id, got)
		}
	}
	if v, err := Read(nil); err != nil || len(v.SameNameSkills) != 0 {
		t.Errorf("still listed: %+v %v", v.SameNameSkills, err)
	}

	// the library's picked: the agent's own goes, the library's stays
	skill(t, claude+"-x", "notes", "Again")
	os.Remove(claude)
	if err := os.Rename(claude+"-x", claude); err != nil {
		t.Fatal(err)
	}
	ok(t)(PickSkillCopy("notes", ""))
	if !ours(claude, "notes") || !strings.Contains(read(t, filepath.Join(skillDir("notes"), "SKILL.md")), "Claude's") {
		t.Error("the library's wasn't kept")
	}
	if got := asideHolds(t, "claude", "notes", "SKILL.md"); len(got) != 2 {
		t.Errorf("claude's second own isn't kept with the backups: %q", got)
	}
}

func TestLineDiff(t *testing.T) {
	got, cut := lineDiff(nil, []string{"x"})
	if cut || !slices.Equal(got, []DiffLine{{"+", "x"}}) {
		t.Errorf("added: %+v", got)
	}
	x := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}
	y := slices.Clone(x)
	y[0], y[11] = "one", "twelve"
	got, _ = lineDiff(x, y)
	want := []DiffLine{{"-", "1"}, {"+", "one"}, {" ", "2"}, {" ", "3"}, {" ", "4"}, {"…", ""}, {" ", "9"}, {" ", "10"}, {" ", "11"}, {"-", "12"}, {"+", "twelve"}}
	if !slices.Equal(got, want) {
		t.Errorf("two changes far apart: %+v", got)
	}
}
