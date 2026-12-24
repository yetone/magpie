package library

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// signedRepos is a GitHub of owner's repositories: one that is open is
// handed to anyone, any other only to the token in Settings, as GitHub
// does.
type signedRepos struct {
	mu     sync.Mutex
	files  map[string]map[string]string // by owner/name
	closed map[string]bool
	sha    string // the last commit, of every one
	signed int    // requests with the token
}

func newSignedRepos(t *testing.T, files map[string]map[string]string) *signedRepos {
	t.Helper()
	g := &signedRepos{files: files, closed: map[string]bool{}, sha: "s1"}
	find := func(path string) (repo, rest string) {
		p := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 3)
		if len(p) < 2 {
			return "", ""
		}
		if len(p) == 3 {
			rest = p[2]
		}
		return p[0] + "/" + p[1], rest
	}
	tar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		path, signed := strings.CutPrefix(r.URL.Path, "/signed")
		repo, _ := find(strings.TrimPrefix(path, "/tar"))
		if g.files[repo] == nil || g.closed[repo] && !signed {
			http.NotFound(w, r)
			return
		}
		w.Write(tarball(t, g.files[repo]))
	}))
	t.Cleanup(tar.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		token := r.Header.Get("Authorization") == "Bearer ghp_reads"
		if token {
			g.signed++
		}
		repo, rest := find(strings.TrimPrefix(r.URL.Path, "/repos"))
		if g.files[repo] == nil || g.closed[repo] && !token {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasPrefix(rest, "tarball"):
			http.Redirect(w, r, tar.URL+"/signed/tar/"+repo, http.StatusFound)
		case strings.HasPrefix(rest, "git/trees/"):
			_, under, _ := strings.Cut(strings.TrimPrefix(rest, "git/trees/"), ":")
			var tree gitTree
			for p := range g.files[repo] {
				if under == "" {
					tree.Tree = append(tree.Tree, gitEntry{Path: p, Type: "blob"})
				} else if in, ok := strings.CutPrefix(p, under+"/"); ok {
					tree.Tree = append(tree.Tree, gitEntry{Path: in, Type: "blob"})
				}
			}
			sort.Slice(tree.Tree, func(i, j int) bool { return tree.Tree[i].Path < tree.Tree[j].Path })
			b, _ := json.Marshal(tree)
			w.Write(b)
		default:
			fmt.Fprintf(w, `[{"sha":%q,"commit":{"message":"m","committer":{"date":"2026-12-24T10:00:00Z"}}}]`, g.sha)
		}
	}))
	t.Cleanup(api.Close)
	oldT, oldA := tarballURL, githubAPI
	tarballURL = func(repo, ref string) string { return tar.URL + "/tar/" + repo }
	githubAPI = strings.Replace(api.URL, "127.0.0.1", "localhost", 1)
	t.Cleanup(func() { tarballURL, githubAPI = oldT, oldA })
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	setGitHubToken(t, "ghp_reads")
	autoUpdate.Lock()
	autoUpdate.at = time.Time{}
	autoUpdate.Unlock()
	t.Cleanup(func() { checkedAt.Store(0) })
	return g
}

// set puts a file in a repository, as a commit of its own.
func (g *signedRepos) set(repo, path, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[repo][path] = body
	g.sha += "+"
}

func (g *signedRepos) close(repo string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed[repo] = true
}

// asked is how many requests came with the token since it was last asked.
func (g *signedRepos) asked() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.signed
	g.signed = 0
	return n
}

func skillNoted(name string) string {
	return "---\nname: " + name + "\ndescription: d\n---\n"
}

func skillNotes(name string) string {
	b, _ := os.ReadFile(filepath.Join(skillDir(name), "notes.md"))
	return string(b)
}

// installedAsAnyone is the names of the library's skills that are fetched
// without the user's sign-ins (Source.Anonymous).
func installedAsAnyone(t *testing.T) []string {
	t.Helper()
	out := []string{}
	for _, s := range mustLoad(t).Skills {
		if s.Source != nil && s.Source.Anonymous {
			out = append(out, s.Name)
		}
	}
	sort.Strings(out)
	return out
}

