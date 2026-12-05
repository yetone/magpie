package library

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSpecName(t *testing.T) {
	for in, want := range map[string]string{
		"neat-freak-KKKKhazix":    "neat-freak-kkkkhazix",
		"PDF__Tools--v2":          "pdf-tools-v2",
		"-Tidy_Notes-":            "tidy-notes",
		"数据分析":                    "",
		"CTF•密码学":                 "ctf",
		strings.Repeat("Ab-", 30): strings.Repeat("ab-", 21) + "a",
	} {
		got := specName(in)
		if got != want {
			t.Errorf("specName(%q) = %q, want %q", in, got, want)
		}
		if got != "" && !specOK(got) {
			t.Errorf("specName(%q) = %q, which the spec doesn't take", in, got)
		}
	}
	for _, n := range []string{taggedName("", "数据分析"), taggedName(strings.Repeat("a", 64), "x"), taggedName("pdf-tools", "PDF_Tools")} {
		if !specOK(n) {
			t.Errorf("taggedName gave %q, which the spec doesn't take", n)
		}
	}
	if taggedName("pdf-tools", "PDF_Tools") == taggedName("pdf-tools", "Pdf-Tools") {
		t.Error("two skills by one fit name are tagged alike")
	}
}

func TestNameLine(t *testing.T) {
	for _, c := range []struct{ in, line, out, was string }{
		{"---\nname: A_B\ndescription: d\n---\nbody\n", "name: a-b", "---\nname: a-b\ndescription: d\n---\nbody\n", "name: A_B"},
		{"---\r\nname: \"A_B\"\r\ndescription: d\r\n---\r\n", "name: a-b", "---\r\nname: a-b\r\ndescription: d\r\n---\r\n", "name: \"A_B\""},
		{"---\ndescription: d\n---\n", "name: x", "---\nname: x\ndescription: d\n---\n", ""},
		{"---\nname: x\ndescription: d\n---\n", "", "---\ndescription: d\n---\n", "name: x"},
		// a name under another key is no skill's name
		{"---\nmetadata:\n  name: Y\ndescription: d\n---\n", "name: y", "---\nname: y\nmetadata:\n  name: Y\ndescription: d\n---\n", ""},
	} {
		out, was, ok := nameLine(c.in, c.line)
		if !ok || out != c.out || was != c.was {
			t.Errorf("nameLine(%q, %q) = %q, %q, %v; want %q, %q", c.in, c.line, out, was, ok, c.out, c.was)
		}
		// and back
		if back, _, _ := nameLine(out, c.was); back != c.in && !strings.Contains(c.in, "metadata") {
			t.Errorf("nameLine back = %q, want %q", back, c.in)
		}
	}
	if _, _, ok := nameLine("# no front matter\n", "name: x"); ok {
		t.Error("a SKILL.md with no front matter was named")
	}
}

