package library

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// pstackFiles is the shape of vizmoe42's repository on X: cursor/plugins,
// whose pstack plugin keeps its skills a folder each under pstack/skills,
// beside skills of other plugins elsewhere in it.
func pstackFiles() map[string]string {
	return map[string]string{
		"README.md":                                  "# plugins",
		"pstack/README.md":                           "# pstack",
		"pstack/skills/architect/SKILL.md":           "---\nname: architect\ndescription: Designs\n---\n",
		"pstack/skills/arena/SKILL.md":               "---\nname: arena\ndescription: Compares\n---\n",
		"pstack/skills/no-comments/SKILL.md":         "---\nname: no-comments\ndescription: No comments\n---\n",
		"pstack/automations/benny/skills/x/SKILL.md": "---\nname: benny-x\n---\n",
		"other/skills/elsewhere/SKILL.md":            "---\nname: elsewhere\n---\n",
	}
}

const pstackURL = "https://github.com/cursor/plugins/tree/main/pstack/skills"

func libSkill(t *testing.T, name string) *Skill {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return l.skill(name)
}

// forgetFound is a magpie started again: what the last check found is gone.
func forgetFound() {
	newFound.Lock()
	newFound.m = map[string][]NewSkill{}
	newFound.Unlock()
}

// vizmoe42 on X: every skill of cursor/plugins' pstack/skills was
// installed, the repository added no-prose on 12-04, and an update
// brought in only the skills the library had. A folder taken whole takes
// in what it adds, with an update after a check, and with one from the
// command line that never checks; for the agents that have the others.
func TestUpdateTakesInWhatAWholeFolderAdds(t *testing.T) {
	sandbox(t)
	forgetFound()
	t.Cleanup(forgetFound)
	files := pstackFiles()
	_, fmu := fakeSkillRepo(t, files)
	add := func(path, body string) { fmu.Lock(); files[path] = body; fmu.Unlock() }
	ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena", "pstack/skills/no-comments"}, []string{"claude", "codex"}))
	check(t)

	add("pstack/skills/no-prose/SKILL.md", "---\nname: no-prose\ndescription: No prose\n---\n")
	check(t)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.NewSkills) != 1 || v.NewSkills[0].Name != "no-prose" || !v.NewSkills[0].Auto {
		t.Fatalf("new: %+v", v.NewSkills)
	}
	res := ok(t)(UpdateSkills())
	if !slices.Equal(res.Installed, []string{"no-prose"}) {
		t.Errorf("installed by the update: %v", res.Installed)
	}
	s := libSkill(t, "no-prose")
	if s == nil {
		t.Fatal("the update didn't take no-prose in")
	}
	if s.Source.Repo != "cursor/plugins" || s.Source.Ref != "main" || s.Source.Path != "pstack/skills/no-prose" || !slices.Equal(s.Agents, []string{"claude", "codex"}) {
		t.Errorf("no-prose: %+v %+v", s, s.Source)
	}
	if got := newNames(t); len(got) != 0 {
		t.Errorf("still offered after the update: %v", got)
	}

	// a magpie started again, updated from the command line: no check
	// has looked, and the update looks itself
	forgetFound()
	add("pstack/skills/later/SKILL.md", "---\nname: later\n---\n")
	res = ok(t)(UpdateSkills())
	if !slices.Equal(res.Installed, []string{"later"}) || libSkill(t, "later") == nil {
		t.Errorf("an update with no check before it took in %v", res.Installed)
	}

	// the same with Update by themselves on: a check that found nothing
	// changed takes it in
	ok(t)(SetAutoUpdateSkills(true))
	add("pstack/skills/third/SKILL.md", "---\nname: third\n---\n")
	if _, _, err := CheckSkillsUpdating(); err != nil {
		t.Fatal(err)
	}
	if libSkill(t, "third") == nil {
		t.Error("updating by themselves didn't take in the folder's new skill")
	}
	// nothing from the repository's other folders, which weren't taken
	for _, n := range []string{"benny-x", "elsewhere"} {
		if libSkill(t, n) != nil {
			t.Errorf("%s was taken in from another folder", n)
		}
	}
}

