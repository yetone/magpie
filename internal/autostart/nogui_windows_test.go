package autostart

import (
	"debug/pe"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// sandboxRun has the tests' own Run key (keepToTheSandbox), with nothing
// in it, and takes it away after: the real registry, never the user's
// real Run key.
func sandboxRun(t *testing.T) {
	t.Helper()
	if runKey != testRoot+`\Run` || approvedKey != testRoot+`\StartupApproved\Run` {
		t.Fatalf("the test would write %s", runKey)
	}
	wipe := func() {
		for _, k := range []string{approvedKey, testRoot + `\StartupApproved`, runKey, testRoot} {
			if err := registry.DeleteKey(registry.CURRENT_USER, k); err != nil && !errors.Is(err, registry.ErrNotExist) {
				t.Errorf("removing %s: %v", k, err)
			}
		}
	}
	wipe()
	t.Cleanup(wipe)
	was, wasGUI, wasInstalled := executable, guiBuild, installedApp
	t.Cleanup(func() { executable, guiBuild, installedApp = was, wasGUI, wasInstalled })
	installedApp = func() string { return "" }
}

// runValue is the magpie Run value as Windows reads it, "" when none.
func runValue(t *testing.T) string {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func setRunValue(t *testing.T, v string) {
	t.Helper()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetStringValue(name, v); err != nil {
		t.Fatal(err)
	}
}

// running has the test run as the program at path.
func running(path string) { executable = func() (string, error) { return path, nil } }

// `magpie autostart on` from magpie-cli.exe wrote a Run value starting
// `magpie-cli.exe tray`, which exits at once: magpie never came back after
// a reboot (#5308). Whichever build turns it on, the value opens the app,
// quoted for a folder with spaces, and off takes it away.
func TestAnyBuildNamesTheAppInTheRunKey(t *testing.T) {
	sandboxRun(t)
	dir := filepath.Join(t.TempDir(), "My Programs", "magpie")
	app, cli := filepath.Join(dir, "magpie.exe"), filepath.Join(dir, "magpie-cli.exe")
	fakePE(t, app, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	fakePE(t, cli, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	want := `"` + app + `" tray`

	for _, c := range []struct {
		from string
		gui  bool
	}{{cli, false}, {app, true}} {
		running(c.from)
		guiBuild = c.gui
		if err := Set(true); err != nil {
			t.Fatalf("on from %s: %v", filepath.Base(c.from), err)
		}
		if got := runValue(t); got != want {
			t.Fatalf("on from %s, the Run value is %q; want %q", filepath.Base(c.from), got, want)
		}
		if Enabled() != On {
			t.Fatalf("on from %s reads %s", filepath.Base(c.from), Enabled())
		}
		if err := Set(false); err != nil {
			t.Fatal(err)
		}
		if got := runValue(t); got != "" || Enabled() != Off {
			t.Fatalf("off from %s left %q", filepath.Base(c.from), got)
		}
	}

	// magpie-cli.exe kept in a folder of its own names the app installed
	elsewhere := filepath.Join(t.TempDir(), "tools", "magpie-cli.exe")
	fakePE(t, elsewhere, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	running(elsewhere)
	guiBuild = false
	installedApp = func() string { return app }
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	if got := runValue(t); got != want {
		t.Fatalf("on from %s, the Run value is %q; want %q", elsewhere, got, want)
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}

	// with no app to name (a magpie.exe that is a terminal build renamed
	// isn't one), it says so and writes nothing
	renamed := filepath.Join(t.TempDir(), "magpie.exe")
	fakePE(t, renamed, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	installedApp = func() string { return renamed }
	if err := Set(true); !errors.Is(err, ErrNoApp) {
		t.Fatalf("on with no app: %v; want ErrNoApp", err)
	}
	if got := runValue(t); got != "" {
		t.Fatalf("on with no app wrote %q", got)
	}
}

// The app opening repairs a Run value an older magpie-cli.exe wrote, kept
// switched off in Task Manager if it was; any other value is left.
func TestRefreshRepairsATerminalBuildsRunValue(t *testing.T) {
	sandboxRun(t)
	dir := filepath.Join(t.TempDir(), "My Programs", "magpie")
	app, cli := filepath.Join(dir, "magpie.exe"), filepath.Join(dir, "magpie-cli.exe")
	fakePE(t, app, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	fakePE(t, cli, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	otherApp := filepath.Join(t.TempDir(), "magpie.exe")
	fakePE(t, otherApp, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	// a real console program's bytes: the test's own
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// unquoted, as one written by hand would be: a folder with no spaces
	plain := filepath.Join(t.TempDir(), "magpie-cli.exe")
	fakePE(t, plain, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	running(app)
	guiBuild = true

	for _, c := range []struct{ was, want string }{
		{`"` + cli + `" tray`, `"` + app + `" tray`},
		{`"` + own + `" tray`, `"` + app + `" tray`},
		{plain + ` tray --x`, `"` + app + `" tray --x`},
		// another copy of the app, a program not there, a bare name: left
		{`"` + otherApp + `" tray`, `"` + otherApp + `" tray`},
		{`"` + filepath.Join(dir, "gone.exe") + `" tray`, `"` + filepath.Join(dir, "gone.exe") + `" tray`},
		{`magpie-cli.exe tray`, `magpie-cli.exe tray`},
		{`"` + app + `" tray`, `"` + app + `" tray`},
	} {
		setRunValue(t, c.was)
		if err := Refresh(); err != nil {
			t.Fatalf("Refresh over %q: %v", c.was, err)
		}
		if got := runValue(t); got != c.want {
			t.Errorf("Refresh over %q left %q; want %q", c.was, got, c.want)
		}
	}

	// switched off in Task Manager: repaired, and still off
	setRunValue(t, `"`+cli+`" tray`)
	a, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetBinaryValue(name, []byte{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	if got := runValue(t); got != `"`+app+`" tray` {
		t.Fatalf("Refresh over a switched-off value left %q", got)
	}
	if Enabled() != Off {
		t.Fatal("Refresh switched back on what Task Manager switched off")
	}

	// none there: none written; a build with no GUI repairs nothing
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if err := Refresh(); err != nil || runValue(t) != "" {
		t.Fatalf("Refresh wrote a Run value where there was none: %v", err)
	}
	guiBuild = false
	setRunValue(t, `"`+cli+`" tray`)
	if err := Refresh(); err != nil || runValue(t) != `"`+cli+`" tray` {
		t.Fatalf("a build with no GUI repointed the Run value: %v", err)
	}
}
