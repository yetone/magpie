package plugin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Each plugin's own automatic updates switch (@ApocalypseYun on X): the
// hourly look updates a third-party plugin the user switched on and
// leaves a community one they switched off where it is, waiting for them
// with its Update button; with no choice made, magpie's default (the
// community's npm packages update by themselves, anyone else's wait). One
// pinned to a version stays there whatever the file says, and a git one
// is fetched again from its repository only when switched on.
func TestCheckUpdatesFollowsTheUsersChoice(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	const (
		ours      = "@magpie-community/opencode-zed-auth"  // default: updates
		oursHeld  = "@magpie-community/opencode-kiro-auth" // switched off: waits
		theirs    = "opencode-gemini-auth"                 // default: waits
		theirsOn  = "opencode-other-auth"                  // switched on: updates
		pinnedOn  = "@magpie-community/opencode-grok-auth" // pinned: waits, whatever it says
		gitOn     = "github:me/git-on"
		gitWaits  = "github:me/git-waits"
		gitOnName = "opencode-git-on"
		gitWName  = "opencode-git-waits"
	)
	if err := save(List{Plugins: []Entry{
		{Spec: ours + "@latest"},
		{Spec: oursHeld + "@latest", AutoUpdate: AutoUpdateOff},
		{Spec: theirs + "@latest"},
		{Spec: theirsOn + "@latest", AutoUpdate: AutoUpdateOn},
		{Spec: pinnedOn + "@0.1.2", AutoUpdate: AutoUpdateOn},
		{Spec: gitOn, AutoUpdate: AutoUpdateOn},
		{Spec: gitWaits},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{ours, oursHeld, theirs, theirsOn, pinnedOn} {
		installedAt(t, p, "0.1.2")
	}
	// the git ones as bun installs them: named by plugins/package.json,
	// their commit beside them
	pj := `{"name":"magpie-plugins","private":true,"dependencies":{"` + gitOnName + `":"` + gitOn + `","` + gitWName + `":"` + gitWaits + `"}}`
	if err := os.WriteFile(filepath.Join(Dir(), "package.json"), []byte(pj), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{gitOnName, gitWName} {
		installedAt(t, n, "1.0.0")
		if err := os.WriteFile(filepath.Join(Dir(), "node_modules", n, ".bun-tag"), []byte("me-"+n+"-aaaaaaa"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	latest := map[string]string{ours: "0.1.4", oursHeld: "0.1.4", theirs: "1.0.0", theirsOn: "1.0.0", pinnedOn: "0.1.4"}
	var installed, fetched []string
	was, wasInstall, wasHead, wasReinstall := latestOf, installNewest, gitHeadOf, reinstallGit
	t.Cleanup(func() { latestOf, installNewest, gitHeadOf, reinstallGit = was, wasInstall, wasHead, wasReinstall })
	latestOf = func(context.Context, []string) map[string]NPM { return versionsOnly(latest) }
	installNewest = func(_ context.Context, pkg, _ string) error {
		installed = append(installed, pkg)
		installedAt(t, pkg, latest[pkg])
		return nil
	}
	gitHeadOf = func(context.Context, string) (string, error) { return "bbbbbbb000", nil }
	reinstallGit = func(_ context.Context, spec string) error {
		fetched = append(fetched, spec)
		return nil
	}

	u, err := CheckUpdates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(installed)
	if want := []string{ours, theirsOn}; !slices.Equal(installed, want) {
		t.Fatalf("installed %v, want %v", installed, want)
	}
	if !slices.Equal(fetched, []string{gitOn}) {
		t.Fatalf("fetched again %v, want only %s", fetched, gitOn)
	}
	var made []string
	for _, x := range u.Updated {
		made = append(made, x.Package)
	}
	slices.Sort(made)
	if want := []string{theirsOn, ours, gitOnName}; !slices.Equal(made, slices.Sorted(slices.Values(want))) {
		t.Fatalf("Updated %v, want %v", made, want)
	}
	var waiting []string
	for _, w := range PendingUpdates().Waiting {
		waiting = append(waiting, w.Package)
	}
	slices.Sort(waiting)
	if want := slices.Sorted(slices.Values([]string{oursHeld, theirs, pinnedOn, gitWName})); !slices.Equal(waiting, want) {
		t.Fatalf("Waiting %v, want %v", waiting, want)
	}

	// the reader's Check for updates says the same of each
	for _, tc := range []struct {
		spec string
		auto bool
	}{{ours + "@latest", true}, {oursHeld + "@latest", false}, {theirs + "@latest", false}, {theirsOn + "@latest", true}, {pinnedOn + "@0.1.2", false}, {gitOn, true}, {gitWaits, false}} {
		i := slices.IndexFunc(Load().Plugins, func(e Entry) bool { return e.Spec == tc.spec })
		if got := AutoUpdates(Load().Plugins[i]); got != tc.auto {
			t.Errorf("AutoUpdates(%s) = %v, want %v", tc.spec, got, tc.auto)
		}
	}
}

// The user's choice is kept: through Load, turning the plugin off and on,
// and an install of it again (Update, Upgrade and the mover's min all go
// through add). "" gives it back to magpie's default; a value magpie
// doesn't know, a folder and a pinned plugin take none.
func TestAutoUpdateChoiceKept(t *testing.T) {
	offSandbox(t)
	writeList(t, `{"plugins":[{"spec":"`+pkg+`@latest"},{"spec":"opencode-pinned-auth@1.0.0"},{"spec":"/Users/me/plugins/mine"}]}`)
	writeInstalled(t, "1.2.3")
	entry := func() Entry {
		t.Helper()
		l, err := LoadNow()
		if err != nil {
			t.Fatal(err)
		}
		return l.Plugins[slices.IndexFunc(l.Plugins, func(e Entry) bool { return Name(e.Spec) == pkg })]
	}
	if !AutoUpdates(entry()) {
		t.Fatal("a community plugin with no choice made doesn't update by itself")
	}
	if err := SetAutoUpdate(pkg, AutoUpdateOff); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.AutoUpdate != AutoUpdateOff || AutoUpdates(e) {
		t.Fatalf("after switching it off: %+v", e)
	}
	if err := SetOff(pkg, true); err != nil {
		t.Fatal(err)
	}
	if err := SetOff(pkg, false); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.AutoUpdate != AutoUpdateOff {
		t.Fatalf("turned off and on, the choice went: %+v", e)
	}
	// installed again at a version (what the mover's min does with it
	// off): the choice, and the spec unpinned, stay
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := InstallVersion(ctx, pkg, "1.2.4"); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.AutoUpdate != AutoUpdateOff || e.Spec != pkg+"@latest" {
		t.Fatalf("installed again: %+v, want %s@latest, still off", e, pkg)
	}
	if err := SetAutoUpdate(pkg, ""); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.AutoUpdate != "" || !AutoUpdates(e) {
		t.Fatalf("back to the default: %+v", e)
	}
	for _, tc := range []struct{ name, value, says string }{
		{pkg, "sometimes", "not \"sometimes\""},
		{"opencode-pinned-auth", AutoUpdateOn, "pinned"},
		{"/Users/me/plugins/mine", AutoUpdateOn, "folder"},
		{"opencode-nothing-auth", AutoUpdateOn, "no plugin"},
	} {
		if err := SetAutoUpdate(tc.name, tc.value); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("SetAutoUpdate(%s, %s) = %v, want it refused (%s)", tc.name, tc.value, err, tc.says)
		}
	}
}

// A plugin turned off keeps what its switch says (jjiabdhhdhjiann on X:
// 不能启用自动更新): AutoUpdateWanted is the user's choice, else magpie's
// default, off or on, while AutoUpdates, what the hourly look acts on, is
// false for every turned-off one. The switch drew AutoUpdates, so on a
// turned-off plugin a click on "on" came back off, every time.
func TestAutoUpdateWantedWhileTurnedOff(t *testing.T) {
	const ours, theirs = "@magpie-community/opencode-zed-auth@latest", "opencode-gemini-auth@latest"
	for _, tc := range []struct {
		e            Entry
		wanted, auto bool
	}{
		{Entry{Spec: ours}, true, true},
		{Entry{Spec: ours, Off: true}, true, false},
		{Entry{Spec: ours, Off: true, AutoUpdate: AutoUpdateOff}, false, false},
		{Entry{Spec: theirs}, false, false},
		{Entry{Spec: theirs, Off: true}, false, false},
		{Entry{Spec: theirs, Off: true, AutoUpdate: AutoUpdateOn}, true, false},
		{Entry{Spec: theirs, AutoUpdate: AutoUpdateOn}, true, true},
		{Entry{Spec: "github:me/repo", Off: true, AutoUpdate: AutoUpdateOn}, true, false},
		{Entry{Spec: "github:me/repo", AutoUpdate: AutoUpdateOn}, true, true},
		{Entry{Spec: "github:me/repo"}, false, false},
		// no switch: pinned, or a folder
		{Entry{Spec: "opencode-gemini-auth@1.0.0", AutoUpdate: AutoUpdateOn}, false, false},
		{Entry{Spec: "/Users/me/plugins/mine", AutoUpdate: AutoUpdateOn}, false, false},
	} {
		if got := AutoUpdateWanted(tc.e); got != tc.wanted {
			t.Errorf("AutoUpdateWanted(%+v) = %v, want %v", tc.e, got, tc.wanted)
		}
		if got := AutoUpdates(tc.e); got != tc.auto {
			t.Errorf("AutoUpdates(%+v) = %v, want %v", tc.e, got, tc.auto)
		}
	}
}