// An update asked for with an Anonymous ctx is fetched as an install is:
// GitHub without the user's token. One the user's token is needed for is
// left as it is and said, the others are updated, and each stays the
// user's: their own next update signs in as before.
func TestAnonymousUpdateTakesNoGitHubToken(t *testing.T) {
	sandbox(t)
	g := newSignedRepos(t, map[string]map[string]string{
		"owner/upd-open": {"skills/pdf/SKILL.md": skillNoted("pdf"), "skills/pdf/notes.md": "one"},
		"owner/upd-team": {"skills/team/SKILL.md": skillNoted("team"), "skills/team/notes.md": "one"},
	})
	g.close("owner/upd-team")
	ok(t)(InstallSkills("owner/upd-open", []string{"skills/pdf"}, []string{"claude"}))
	ok(t)(InstallSkills("owner/upd-team", []string{"skills/team"}, []string{"claude"}))
	if g.asked() == 0 {
		t.Fatal("the user's own install never used the token, so this test tests nothing")
	}
	g.set("owner/upd-open", "skills/pdf/notes.md", "two")
	g.set("owner/upd-team", "skills/team/notes.md", "two")
	anon := Anonymous(context.Background())

	if _, err := UpdateSkillSeenCtx(anon, "team", false, ""); err == nil || !strings.Contains(err.Error(), "no public repository owner/upd-team") {
		t.Fatalf("one skill: %v", err)
	}
	res, err := UpdateSkillsCtx(anon)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Updated, []string{"pdf"}) || len(res.Unupdated) != 1 || res.Unupdated[0].What != "skill:team" ||
		!strings.Contains(res.Unupdated[0].Error, "no public repository owner/upd-team") {
		t.Fatalf("every skill: updated %v, not %+v", res.Updated, res.Unupdated)
	}
	if n := g.asked(); n != 0 {
		t.Errorf("GitHub was asked with the token %d times", n)
	}
	if skillNotes("pdf") != "two" || skillNotes("team") != "one" {
		t.Errorf("the files: pdf %q, team %q", skillNotes("pdf"), skillNotes("team"))
	}
	if names := installedAsAnyone(t); len(names) != 0 {
		t.Errorf("no longer the user's: %v", names)
	}

	ok(t)(UpdateSkill("team", false))
	if skillNotes("team") != "two" || g.asked() == 0 {
		t.Errorf("the user's own update: %q", skillNotes("team"))
	}
}

// A skill installed with an Anonymous ctx is fetched so from then on: by
// the user's update, by a check and by the automatic one. Once its
// repository isn't handed to anyone, each says so and asks nothing with
// the token. The user installing it makes it theirs.
func TestSkillInstalledAnonymouslyIsFetchedSo(t *testing.T) {
	sandbox(t)
	const repo = "owner/kept-anon"
	g := newSignedRepos(t, map[string]map[string]string{
		repo: {"skills/pdf/SKILL.md": skillNoted("pdf"), "skills/pdf/notes.md": "one"},
	})
	ok(t)(InstallSkillsCtx(Anonymous(context.Background()), repo, []string{"skills/pdf"}, []string{"claude"}))
	if names := installedAsAnyone(t); !slices.Equal(names, []string{"pdf"}) {
		t.Fatalf("kept as installed so: %v", names)
	}
	g.set(repo, "skills/pdf/notes.md", "two")
	ok(t)(UpdateSkill("pdf", false))
	if skillNotes("pdf") != "two" || g.asked() != 0 {
		t.Fatalf("an update while anyone can download it: %q", skillNotes("pdf"))
	}
	if names := installedAsAnyone(t); !slices.Equal(names, []string{"pdf"}) {
		t.Fatalf("after an update: %v", names)
	}

	g.set(repo, "skills/pdf/notes.md", "three")
	g.close(repo)
	const want = "no public repository " + repo
	if _, err := UpdateSkill("pdf", false); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("an update: %v", err)
	}
	if c := check(t)["pdf"]; c.Status != "unknown" || !strings.Contains(c.Error, want) {
		t.Errorf("a check: %+v", c)
	}
	if _, err := SetAutoUpdateSkills(true); err != nil {
		t.Error(err)
	}
	if _, err := AutoUpdateTick(time.Now().Add(checkEvery)); err != nil {
		t.Error(err)
	}
	if n := g.asked(); n != 0 || skillNotes("pdf") != "two" {
		t.Errorf("GitHub was asked with the token %d times; the files are %q", n, skillNotes("pdf"))
	}

	if _, err := InstallSkills(repo, []string{"skills/pdf"}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if names := installedAsAnyone(t); len(names) != 0 {
		t.Fatalf("installed by the user, and still not theirs: %v", names)
	}
	ok(t)(UpdateSkill("pdf", false))
	if skillNotes("pdf") != "three" || g.asked() == 0 {
		t.Errorf("the user's update of it: %q", skillNotes("pdf"))
	}
}

// git too: an update with an Anonymous ctx speaks https and http only, so
// a skill the user installed from a repository on this computer is left,
// and their own update takes it as before.
func TestAnonymousUpdateLeavesOtherTransports(t *testing.T) {
	sandbox(t)
	addr, commit := gitRepo(t, map[string]string{"skills/pdf/SKILL.md": skillNoted("pdf"), "skills/pdf/notes.md": "one"})
	ok(t)(InstallSkills(addr, []string{"skills/pdf"}, []string{"claude"}))
	commit(map[string]string{"skills/pdf/notes.md": "two"})
	anon := Anonymous(context.Background())
	if _, err := UpdateSkillSeenCtx(anon, "pdf", false, ""); err == nil {
		t.Error("one skill: updated")
	}
	if res, err := UpdateSkillsCtx(anon); err != nil || len(res.Updated) != 0 || len(res.Unupdated) != 1 {
		t.Errorf("every skill: %+v %v", res, err)
	}
	if skillNotes("pdf") != "one" {
		t.Errorf("the files: %q", skillNotes("pdf"))
	}
	ok(t)(UpdateSkill("pdf", false))
	if skillNotes("pdf") != "two" {
		t.Errorf("the user's own update: %q", skillNotes("pdf"))
	}
}

