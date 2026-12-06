package autostart

import (
	"errors"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// macHome is a home of the test's own, with Applications folders the
// test's too, and how it runs (the program, a GUI build or not) put back
// after.
func macHome(t *testing.T) (home, sysApps string) {
	t.Helper()
	// Resolved: /var is a link to /private/var, and self() follows links.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sysApps = filepath.Join(home, "system", "Applications")
	was, wasGUI, wasDirs := executable, guiBuild, appDirs
	t.Cleanup(func() { executable, guiBuild, appDirs = was, wasGUI, wasDirs })
	appDirs = func() []string { return []string{sysApps, filepath.Join(home, "Applications")} }
	return home, sysApps
}

// launchProgram is the program the launch agent starts.
func launchProgram(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(record())
	if err != nil {
		t.Fatal(err)
	}
	m := program.FindSubmatch(b)
	if m == nil {
		t.Fatalf("no program in:\n%s", b)
	}
	if out, err := exec.Command("plutil", "-lint", record()).CombinedOutput(); err != nil {
		t.Fatalf("not a valid plist: %s", out)
	}
	return html.UnescapeString(string(m[1]))
}

// `magpie autostart on` from magpie-cli-darwin names magpie.app's program,
// /Applications' before ~/Applications'; with no app, it says so and
// writes nothing (#5308).
func TestTerminalBuildNamesTheMacApp(t *testing.T) {
	home, sysApps := macHome(t)
	cli := filepath.Join(home, ".local", "bin", "magpie")
	writeFile(t, cli, machO(libSys))
	executable = func() (string, error) { return cli, nil }
	guiBuild = false

	if err := Set(true); !errors.Is(err, ErrNoApp) {
		t.Fatalf("on with no app: %v; want ErrNoApp", err)
	}
	if _, err := os.Stat(record()); !os.IsNotExist(err) {
		t.Fatal("on with no app wrote a launch agent")
	}

	own := filepath.Join(home, "Applications", "magpie.app", "Contents", "MacOS", "magpie")
	writeFile(t, own, machO(libSys, webKit))
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	if got := launchProgram(t); got != own {
		t.Fatalf("the launch agent starts %s; want %s", got, own)
	}
	sys := filepath.Join(sysApps, "magpie.app", "Contents", "MacOS", "magpie")
	writeFile(t, sys, machO(libSys, webKit))
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	if got := launchProgram(t); got != sys {
		t.Fatalf("the launch agent starts %s; want %s", got, sys)
	}
	if err := Set(false); err != nil || Enabled() != Off {
		t.Fatalf("still on after off: %v", err)
	}
}

// The app opening names itself in a launch agent an older magpie-cli-darwin
// wrote, which exits at login; one naming any other program stays.
func TestRefreshRepairsATerminalBuildsLaunchAgent(t *testing.T) {
	home, sysApps := macHome(t)
	app := filepath.Join(sysApps, "magpie.app", "Contents", "MacOS", "magpie")
	writeFile(t, app, machO(libSys, webKit))
	cli := filepath.Join(home, ".local", "bin", "magpie")
	writeFile(t, cli, machO(libSys))
	other := filepath.Join(home, "Applications", "magpie.app", "Contents", "MacOS", "magpie")
	writeFile(t, other, machO(libSys, webKit))
	wrapper := filepath.Join(home, ".nix-profile", "bin", "magpie")
	writeFile(t, wrapper, []byte("#!/bin/sh\nexec /nix/store/x/bin/.magpie-wrapped \"$@\"\n"))
	gone := filepath.Join(home, "gone", "magpie")

	for _, c := range []struct{ was, want string }{
		{cli, app},
		{other, other},
		{wrapper, wrapper},
		{gone, gone},
		{app, app},
	} {
		writeFile(t, record(), plist(c.was))
		guiBuild = true
		executable = func() (string, error) { return app, nil }
		if err := Refresh(); err != nil {
			t.Fatal(err)
		}
		if got := launchProgram(t); got != c.want {
			t.Errorf("Refresh over a launch agent for %s: it starts %s; want %s", c.was, got, c.want)
		}
	}

	// the terminal build itself repairs nothing
	writeFile(t, record(), plist(cli))
	guiBuild = false
	executable = func() (string, error) { return cli, nil }
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if got := launchProgram(t); got != cli {
		t.Fatalf("a build with no GUI repointed the launch agent to %s", got)
	}
}