// dsh drops a skill whose SKILL.md names it in anything but lowercase
// letters, digits and single hyphens, or not at all, and says nothing
// (dsh-skill-filesystem 0.2.2-rc.5, parseSkillFile: "ignored: invalid
// skill name"). neat-freak-KKKKhazix vanished from dsh that way; xiall
// on X found why. dsh gets a copy named as it takes; the user's folder,
// and an agent that takes the name, keep it as it is.
func TestDshGetsSkillsByANameItTakes(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	src := filepath.Join(h, "src")
	const name, fit = "neat-freak-KKKKhazix", "neat-freak-kkkkhazix"
	skill(t, filepath.Join(src, name), name, "Tidy docs and memory")
	// a name the folder gives, the SKILL.md none
	write(t, filepath.Join(src, "Tidy_Notes", "SKILL.md"), "---\ndescription: Tidy notes\n---\n\n# Tidy notes\n")
	mine := read(t, filepath.Join(src, name, "SKILL.md"))
	ok(t)(InstallSkills(src, []string{name, "Tidy_Notes"}, []string{"dsh", "claude"}))
	dsh := filepath.Join(h, ".dsh", "skills")
	check := func(when string) {
		t.Helper()
		for n, want := range map[string]string{name: fit, "Tidy_Notes": "tidy-notes"} {
			p := filepath.Join(dsh, n)
			if linked(p) || !ours(p, n) {
				t.Fatalf("%s: dsh's %s isn't magpie's copy", when, n)
			}
			m, _ := readMeta(p)
			if m.Name != want || !specOK(m.Name) {
				t.Errorf("%s: dsh's %s says name %q, want %q", when, n, m.Name, want)
			}
			if m.Description == "" {
				t.Errorf("%s: dsh's %s lost its description", when, n)
			}
			if read(t, filepath.Join(p, "scripts", "run.sh")) == "" && n == name {
				t.Errorf("%s: dsh's %s lost its files", when, n)
			}
		}
		if got := read(t, filepath.Join(src, name, "SKILL.md")); got != mine {
			t.Errorf("%s: the user's own SKILL.md was written:\n%s", when, got)
		}
		if got := read(t, filepath.Join(src, "Tidy_Notes", "SKILL.md")); strings.Contains(got, "name:") {
			t.Errorf("%s: the user's own SKILL.md was named:\n%s", when, got)
		}
		// Claude Code takes the name as it is: its link stays
		if p := filepath.Join(h, ".claude", "skills", name); !linked(p) {
			t.Errorf("%s: Claude Code's %s isn't the library's link", when, name)
		}
	}
	check("installed")
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("a second sync made the copy again: changed %v", r.Changed)
	}
	check("synced again")

	// the user changes their skill: dsh's copy is made again, named so
	write(t, filepath.Join(src, name, "SKILL.md"), strings.Replace(mine, "# "+name, "# "+name+" v2", 1))
	ok(t)(Sync())
	if got := read(t, filepath.Join(dsh, name, "SKILL.md")); !strings.Contains(got, "v2") || !strings.Contains(got, "\nname: "+fit+"\n") {
		t.Fatalf("dsh's copy after the user's change:\n%s", got)
	}
	mine = read(t, filepath.Join(src, name, "SKILL.md"))

	// dsh's copy edited there: the edit goes back to the library with the
	// library's own name, and dsh keeps its name
	p := filepath.Join(dsh, name, "SKILL.md")
	write(t, p, strings.Replace(read(t, p), "v2", "v3", 1))
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(p, later, later)
	ok(t)(Sync())
	if got := read(t, filepath.Join(src, name, "SKILL.md")); got != strings.Replace(mine, "v2", "v3", 1) {
		t.Fatalf("the edit taken back from dsh:\n%s", got)
	}
	if got := read(t, p); !strings.Contains(got, "v3") || !strings.Contains(got, "\nname: "+fit+"\n") {
		t.Fatalf("dsh's copy after its edit was taken:\n%s", got)
	}
}

// A skill a magpie before this one linked into dsh by a name dsh drops is
// given as a copy it takes on the next sync, for every user: no install
// again needed.
func TestDshLinkByADroppedNameMadeACopy(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	src := filepath.Join(h, "src")
	const name = "neat-freak-KKKKhazix"
	skill(t, filepath.Join(src, name), name, "Tidy docs and memory")
	was := specAgents
	specAgents = map[string]bool{}
	ok(t)(InstallSkills(src, []string{name}, []string{"dsh"}))
	specAgents = was
	p := filepath.Join(h, ".dsh", "skills", name)
	if !linked(p) {
		t.Fatal("the fixture's dsh has no link")
	}
	r := ok(t)(Sync())
	if len(r.Changed) == 0 || linked(p) {
		t.Fatalf("the next sync left dsh's link: changed %v", r.Changed)
	}
	if m, _ := readMeta(p); m.Name != "neat-freak-kkkkhazix" {
		t.Fatalf("dsh's copy says name %q", m.Name)
	}
}

// Two skills by names that come out the same once fit, and one whose own
// name is that already, are three skills in dsh, each by a name of its own.
func TestDshNamesKeptApart(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf-tools"), "pdf-tools", "One")
	skill(t, filepath.Join(src, "PDF_Tools"), "PDF_Tools", "Two")
	skill(t, filepath.Join(src, "Pdf--Tools"), "Pdf--Tools", "Three")
	ok(t)(InstallSkills(src, []string{"pdf-tools", "PDF_Tools", "Pdf--Tools"}, []string{"dsh"}))
	seen := map[string]string{}
	for _, n := range []string{"pdf-tools", "PDF_Tools", "Pdf--Tools"} {
		m, _ := readMeta(filepath.Join(h, ".dsh", "skills", n))
		if !specOK(m.Name) {
			t.Errorf("dsh's %s says name %q", n, m.Name)
		}
		if o, ok := seen[m.Name]; ok {
			t.Errorf("dsh has %s and %s both by the name %s", o, n, m.Name)
		}
		seen[m.Name] = n
	}
	if p := filepath.Join(h, ".dsh", "skills", "pdf-tools"); !linked(p) {
		t.Error("pdf-tools, by a name dsh takes, isn't a link")
	}
}

// The router on, a skill is typed in dsh by its stub, which names it: one
// named as dsh drops was no /name at all.
func TestDshStubByANameItTakes(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	ok(t)(SetSkillRouter(true))
	src := filepath.Join(h, "src")
	const name = "neat-freak-KKKKhazix"
	skill(t, filepath.Join(src, name), name, "Tidy docs and memory")
	ok(t)(InstallSkills(src, []string{name}, []string{"dsh", "codex"}))
	dsh := filepath.Join(targetByID("dsh").Skills, name)
	if !stubOf(dsh) {
		t.Fatalf("dsh has no stub of %s", name)
	}
	if m, _ := readMeta(dsh); m.Name != "neat-freak-kkkkhazix" {
		t.Fatalf("dsh's stub says name %q", m.Name)
	}
}