// The automatic update turned on with an Anonymous ctx fetches nothing by
// itself: the next look, magpie's own, does.
func TestAnonymousAutoUpdateOnlySwitches(t *testing.T) {
	sandbox(t)
	autoUpdate.Lock()
	autoUpdate.at = time.Now() // it looked a moment ago, and was turned off
	autoUpdate.Unlock()
	addr, commit := gitRepo(t, map[string]string{"skills/pdf/SKILL.md": skillNoted("pdf"), "skills/pdf/notes.md": "one"})
	ok(t)(InstallSkills(addr, []string{"skills/pdf"}, []string{"claude"}))
	commit(map[string]string{"skills/pdf/notes.md": "two"})
	res, err := SetAutoUpdateSkillsCtx(Anonymous(context.Background()), true)
	if err != nil || len(res.Updated) != 0 || skillNotes("pdf") != "one" {
		t.Fatalf("switched on: %+v %v, notes %q", res, err, skillNotes("pdf"))
	}
	if !mustLoad(t).AutoUpdateSkills {
		t.Fatal("not on")
	}
	if _, err := AutoUpdateTick(time.Now()); err != nil || skillNotes("pdf") != "two" {
		t.Fatalf("the next look: %v, notes %q", err, skillNotes("pdf"))
	}
}

// A skill added since to a folder taken whole with an Anonymous ctx comes
// in fetched as the ones beside it are; one the user adds themselves is
// theirs.
func TestNewSkillBesideAnonymousOnes(t *testing.T) {
	sandbox(t)
	const whole, one = "owner/anon-whole", "owner/anon-one"
	g := newSignedRepos(t, map[string]map[string]string{
		whole: {"skills/a/SKILL.md": skillNoted("a"), "skills/b/SKILL.md": skillNoted("b")},
		one:   {"skills/x/SKILL.md": skillNoted("x")},
	})
	anon := Anonymous(context.Background())
	ok(t)(InstallSkillsCtx(anon, whole, []string{"skills/a", "skills/b"}, []string{"claude"}))
	ok(t)(InstallSkillsCtx(anon, one, []string{"skills/x"}, []string{"claude"}))

	g.set(whole, "skills/c/SKILL.md", skillNoted("c"))
	res, err := UpdateSkills()
	if err != nil || !slices.Equal(res.Installed, []string{"c"}) {
		t.Fatalf("taken in: %+v %v", res, err)
	}
	if names := installedAsAnyone(t); !slices.Equal(names, []string{"a", "b", "c", "x"}) {
		t.Fatalf("fetched as anyone: %v", names)
	}

	g.set(one, "skills/y/SKILL.md", skillNoted("y"))
	check(t)
	id := (&Source{Kind: "github", Repo: one, Path: "skills/y"}).String()
	if found := newSkills(mustLoad(t)); !slices.ContainsFunc(found, func(n NewSkill) bool { return n.ID == id }) {
		t.Fatalf("found beside it: %+v", found)
	}
	ok(t)(AddNewSkills([]string{id}))
	if names := installedAsAnyone(t); !slices.Equal(names, []string{"a", "b", "c", "x"}) {
		t.Errorf("after the user's own add: %v", names)
	}

	// not handed to anyone any more: nothing of it is looked for or taken
	g.asked()
	g.set(whole, "skills/d/SKILL.md", skillNoted("d"))
	g.close(whole)
	if res, err := UpdateSkills(); err != nil || len(res.Installed) != 0 || len(res.Unupdated) != 3 {
		t.Errorf("closed: %+v %v", res, err)
	}
	if mustLoad(t).skill("d") != nil {
		t.Error("d was taken in")
	}
}

// A place new skills can't be fetched from is said by itself, and the
// other places' are added.
func TestNewSkillsPlaceNotFetched(t *testing.T) {
	sandbox(t)
	const open, team = "owner/place-open", "owner/place-team"
	g := newSignedRepos(t, map[string]map[string]string{
		open: {"skills/a/SKILL.md": skillNoted("a")},
		team: {"skills/b/SKILL.md": skillNoted("b")},
	})
	g.close(team)
	adds, bad := prepareNew([]NewSkill{{From: team, Path: "skills/b", Name: "b"}, {From: open, Path: "skills/a", Name: "a"}}, true)
	if len(bad) != 1 || bad[team] == nil || !slices.Equal(adds.order, []string{open}) || adds.groups[open] == nil {
		t.Fatalf("left out %v, kept %v", bad, adds.order)
	}
	if n := g.asked(); n != 0 {
		t.Errorf("GitHub was asked with the token %d times", n)
	}
}
