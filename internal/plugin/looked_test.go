package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// An X user: after installing a plugin from GitHub there seemed no way to
// update it, nor to tell when it was last checked. A git plugin's
// repository is asked for its branch's commit as npm is asked for its
// newest version, hourly and from a Check of that one plugin, and each
// plugin keeps when its source last answered. A repository that doesn't
// answer is "unknown", never "current", and an update found before it
// went quiet still waits for the reader. A version range has no commit to
// compare. Asked against a fake GitHub, never the network.
func TestGitPluginLookedFakeGitHub(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")

	const (
		installed = "abc1234def5678abc1234def5678abc1234def56"
		newer     = "def5678abc1234def5678abc1234def5678abc12"
		up        = "github:me/up"
		same      = "github:me/same"
		down      = "github:me/down"
		ranged    = "github:me/ranged#semver:^1.0.0"
	)
	// what the fake GitHub answers for each repository: a commit, or a
	// status with headers
	var mu sync.Mutex
	answers := map[string]func(http.ResponseWriter){}
	commit := func(sha string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { fmt.Fprintf(w, `[{"sha":%q}]`, sha) }
	}
	set := func(repo string, a func(http.ResponseWriter)) {
		mu.Lock()
		answers[repo] = a
		mu.Unlock()
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		repo, ok := strings.CutPrefix(r.URL.Path, "/repos/me/")
		repo, ok2 := strings.CutSuffix(repo, "/commits")
		mu.Lock()
		a := answers[repo]
		mu.Unlock()
		if !ok || !ok2 || a == nil {
			http.NotFound(w, r)
			return
		}
		a(w)
	}))
	t.Cleanup(api.Close)
	was := githubAPI
	githubAPI = api.URL
	t.Cleanup(func() { githubAPI = was; forgetHeads() })
	forgetHeads()
	wasReinstall := reinstallGit
	t.Cleanup(func() { reinstallGit = wasReinstall })
	reinstallGit = func(context.Context, string) error {
		t.Error("a git plugin was fetched again: none was switched on")
		return nil
	}
	set("up", commit(newer))
	set("same", commit(installed))
	set("down", commit(newer))
	set("ranged", commit(newer))

	// the four as bun installs them, each at abc1234
	if err := save(List{Plugins: []Entry{{Spec: up}, {Spec: same}, {Spec: down}, {Spec: ranged}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	deps := []string{}
	for _, s := range []string{up, same, down, ranged} {
		n := "opencode-" + strings.TrimPrefix(strings.SplitN(s, "#", 2)[0], "github:me/")
		deps = append(deps, fmt.Sprintf("%q:%q", n, s))
	}
	if err := os.WriteFile(filepath.Join(Dir(), "package.json"), []byte(`{"dependencies":{`+strings.Join(deps, ",")+`}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{up, same, down, ranged} {
		installedAt(t, Name(s), "1.0.0")
		if err := os.WriteFile(filepath.Join(Target(s), ".bun-tag"), []byte("me-"+Name(s)+"-abc1234\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	waits := func() []string {
		var w []string
		for _, x := range PendingUpdates().Waiting {
			w = append(w, x.Spec)
		}
		slices.Sort(w)
		return w
	}

	// the hourly look: up and down have new commits, same has none
	if _, err := CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w := waits(); !slices.Equal(w, []string{down, up}) {
		t.Fatalf("waiting %v, want %s and %s", w, down, up)
	}
	u := PendingUpdates()
	for _, s := range []string{up, same, down} {
		if lk := u.Looked[s]; lk.At.IsZero() || !lk.Failed.IsZero() {
			t.Errorf("%s: looked %+v, want an answer's time", s, lk)
		}
	}
	if lk, ok := u.Looked[ranged]; ok {
		t.Errorf("a version range has no commit to look at: %+v", lk)
	}
	answered := u.Looked[down].At

	// down's repository stops answering (500), then GitHub's limit is used
	// up: unknown each time, its update still waiting, when it last
	// answered kept
	for _, c := range []struct {
		name, why string
		answer    func(http.ResponseWriter)
	}{
		{"500", "registry", func(w http.ResponseWriter) { w.WriteHeader(500) }},
		{"limited", "limited", func(w http.ResponseWriter) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", fmt.Sprint(time.Date(2030, 1, 2, 3, 4, 0, 0, time.UTC).Unix()))
			w.WriteHeader(403)
			fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
		}},
	} {
		set("down", c.answer)
		if _, err := CheckUpdates(context.Background()); err != nil {
			t.Fatal(err)
		}
		if w := waits(); !slices.Equal(w, []string{down, up}) {
			t.Fatalf("%s: waiting %v, want %s's update kept", c.name, w, down)
		}
		lk := PendingUpdates().Looked[down]
		if !lk.At.Equal(answered) || lk.Failed.IsZero() || lk.Why != c.why || lk.Error == "" {
			t.Fatalf("%s: looked %+v, want its last answer kept and why it failed", c.name, lk)
		}
		if (c.why == "limited") != (lk.Limited != nil) {
			t.Errorf("%s: limited %+v", c.name, lk.Limited)
		}
		// the plugin's own Check says the same: unknown, never current
		cs := CheckNow(context.Background(), down).Plugins
		if len(cs) != 1 || cs[0].Status != "unknown" || cs[0].Why != c.why {
			t.Fatalf("%s: Check %+v, want unknown (%s)", c.name, cs, c.why)
		}
		if lk := PendingUpdates().Looked[down]; lk.Failed.IsZero() || lk.Why != c.why {
			t.Fatalf("%s: after its Check, looked %+v", c.name, lk)
		}
	}

	// one plugin's Check asks its repository alone, and leaves when every
	// plugin was last checked where it was
	checked := PendingUpdates().Checked
	set("same", commit(newer))
	cs := CheckNow(context.Background(), same).Plugins
	if len(cs) != 1 || cs[0].Spec != same || cs[0].Status != "update" || cs[0].Head == "" {
		t.Fatalf("Check of %s: %+v", same, cs)
	}
	u = PendingUpdates()
	if !u.Checked.Equal(checked) {
		t.Errorf("one plugin's Check moved Checked from %v to %v", checked, u.Checked)
	}
	if !slices.Contains(waits(), same) {
		t.Errorf("waiting %v: %s's update found by its Check doesn't wait", waits(), same)
	}
	if lk := u.Looked[same]; lk.At.IsZero() || !lk.Failed.IsZero() {
		t.Errorf("%s: looked %+v after its Check", same, lk)
	}
	set("same", commit(installed))
	if cs := CheckNow(context.Background(), same).Plugins; len(cs) != 1 || cs[0].Status != "current" {
		t.Fatalf("Check of %s, at its commit: %+v", same, cs)
	}
	// down answers again: the failure is gone
	set("down", commit(installed))
	if cs := CheckNow(context.Background(), down).Plugins; len(cs) != 1 || cs[0].Status != "current" {
		t.Fatalf("Check of %s answering again: %+v", down, cs)
	}
	if lk := PendingUpdates().Looked[down]; lk.At.IsZero() || !lk.Failed.IsZero() || lk.Why != "" {
		t.Errorf("%s: looked %+v once it answered", down, lk)
	}
	// a version range has no commit to compare: "git", not unknown
	if cs := CheckNow(context.Background(), ranged).Plugins; len(cs) != 1 || cs[0].Status != "git" {
		t.Fatalf("Check of %s: %+v, want git", ranged, cs)
	}

	// a plugin taken off the list takes its look with it
	if err := save(List{Plugins: []Entry{{Spec: up}, {Spec: down}, {Spec: ranged}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := PendingUpdates().Looked[same]; ok {
		t.Errorf("%s was taken off and its look kept", same)
	}
}
