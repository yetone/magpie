package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// A Mac restart by itself with no window up opens the app as a login launch
// does, its menu bar icon only (#2096); one with the window opens it. Both
// ask for a new instance (-n), so LaunchServices launches the bundle rather
// than send a reopen to the magpie that has just exited (Linka's -600).
//
// Only a restart the user asked for, with its window coming back, brings
// magpie to the front. One magpie made by itself (quiet), or one with only
// the menu bar icon to come back, opens in the background (-g): without
// it, Settings' AutoRestart took the focus from the app the user was
// typing in (xyxyxy_15591 on Discord).
//
// One with the window says gui, never opening magpie bare: a bare open
// is the Finder's, which Show window when magpie opens Off answers with
// the menu bar icon alone (Alex on Discord), and the window a restart
// brings back would stay away.
func TestRelaunchOpen(t *testing.T) {
	const app = "/Applications/magpie.app"
	for _, c := range []struct {
		window, quiet bool
		want          string
	}{
		{true, false, `open -n '/Applications/magpie.app' --args gui`},
		{true, true, `open -n -g '/Applications/magpie.app' --args gui`},
		{false, false, `open -n -g '/Applications/magpie.app' --args tray`},
		{false, true, `open -n -g '/Applications/magpie.app' --args tray`},
	} {
		if got := relaunchOpen(app, c.window, c.quiet); got != c.want {
			t.Errorf("relaunch, window %v quiet %v: %s, want %s", c.window, c.quiet, got, c.want)
		}
		// a restart that hands the gateway over opens the new version
		// while this one runs: a new instance (-n), which LaunchServices
		// would otherwise send to the one running, as quiet as Relaunch's
		if got := openBeside(app, c.window, c.quiet); got != c.want {
			t.Errorf("beside, window %v quiet %v: %s, want %s", c.window, c.quiet, got, c.want)
		}
	}
}

// The open runs in /bin/sh, which expands $ and backticks inside double
// quotes: an app kept in a folder with one in its name was never opened
// again after an update, and what the name held was run.
func TestRelaunchOpenTakesThePathAsWritten(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /bin/sh")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "open"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{
		"/Volumes/a$HOME b/magpie.app",
		"/Volumes/$(echo ran)/magpie.app",
		"/Volumes/`echo ran`/magpie.app",
		"/Volumes/it's \"here\" \\ 工具/magpie.app",
	} {
		for _, line := range []string{relaunchOpen(app, true, false), openBeside(app, false, true)} {
			cmd := exec.Command("/bin/sh", "-c", line)
			cmd.Env = []string{"PATH=" + dir, "HOME=/home/someone"}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", line, err, out)
			}
			if !slices.Contains(strings.Split(string(out), "\n"), app) {
				t.Errorf("%s opened\n%s\nwant %s", line, out, app)
			}
		}
	}
}

// The new version a handover starts isn't told to wait for this one to
// exit (it would wait while this one waits for it), and gets the args
// RelaunchBinary gives.
func TestStartBesideWaitsForNothing(t *testing.T) {
	t.Setenv("MAGPIE_REPLACES", "")
	var gotArgs, gotEnv []string
	stubLaunch(t, func(exe string, args, env []string) (<-chan struct{}, func(), error) {
		gotArgs, gotEnv = args, env
		return nil, nil, nil
	})
	if err := StartBeside("/opt/magpie", true, "routing"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotArgs, " ") != "gui routing" {
		t.Errorf("args %q", gotArgs)
	}
	for _, e := range gotEnv {
		if strings.HasPrefix(e, "MAGPIE_REPLACES=") && e != "MAGPIE_REPLACES=" {
			t.Errorf("told to wait: %s", e)
		}
	}
}
