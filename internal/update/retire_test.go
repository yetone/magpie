//go:build !windows

package update

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/proc"
)

// #4983, #2362: on macOS 13 every update quit magpie for good. Install
// deleted the app magpie was running from, and a process whose program
// file is gone is refused every program it starts: the open of the new
// version (the handover's, which waited 60s for nothing) and the shell
// that relaunches it, which never wrote a line to relaunch.log. The copy
// magpie runs from stays, on the app's volume, where neither the next
// download (Stage clears stageDir) nor anything else removes it, and it
// isn't named like an app (#3965).
func TestInstallKeepsTheAppItRunsFrom(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	app(t, bundle, "old")
	// the file a running magpie is: the same file, moved, is still it
	exe := filepath.Join(bundle, "Contents", "MacOS", "magpie")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, []byte("old magpie"), 0o755)
	running, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(stageDir(apps), stagedName)
	app(t, staged, "new")

	if err := Install(staged, bundle); err != nil {
		t.Fatal(err)
	}
	if version(t, bundle) != "new" {
		t.Fatal("the new app isn't in place")
	}
	// the next update's download starts its folder over
	os.RemoveAll(stageDir(apps))
	kept, _ := filepath.Glob(filepath.Join(retiredDir(bundle), "*", "Contents", "MacOS", "magpie"))
	if len(kept) != 1 {
		t.Fatalf("install deleted the app magpie was running from: kept %q", kept)
	}
	if fi, err := os.Stat(kept[0]); err != nil || !os.SameFile(fi, running) {
		t.Errorf("the program kept isn't the one running (%v)", err)
	}
	if !strings.HasPrefix(kept[0], apps+string(filepath.Separator)) {
		t.Errorf("kept off the app's folder, where a move is a copy and a delete: %s", kept[0])
	}
	noApps(t, retiredDir(bundle))

	// a second update, while the first copy still runs, keeps each apart
	was := runFrom
	runFrom = func(string) bool { return true }
	defer func() { runFrom = was }()
	staged = filepath.Join(stageDir(apps), stagedName)
	app(t, staged, "newer")
	if err := Install(staged, bundle); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(retiredDir(bundle)); len(es) != 2 {
		t.Errorf("after two installs %d copies are kept, want 2", len(es))
	}
}

// leon38998 on Discord, #8280: macOS asked again to let magpie find
// devices on the local network after every update. The magpie finishing
// its requests after an update ran from .magpie-old/<pid>-<random>, a
// path new each time. The copy goes to the first free numbered place
// instead, the same one each update once the copy before is gone.
func TestRetiredCopyKeepsOneName(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	app(t, bundle, "v1")
	was := runFrom
	t.Cleanup(func() { runFrom = was })
	install := func(v string) {
		t.Helper()
		staged := filepath.Join(stageDir(apps), stagedName)
		app(t, staged, v)
		if err := Install(staged, bundle); err != nil {
			t.Fatal(err)
		}
	}
	kept := func() []string {
		es, _ := os.ReadDir(retiredDir(bundle))
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		return names
	}

	install("v2")
	if got := kept(); len(got) != 1 || got[0] != "0" {
		t.Fatalf("the copy replaced is kept as %q, want [0]", got)
	}
	if version(t, filepath.Join(retiredDir(bundle), "0")) != "v1" {
		t.Error("the copy at 0 isn't the one replaced")
	}

	// still run from: the next goes beside it, never over it
	runFrom = func(string) bool { return true }
	install("v3")
	if got := kept(); len(got) != 2 || got[0] != "0" || got[1] != "1" {
		t.Fatalf("with the first still run from, kept %q, want [0 1]", got)
	}
	if version(t, filepath.Join(retiredDir(bundle), "0")) != "v1" {
		t.Error("a copy in use was written over")
	}

	if runtime.GOOS != "darwin" {
		return // the copies are removed on a Mac only (unusedRetired)
	}
	// once nothing runs from them, the next update's copy is at 0 again
	runFrom = func(string) bool { return false }
	install("v4")
	if got := kept(); len(got) != 1 || got[0] != "0" {
		t.Fatalf("after the old copies were done with, kept %q, want [0]", got)
	}
	if version(t, filepath.Join(retiredDir(bundle), "0")) != "v3" {
		t.Error("the copy at 0 isn't the one just replaced")
	}
	if version(t, bundle) != "v4" {
		t.Error("the new app isn't in place")
	}
}

