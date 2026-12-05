package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Check of a plugin whose git spec names its commit says it is pinned,
// not up to date and not at its repository's newest commit, and asks the
// repository nothing. One installed off its pin is offered the pin again,
// waiting as the hourly look has it wait: from the commit installed to
// the pin (#9032).
func TestCheckNowGitCommitPin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")

	const (
		held  = "github:me/held#abc1234def5678abc1234def5678abc1234def56"
		drift = "github:me/drift#def5678abc1234def5678abc1234def5678abc12"
	)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a pinned plugin's repository was asked: %s", r.URL.Path)
		fmt.Fprint(w, `[{"sha":"0000000000000000000000000000000000000000"}]`)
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

	// both as bun installs them, each at abc1234
	if err := save(List{Plugins: []Entry{{Spec: held}, {Spec: drift}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	deps := []string{}
	for _, s := range []string{held, drift} {
		n := "opencode-" + strings.TrimPrefix(strings.SplitN(s, "#", 2)[0], "github:me/")
		deps = append(deps, fmt.Sprintf("%q:%q", n, s))
	}
	if err := os.WriteFile(filepath.Join(Dir(), "package.json"), []byte(`{"dependencies":{`+strings.Join(deps, ",")+`}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{held, drift} {
		installedAt(t, Name(s), "1.0.0")
		if err := os.WriteFile(filepath.Join(Target(s), ".bun-tag"), []byte("me-"+Name(s)+"-abc1234\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	by := map[string]VersionCheck{}
	for _, c := range CheckNow(context.Background()).Plugins {
		by[c.Spec] = c
	}
	if c := by[held]; c.Status != "pinned" || c.Pin != GitPin(held) || c.Head != "" {
		t.Errorf("Check of a plugin at its pin: %+v, want pinned to %s with no head", c, GitPin(held))
	}
	if c := by[drift]; c.Status != "update" || c.Pin != GitPin(drift) || c.Head != "" {
		t.Errorf("Check of a plugin off its pin: %+v, want an update to %s with no head", c, GitPin(drift))
	}
	checked := PendingUpdates().Waiting
	if len(checked) != 1 || checked[0].Spec != drift || !checked[0].Git || checked[0].Version != "abc1234" || checked[0].Latest != "def5678" {
		t.Errorf("after a Check, waiting %+v, want %s from abc1234 to its pin def5678", checked, drift)
	}

	// the hourly look leaves the same one waiting, the same way
	if _, err := CheckUpdates(context.Background()); err != nil {
		t.Fatal(err)
	}
	hourly := PendingUpdates().Waiting
	if len(hourly) != 1 || hourly[0] != checked[0] {
		t.Errorf("after the hourly look, waiting %+v, want %+v", hourly, checked)
	}
	if h := GitHeads(context.Background()); len(h) != 0 {
		t.Errorf("GitHeads named a pin as a repository's head: %v", h)
	}
}
