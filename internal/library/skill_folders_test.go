package library

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// slowOf is the skill p is in, found by comparing p with every skill.
func slowOf(dirs []string, p string) string {
	in := ""
	for _, d := range dirs {
		if (d == "." || strings.HasPrefix(p, d+"/")) && (in == "" || in == "." || len(d) > len(in)) {
			in = d
		}
	}
	return in
}

// The skill a file is in is the deepest over it.
func TestSkillOfAFile(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	path := func(most int) string {
		var parts []string
		for range 1 + r.IntN(most) {
			parts = append(parts, []string{"a", "b", "ab", "a b"}[r.IntN(4)])
		}
		return strings.Join(parts, "/")
	}
	for range 20_000 {
		var mds []string
		for range r.IntN(6) {
			if r.IntN(8) == 0 {
				mds = append(mds, "SKILL.md")
			} else {
				mds = append(mds, path(4)+"/SKILL.md")
			}
		}
		s := skillFoldersOf(mds, "", []string{"", "a"}[r.IntN(2)])
		for range 6 {
			p := path(5)
			want := slowOf(s.dirs, p)
			if got := s.of(p); got != want || s.has(p) != (want != "") {
				t.Fatalf("%q in skills %q: %q (has %v), want %q", p, s.dirs, got, s.has(p), want)
			}
		}
	}
	if (skillFolders{}).has("a/b") {
		t.Error("a file is in a skill of none")
	}
}

// Finding each file's skill doesn't compare it with every skill.
func TestSkillOfAFileAmongManySkills(t *testing.T) {
	const skills, files = 50_000, 200_000
	mds := make([]string, skills)
	for i := range mds {
		mds[i] = fmt.Sprintf("skills/%d/SKILL.md", i)
	}
	s := skillFoldersOf(mds, "", "")
	most := 2 * time.Second
	if raceOn {
		most *= 10
	}
	began := time.Now()
	for i := range files {
		if s.of(fmt.Sprintf("skills/%d/references/notes.md", i%(skills+1))) == "" && i%(skills+1) != skills {
			t.Fatal("a skill's file isn't in it")
		}
		if i%1000 == 0 && time.Since(began) > most {
			t.Fatalf("%d files among %d skills took over %s", i, skills, most)
		}
	}
}
