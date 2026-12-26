package update

import (
	"os"
	"path/filepath"
	"testing"
)

// The magpie command of an app opened where it was downloaded is kept in the
// folder the app would be installed in, naming the app by its whole path:
// Downloads or the Desktop in PATH would have a git.exe saved there next run
// as git in every terminal.
func TestCommandOfADownloadIsKeptApart(t *testing.T) {
	f := newInstallFixture(t)
	was := comLauncher
	t.Cleanup(func() { comLauncher = was })
	own := filepath.Dir(f.to)
	com := filepath.Join(own, comName)

	comLauncher = nil
	if d := comDir(f.exe); d != "" {
		t.Errorf("a build with no launcher has %q put on PATH", d)
	}
	comLauncher = []byte("MZ launcher")
	if d := comDir(f.exe); d != own {
		t.Fatalf("an app in Downloads has %q put on PATH, want %q", d, own)
	}
	elsewhere := filepath.Join(t.TempDir(), "magpie", "magpie.exe")
	if d := comDir(elsewhere); d != filepath.Dir(elsewhere) {
		t.Errorf("an app in a folder of its own has %q put on PATH", d)
	}

	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	// nothing is there until it is added
	if err := EnsureCompanion(f.exe); err != nil || exists(com) {
		t.Fatalf("a start added the command: %v", err)
	}
	if _, err := writeCom([]byte("MZ older launcher"), own, f.exe); err != nil {
		t.Fatal(err)
	}
	if !comRuns(com, f.exe) || comRuns(com, f.to) || comRuns(com, filepath.Join(f.downloads, "magpie.exe")) {
		t.Fatal("magpie.com not read as running the app in Downloads alone")
	}
	// kept up to date by a start, beside another copy named magpie.exe too
	if err := os.WriteFile(filepath.Join(f.downloads, "magpie.exe"), []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCompanion(f.exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(com); string(b) != string(comText(comLauncher, own, f.exe)) || comTarget(b) != f.exe {
		t.Fatalf("magpie.com not brought up to date: %q", b)
	}
	if exists(filepath.Join(f.downloads, comName)) {
		t.Fatal("a magpie.com was put in Downloads")
	}

	// installed in another folder since: that one's command runs now
	t.Setenv(installedFromEnv, f.exe)
	Settled()
	if exists(com) {
		t.Error("the command of the app installed from it was left")
	}

	// an installed magpie keeps its command
	if err := os.WriteFile(f.to, []byte("MZ installed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if d := comDir(f.exe); d != "" {
		t.Errorf("the installed magpie's folder %q offered to another copy", d)
	}
	if _, err := writeCom(comLauncher, own, f.to); err != nil {
		t.Fatal(err)
	}
	clearBeside(f.exe)
	if !comRuns(com, f.to) {
		t.Error("the installed magpie's command was removed")
	}
}
