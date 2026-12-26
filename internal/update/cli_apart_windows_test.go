package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// Add of an app opened in Downloads puts a folder of magpie's own on PATH,
// never Downloads, and the magpie there runs the app.
func TestAddFromDownloadsLeavesItOffPath(t *testing.T) {
	f := newInstallFixture(t)
	wasCom, wasPut, wasExe, wasShells, wasPath := comLauncher, putInPath, cliExe, cliShells, cliShellPath
	t.Cleanup(func() {
		comLauncher, putInPath, cliExe, cliShells, cliShellPath = wasCom, wasPut, wasExe, wasShells, wasPath
	})
	tmp := t.TempDir()
	build := func(out, src string) {
		t.Helper()
		cmd := proc.Command("go", "build", "-o", out, src)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build %s: %v: %s", src, err, strings.Join(strings.Fields(string(b)), " "))
		}
	}
	src := filepath.Join(tmp, "app.go")
	if err := os.WriteFile(src, []byte("package main\n\nimport \"os\"\n\nfunc main() { exe, _ := os.Executable(); os.Stdout.WriteString(exe + \"|\" + os.Args[1]) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Remove(f.exe) // go build writes over no file but a program
	build(f.exe, src)
	launcher := filepath.Join(tmp, "launcher.com")
	build(launcher, "./launcher")
	b, err := os.ReadFile(launcher)
	if err != nil {
		t.Fatal(err)
	}
	comLauncher = b

	var path []string
	putInPath = func(dir string) error { path = append([]string{dir}, path...); return nil }
	cliExe = func() (string, error) { return f.exe, nil }
	cliShells = func() []cliShell { return []cliShell{{Name: "cmd", Default: true}} }
	cliShellPath = func(string) []string { return path }

	v, err := addCLI("")
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Dir(f.to)
	if len(path) != 1 || !samePath(path[0], own) {
		t.Fatalf("PATH was given %q, want %q alone", path, own)
	}
	if com := filepath.Join(own, comName); !v.Ours || !samePath(v.Command, com) {
		t.Fatalf("a terminal's magpie is %q (this app: %v), want %q", v.Command, v.Ours, com)
	}
	if left, _ := filepath.Glob(filepath.Join(f.downloads, "*")); len(left) != 1 {
		t.Errorf("Downloads holds more than the app: %q", left)
	}
	out, err := proc.Command(v.Command, "a b").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, arg, _ := strings.Cut(string(out), "|")
	if !samePath(got, f.exe) || arg != "a b" {
		t.Errorf("magpie ran %q with %q, want %q with %q", got, arg, f.exe, "a b")
	}

	// where an installed magpie is, its command stays
	if err := os.WriteFile(f.to, []byte("MZ installed"), 0o755); err != nil {
		t.Fatal(err)
	}
	path = nil
	if _, err := addCLI(""); err == nil || len(path) != 0 {
		t.Errorf("added over the installed magpie: %v, PATH given %q", err, path)
	}
}
