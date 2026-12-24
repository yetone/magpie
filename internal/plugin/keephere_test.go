package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// With KeepHere an add never puts a plugin in the place of one here: not
// another repository of its package's name, which is known only once it is
// fetched, not npm's package of that name, and not one that couldn't be
// fetched. Nothing of plugins/ or plugins.json changes.
func TestKeepHere(t *testing.T) {
	github, log := gitSandbox(t)
	// each repository's package is my-oc-plugin
	newGitRepo(t, filepath.Join(github, "owner", "repo.git"))
	newGitRepo(t, filepath.Join(github, "other", "fork.git"))
	const mine, fork = "github:owner/repo", "github:other/fork"
	ctx := ctxMinute(t)
	keep := KeepHere(ctx)
	if e, err := AddExact(keep, mine); err != nil || Name(e.Spec) != "my-oc-plugin" {
		t.Fatalf("none of its package here: %+v, %v; want it added", e, err)
	}
	read := func() string {
		t.Helper()
		var all []string
		for _, p := range []string{listPath(), filepath.Join(Dir(), "package.json"), filepath.Join(Dir(), "node_modules", "my-oc-plugin", ".bun-tag")} {
			b, err := os.ReadFile(p)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			all = append(all, string(b))
		}
		return strings.Join(all, "\n")
	}
	was := read()
	for _, spec := range []string{fork, "my-oc-plugin@2.0.0", "my-oc-plugin"} {
		_, err := AddExact(keep, spec)
		var he *HereError
		if !errors.As(err, &he) || he.Name != "my-oc-plugin" || he.Spec != mine {
			t.Errorf("%s: %v; want it refused for %s", spec, err, mine)
		}
		if now := read(); now != was {
			t.Fatalf("%s changed what is here:\n%s\nwas\n%s", spec, now, was)
		}
	}
	// one that can't be fetched isn't tried in plugins/
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AddExact(keep, "github:nobody/none"); err == nil {
		t.Error("a repository that isn't there was added")
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(l, "fetch: ") {
			t.Errorf("bun ran in plugins/ for one that couldn't be fetched: %s", l)
		}
	}
	if now := read(); now != was {
		t.Fatalf("one that couldn't be fetched changed what is here:\n%s\nwas\n%s", now, was)
	}
	// without it the other repository takes its place, as an add by hand
	// has it
	if _, err := AddExact(ctx, fork); err != nil {
		t.Fatal(err)
	}
	if l := Load().Plugins; len(l) != 1 || !slices.ContainsFunc(l, func(e Entry) bool { return e.Spec == fork }) {
		t.Fatalf("an add by hand left %+v, want %s in place of %s", l, fork, mine)
	}
}