// What the user chose of a folder stays their choice: a folder they
// picked some of, one they set a skill of aside, and one they removed a
// skill from have the new skill offered, to Add or Ignore, and an update
// leaves it out.
func TestUpdateLeavesNewOutOfAFolderPicked(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, add func(path, body string))
	}{
		{"picked some", func(t *testing.T, add func(path, body string)) {
			ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena"}, []string{"claude"}))
		}},
		{"removed one", func(t *testing.T, add func(path, body string)) {
			ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena", "pstack/skills/no-comments"}, []string{"claude"}))
			ok(t)(RemoveSkills([]string{"no-comments"}))
		}},
		{"set one aside", func(t *testing.T, add func(path, body string)) {
			ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena", "pstack/skills/no-comments"}, []string{"claude"}))
			add("pstack/skills/unwanted/SKILL.md", "---\nname: unwanted\n---\n")
			check(t)
			v, _ := Read(nil)
			if len(v.NewSkills) != 1 || !v.NewSkills[0].Auto {
				t.Fatalf("new: %+v", v.NewSkills)
			}
			if err := IgnoreNewSkills([]string{v.NewSkills[0].ID}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			forgetFound()
			t.Cleanup(forgetFound)
			forgetProbes()
			files := pstackFiles()
			_, fmu := fakeSkillRepo(t, files)
			add := func(path, body string) { fmu.Lock(); files[path] = body; fmu.Unlock() }
			tc.do(t, add)
			add("pstack/skills/no-prose/SKILL.md", "---\nname: no-prose\n---\n")
			check(t)
			v, _ := Read(nil)
			if len(v.NewSkills) != 1 || v.NewSkills[0].Name != "no-prose" || v.NewSkills[0].Auto {
				t.Fatalf("new: %+v", v.NewSkills)
			}
			res := ok(t)(UpdateSkills())
			if len(res.Installed) != 0 || libSkill(t, "no-prose") != nil {
				t.Errorf("the update took in %v", res.Installed)
			}
			if got := newNames(t); !slices.Equal(got, []string{"no-prose"}) {
				t.Errorf("offered after the update: %v", got)
			}
		})
	}
}

// A library from before magpie kept what the picker showed (10-07) can't
// tell a folder taken whole from one picked: its new skills are offered
// only.
func TestUpdateLeavesNewOutWithNothingKept(t *testing.T) {
	sandbox(t)
	forgetFound()
	t.Cleanup(forgetFound)
	forgetProbes()
	files := pstackFiles()
	_, fmu := fakeSkillRepo(t, files)
	ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena"}, []string{"claude"}))
	mu.Lock()
	l, _ := load()
	l.SeenSkills = nil
	l.save()
	mu.Unlock()
	fmu.Lock()
	files["pstack/skills/no-prose/SKILL.md"] = "---\nname: no-prose\n---\n"
	fmu.Unlock()
	res := ok(t)(UpdateSkills())
	if len(res.Installed) != 0 || libSkill(t, "no-prose") != nil {
		t.Errorf("the update took in %v", res.Installed)
	}
}

// Without a token GitHub answers 60 requests an hour, and the check asked
// about each skill's folder before it asked for the repository's list:
// vizmoe42's 59 skills from pstack/skills used the hour up, and the list
// that would have shown no-prose was never asked for. It is asked first.
func TestCheckFindsNewBeforeTheLimit(t *testing.T) {
	sandbox(t)
	forgetFound()
	t.Cleanup(forgetFound)
	forgetProbes()
	files := pstackFiles()
	var (
		amu   sync.Mutex
		count bool
		left  = 1 // the hour's requests left once the check starts
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		amu.Lock()
		defer amu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/tar/") {
			w.Write(tarball(t, files))
			return
		}
		if count {
			if left == 0 {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", "4102444800")
				w.WriteHeader(403)
				w.Write([]byte(`{"message":"API rate limit exceeded"}`))
				return
			}
			left--
		}
		if i := strings.Index(r.URL.Path, "/git/trees/"); i >= 0 {
			_, under, _ := strings.Cut(r.URL.Path[i+len("/git/trees/"):], ":")
			var tree gitTree
			for p := range files {
				if rest, in := strings.CutPrefix(p, under+"/"); in || under == "" {
					if under == "" {
						rest = p
					}
					tree.Tree = append(tree.Tree, gitEntry{Path: rest, Type: "blob"})
				}
			}
			b, _ := json.Marshal(tree)
			w.Write(b)
			return
		}
		w.Write([]byte(`[{"sha":"s1","commit":{"message":"m","committer":{"date":"2026-09-01T10:00:00Z"}}}]`))
	}))
	t.Cleanup(srv.Close)
	oldT, oldA := tarballURL, githubAPI
	tarballURL = func(repo, ref string) string { return srv.URL + "/tar/" + repo }
	githubAPI = srv.URL
	t.Cleanup(func() { tarballURL, githubAPI = oldT, oldA })

	ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena", "pstack/skills/no-comments"}, []string{"claude"}))
	amu.Lock()
	files["pstack/skills/no-prose/SKILL.md"] = "---\nname: no-prose\n---\n"
	count = true
	amu.Unlock()
	check(t)
	if got := newNames(t); !slices.Equal(got, []string{"no-prose"}) {
		t.Errorf("new with one request left: %v", got)
	}
}