// A failed swap leaves the app where it was, and no folder of old copies.
func TestInstallFailingKeepsTheAppInPlace(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	app(t, bundle, "old")
	if err := Install(filepath.Join(stageDir(apps), stagedName), bundle); err == nil {
		t.Fatal("installed with nothing staged")
	}
	if version(t, bundle) != "old" {
		t.Error("the app wasn't put back")
	}
	if _, err := os.Stat(retiredDir(bundle)); !os.IsNotExist(err) {
		t.Errorf("a folder of old copies is left: %v", err)
	}
}

// helperEnv has this test binary, copied into an app, run as the magpie
// still running the old version (a `magpie web` beside the app).
const (
	helperEnv = "MAGPIE_TEST_RETIRED_RUNNING"
	helperUp  = "running from the old app"
)

func TestRetiredHelper(t *testing.T) {
	if os.Getenv(helperEnv) == "" {
		t.Skip("the process TestRetiredKeptWhileRunFrom runs from the old app")
	}
	fmt.Println(helperUp)
	time.Sleep(time.Minute)
}

// startFrom starts TestRetiredHelper from bundle, as its magpie.
func startFrom(t *testing.T, bundle string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bundle, "Contents", "MacOS", "magpie")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	if b, err := exec.Command("cp", self, exe).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, b)
	}
	web := exec.Command(exe, "-test.run=^TestRetiredHelper$")
	web.Env = append(os.Environ(), helperEnv+"=1")
	said, err := web.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := web.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { web.Process.Kill(); web.Wait() })
	// Start returns before macOS has checked the program, and it kills one
	// whose file is moved meanwhile: nothing then ran from the old app, and
	// it was rightly removed (#8046)
	if line, err := bufio.NewReader(said).ReadString('\n'); strings.TrimSpace(line) != helperUp {
		t.Fatalf("the process to run from the old app said %q: %v", line, err)
	}
	return web
}

// The copy an update replaced is removed once nothing runs from it, and
// not before: a `magpie web` started from the app runs on as the old
// version after the app updated (#4983's reporter runs one under launchd),
// and it starts agents and plugin hosts as long as it lives.
func TestRetiredKeptWhileRunFrom(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lsof, and an app bundle")
	}
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	app(t, bundle, "old")
	web := startFrom(t, bundle)
	staged := filepath.Join(stageDir(apps), stagedName)
	app(t, staged, "new")
	if err := Install(staged, bundle); err != nil {
		t.Fatal(err)
	}

	RemoveRetired(bundle)
	if kept, _ := os.ReadDir(retiredDir(bundle)); len(kept) != 1 {
		t.Fatalf("the app a running magpie runs from was removed (%d kept)", len(kept))
	}
	web.Process.Kill()
	web.Wait()
	RemoveRetired(bundle)
	if _, err := os.Stat(retiredDir(bundle)); !os.IsNotExist(err) {
		t.Errorf("the old copy outlived the last process running it: %v", err)
	}
	if version(t, bundle) != "new" {
		t.Error("cleaning up touched the installed app")
	}
}

// A copy whose use can't be told (lsof failed or timed out) is kept.
func TestRetiredKeptWhenUnknown(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lsof")
	}
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	old := filepath.Join(retiredDir(bundle), "1-x")
	os.MkdirAll(filepath.Join(old, "Contents", "MacOS"), 0o755)
	os.WriteFile(filepath.Join(old, "Contents", "MacOS", "magpie"), []byte("x"), 0o755)
	was := runFrom
	runFrom = func(string) bool { return true }
	defer func() { runFrom = was }()
	RemoveRetired(bundle)
	if _, err := os.Stat(old); err != nil {
		t.Errorf("a copy whose use couldn't be told was removed: %v", err)
	}
}

