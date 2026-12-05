package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/testenv"
)

// fakeCodexRTK is rtk 1.x as its installer is for Codex: rtk init -g
// --codex writes its hook into Codex's hooks.json and touches nothing else
// of Codex's.
const fakeCodexRTK = `#!/bin/sh
case "$1" in
--version) echo "rtk 1.3.0"; exit 0 ;;
gain) exit 1 ;;
esac
d="${CODEX_HOME:-$HOME/.codex}"
[ "$*" = "init -g --codex" ] || { echo "unknown: $*" >&2; exit 2; }
echo '{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"rtk hook codex"}]}]}}' > "$d/hooks.json"
`

// codexUserConfig is a Codex config.toml of the user's own, with roots of
// their own for the sandbox.
const codexUserConfig = `# mine
model = "gpt-5.5"
sandbox_mode = "workspace-write"

[sandbox_workspace_write]
network_access = true
writable_roots = ["/Users/me/data"] # my data

[projects."/Users/me/work"]
trust_level = "trusted"
`

// canonDir is p with its links followed, made first.
func canonDir(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func rootsIn(t *testing.T, cfg string) []string {
	t.Helper()
	roots, err := codexRoots(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return roots
}

func codexRTKSandbox(t *testing.T, osName string) (h, codex string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake rtk is a shell script")
	}
	h = sandbox(t)
	codex = filepath.Join(h, ".codex")
	t.Setenv("CODEX_HOME", codex)
	t.Setenv("XDG_DATA_HOME", "")
	testenv.Program(t, filepath.Join(h, "bin", "rtk"), fakeCodexRTK)
	was := rtkRootOS
	rtkRootOS = osName
	t.Cleanup(func() { rtkRootOS = was })
	return h, codex
}

// zyh6036 on X: with RTK on, Pi's savings counted and Codex's didn't. Codex
// runs rtk in its workspace-write sandbox, where rtk can't write its
// history (~/Library/Application Support/rtk on macOS). Switching RTK on
// for Codex adds that folder to Codex's writable_roots after the user's
// own, and switching it off takes out only that, the file as it was.
func TestRTKCodexSandboxRoot(t *testing.T) {
	h, codex := codexRTKSandbox(t, "darwin")
	cfg := filepath.Join(codex, "config.toml")
	write(t, cfg, codexUserConfig)
	root := filepath.Join(canonDir(t, h), "Library", "Application Support", "rtk")

	if _, err := SetRTK("codex", true); err != nil {
		t.Fatal(err)
	}
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{"/Users/me/data", root}) {
		t.Fatalf("writable_roots = %q, want the user's and %s", got, root)
	}
	if !exists(root) {
		t.Fatal("rtk's folder wasn't made: Codex's Linux sandbox passes over a root that isn't there")
	}
	var c struct {
		Model string `toml:"model"`
		W     struct {
			Net bool `toml:"network_access"`
		} `toml:"sandbox_workspace_write"`
	}
	if err := edit.UnmarshalTOML([]byte(read(t, cfg)), &c); err != nil || c.Model != "gpt-5.5" || !c.W.Net {
		t.Fatalf("the user's config changed: %+v %v\n%s", c, err, read(t, cfg))
	}

	if _, err := SetRTK("codex", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); got != codexUserConfig {
		t.Fatalf("switched off, config.toml is\n%s\nwant it as it was\n%s", got, codexUserConfig)
	}
}

