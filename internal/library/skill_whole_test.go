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

// emilFiles is the shape of JJasonSun's repository in #9244:
// emilkowalski/skills, its skills a folder each under skills/ (21 there;
// four stand for them).
func emilFiles() map[string]string {
	return map[string]string{
		"README.md":                         "# skills",
		"skills/apple-design/SKILL.md":      "---\nname: apple-design\ndescription: Apple\n---\n",
		"skills/emil-design-eng/SKILL.md":   "---\nname: emil-design-eng\ndescription: Design\n---\n",
		"skills/animate/SKILL.md":           "---\nname: animate\ndescription: Animate\n---\n",
		"skills/break-ui/SKILL.md":          "---\nname: break-ui\ndescription: Break\n---\n",
		"skills/review-animations/SKILL.md": "---\nname: review-animations\ndescription: Review\n---\n",
	}
}

// #9244 (JJasonSun on Discord): two skills of emilkowalski/skills
// installed one at a time, from the market, were all SeenSkills kept of
// skills/, so the folder read as taken whole and an update took in its
// other 19: Update all, an update of one skill named, and a sync's fetch
// of the skills it brought alike. Skills installed apart are never a
// folder taken whole, and an update of skills named, or a sync's fetch,
// takes in nothing it wasn't given.
func TestSeparateInstallsTakeNoFolderIn(t *testing.T) {
	marketTwo := func(t *testing.T) {
		ok(t)(InstallMarketSkill("emilkowalski/skills", "apple-design", []string{"claude"}))
		ok(t)(InstallMarketSkill("emilkowalski/skills", "emil-design-eng", []string{"claude"}))
	}
	// the picker one skill at a time, as the TUI installs, every one of
	// the folder's: the folder was never picked whole either
	pickerEach := func(t *testing.T) {
		for _, p := range []string{"apple-design", "emil-design-eng", "animate", "break-ui", "review-animations"} {
			ok(t)(InstallSkills("emilkowalski/skills", []string{"skills/" + p}, []string{"claude"}))
		}
	}
	updateAll := func(t *testing.T) []string { return ok(t)(UpdateSkills()).Installed }
	updateOne := func(t *testing.T) []string {
		return ok(t)(UpdateSomeSkills([]string{"apple-design"})).Installed
	}
	syncFetch := func(t *testing.T) []string {
		res := &Result{}
		fetchSkills([]string{"apple-design"}, res)
		if len(res.Problems) > 0 {
			t.Fatalf("fetch: %+v", res.Problems)
		}
		return nil
	}
	for _, tc := range []struct {
		name    string
		install func(*testing.T)
		update  func(*testing.T) []string
		had     []string
	}{
		{"market, update all", marketTwo, updateAll, []string{"apple-design", "emil-design-eng"}},
		{"market, update one", marketTwo, updateOne, []string{"apple-design", "emil-design-eng"}},
		{"market, sync fetch", marketTwo, syncFetch, []string{"apple-design", "emil-design-eng"}},
		{"picker one at a time, update all", pickerEach, updateAll, []string{"animate", "apple-design", "break-ui", "emil-design-eng", "review-animations"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			forgetFound()
			t.Cleanup(forgetFound)
			forgetProbes()
			t.Cleanup(forgetProbes)
			files := emilFiles()
			_, fmu := fakeSkillRepo(t, files)
			tc.install(t)
			// and one the repository adds after
			fmu.Lock()
			files["skills/choreograph/SKILL.md"] = "---\nname: choreograph\n---\n"
			fmu.Unlock()
			forgetProbes()
			if got := tc.update(t); len(got) != 0 {
				t.Errorf("installed by the update: %v", got)
			}
			v, err := Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			var have []string
			for _, s := range v.Skills {
				have = append(have, s.Name)
			}
			slices.Sort(have)
			if !slices.Equal(have, tc.had) {
				t.Errorf("the library has %v, want %v", have, tc.had)
			}
			// the others are offered, to Add or Ignore, never taken in
			check(t)
			v, _ = Read(nil)
			for _, n := range v.NewSkills {
				if n.Auto {
					t.Errorf("%s is to be taken in by an update", n.Name)
				}
			}
		})
	}
}

// A folder picked whole after one of its skills came from the market:
// the picker can't pick what the library has, so the rest picked in one
// install takes it whole, and an update takes in what it adds later.
func TestFolderPickedWholeAroundOneHad(t *testing.T) {
	sandbox(t)
	forgetFound()
	t.Cleanup(forgetFound)
	forgetProbes()
	t.Cleanup(forgetProbes)
	files := emilFiles()
	_, fmu := fakeSkillRepo(t, files)
	ok(t)(InstallMarketSkill("emilkowalski/skills", "apple-design", []string{"claude"}))
	forgetProbes()
	ok(t)(InstallSkills("emilkowalski/skills", []string{"skills/emil-design-eng", "skills/animate", "skills/break-ui", "skills/review-animations"}, []string{"claude"}))
	fmu.Lock()
	files["skills/choreograph/SKILL.md"] = "---\nname: choreograph\n---\n"
	fmu.Unlock()
	forgetProbes()
	if got := ok(t)(UpdateSkills()).Installed; !slices.Equal(got, []string{"choreograph"}) {
		t.Errorf("installed by the update: %v", got)
	}
}

// A folder taken whole still takes nothing in with an update of skills
// named, or a sync's fetch (#9244): those stay within the names given.
// Update all takes it in.
func TestWholeFolderNamedUpdateTakesNothingIn(t *testing.T) {
	sandbox(t)
	forgetFound()
	t.Cleanup(forgetFound)
	forgetProbes()
	t.Cleanup(forgetProbes)
	files := pstackFiles()
	_, fmu := fakeSkillRepo(t, files)
	ok(t)(InstallSkills(pstackURL, []string{"pstack/skills/architect", "pstack/skills/arena", "pstack/skills/no-comments"}, []string{"claude"}))
	fmu.Lock()
	files["pstack/skills/no-prose/SKILL.md"] = "---\nname: no-prose\n---\n"
	fmu.Unlock()
	if got := ok(t)(UpdateSomeSkills([]string{"architect"})).Installed; len(got) != 0 || libSkill(t, "no-prose") != nil {
		t.Errorf("an update of architect took in %v", got)
	}
	res := &Result{}
	fetchSkills([]string{"arena"}, res)
	if len(res.Problems) > 0 || libSkill(t, "no-prose") != nil {
		t.Errorf("a sync's fetch of arena took no-prose in: %+v", res.Problems)
	}
	if got := ok(t)(UpdateSkills()).Installed; !slices.Equal(got, []string{"no-prose"}) {
		t.Errorf("Update all took in %v", got)
	}
}
