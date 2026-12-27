package update

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/testenv"
)

// drive is a folder every account of the computer may change what is made
// in, as the top of another drive is.
func drive(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "drive")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.AsOnADrive(t, d)
	return d
}

func notOthers(t *testing.T, ps ...string) {
	t.Helper()
	for _, p := range ps {
		if testenv.OthersMayChange(t, p) {
			t.Errorf("every account may change %s", p)
		}
	}
}

// Installed in a folder on another drive, the program is the user's alone
// to change, or another account's could take its place and run as them.
func TestProgramInstalledOnAnotherDrive(t *testing.T) {
	f := newInstallFixture(t)
	dir := filepath.Join(drive(t), "magpie")
	to := filepath.Join(dir, "magpie.exe")
	f.ask(t, dir)
	if err := installFresh(f.exe, to); err != nil {
		t.Fatal(err)
	}
	notOthers(t, dir, to)

	// and the terminal's command, made there later
	com, err := writeCom([]byte("MZ launcher"), filepath.Dir(to), to)
	if err != nil {
		t.Fatal(err)
	}
	notOthers(t, com)
}

// An update waits beside the program for the next restart, for days
// maybe: only the user may change it. A folder for it that another account
// put there isn't used.
func TestProgramUpdateOnAnotherDrive(t *testing.T) {
	was := stageCache
	t.Cleanup(func() { stageCache = was })
	stageCache = func() (string, error) { return "", errors.New("no cache") }
	exe := filepath.Join(drive(t), "magpie.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage := func() {
		t.Helper()
		p, err := binaryStage(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("MZ new"), 0o755); err != nil {
			t.Fatal(err)
		}
		notOthers(t, filepath.Dir(p), p)
		if !appdir.TrustBeside(exe, filepath.Dir(p)) {
			t.Errorf("%s is another account's", filepath.Dir(p))
		}
	}
	stage()
	d := filepath.Join(filepath.Dir(exe), besideStage)
	if err := os.RemoveAll(d); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.GiveToGuest(t, d)
	stage()
}

