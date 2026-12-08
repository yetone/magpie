package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentsGetMissingSkillNames(t *testing.T) {
	for _, id := range []string{"gemini", "kimi", "qwen", "goose", "alma"} {
		t.Run(id, func(t *testing.T) {
			h := sandbox(t)
			holdCLI(t, h, "kimi")
			holdCLI(t, h, "qwen")
			write(t, filepath.Join(h, ".kimi-code", "config.toml"), "")
			write(t, filepath.Join(h, ".qwen", "settings.json"), "{}")
			almaHere(t, h)
			target := targetByID(id)
			if target == nil {
				t.Fatalf("%s is not a target", id)
			}
			src := filepath.Join(h, "src")
			const name = "Tidy-Notes"
			const original = "---\ndescription: Tidy notes\n---\n\n# Notes\n"
			write(t, filepath.Join(src, name, "SKILL.md"), original)
			skill(t, filepath.Join(src, "PDF_Tools"), "PDF_Tools", "Read PDFs")
			agents := []string{id}
			if id == "goose" {
				// Crush reads Goose's shared folder and requires its name to match
				// the folder, including when that folder contains uppercase letters
				agents = append(agents, "crush")
			}
			ok(t)(InstallSkills(src, []string{name, "PDF_Tools"}, agents))
			p := filepath.Join(target.Skills, name)
			if m, _ := readMeta(p); linked(p) || !ours(p, name) || m.Name != name {
				t.Fatalf("%s's missing-name skill: linked %v, name %q, want %q", id, linked(p), m.Name, name)
			}
			if m, _ := readMeta(filepath.Join(target.Skills, "PDF_Tools")); m.Name != "PDF_Tools" {
				t.Fatalf("%s's existing name became %q", id, m.Name)
			}
			if got := read(t, filepath.Join(src, name, "SKILL.md")); got != original {
				t.Fatalf("the source changed: %q", got)
			}
			if r := ok(t)(Sync()); len(r.Changed) != 0 {
				t.Fatalf("a second sync changed %v", r.Changed)
			}
			write(t, filepath.Join(p, "SKILL.md"), strings.Replace(read(t, filepath.Join(p, "SKILL.md")), "# Notes", "# Edited notes", 1))
			later := time.Now().Add(2 * time.Second)
			if err := os.Chtimes(filepath.Join(p, "SKILL.md"), later, later); err != nil {
				t.Fatal(err)
			}
			ok(t)(Sync())
			if got := read(t, filepath.Join(src, name, "SKILL.md")); got != strings.Replace(original, "# Notes", "# Edited notes", 1) {
				t.Fatalf("the edit taken back kept the inserted name or lost the edit: %q", got)
			}
		})
	}
}

func TestMissingNameProjectSkills(t *testing.T) {
	for _, id := range []string{"gemini", "kimi", "qwen", "goose"} {
		t.Run(id, func(t *testing.T) {
			h, proj := projectLib(t)
			src := filepath.Join(h, "src")
			const name = "Tidy-Notes"
			write(t, filepath.Join(src, name, "SKILL.md"), "---\ndescription: Tidy notes\n---\n\n# Notes\n")
			ok(t)(InstallSkills(src, []string{name}, nil))
			ok(t)(ProjectSkill(proj, name, []string{id}))
			p := filepath.Join(proj, ProjectSkillsDir(id), name)
			if m, _ := readMeta(p); linked(p) || !ours(p, name) || m.Name != name {
				t.Fatalf("%s's project skill: linked %v, name %q, want %q", id, linked(p), m.Name, name)
			}
			if r := ok(t)(Sync()); len(r.Changed) != 0 {
				t.Fatalf("a second sync changed %v", r.Changed)
			}
		})
	}
}