// A Codex with no [sandbox_workspace_write] gets one, and loses it again.
func TestRTKCodexSandboxRootNew(t *testing.T) {
	h, codex := codexRTKSandbox(t, "linux")
	cfg := filepath.Join(codex, "config.toml")
	const conf = "model = \"gpt-5.5\"\n"
	write(t, cfg, conf)
	data := filepath.Join(h, "data")
	t.Setenv("XDG_DATA_HOME", data)

	if _, err := SetRTK("codex", true); err != nil {
		t.Fatal(err)
	}
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{filepath.Join(canonDir(t, data), "rtk")}) {
		t.Fatalf("writable_roots = %q, want $XDG_DATA_HOME/rtk", got)
	}
	if _, err := SetRTK("codex", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); got != conf {
		t.Fatalf("switched off, config.toml is\n%s", got)
	}

	// rtk's own config.toml moving its history moves the root with it
	db := filepath.Join(h, "srv", "rtk", "h.db")
	write(t, filepath.Join(h, ".config", "rtk", "config.toml"), "[tracking]\ndatabase_path = '"+db+"'\n")
	if _, err := SetRTK("codex", true); err != nil {
		t.Fatal(err)
	}
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{filepath.Join(canonDir(t, h), "srv", "rtk")}) {
		t.Fatalf("writable_roots = %q, want database_path's folder", got)
	}
}

// Codex 0.172's macOS sandbox refuses a writable root with a link in its
// path and runs nothing: a home reached through a link (as /var is on a
// Mac, or a home moved to another drive and linked) gets the folder it
// leads to.
func TestRTKCodexSandboxRootLinked(t *testing.T) {
	h, codex := codexRTKSandbox(t, "darwin")
	cfg := filepath.Join(codex, "config.toml")
	write(t, cfg, "")
	drive := filepath.Join(canonDir(t, h), "drive")
	if err := os.MkdirAll(filepath.Join(drive, "Application Support"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(drive, filepath.Join(h, "Library")); err != nil {
		t.Fatal(err)
	}
	if err := giveCodexRTKRoot(nil); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(drive, "Application Support", "rtk")
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{want}) {
		t.Fatalf("writable_roots = %q, want %s, with no link in it", got, want)
	}
	if err := takeCodexRTKRoot(nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); strings.TrimSpace(got) != "" {
		t.Fatalf("switched off, config.toml is\n%s", got)
	}
}

// A root the user had already is neither doubled nor taken out with RTK.
func TestRTKCodexSandboxRootUsers(t *testing.T) {
	h, codex := codexRTKSandbox(t, "darwin")
	cfg := filepath.Join(codex, "config.toml")
	root := filepath.Join(h, "Library", "Application Support", "rtk")
	conf := "[sandbox_workspace_write]\nwritable_roots = [\"" + root + "\"]\n"
	write(t, cfg, conf)

	if _, err := SetRTK("codex", true); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); got != conf {
		t.Fatalf("the user's root was there, yet config.toml is\n%s", got)
	}
	if _, err := SetRTK("codex", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); got != conf {
		t.Fatalf("switched off, the user's own root went:\n%s", got)
	}
}

// A user who switched RTK on for Codex before this gets the root once,
// from KeepLinked's loop; taken out by hand, it stays out.
func TestRTKCodexSandboxRootKept(t *testing.T) {
	h, codex := codexRTKSandbox(t, "darwin")
	cfg := filepath.Join(codex, "config.toml")
	write(t, cfg, codexUserConfig)
	root := filepath.Join(canonDir(t, h), "Library", "Application Support", "rtk")

	keepCodexRTKRoot()
	if got := read(t, cfg); got != codexUserConfig {
		t.Fatalf("no rtk hook, yet config.toml is\n%s", got)
	}
	write(t, filepath.Join(codex, "hooks.json"), `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"rtk hook codex"}]}]}}`)
	keepCodexRTKRoot()
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{"/Users/me/data", root}) {
		t.Fatalf("writable_roots = %q, want the user's and %s", got, root)
	}
	write(t, cfg, codexUserConfig)
	keepCodexRTKRoot()
	if got := read(t, cfg); got != codexUserConfig {
		t.Fatalf("the root the user took out came back:\n%s", got)
	}
	// and switching off leaves the user's own roots alone
	if _, err := SetRTK("codex", false); err != nil {
		t.Fatal(err)
	}
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{"/Users/me/data"}) {
		t.Fatalf("writable_roots = %q", got)
	}
}

