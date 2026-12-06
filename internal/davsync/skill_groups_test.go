package davsync

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/library"
)

// The groups made of the skills on one computer are the other's after its
// next sync, it doesn't push them back, and taking the last group out on
// the first takes it out on the other (#8410, Morganwan90).
func TestSyncSkillGroups(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.Error != "" {
			t.Fatalf("sync: %+v", v)
		}
	}
	groups := func(t *testing.T) []library.SkillGroup {
		t.Helper()
		v, err := library.Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.SkillGroups
	}
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	os.MkdirAll(filepath.Join(string(a), ".claude"), 0o755)
	src := filepath.Join(string(a), "src")
	for _, n := range []string{"pdf", "xlsx"} {
		p := filepath.Join(src, n, "SKILL.md")
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("---\nname: "+n+"\ndescription: "+n+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := library.InstallSkills(src, []string{"pdf", "xlsx"}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := library.GroupSkills("", "office", []string{"xlsx", "pdf"}); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	now(t)

	b.use(t)
	os.MkdirAll(filepath.Join(string(b), ".claude"), 0o755)
	Configure(cfg)
	now(t)
	want := []library.SkillGroup{{Name: "office", Skills: []string{"xlsx", "pdf"}}}
	if got := groups(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("b's groups: %+v", got)
	}
	puts := fake.puts
	now(t)
	if fake.puts != puts {
		t.Fatalf("b pushed back the groups it brought in (%d puts)", fake.puts-puts)
	}

	a.use(t)
	if _, err := library.UngroupSkills("office", nil); err != nil {
		t.Fatal(err)
	}
	now(t)
	b.use(t)
	now(t)
	if got := groups(t); len(got) != 0 {
		t.Errorf("b's groups after a took the last one out: %+v", got)
	}
}

// A library with no groups hashes as it did before they were carried, so
// a magpie that starts carrying them doesn't see a change to sync.
func TestNoSkillGroupsHashAsBefore(t *testing.T) {
	none := []library.SkillGroup{}
	with := backup.Bundle{Library: &library.Bundle{MCP: []*library.Server{}, Skills: []*library.CarriedSkill{}, SkillGroups: &none}}
	before := backup.Bundle{Library: &library.Bundle{MCP: []*library.Server{}, Skills: []*library.CarriedSkill{}}}
	if hashes(with)["library"] != hashes(before)["library"] {
		t.Error("an empty list of groups changed the library's hash")
	}
	one := []library.SkillGroup{{Name: "office", Skills: []string{"pdf"}}}
	with.Library.SkillGroups = &one
	if hashes(with)["library"] == hashes(before)["library"] {
		t.Error("a group didn't change the library's hash")
	}
}