// The magpie.com a terminal runs is never one another account wrote, even
// with magpie's own bytes in it: it is that account's to change after.
func TestProgramComFromAnotherAccount(t *testing.T) {
	exe := filepath.Join(drive(t), "magpie.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	launcher := []byte("MZ launcher")
	com, err := writeCom(launcher, filepath.Dir(exe), exe)
	if err != nil {
		t.Fatal(err)
	}
	testenv.GiveToGuest(t, com)
	if appdir.TrustBeside(exe, com) {
		t.Fatal("the guest's magpie.com is trusted")
	}
	if _, err := writeCom(launcher, filepath.Dir(exe), exe); err != nil {
		t.Fatal(err)
	}
	if !appdir.TrustBeside(exe, com) {
		t.Error("another account's magpie.com was left in place")
	}
	notOthers(t, com)
}

// No installing in a folder of another account's, which can put anything
// there after.
func TestProgramNotInstalledInAnotherAccountsFolder(t *testing.T) {
	f := newInstallFixture(t)
	theirs := filepath.Join(drive(t), "theirs")
	if err := os.Mkdir(theirs, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(theirs, "magpie")
	if err := Installable(dir); err != nil {
		t.Fatal(err)
	}
	testenv.GiveToGuest(t, theirs)
	if err := Installable(dir); !errors.Is(err, appdir.ErrOthersFolder) {
		t.Errorf("the check says %v", err)
	}
	if err := installFresh(f.exe, filepath.Join(dir, "magpie.exe")); !errors.Is(err, appdir.ErrOthersFolder) {
		t.Errorf("installing says %v", err)
	}
	if exists(dir) {
		t.Error("the folder was made")
	}
}

// A portable magpie on another drive writes scripts beside itself a
// terminal runs as the user: magpie.cmd, and claude-magpie.cmd. Only the
// user may change them. One another account wrote, magpie's own text in it
// or not, is that account's to change after, and is written anew.
func TestProgramScriptsOnAnotherDrive(t *testing.T) {
	exe := filepath.Join(drive(t), "magpie-windows-amd64.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(filepath.Dir(exe), LauncherFile("windows", "claude-magpie"))
	text := launcherText("windows", exe, "claude", "run")
	for _, c := range []struct {
		p     string
		write func() error
	}{
		{filepath.Join(filepath.Dir(exe), shimName), func() error { _, err := writeShim(exe); return err }},
		{launcher, func() error { return writeLauncher(exe, launcher, text) }},
	} {
		t.Run(filepath.Base(c.p), func(t *testing.T) {
			if err := c.write(); err != nil {
				t.Fatal(err)
			}
			notOthers(t, c.p)
			testenv.GiveToGuest(t, c.p)
			if appdir.TrustBeside(exe, c.p) {
				t.Fatal("the guest's script is trusted")
			}
			if err := c.write(); err != nil {
				t.Fatal(err)
			}
			if !appdir.TrustBeside(exe, c.p) {
				t.Error("another account's script was left in place")
			}
			notOthers(t, c.p)
		})
	}
}

// What an older magpie left beside itself, open to every account, is
// closed at the next start: each script it makes.
func TestProgramScriptsClosedAtTheNextStart(t *testing.T) {
	dir := filepath.Join(drive(t), "Tools")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"magpie.exe", comName, shimName}
	for name := range Launchers {
		names = append(names, LauncherFile("windows", name))
	}
	if len(names) < 4 {
		t.Fatal("no launcher is known")
	}
	var ps []string
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		if !testenv.OthersMayChange(t, p) {
			t.Fatalf("%s isn't open to begin with", p)
		}
		ps = append(ps, p)
	}
	keepProgram(ps[0], "")
	notOthers(t, ps...)
}

// The command of an app in a folder every account of the computer may put
// programs in goes to a folder of magpie's own, as one in Downloads does:
// on PATH, a git.exe another account put beside it would run as the user.
// A folder that lets everyone read only is put on PATH as it is.
func TestProgramCommandNotFromASharedFolder(t *testing.T) {
	f := newInstallFixture(t)
	was := comLauncher
	t.Cleanup(func() { comLauncher = was })
	comLauncher = []byte("MZ launcher")

	shared := drive(t)
	exe := filepath.Join(shared, "magpie.exe")
	if got, want := comDir(exe), filepath.Dir(f.to); !samePath(got, want) {
		t.Errorf("the command of an app in a shared folder goes to %q, want %q", got, want)
	}
	own := filepath.Join(shared, "magpie")
	if err := appdir.MkdirProgram(own); err != nil {
		t.Fatal(err)
	}
	if got := comDir(filepath.Join(own, "magpie.exe")); !samePath(got, own) {
		t.Errorf("the command of an app in a folder closed to others goes to %q, want %q", got, own)
	}
	if mine := t.TempDir(); !samePath(comDir(filepath.Join(mine, "magpie.exe")), mine) {
		t.Errorf("the command of an app in the user's own folder goes to %q", comDir(filepath.Join(mine, "magpie.exe")))
	}

	// where that can't be, for a magpie installed there, Add says why
	if err := os.MkdirAll(filepath.Dir(f.to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.to, []byte("MZ installed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := comDir(exe); got != "" {
		t.Errorf("beside an installed magpie the command goes to %q", got)
	}
	wasPut, wasExe, wasShells, wasPath := putInPath, cliExe, cliShells, cliShellPath
	t.Cleanup(func() { putInPath, cliExe, cliShells, cliShellPath = wasPut, wasExe, wasShells, wasPath })
	var path []string
	putInPath = func(dir string) error { path = append(path, dir); return nil }
	cliExe = func() (string, error) { return exe, nil }
	cliShells = func() []cliShell { return []cliShell{{Name: "cmd", Default: true}} }
	cliShellPath = func(string) []string { return slices.Clone(path) }
	if _, err := addCLI(""); err == nil || !strings.Contains(err.Error(), "every account on this computer") || len(path) != 0 {
		t.Errorf("Add says %v, PATH was given %q", err, path)
	}
}