// dsh reads ~/.agents/skills too, where a skill given to Goose is: by a
// name dsh drops it has nothing there, so it gets its own copy.
func TestDshOwnCopyBesideTheSharedFolder(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	src := filepath.Join(h, "src")
	const name = "neat-freak-KKKKhazix"
	skill(t, filepath.Join(src, name), name, "Tidy docs and memory")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{name, "pdf"}, []string{"dsh", "goose"}))
	for _, n := range []string{name, "pdf"} {
		if p := filepath.Join(h, ".agents", "skills", n); !linked(p) {
			t.Fatalf("Goose's %s isn't the library's link", n)
		}
	}
	p := filepath.Join(h, ".dsh", "skills", name)
	if m, _ := readMeta(p); linked(p) || m.Name != "neat-freak-kkkkhazix" {
		t.Fatalf("dsh's own %s: linked %v, name %q", name, linked(p), m.Name)
	}
	// one by a name dsh takes it has from the shared folder, as before
	if _, err := os.Lstat(filepath.Join(h, ".dsh", "skills", "pdf")); err == nil {
		t.Fatal("dsh got a second pdf beside the shared folder's")
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("a second sync: changed %v", r.Changed)
	}
}

// A project's .agents/skills, which dsh reads, holds a copy named as dsh
// takes when dsh is given the skill there; Claude Code's .claude/skills
// keeps its link.
func TestDshProjectSkillByANameItTakes(t *testing.T) {
	h, proj := projectLib(t)
	src := filepath.Join(h, "src")
	const name = "neat-freak-KKKKhazix"
	skill(t, filepath.Join(src, name), name, "Tidy docs and memory")
	ok(t)(InstallSkills(src, []string{name}, nil))
	ok(t)(ProjectSkill(proj, name, []string{"dsh", "claude"}))
	sh, cl := filepath.Join(proj, ".agents", "skills", name), filepath.Join(proj, ".claude", "skills", name)
	if m, _ := readMeta(sh); linked(sh) || !ours(sh, name) || m.Name != "neat-freak-kkkkhazix" {
		t.Fatalf("the project's .agents/skills/%s: linked %v, name %q", name, linked(sh), m.Name)
	}
	if runtime.GOOS != "windows" && !linked(cl) {
		t.Fatalf("the project's .claude/skills/%s isn't a link", name)
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("a second sync: changed %v", r.Changed)
	}
	if m, _ := readMeta(sh); m.Name != "neat-freak-kkkkhazix" {
		t.Fatalf("after a sync the project's copy says %q", m.Name)
	}
	// dsh unticked there: the link again
	ok(t)(ProjectSkill(proj, name, []string{"codex"}))
	if runtime.GOOS != "windows" && !linked(sh) {
		t.Error("the project's copy stayed with dsh unticked")
	}
}

// Mistral Vibe, Droid and oi drop such a name too (Vibe with a warning,
// Droid as an invalid skill it won't run, oi with an error): each gets a
// copy named as it takes, while Claude Code keeps its link.
func TestSpecAgentsGetSkillsByANameTheyTake(t *testing.T) {
	h := sandbox(t)
	t.Setenv("VIBE_HOME", "")
	holdCLI(t, h, "oi")
	write(t, filepath.Join(h, ".vibe", "config.toml"), "")
	write(t, filepath.Join(h, ".factory", "settings.json"), "{}")
	write(t, filepath.Join(h, ".config", "oi", "config.json"), "{}")
	src := filepath.Join(h, "src")
	const name, fit = "neat-freak-KKKKhazix", "neat-freak-kkkkhazix"
	skill(t, filepath.Join(src, name), name, "Tidy docs and memory")
	agents := []string{"vibe", "droid", "oi", "claude"}
	for _, id := range agents {
		if targetByID(id) == nil {
			t.Fatalf("%s is not a target: %v", id, ids(Targets()))
		}
	}
	ok(t)(InstallSkills(src, []string{name}, agents))
	for _, id := range agents[:3] {
		p := filepath.Join(targetByID(id).Skills, name)
		if m, _ := readMeta(p); linked(p) || !ours(p, name) || m.Name != fit {
			t.Errorf("%s's %s: linked %v, name %q", id, name, linked(p), m.Name)
		}
	}
	if p := filepath.Join(h, ".claude", "skills", name); runtime.GOOS != "windows" && !linked(p) {
		t.Errorf("Claude Code's %s isn't a link", name)
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("a second sync: changed %v", r.Changed)
	}
}
