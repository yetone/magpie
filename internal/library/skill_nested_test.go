package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// hermesSkills is a sandbox with Hermes Agent installed, its skills laid
// out as 南京最清纯's on Discord: most in category folders, as Hermes's
// skill_manage writes them (finance/mx-data, productivity/microsoft-office,
// apple/macos-apps), one two folders down as its hub installs
// (mlops/training/axolotl), one at the first level, one Hermes put there
// itself (.bundled_manifest), and a link back up its own folder. It gives
// the sandbox's home and Hermes's skills folder.
func hermesSkills(t *testing.T) (string, string) {
	t.Helper()
	h := sandbox(t)
	noGoose(t, h)
	dir := filepath.Join(h, ".hermes")
	t.Setenv("HERMES_HOME", dir)
	write(t, filepath.Join(dir, "config.yaml"), hermesConfig)
	holdCLI(t, h, "hermes")
	sk := filepath.Join(dir, "skills")
	skill(t, filepath.Join(sk, "finance/mx-data"), "mx-data", "Market data")
	// a skill's own folders are no categories: nothing in them is a skill
	skill(t, filepath.Join(sk, "finance/mx-data/references/inner"), "inner", "Not a skill")
	skill(t, filepath.Join(sk, "productivity/microsoft-office"), "microsoft-office", "Office files")
	write(t, filepath.Join(sk, "productivity/DESCRIPTION.md"), "Getting things done\n")
	skill(t, filepath.Join(sk, "apple/macos-apps"), "macos-apps", "Drive macOS apps")
	skill(t, filepath.Join(sk, "mlops/training/axolotl"), "axolotl", "Fine-tune")
	skill(t, filepath.Join(sk, "my-flat"), "my-flat", "At the top")
	skill(t, filepath.Join(sk, "apple/apple-notes"), "apple-notes", "Hermes's own")
	write(t, filepath.Join(sk, ".bundled_manifest"), "apple-notes:5e448abf984561fb33b197045ce41388\n")
	skill(t, filepath.Join(sk, ".hub/quarantine/held"), "held", "Not installed")
	skill(t, filepath.Join(sk, "_org/acme/org-only"), "org-only", "The organisation's")
	if err := os.Symlink("..", filepath.Join(sk, "apple/up")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	return h, sk
}

func foundNames(t *testing.T) ([]string, *View) {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range v.FoundSkills {
		names = append(names, f.Name)
	}
	return names, v
}

// Library › Skills lists Hermes's skills in category folders under In
// your agents, by their folder's name, never the category's; Hermes's own
// (bundled, the hub's quarantine, an organisation's mirror) and a skill's
// own folders are left out, and a link back up is walked once.
func TestHermesSkillsInCategoriesFound(t *testing.T) {
	_, sk := hermesSkills(t)
	names, v := foundNames(t)
	if want := []string{"axolotl", "macos-apps", "microsoft-office", "mx-data", "my-flat"}; !slices.Equal(names, want) {
		t.Fatalf("found %v, want %v", names, want)
	}
	for _, f := range v.FoundSkills {
		if !slices.Equal(f.Agents, []string{"hermes"}) || len(f.Others) != 0 || len(f.Copies) != 0 {
			t.Errorf("%s: agents %v others %v copies %v", f.Name, f.Agents, f.Others, f.Copies)
		}
	}
	if f := v.FoundSkills[slices.IndexFunc(v.FoundSkills, func(f FoundSkill) bool { return f.Name == "mx-data" })]; f.Description != "Market data" {
		t.Errorf("mx-data: %+v", f)
	}
	// a category folder by a skill's name is no skill of that name
	if got := skillEntry(targetByID("hermes"), "finance"); got != filepath.Join(sk, "finance") {
		t.Errorf("finance: %s", got)
	}
	if got := skillEntry(targetByID("hermes"), "axolotl"); got != filepath.Join(sk, "mlops/training/axolotl") {
		t.Errorf("axolotl: %s", got)
	}
}

// Taken over, a skill in a category folder is the library's, and Hermes
// finds it where it was: magpie's link in the category folder, no second
// one at the first level. Unticked and ticked again it goes back there;
// taken out of the library it is put back as the folder it was.
func TestHermesSkillInCategoryTakenOver(t *testing.T) {
	h, sk := hermesSkills(t)
	// a skill in the library, given to Hermes: magpie's own link is no
	// skill of Hermes's own
	skill(t, filepath.Join(h, ".claude/skills/pdf"), "pdf", "Read PDFs")
	ok(t)(ImportSkill("pdf"))
	ok(t)(SkillAgents("pdf", []string{"claude", "hermes"}))
	if !ours(filepath.Join(sk, "pdf"), "pdf") {
		t.Fatal("pdf not given to Hermes")
	}
	news, err := NewFoundSkills()
	if err != nil || !slices.Equal(news, []string{"axolotl", "macos-apps", "microsoft-office", "mx-data", "my-flat"}) {
		t.Fatalf("new: %v %v", news, err)
	}

	ok(t)(TakeOverSkills([]string{"mx-data", "axolotl"}))
	at := filepath.Join(sk, "finance/mx-data")
	for name, p := range map[string]string{"mx-data": at, "axolotl": filepath.Join(sk, "mlops/training/axolotl")} {
		if lib := skillDir(name); linked(lib) || !realFolder(lib) {
			t.Errorf("%s: the library's isn't a folder of its own", name)
		}
		if !linked(p) || !ours(p, name) {
			t.Errorf("%s: Hermes's entry %s isn't magpie's link", name, p)
		}
		if _, err := os.Lstat(filepath.Join(sk, name)); !os.IsNotExist(err) {
			t.Errorf("%s: a second entry at the first level: %v", name, err)
		}
		if s := offView(t, name); !slices.Contains(s.Agents, "hermes") {
			t.Errorf("%s: agents %v", name, s.Agents)
		}
	}
	names, v := foundNames(t)
	if slices.Contains(names, "mx-data") || len(v.SameNameSkills) != 0 {
		t.Fatalf("after: found %v same-name %+v", names, v.SameNameSkills)
	}

	ok(t)(SkillAgents("mx-data", []string{"claude"}))
	if _, err := os.Lstat(at); !os.IsNotExist(err) {
		t.Fatalf("unticked, still in Hermes: %v", err)
	}
	ok(t)(SkillAgents("mx-data", []string{"claude", "hermes"}))
	if !ours(at, "mx-data") {
		t.Fatal("ticked again, not back in its category folder")
	}
	if _, err := os.Lstat(filepath.Join(sk, "mx-data")); !os.IsNotExist(err) {
		t.Fatalf("ticked again, at the first level: %v", err)
	}

	ok(t)(RemoveSkill("mx-data"))
	if !realFolder(at) || read(t, filepath.Join(at, "SKILL.md")) == "" {
		t.Fatal("taken out of the library, not put back as it was")
	}
	if names, _ := foundNames(t); !slices.Contains(names, "mx-data") {
		t.Fatalf("put back, not found again: %v", names)
	}
}

// A library skill by the name of one of Hermes's own in a category folder
// is that one's rival: listed as Hermes's, not given over it, and never a
// second skill of that name at the first level. A name a category's skill
// has is taken, as one at the first level is.
func TestHermesSameNameInCategory(t *testing.T) {
	_, sk := hermesSkills(t)
	if _, err := CreateSkill("microsoft-office", "The library's", []string{"claude"}); err == nil {
		t.Error("a new skill took the name of Hermes's own in a category folder")
	}
	ok(t)(CreateSkill("pptx", "The library's", []string{"claude"}))
	own := filepath.Join(sk, "productivity/pptx")
	skill(t, own, "pptx", "Mine")
	r, err := SkillAgents("pptx", []string{"claude", "hermes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != "hermes" || !r.Problems[0].Own {
		t.Errorf("problems: %+v", r.Problems)
	}
	if _, err := os.Lstat(filepath.Join(sk, "pptx")); !os.IsNotExist(err) {
		t.Fatalf("given beside Hermes's own: %v", err)
	}
	names, v := foundNames(t)
	if slices.Contains(names, "pptx") || len(v.SameNameSkills) != 1 {
		t.Fatalf("found %v same-name %+v", names, v.SameNameSkills)
	}
	if f := v.SameNameSkills[0]; f.Path != own || !slices.Equal(f.Agents, []string{"hermes"}) || f.Description != "Mine" {
		t.Errorf("same-name: %+v", f)
	}
	// the library's for Hermes: its own set aside, the library's where it was
	ok(t)(UseLibrarySkill("pptx", "hermes"))
	if realFolder(own) {
		t.Fatal("Hermes's own still in its category folder beside the library's")
	}
	if p := skillPath(targetByID("hermes"), "pptx"); !ours(p, "pptx") {
		t.Fatalf("Hermes's entry %s isn't the library's", p)
	}
}

// Taken out of every agent, a skill in a category folder goes to the
// backups from where it is.
func TestHermesRemoveFoundInCategory(t *testing.T) {
	_, sk := hermesSkills(t)
	ok(t)(RemoveFoundSkill("macos-apps"))
	if _, err := os.Lstat(filepath.Join(sk, "apple/macos-apps")); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	if !realFolder(filepath.Join(sk, "apple/apple-notes")) {
		t.Fatal("Hermes's own beside it went too")
	}
}