// A config.toml magpie can't read is unknown: nothing is written into it,
// and a record that can't be read writes nothing either.
func TestRTKCodexSandboxRootUnread(t *testing.T) {
	_, codex := codexRTKSandbox(t, "darwin")
	cfg := filepath.Join(codex, "config.toml")
	const bad = "model = \"gpt\n[sandbox_workspace_write\n"
	write(t, cfg, bad)
	if err := giveCodexRTKRoot(nil); err == nil {
		t.Fatal("no error for a config.toml that doesn't parse")
	}
	if got := read(t, cfg); got != bad {
		t.Fatalf("an unreadable config.toml was written:\n%s", got)
	}
	write(t, cfg, codexUserConfig)
	write(t, rtkCodexRootsFile(), "{")
	if err := giveCodexRTKRoot(nil); err == nil {
		t.Fatal("no error for a record that doesn't parse")
	}
	if got := read(t, cfg); got != codexUserConfig {
		t.Fatalf("written with the record unknown:\n%s", got)
	}
}

// On Windows, and for a Codex in WSL, nothing is added (see
// rtk_codex_roots.go).
func TestRTKCodexSandboxRootWindows(t *testing.T) {
	h := sandbox(t)
	codex := filepath.Join(h, ".codex")
	t.Setenv("CODEX_HOME", codex)
	was := rtkRootOS
	rtkRootOS = "windows"
	t.Cleanup(func() { rtkRootOS = was })
	cfg := filepath.Join(codex, "config.toml")
	write(t, cfg, codexUserConfig)
	if err := giveCodexRTKRoot(nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); got != codexUserConfig {
		t.Fatalf("config.toml on Windows is\n%s", got)
	}
	if _, err := os.Stat(rtkCodexRootsFile()); err == nil {
		t.Fatal("a record was written for nothing done")
	}
}

// TestRTKCodexRootNeverTheHome: rtk's database_path is the user's to set,
// and one right in the home folder (or at "/") made its folder the home.
// Given to Codex's sandbox, the home was writable to every sandboxed
// command, Codex's own config.toml and hooks.json with it, so a command
// could turn the sandbox off for the next turn. No such root is given,
// and one an older magpie gave is taken back.
func TestRTKCodexRootNeverTheHome(t *testing.T) {
	h, codex := codexRTKSandbox(t, "linux")
	cfg := filepath.Join(codex, "config.toml")
	const conf = "model = \"gpt-5.5\"\n"
	rtkConf := filepath.Join(h, ".config", "rtk", "config.toml")
	for _, db := range []string{filepath.Join(h, "h.db"), "/h.db", filepath.Join(codex, "h.db")} {
		write(t, cfg, conf)
		write(t, rtkConf, "[tracking]\ndatabase_path = '"+db+"'\n")
		if _, err := SetRTK("codex", true); err != nil {
			t.Fatal(err)
		}
		if got := rootsIn(t, cfg); len(got) != 0 {
			t.Fatalf("database_path %s: writable_roots = %q, want none", db, got)
		}
		if _, err := SetRTK("codex", false); err != nil {
			t.Fatal(err)
		}
	}

	// what an older magpie left: the home given, and recorded as given
	home := canonDir(t, h)
	write(t, cfg, conf+"\n[sandbox_workspace_write]\nwritable_roots = [\"/Users/me/data\", \""+home+"\"]\n")
	if err := writeRTKCodexRoots(map[string]rtkCodexRoot{cfg: {Root: home, Added: true}}); err != nil {
		t.Fatal(err)
	}
	keepCodexRTKRoot()
	if got := rootsIn(t, cfg); !slices.Equal(got, []string{"/Users/me/data"}) {
		t.Fatalf("after the loop, writable_roots = %q, want only the user's", got)
	}
	if m, err := readRTKCodexRoots(); err != nil || len(m) != 0 {
		t.Fatalf("record = %v %v, want it gone", m, err)
	}
	if strings.Contains(read(t, cfg), home+"\"") {
		t.Fatalf("config.toml still names the home:\n%s", read(t, cfg))
	}
}
