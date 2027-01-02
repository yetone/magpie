package memory

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Dismissed gives the newest n texts thrown away, oldest of them first,
// and every one for n <= 0 or more than there are; one an agent saved
// and forgot itself is never among them.
func TestDismissedNewestLast(t *testing.T) {
	fresh(t)
	for i := range 5 {
		text := fmt.Sprintf("Distilled %d.", i)
		m, _, err := Save(Input{Text: &text}, FromInferred, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := Remove(m.ID); err != nil {
			t.Fatal(err)
		}
	}
	own := save(t, "Forgotten by the agent", Preference, Global)
	if _, err := Forget(own.ID); err != nil {
		t.Fatal(err)
	}
	all := []string{"distilled 0", "distilled 1", "distilled 2", "distilled 3", "distilled 4"}
	for _, n := range []int{0, -1, 5, 9} {
		if got, err := Dismissed(n); err != nil || !slices.Equal(got, all) {
			t.Fatalf("Dismissed(%d) = %q %v", n, got, err)
		}
	}
	if got, err := Dismissed(2); err != nil || !slices.Equal(got, all[3:]) {
		t.Fatalf("Dismissed(2) = %q %v", got, err)
	}
	// a copy: changing it changes nothing kept
	got, _ := Dismissed(0)
	got[0] = "x"
	if again, _ := Dismissed(0); again[0] != "distilled 0" {
		t.Fatalf("%q", again)
	}
}

// DismissedFor gives what was thrown away everyone's and in proj alone,
// newest last, never another project's; Dismissed still has every one,
// for the check that a text isn't proposed again.
func TestDismissedForKeepsProjectsApart(t *testing.T) {
	fresh(t)
	a := &Project{Key: "dir:/a", Name: "a"}
	b := &Project{Key: "dir:/b", Name: "b"}
	throw := func(text string, p *Project) {
		t.Helper()
		scope, kind := Global, Fact
		if p != nil {
			scope = "project:" + p.Key
		}
		m, _, err := Save(Input{Text: &text, Kind: &kind, Scope: &scope}, FromInferred, nil, p)
		if err != nil {
			t.Fatal(err)
		}
		if err := Remove(m.ID); err != nil {
			t.Fatal(err)
		}
	}
	throw("Everyone one", nil)
	throw("A one", a)
	throw("B one", b)
	throw("A two", a)
	throw("Everyone two", nil)
	for _, c := range []struct {
		p    *Project
		n    int
		want []string
	}{
		{a, 0, []string{"everyone one", "a one", "a two", "everyone two"}},
		{b, 0, []string{"everyone one", "b one", "everyone two"}},
		{nil, 0, []string{"everyone one", "everyone two"}},
		{a, 2, []string{"a two", "everyone two"}},
	} {
		got, err := DismissedFor(c.p, c.n)
		slices.Sort(got)
		want := slices.Clone(c.want)
		slices.Sort(want)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("DismissedFor(%v, %d) = %q %v, want %q", c.p, c.n, got, err, c.want)
		}
	}
	if all, _ := Dismissed(0); len(all) != 5 {
		t.Fatalf("Dismissed lost some: %q", all)
	}
}

// What the user deletes or archives is noted wherever it came from
// (#10452): everyone's in Dismissed, a project's, unless it was
// distilled, for that project alone. An agent forgetting what it saved,
// and a memory that only expired, say nothing of the user.
func TestThrownAwayByTheUserIsNotedWhoeverSavedIt(t *testing.T) {
	a, b := &Project{Key: "dir:/a", Name: "a"}, &Project{Key: "dir:/b", Name: "b"}
	ways := map[string]func(id string) error{
		"deleted": func(id string) error { return Remove(id) },
		"archived": func(id string) error {
			st := Archived
			_, err := Edit(id, Input{Status: &st}, true)
			return err
		},
	}
	for how, throw := range ways {
		for _, origin := range []string{FromAgent, FromUser, FromImported, FromInferred} {
			t.Run(how+"/"+origin, func(t *testing.T) {
				fresh(t)
				add := func(text, scope string, p *Project) {
					t.Helper()
					kind := Fact
					m, _, err := Save(Input{Text: &text, Kind: &kind, Scope: &scope}, origin, nil, p)
					if err != nil {
						t.Fatal(err)
					}
					if err := throw(m.ID); err != nil {
						t.Fatal(err)
					}
				}
				add("Everyone one", Global, nil)
				add("A one", "project:"+a.Key, a)
				all := []string{"everyone one"}
				if origin == FromInferred {
					all = append(all, "a one")
				}
				if got, err := Dismissed(0); err != nil || !slices.Equal(got, all) {
					t.Errorf("Dismissed = %q %v, want %q", got, err, all)
				}
				for _, c := range []struct {
					p    *Project
					want []string
				}{{a, []string{"a one", "everyone one"}}, {b, []string{"everyone one"}}, {nil, []string{"everyone one"}}} {
					got, err := DismissedFor(c.p, 0)
					slices.Sort(got)
					if err != nil || !slices.Equal(got, c.want) {
						t.Errorf("DismissedFor(%v) = %q %v, want %q", c.p, got, err, c.want)
					}
				}
			})
		}
	}

	t.Run("expired", func(t *testing.T) {
		at := fresh(t)
		m := save(t, "Saved by an agent", Fact, Global)
		if _, err := Forget(m.ID); err != nil {
			t.Fatal(err)
		}
		*at = at.Add(Keep + time.Hour)
		if p, err := Prune(); err != nil || p.Removed != 1 {
			t.Fatalf("%+v %v", p, err)
		}
		if got, err := Dismissed(0); err != nil || len(got) != 0 {
			t.Fatalf("Dismissed = %q %v", got, err)
		}
	})
}

// Deleting a memory deletes the key or password in it: what is kept of it,
// for the same text not to be proposed again, has each taken out, and the
// same text is still known.
func TestThrownAwaySecretIsNotKept(t *testing.T) {
	a := &Project{Key: "dir:/a", Name: "a"}
	for _, origin := range []string{FromUser, FromInferred} {
		for _, p := range []*Project{nil, a} {
			t.Run(fmt.Sprint(origin, "/", p != nil), func(t *testing.T) {
				fresh(t)
				text, scope, kind := "The deploy key is AKIAIOSFODNN7EXAMPLE, the db password is hunter2swordfish", Global, Fact
				if p != nil {
					scope = "project:" + p.Key
				}
				in := Input{Text: &text, Kind: &kind, Scope: &scope}
				m, _, err := Save(in, origin, nil, p)
				if err != nil {
					t.Fatal(err)
				}
				if err := Remove(m.ID); err != nil {
					t.Fatal(err)
				}
				got, err := DismissedFor(p, 0)
				if err != nil || len(got) != 1 || !strings.HasPrefix(got[0], "the deploy key is [redacted:") {
					t.Fatalf("DismissedFor = %q %v", got, err)
				}
				err = filepath.WalkDir(filepath.Dir(Path()), func(f string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					b, err := os.ReadFile(f)
					if l := strings.ToLower(string(b)); strings.Contains(l, "akiaiosfodnn7example") || strings.Contains(l, "hunter2swordfish") {
						t.Errorf("%s still has the secret: %s", filepath.Base(f), b)
					}
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				if origin != FromInferred {
					return
				}
				if again, _, err := Save(in, FromInferred, nil, p); err != nil || again != nil {
					t.Errorf("proposed again: %+v %v", again, err)
				}
			})
		}
	}
}