// An app Install replaced and couldn't move to retiredDir, which is another
// user's here, stays where the new one was staged, and may run on from
// there. The next update leaves it there and is staged in this user's cache,
// beside a download that waits there (#12224).
func TestStageKeepsAnAppStillRunFrom(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ditto and codesign")
	}
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	stubUnregister(t)
	cache := ownCache(t)
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	fakeApp(t, bundle, "1.0")
	theirs := retiredDir(bundle)
	if err := os.MkdirAll(theirs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(theirs, "kept"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(theirs, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(theirs, 0o755) })
	waiting := filepath.Join(cache, "update", "0123456789ab", "magpie.new") // as binaryStage's
	if err := os.MkdirAll(filepath.Dir(waiting), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(waiting, nil, 0o755); err != nil {
		t.Fatal(err)
	}

	startFrom(t, bundle)
	beside := filepath.Join(apps, ".magpie-update")
	for _, u := range []struct{ version, in string }{{"2.0", beside}, {"3.0", filepath.Join(cache, "update-1")}} {
		staged, err := Stage(context.Background(), zippedRelease(t, u.version), bundle)
		if err != nil {
			t.Fatalf("Stage %s: %v", u.version, err)
		}
		if want := filepath.Join(u.in, stagedName); staged != want {
			t.Fatalf("%s is staged at %s, want %s", u.version, staged, want)
		}
		if err := Install(staged, bundle); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(beside, stagedName, "Contents", "MacOS", "magpie")); err != nil {
			t.Fatalf("the program of the running app is gone after %s: %v", u.version, err)
		}
	}
	if _, err := os.Stat(waiting); err != nil {
		t.Errorf("another download in the cache was cleared: %v", err)
	}
}

