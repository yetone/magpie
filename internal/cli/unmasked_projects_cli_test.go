package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// `magpie settings unmasked-projects` (#10565): what it lists, takes and
// refuses, each refusal with the list kept as it was.
func TestUnmaskedProjectsCommand(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	site, app := filepath.Join(h, "site"), filepath.Join(h, "app")
	for _, d := range []string{site, app} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		t.Helper()
		return stdoutOf(t, func() error { return settingsCmd(append([]string{"unmasked-projects"}, args...)) })
	}
	listed := func(want ...string) {
		t.Helper()
		if got := settings.Load().UnmaskedProjects; !slices.Equal(got, want) {
			t.Fatalf("the list is %q, want %q", got, want)
		}
	}
	rows := func(args ...string) (out []projectRow) {
		t.Helper()
		s, err := run(args...)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
			t.Fatalf("%v gave no JSON list: %v %q", args, err, s)
		}
		return out
	}
	if out, err := run(); err != nil || !strings.Contains(out, "no project is sent unmasked") {
		t.Fatalf("with nothing listed: %q %v", out, err)
	}
	if got := rows("--json"); len(got) != 0 {
		t.Fatalf("with nothing listed: %v", got)
	}
	// ~ is the home folder, and a folder not named whole is where the
	// command runs
	if out, err := run("add", "~/site"); err != nil || !strings.Contains(out, "as written") {
		t.Fatalf("add: %q %v", out, err)
	}
	listed(site)
	if out, err := run("add", site); err != nil || !strings.Contains(out, "already") {
		t.Fatalf("add again: %q %v", out, err)
	}
	listed(site)
	t.Chdir(h)
	if _, err := run("add", "app"); err != nil {
		t.Fatal(err)
	}
	got := settings.Load().UnmaskedProjects
	if len(got) != 2 || got[0] != site || filepath.Base(got[1]) != "app" || !filepath.IsAbs(got[1]) {
		t.Fatalf("a relative folder made the list %q", got)
	}
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	if all := rows("list", "--json"); len(all) != 2 || all[0] != (projectRow{Dir: site}) || !all[1].Missing {
		t.Fatalf("listed as %+v", all)
	}
	if out, err := run("list"); err != nil || !strings.Contains(out, "not on this computer now") {
		t.Fatalf("list: %q %v", out, err)
	}
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"add"}, "usage"},
		{[]string{"add", site, app}, "usage"},
		{[]string{"wipe"}, "usage"},
		{[]string{"add", " "}, "name a folder"},
		{[]string{"add", "--gone"}, "unknown flag"},
		{[]string{"add", "~"}, "home folder"},
		{[]string{"add", "gone"}, "no folder"},
		{[]string{"remove", "gone"}, "isn't in the list"},
	} {
		if out, err := run(c.args...); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%q: %q %v, want it refused with %q", c.args, out, err, c.says)
		}
		listed(got...)
	}
	// the one gone from the disk is taken off by the path it was listed by
	if _, err := run("remove", got[1]); err != nil {
		t.Fatal(err)
	}
	listed(site)
	if left := rows("rm", "~/site", "--json"); len(left) != 0 {
		t.Fatalf("after the last was taken off: %v", left)
	}
	listed()
}

// Asked for help, the command says how it is used; magpie settings --help
// names it.
func TestUnmaskedProjectsHelp(t *testing.T) {
	args := []string{"settings", "unmasked-projects", "add", "--help"}
	if !helpAsked(args) || !strings.Contains(helpFor(args), "magpie settings unmasked-projects") {
		t.Fatalf("magpie %s says %q", strings.Join(args, " "), helpFor(args))
	}
}
