package library

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestCrushSkillNames(t *testing.T) {
	for _, c := range []struct{ folder, name string }{
		{"Tidy_Notes", ""},
		{"pdf_tools", "pdf_tools"},
		{"folder", "another-name"},
		{"PDF-Tools", "pdf-tools"},
		{"neat-freak-KKKKhazix", "neat-freak-KKKKhazix"},
		{strings.Repeat("A", 64), strings.Repeat("A", 64)},
		{strings.Repeat("A", 65), strings.Repeat("A", 65)},
		{"-PDF--Tools-", "-PDF--Tools-"},
	} {
		t.Run(c.folder, func(t *testing.T) {
			h := sandbox(t)
			src := filepath.Join(h, "src")
			original := "---\ndescription: Read PDFs\n---\n\n# Original\n"
			if c.name != "" {
				original = strings.Replace(original, "---\n", "---\nname: "+c.name+"\n", 1)
			}
			// Import by the folder, then give the linked source the reported
			// name, including one that differs from the library's alias
			write(t, filepath.Join(src, c.folder, "SKILL.md"), "---\ndescription: Read PDFs\n---\n\n# Original\n")
			write(t, filepath.Join(src, c.folder, "scripts", "read.txt"), "supporting file\n")
			ok(t)(InstallSkills(src, []string{c.folder}, []string{"crush", "claude"}))
			name := nameFor(c.folder, meta{})
			write(t, filepath.Join(src, c.folder, "SKILL.md"), original)
			ok(t)(Sync())
			root := targetByID("crush").Skills
			p := crushSkill(t, root)
			m, _ := readMeta(p)
			if !regexp.MustCompile(`^[a-zA-Z0-9]+(-[a-zA-Z0-9]+)*$`).MatchString(m.Name) || len(m.Name) > 64 || !strings.EqualFold(m.Name, filepath.Base(p)) {
				t.Fatalf("Crush drops folder %q with name %q", filepath.Base(p), m.Name)
			}
			if c.folder == "PDF-Tools" || c.folder == "neat-freak-KKKKhazix" || len(c.folder) == 64 {
				if filepath.Base(p) != c.folder || read(t, filepath.Join(p, "SKILL.md")) != original {
					t.Fatal("a name Crush already accepts was changed")
				}
			}
			v, err := Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range v.FoundSkills {
				t.Errorf("magpie's copy is listed as an agent's own skill: %+v", f)
			}
			if got := read(t, filepath.Join(p, "scripts", "read.txt")); got != "supporting file\n" {
				t.Fatalf("supporting file = %q", got)
			}
			for _, dir := range []string{filepath.Join(src, c.folder), skillDir(name), filepath.Join(h, ".claude", "skills", name)} {
				if got := read(t, filepath.Join(dir, "SKILL.md")); got != original {
					t.Fatalf("source or Claude changed at %s: %q", dir, got)
				}
			}
			if r := ok(t)(Sync()); len(r.Changed) != 0 {
				t.Fatalf("second sync changed %v", r.Changed)
			}
			ok(t)(SkillHere(name, false))
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Fatalf("disabled skill remains at %s: %v", p, err)
			}
		})
	}
}

func crushSkill(t *testing.T, root string) string {
	t.Helper()
	es, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range es {
		p := filepath.Join(root, e.Name())
		if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err == nil {
			paths = append(paths, p)
		}
	}
	if len(paths) != 1 {
		t.Fatalf("Crush has %d skill folders, want one: %v", len(paths), paths)
	}
	return paths[0]
}

func TestCrushSharedSkillEdits(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	const name = "Tidy_Notes"
	const original = "---\ndescription: Tidy notes\n---\n\n# Original\n"
	write(t, filepath.Join(src, name, "SKILL.md"), original)
	ok(t)(InstallSkills(src, []string{name}, []string{"crush", "claude", "goose"}))
	p := crushSkill(t, targetByID("crush").Skills)
	m, _ := readMeta(p)
	if m.Name == "" || !strings.EqualFold(m.Name, filepath.Base(p)) || strings.Contains(m.Name, "_") {
		t.Fatalf("Crush's own copy has folder %q, name %q", filepath.Base(p), m.Name)
	}
	for _, dir := range []string{filepath.Join(h, ".agents", "skills", name), filepath.Join(h, ".claude", "skills", name)} {
		m, _ := readMeta(dir)
		want := ""
		if strings.Contains(dir, ".agents") {
			want = name
		}
		if m.Name != want {
			t.Fatalf("shared reader at %s has name %q, want %q", dir, m.Name, want)
		}
	}
	write(t, filepath.Join(p, "SKILL.md"), strings.Replace(read(t, filepath.Join(p, "SKILL.md")), "# Original", "# Edited", 1))
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(p, "SKILL.md"), later, later); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	for _, dir := range []string{filepath.Join(src, name), skillDir(name), filepath.Join(h, ".claude", "skills", name)} {
		if got := read(t, filepath.Join(dir, "SKILL.md")); got != strings.Replace(original, "# Original", "# Edited", 1) {
			t.Fatalf("edit lost or Crush name leaked into %s: %q", dir, got)
		}
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("second sync after edit changed %v", r.Changed)
	}
}

func TestCrushOldCopyAndDistinctNames(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	for _, name := range []string{"pdf_tools", "pdf-tools"} {
		skill(t, filepath.Join(src, name), name, "Read PDFs")
	}
	ok(t)(InstallSkills(src, []string{"pdf_tools", "pdf-tools"}, []string{"crush", "claude"}))
	root := targetByID("crush").Skills
	es, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range es {
		p := filepath.Join(root, e.Name())
		m, ok := readMeta(p)
		if !ok {
			continue
		}
		if strings.Contains(m.Name, "_") || !strings.EqualFold(m.Name, e.Name()) || seen[strings.ToLower(m.Name)] {
			t.Fatalf("Crush's colliding skill at %s has name %q", p, m.Name)
		}
		seen[strings.ToLower(m.Name)] = true
	}
	if len(seen) != 2 {
		t.Fatalf("Crush sees %d distinct names, want two", len(seen))
	}
	old := filepath.Join(root, "pdf_tools")
	if err := copyIn(old, "pdf_tools"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(old, "SKILL.md")
	original := read(t, file)
	edited := strings.Replace(original, "# pdf_tools", "# Edited", 1)
	write(t, file, edited)
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	if _, err := os.Lstat(old); !os.IsNotExist(err) {
		t.Fatalf("old Crush folder remains: %v", err)
	}
	if got := read(t, filepath.Join(src, "pdf_tools", "SKILL.md")); got != edited {
		t.Fatalf("old copy's edit lost or name changed: %q", got)
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("sync after migration changed %v", r.Changed)
	}
}
