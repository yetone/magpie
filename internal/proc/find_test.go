package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A tool off PATH is found in the folders it is installed in, by its
// Windows name too (#839: ~/.local/bin/claude.exe was looked for as
// ~/.local/bin/claude, so Windows' Claude sign-in said none was installed).
func TestToolIn(t *testing.T) {
	d := t.TempDir()
	empty, bin, npm := filepath.Join(d, "empty"), filepath.Join(d, "bin"), filepath.Join(d, "npm")
	for _, x := range []string{empty, bin, npm} {
		os.MkdirAll(x, 0o755)
	}
	os.WriteFile(filepath.Join(bin, "claude.exe"), nil, 0o755)
	os.WriteFile(filepath.Join(npm, "codex.cmd"), nil, 0o755)
	os.MkdirAll(filepath.Join(npm, "claude"), 0o755) // a folder isn't the tool
	if got := toolIn("claude", "windows", []string{"", empty, npm, bin}); got != filepath.Join(bin, "claude.exe") {
		t.Errorf("windows claude: %q", got)
	}
	if got := toolIn("codex", "windows", []string{bin, npm}); got != filepath.Join(npm, "codex.cmd") {
		t.Errorf("windows codex: %q", got)
	}
	if got := toolIn("claude", "darwin", []string{bin, npm}); got != "" {
		t.Errorf("darwin: %q", got)
	}
	os.WriteFile(filepath.Join(bin, "claude"), nil, 0o755)
	if got := toolIn("claude", "linux", []string{empty, bin}); got != filepath.Join(bin, "claude") {
		t.Errorf("linux: %q", got)
	}
}