// An update is unpacked in the first place no app runs from, and every other
// such place is cleared. Not being able to tell keeps the app; with every
// place taken the update still goes on, beside the app (#12224).
func TestStagePlaceIsTheFirstFreeOne(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac's app is left where it was staged")
	}
	defer func(e func() ([]string, error)) { exePaths = e }(exePaths)
	for _, c := range []struct {
		name          string
		left, running []int // places an app was left in, and those one runs from
		unknown       bool
		want          int
		kept          []int
	}{
		{name: "nothing left", want: 0},
		{name: "nothing runs", left: []int{0, 1, 2, 3}, want: 0},
		{name: "one runs", left: []int{0, 1, 2, 3}, running: []int{0}, want: 1, kept: []int{0}},
		{name: "two run", left: []int{0, 1, 2, 3}, running: []int{0, 1}, want: 2, kept: []int{0, 1}},
		{name: "one runs from the cache", left: []int{1, 2}, running: []int{2}, want: 0, kept: []int{2}},
		{name: "can't be told", left: []int{0}, unknown: true, want: 1, kept: []int{0}},
		{name: "all run", left: []int{0, 1, 2, 3}, running: []int{0, 1, 2, 3}, want: 0, kept: []int{1, 2, 3}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cache, apps := ownCache(t), t.TempDir()
			places := []string{filepath.Join(apps, ".magpie-update"), filepath.Join(cache, "update-1"),
				filepath.Join(cache, "update-2"), filepath.Join(cache, "update-3")}
			exe := func(i int) string { return filepath.Join(places[i], stagedName, "Contents", "MacOS", "magpie") }
			for _, i := range c.left {
				if err := os.MkdirAll(filepath.Dir(exe(i)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(exe(i), nil, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			exePaths = func() ([]string, error) {
				if c.unknown {
					return nil, errors.New("refused")
				}
				exes := []string{"/sbin/launchd"}
				for _, i := range c.running {
					exes = append(exes, exe(i))
				}
				return exes, nil
			}
			got, err := freshStageDir(apps)
			if err != nil || got != places[c.want] {
				t.Errorf("staged in %s (%v), want %s", got, err, places[c.want])
			}
			for i := range places {
				_, err := os.Stat(exe(i))
				if kept := err == nil; kept != slices.Contains(c.kept, i) {
					t.Errorf("the app in %s: kept %v, want %v", places[i], kept, !kept)
				}
			}
		})
	}
}

// ownCache gives the test a home of its own, and is its cache folder.
func ownCache(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", "")
	cache, err := appdir.SystemCache()
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

// Another user of the Mac (fast user switching) may run a copy an update
// replaced, and lsof, asked as this user, doesn't say so (#12222). The copy
// theirs runs from is kept, by this user's cleanup and by the
// administrator's script, and the others go; theirs goes once it has quit.
func TestCopyAnotherUserRunsIsKept(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the copies are removed on a Mac only (unusedRetired)")
	}
	defer func(r func(string) bool, e func() ([]string, error)) { runFrom, exePaths = r, e }(runFrom, exePaths)
	defer func(r func(string, ...string) ([]byte, error)) { run = r }(run)
	var script string
	run = func(name string, args ...string) ([]byte, error) {
		script = args[len(args)-1]
		return nil, nil
	}
	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "magpie.app")
	install := func(v string) {
		t.Helper()
		staged := filepath.Join(stageDir(apps), stagedName)
		app(t, staged, v)
		if err := Install(staged, bundle); err != nil {
			t.Fatal(err)
		}
	}
	runFrom = func(string) bool { return true } // every copy stays while they are made
	app(t, bundle, "v1")
	install("v2")
	theirs := startFrom(t, bundle)
	install("v3")
	install("v4")
	copyOf := map[string]string{} // version: its copy
	es, _ := os.ReadDir(retiredDir(bundle))
	for _, e := range es {
		p := filepath.Join(retiredDir(bundle), e.Name())
		copyOf[version(t, p)] = p
	}
	if len(copyOf) != 3 {
		t.Fatalf("after three updates the copies are %v, want v1 to v3", copyOf)
	}
	runFrom = func(string) bool { return false } // what lsof says of another user's

	goes := func(name string, want ...string) {
		t.Helper()
		if err := InstallAsAdmin(filepath.Join(t.TempDir(), "update", stagedName), bundle); err != nil {
			t.Fatal(err)
		}
		for v, p := range copyOf {
			if got := strings.Contains(script, appleString(shellQuote(p))); got != slices.Contains(want, v) {
				t.Errorf("%s: the administrator's script removes %s's copy: %v", name, v, got)
			}
		}
	}
	exePaths = func() ([]string, error) { return nil, errors.New("refused") }
	goes("it can't be told")
	RemoveRetired(bundle)
	if es, _ := os.ReadDir(retiredDir(bundle)); len(es) != 3 {
		t.Errorf("when it can't be told, %d of 3 copies are left", len(es))
	}

	exePaths = proc.ExePaths
	goes("theirs runs v2", "v1", "v3")
	RemoveRetired(bundle)
	if es, _ := os.ReadDir(retiredDir(bundle)); len(es) != 1 || version(t, copyOf["v2"]) != "v2" {
		t.Errorf("while theirs runs v2, %d copies are left, want v2's alone", len(es))
	}
	theirs.Process.Kill()
	theirs.Wait()
	RemoveRetired(bundle)
	if _, err := os.Stat(retiredDir(bundle)); !os.IsNotExist(err) {
		t.Errorf("once theirs has quit, the copies are left: %v", err)
	}
}

// diesFirst is a shell that is ended before it runs a line of its script,
// as macOS 13 ends every process a magpie whose app was deleted starts.
func diesFirst(t *testing.T) {
	t.Helper()
	sh := filepath.Join(t.TempDir(), "sh")
	if err := os.WriteFile(sh, []byte("#!/bin/sh\nkill -9 $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := shellPath
	shellPath = sh
	t.Cleanup(func() { shellPath = was })
}

// #4983: the handover's open and the relaunch's shell were started, and
// ended before they ran; Start said nil, so magpie waited for a new
// version no one opened and then quit with nothing to bring it back. A
// shell that never ran is an error, which the restart turns into staying
// up and saying so.
func TestRelaunchShellThatNeverRanIsAnError(t *testing.T) {
	diesFirst(t)
	bundle := filepath.Join(t.TempDir(), "magpie.app")
	start := time.Now()
	if err := Relaunch(bundle, false, false); err == nil {
		t.Error("Relaunch said its shell started, though it never ran")
	}
	if err := OpenBeside(bundle, false, false); err == nil {
		t.Error("OpenBeside said its shell started, though it never ran")
	}
	// the end of the shell is seen as it happens, not after shellReady
	if d := time.Since(start); d > shellReady {
		t.Errorf("took %s to see the shells gone", d)
	}
}

// A shell that runs says so at once, and goes on with its script.
func TestStartShellRuns(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	if err := startShell("echo ran > '" + marker + "'"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(marker); string(b) == "ran\n" {
			return
		}
	}
	t.Fatal("the script never ran")
}
