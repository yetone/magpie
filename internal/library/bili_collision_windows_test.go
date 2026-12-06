package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/proc"
)

// These Windows shims run only cmd's built-ins, in a temporary home, so
// identity and plugin-list checks never start an installed CLI (#6854)
func biliCollisionWindows(t *testing.T) (string, string, string) {
	t.Helper()
	h := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "BUN_INSTALL"} {
		t.Setenv(name, h)
	}
	first := filepath.Join(h, "first", "bili.cmd")
	second := filepath.Join(h, "second", "bili.cmd")
	log := filepath.Join(h, "calls.txt")
	t.Setenv("PATH", filepath.Dir(first)+string(os.PathListSeparator)+filepath.Dir(second))
	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	// Both proc discovery functions stamp the live Windows registry before
	// remapping its folders for tests, so only discover the fixture's PATH
	find, finds := biliFindTool, biliFindTools
	biliFindTool = func(name string) string {
		return proc.ToolIn(name, filepath.SplitList(os.Getenv("PATH")))
	}
	biliFindTools = func(name string) []string {
		var paths []string
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if p := proc.ToolIn(name, []string{dir}); p != "" {
				paths = append(paths, p)
			}
		}
		return paths
	}
	t.Cleanup(func() { biliFindTool, biliFindTools = find, finds })
	return first, second, log
}

func biliWindowsShim(t *testing.T, file, version, log string, fail bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	code := "0"
	if fail {
		code = "2"
	}
	text := "@echo off\r\n" +
		"echo %~1 %~2>>\"" + log + "\"\r\n" +
		"if \"%~1\"==\"--version\" goto version\r\n" +
		"if \"%~1 %~2\"==\"plugin list\" goto plugins\r\n" +
		"exit /b 2\r\n:version\r\necho " + version + "\r\nexit /b " + code + "\r\n" +
		":plugins\r\necho agent     status              version   updates via\r\n" +
		"echo pi        installed ^(0.1.215^)  0.1.215   npm\r\nexit /b 0\r\n"
	if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestBiliCollisionWindowsSkipsForeignCLI(t *testing.T) {
	first, second, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "bili, version 0.6.2", log, false)
	biliWindowsShim(t, second, "0.1.215 ^(4d2382bd5^)", log, false)
	if got := biliPath(); got != second {
		t.Fatalf("biliPath = %q, want billion-context's %q", got, second)
	}
	text, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "plugin list") {
		t.Fatalf("identity discovery ran a plugin command: %s", text)
	}
}

func TestBiliCollisionWindowsRejectsForeignCLI(t *testing.T) {
	first, _, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "bili, version 0.6.2", log, false)
	if got := biliPath(); got != "" {
		t.Fatalf("biliPath = %q, want no billion-context installation", got)
	}
}

func TestBiliCollisionWindowsReadsOwnedPluginList(t *testing.T) {
	first, second, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "bili, version 0.6.2", log, false)
	biliWindowsShim(t, second, "0.1.215 ^(4d2382bd5^)", log, false)
	v := readBili([]*agent.Agent{})
	if v.Path != second || v.Version != "0.1.215" || v.ListErr != "" {
		t.Fatalf("ReadBili = path %q, version %q, list error %q", v.Path, v.Version, v.ListErr)
	}
}

func TestBiliCollisionWindowsRechecksChangedShim(t *testing.T) {
	first, _, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "bili, version 0.6.2", log, false)
	if got := biliPath(); got != "" {
		t.Fatalf("foreign biliPath = %q, want none", got)
	}
	biliWindowsShim(t, first, "0.1.215 ^(4d2382bd5^)", log, false)
	// Give the shim a distinct timestamp even on coarse filesystems
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(first, future, future); err != nil {
		t.Fatal(err)
	}
	if got := biliPath(); got != first {
		t.Fatalf("changed biliPath = %q, want %q", got, first)
	}
}

// A bili whose --version fails is unknown, not another tool's: it is kept
// when no other bili answers as bili's.
func TestBiliCollisionWindowsKeepsFailedVersionAsUnknown(t *testing.T) {
	first, _, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "0.1.215 ^(4d2382bd5^)", log, true)
	if got := biliPath(); got != first {
		t.Fatalf("failed version biliPath = %q, want it kept as %q", got, first)
	}
}

func TestBiliCollisionWindowsRetriesFailedVersion(t *testing.T) {
	first, _, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "0.1.215 ^(4d2382bd5^)", log, false)
	ready := filepath.Join(filepath.Dir(first), "ready")
	text, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	text = []byte(strings.Replace(string(text), ":version\r\n", ":version\r\nif not exist \""+ready+"\" exit /b 2\r\n", 1))
	if err := os.WriteFile(first, text, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := biliPath(); got != first {
		t.Fatalf("failed version biliPath = %q, want it kept as %q", got, first)
	}
	if err := os.WriteFile(ready, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got := biliPath(); got != first {
			t.Fatalf("recovered version biliPath = %q, want %q", got, first)
		}
	}
	text, err = os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(text), "--version"); count != 2 {
		t.Fatalf("--version ran %d times, want twice: the failure asked again, the answer kept", count)
	}
}

func TestBiliCollisionWindowsCachesUnchangedIdentity(t *testing.T) {
	first, _, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "0.1.215 ^(4d2382bd5^)", log, false)
	for range 2 {
		if got := biliPath(); got != first {
			t.Fatalf("biliPath = %q, want %q", got, first)
		}
	}
	text, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(text), "--version"); count != 1 {
		t.Fatalf("unchanged identity ran --version %d times, want once", count)
	}
}

func TestBiliCollisionWindowsRechecksChangedTimestamp(t *testing.T) {
	first, _, log := biliCollisionWindows(t)
	biliWindowsShim(t, first, "0.1.215 ^(4d2382bd5^)", log, false)
	if got := biliPath(); got != first {
		t.Fatalf("initial biliPath = %q, want %q", got, first)
	}
	text, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	text = []byte(strings.Replace(string(text), "0.1.215 ^(4d2382bd5^)", "bili, version 0.6.2  ", 1))
	before, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(text)) != before.Size() {
		t.Fatalf("replacement fixture has size %d, want %d", len(text), before.Size())
	}
	if err := os.WriteFile(first, text, 0o755); err != nil {
		t.Fatal(err)
	}
	future := before.ModTime().Add(time.Minute)
	if err := os.Chtimes(first, future, future); err != nil {
		t.Fatal(err)
	}
	if got := biliPath(); got != "" {
		t.Fatalf("changed version biliPath = %q, want none", got)
	}
}
