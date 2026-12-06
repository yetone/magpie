package backup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// A backup file carries the groups made of the skills (#8410), and one
// from a magpie before them leaves this computer's as they are.
func TestBackupFileCarriesSkillGroups(t *testing.T) {
	skills := func(names ...string) {
		t.Helper()
		src := filepath.Join(os.Getenv("HOME"), "src")
		for _, n := range names {
			p := filepath.Join(src, n, "SKILL.md")
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte("---\nname: "+n+"\ndescription: "+n+"\n---\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := library.InstallSkills(src, names, []string{}); err != nil {
			t.Fatal(err)
		}
	}
	groups := func() []library.SkillGroup {
		t.Helper()
		v, err := library.Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.SkillGroups
	}
	home(t)
	skills("pdf", "xlsx")
	if _, err := library.GroupSkills("", "office", []string{"xlsx", "pdf"}); err != nil {
		t.Fatal(err)
	}
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := Seal(b, "pw")
	old := b
	lib := *b.Library
	lib.SkillGroups = nil // as a magpie before them sealed it
	old.Library = &lib
	older, _ := Seal(old, "pw")

	home(t)
	skills("pdf", "xlsx")
	if _, err := library.GroupSkills("", "mine", []string{"pdf"}); err != nil {
		t.Fatal(err)
	}
	got, _ := Open(older, "pw")
	if _, err := Restore(got, All); err != nil {
		t.Fatal(err)
	}
	if g := groups(); !reflect.DeepEqual(g, []library.SkillGroup{{Name: "mine", Skills: []string{"pdf"}}}) {
		t.Fatalf("an older file changed the groups: %+v", g)
	}
	got, _ = Open(data, "pw")
	if r, err := Restore(got, All); err != nil || !r.Library {
		t.Fatalf("restore: %+v %v", r, err)
	}
	if g := groups(); !reflect.DeepEqual(g, []library.SkillGroup{{Name: "office", Skills: []string{"xlsx", "pdf"}}}) {
		t.Fatalf("groups restored: %+v", g)
	}
}