// Windows follows PATHEXT when a command has several shims. A PowerShell shim
// may therefore be the command FindTool returns, and proc.Command starts
// that same path through the .cmd beside it, as a terminal runs it (#9190).
func TestFindToolWithPowerShellShimFirst(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows PATHEXT")
	}
	d := t.TempDir()
	ps := filepath.Join(d, "claude.ps1")
	cmd := filepath.Join(d, "claude.cmd")
	if err := os.WriteFile(ps, []byte(`Write-Output 'powershell shim'`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cmd, []byte("@echo cmd shim\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d)
	t.Setenv("PATHEXT", ".PS1;.CMD")
	Forget()
	t.Cleanup(Forget)

	for _, got := range []string{mustLook(t, "claude"), FindTool("claude")} {
		if !strings.EqualFold(got, ps) {
			t.Errorf("found %q, want %q", got, ps)
		}
	}
	if got := FindTools("claude"); !slices.EqualFunc(got, []string{ps}, strings.EqualFold) {
		t.Fatalf("FindTools = %q, want %q", got, ps)
	}
	if out, err := Command(FindTool("claude")).Output(); err != nil || strings.TrimSpace(string(out)) != "cmd shim" {
		t.Fatalf("run selected shim: %v %q", err, out)
	}
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := Look(name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A test that empties PATH means a machine without the tool: the folders
// of the machine's own, which the host's Homebrew fills, lie under the
// test's home, and a tool put there is still found (#1525: the host's
// /opt/homebrew/bin/claude was found in tests of a machine without one).
func TestSystemDirsLieInTheTestsHome(t *testing.T) {
	if sandboxVar != testenv.Marker {
		t.Fatalf("sandboxVar %q isn't testenv.Marker %q", sandboxVar, testenv.Marker)
	}
	home := os.Getenv(testenv.Marker)
	t.Setenv("PATH", t.TempDir())
	for _, n := range []string{"claude", "codex", "gemini", "npm", "node", "opencode", "kiro-cli", "devin", "cursor-agent"} {
		if p := FindTool(n); p != "" {
			t.Errorf("with an empty PATH, FindTool(%q) = %q", n, p)
		}
	}
	brew := SystemDirs("/opt/homebrew/bin")[0]
	if rel, err := filepath.Rel(home, brew); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("SystemDirs(/opt/homebrew/bin) = %q, outside the test home %q", brew, home)
	}
	if err := os.MkdirAll(brew, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Join(home, "system")) })
	want := filepath.Join(brew, "claude")
	os.WriteFile(want, nil, 0o755)
	if runtime.GOOS != "windows" {
		if got := FindTool("claude"); got != want {
			t.Errorf("Homebrew's claude in the test's home: FindTool = %q, want %q", got, want)
		}
	}

	t.Setenv(sandboxVar, "") // outside a test: the machine's own folders
	if got := SystemDirs("/opt/homebrew/bin", "", "/usr/local/bin"); !slices.Equal(got, []string{"/opt/homebrew/bin", "", "/usr/local/bin"}) {
		t.Errorf("SystemDirs outside a test = %q", got)
	}
}

// What npm leaves of a package's shims when an install stops partway on
// Windows is its sh shim alone, which Windows can't run: a folder holding
// only that is given as the program it names, when that is a Windows one
// still there, and passed over otherwise (CLJY on Discord: %APPDATA%\npm
// had the 308-byte claude and no claude.cmd, and magpie ran the sh file).
// The shims are cmd-shim 7's own bytes, made on the Windows box.
func TestToolInNPMShShimAlone(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	d := t.TempDir()
	npm, later := filepath.Join(d, "npm"), filepath.Join(d, "later")
	os.MkdirAll(later, 0o755)
	exe := filepath.Join(npm, "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(filepath.Join(npm, "claude"), read("npm-sh-shim-claude"), 0o644)
	os.WriteFile(filepath.Join(npm, "codex"), read("npm-sh-shim-codex"), 0o644)
	os.WriteFile(filepath.Join(npm, "gemini"), []byte("#!/bin/sh\nexec gemini \"$@\"\n"), 0o644)

	// the package's program is gone too: the shim is no tool
	if got := toolIn("claude", "windows", []string{npm}); got != "" {
		t.Errorf("shim of a missing program: %q", got)
	}
	os.WriteFile(exe, []byte("MZ"), 0o755)
	if got := toolIn("claude", "windows", []string{npm, later}); got != exe {
		t.Errorf("claude: %q, want %q", got, exe)
	}
	// a shim that runs node, or anything but npm's, is passed over, for a
	// runnable one in a later folder
	if got := toolIn("codex", "windows", []string{npm}); got != "" {
		t.Errorf("codex's node shim: %q", got)
	}
	if got := toolIn("gemini", "windows", []string{npm}); got != "" {
		t.Errorf("a script that isn't npm's: %q", got)
	}
	os.WriteFile(filepath.Join(later, "codex.exe"), []byte("MZ"), 0o755)
	if got := toolIn("codex", "windows", []string{npm, later}); got != filepath.Join(later, "codex.exe") {
		t.Errorf("codex in a later folder: %q", got)
	}
	// a shim naming a program outside its folder is not followed
	os.WriteFile(filepath.Join(npm, "evil"), []byte("exec \"$basedir/../../x.exe\"   \"$@\"\n"), 0o644)
	if got := toolIn("evil", "windows", []string{npm}); got != "" {
		t.Errorf("a shim leaving its folder: %q", got)
	}
	// elsewhere the sh shim is the tool, as before
	if got := toolIn("claude", "linux", []string{npm}); got != filepath.Join(npm, "claude") {
		t.Errorf("linux: %q", got)
	}
}

// Every claude on the machine is found, first on PATH first, one program
// linked from two folders once, and FindTool's is the first of them: an
// old npm install first on PATH and a newer one after it (zi_xiang5806
// on X) are both there to choose from.
func TestFindTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix names")
	}
	d := t.TempDir()
	a, b, c := filepath.Join(d, "a"), filepath.Join(d, "b"), filepath.Join(d, "c")
	for _, x := range []string{a, b, c} {
		os.MkdirAll(x, 0o755)
	}
	os.WriteFile(filepath.Join(a, "claude"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(b, "claude"), []byte("#!/bin/sh\n"), 0o644) // not a program
	os.WriteFile(filepath.Join(c, "claude"), []byte("#!/bin/sh\n# c\n"), 0o755)
	os.Symlink(filepath.Join(a, "claude"), filepath.Join(b, "link"))
	os.Symlink(filepath.Join(a, "claude"), filepath.Join(c, "claude-a"))
	t.Setenv("PATH", strings.Join([]string{a, b, c}, string(os.PathListSeparator)))
	Forget()
	t.Cleanup(Forget)
	want := []string{filepath.Join(a, "claude"), filepath.Join(c, "claude")}
	if got := FindTools("claude"); !slices.Equal(got, want) {
		t.Errorf("FindTools = %q, want %q", got, want)
	}
	if got := FindTool("claude"); got != want[0] {
		t.Errorf("FindTool = %q, want %q", got, want[0])
	}
	// a link in a later folder to the first is the same program
	os.Remove(filepath.Join(c, "claude"))
	os.Symlink(filepath.Join(a, "claude"), filepath.Join(c, "claude"))
	Forget()
	if got := FindTools("claude"); !slices.Equal(got, want[:1]) {
		t.Errorf("a link to the same program: FindTools = %q", got)
	}
	if got := FindTools("nope"); got != nil {
		t.Errorf("FindTools(nope) = %q", got)
	}
}
