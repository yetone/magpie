package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// kimiTUI is tui.toml as Kimi Code 2.10 writes it at its first start
// (renderTuiConfig of DEFAULT_TUI_CONFIG), its [status_line] a comment.
const kimiTUI = `# ~/.kimi-code/tui.toml
# Client preferences for kimi-code.
# Agent/runtime settings stay in ~/.kimi-code/config.toml.

theme = "auto" # "auto" | "dark" | "light" | custom theme name
# tui_mode = "fullscreen" # "fullscreen" | "regular"
copy_on_select = true # fullscreen only: false copies only when you press Ctrl-C
# wheel_scroll_lines = "auto" # fullscreen only: "auto" or lines per wheel event (e.g. 1, 2, 3, 5, 10)
render_latex = true # false keeps LaTeX math in assistant messages as raw source
disable_paste_burst = false # true disables non-bracketed paste-burst fallback
cache_expiry_hint = true # false disables the "cache expired" dialog on resume / idle submit
auto_session_title = true # false stops the TUI from auto-generating a session title after the first turn
# follow_up_behavior = "queue" # "queue" | "steer"

[editor]
command = "" # Empty uses $VISUAL / $EDITOR

[notifications]
enabled = true # true | false
notification_condition = "unfocused" # "unfocused" | "always"

[upgrade]
auto_install = true # true | false

# [markdown]
# Draw mermaid code blocks as diagrams in the terminal; "off" keeps highlighted source.
# mermaid = "final" # "final" | "off"

# [transcript]
# Fullscreen transcript display preferences.
# tool_call_density = "balanced" # "compact" | "balanced" | "detailed"
# thinking = "grouped" # "grouped" | "ungrouped"

# [status_line]
# Pick and order the built-in footer slots: mode, goal, model, tasks, environment, cwd, git, tips
# items = ["mode","goal","model","tasks","environment","cwd","git","tips"]
# Or render your own: a command whose first stdout line replaces footer line 1.
# It receives a JSON snapshot (model, cwd, git, usage, mode) on stdin.
# command = "~/.kimi-code/statusline.sh"
`

// kimiCodeHome is a home with the new Kimi Code's ~/.kimi-code, its
// tui.toml holding tui ("" for none); the path is tui.toml's.
func kimiCodeHome(t *testing.T, tui string) (home, path string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("KIMI_CODE_HOME", "")
	t.Setenv("KIMI_SHARE_DIR", "")
	dir := filepath.Join(home, ".kimi-code")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "tui.toml")
	if tui != "" {
		if err := os.WriteFile(path, []byte(tui), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home, path
}

// kimiStatusCommandIn is tui.toml's [status_line] command, as Kimi Code
// reads it (a TOML parser, not magpie's).
func kimiStatusCommandIn(t *testing.T, path string) string {
	t.Helper()
	var doc struct {
		StatusLine struct {
			Command string   `toml:"command"`
			Items   []string `toml:"items"`
		} `toml:"status_line"`
		Theme string `toml:"theme"`
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("tui.toml isn't TOML Kimi can read: %v\n%s", err, b)
	}
	return doc.StatusLine.Command
}

// makaba on Discord: Kimi Code on magpie shows no quota in /usage, which
// reads one only for Kimi Code's own sign-in. The switch on Kimi Code's
// row writes tui.toml's [status_line] command to run this magpie's
// statusline, and off gives the file back byte for byte.
func TestKimiStatusLineSwitch(t *testing.T) {
	home, path := kimiCodeHome(t, kimiTUI)
	exe := "/Applications/Magpie.app/Contents/MacOS/magpie"
	claudeStatusAt(t, exe)
	want := kimiStatusCommand(exe, runtime.GOOS)
	a := kimi(home)
	f := a.Field("statusline")
	if f == nil {
		t.Fatal("Kimi Code has no statusline field")
	}
	if f.Get() != "" {
		t.Fatalf("off before: %q", f.Get())
	}
	if opts := f.Options(nil); len(opts) != 1 || opts[0].Value != "on" || !strings.Contains(opts[0].Note, "Kimi Code") {
		t.Fatalf("options with no status line: %+v", opts)
	}
	if err := f.Set("on"); err != nil {
		t.Fatal(err)
	}
	if got := kimiStatusCommandIn(t, path); got != want {
		t.Fatalf("on: command %q, want %q\n%s", got, want, readFile(path))
	}
	if f.Get() != "on" {
		t.Fatalf("Get after on: %q", f.Get())
	}
	if err := f.Set("on"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(path); got != kimiTUI {
		t.Fatalf("off didn't give tui.toml back:\n%s", got)
	}
	if err := f.Set("maybe"); err == nil {
		t.Fatal("a value neither on nor off was taken")
	}
	// no tui.toml yet (Kimi Code not started since it was installed): on
	// writes one Kimi reads
	home, path = kimiCodeHome(t, "")
	if err := kimi(home).Field("statusline").Set("on"); err != nil {
		t.Fatal(err)
	}
	if got := kimiStatusCommandIn(t, path); got != want {
		t.Fatalf("on with no tui.toml: command %q, want %q\n%s", got, want, readFile(path))
	}
}

// A command of the user's own is never written over or taken out; their
// items (Kimi's own slots, no command) stay beside magpie's command.
func TestKimiStatusLineLeavesTheUsers(t *testing.T) {
	theirs := "theme = \"dark\"\n\n[status_line]\ncommand = \"~/.kimi-code/statusline.sh\"\n"
	home, path := kimiCodeHome(t, theirs)
	claudeStatusAt(t, "/usr/local/bin/magpie")
	a := kimi(home)
	f := a.Field("statusline")
	if f.Get() != "" {
		t.Fatalf("the user's command read as magpie's: %q", f.Get())
	}
	if o := f.Options(nil); len(o) != 0 {
		t.Fatalf("offered over the user's own command: %+v", o)
	}
	if err := f.Set("on"); err == nil {
		t.Fatal("on over the user's own command")
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if err := a.Unwire(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(path); got != theirs {
		t.Fatalf("the user's tui.toml changed:\n%s", got)
	}

	items := "[status_line]\nitems = [\"mode\", \"model\"]\n"
	home, path = kimiCodeHome(t, items)
	f = kimi(home).Field("statusline")
	if err := f.Set("on"); err != nil {
		t.Fatal(err)
	}
	if got := kimiStatusCommandIn(t, path); got != kimiStatusCommand("/usr/local/bin/magpie", runtime.GOOS) || !strings.Contains(readFile(path), `items = ["mode", "model"]`) {
		t.Fatalf("on beside the user's items:\n%s", readFile(path))
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(path); got != items {
		t.Fatalf("off beside the user's items:\n%s", got)
	}
}

// Disconnect takes magpie's command out with the rest of magpie.
func TestKimiStatusLineGoesOnDisconnect(t *testing.T) {
	home, path := kimiCodeHome(t, "[status_line]\ncommand = \"magpie statusline\"\n")
	a := kimi(home)
	if a.Field("statusline").Get() != "on" {
		t.Fatal("a hand-written `magpie statusline` isn't read as magpie's")
	}
	if err := a.Unwire(); err != nil {
		t.Fatal(err)
	}
	if got := kimiStatusCommandIn(t, path); got != "" {
		t.Fatalf("magpie's command left after Disconnect:\n%s", readFile(path))
	}
}

// tui.toml that can't be read, or whose status_line isn't a table, is
// unknown: on writes nothing over it. The field refuses on cur()'s error,
// and edit.SetTOMLKey parses before it writes and refuses it as well, so
// this holds the outcome; taking out either check alone leaves it green.
func TestKimiStatusLineUnreadable(t *testing.T) {
	for _, broken := range []string{
		"theme = \"auto\n[status_line\n",
		"[[status_line]]\ncommand = \"x\"\n",
	} {
		home, path := kimiCodeHome(t, broken)
		if err := kimi(home).Field("statusline").Set("on"); err == nil {
			t.Fatalf("on over a tui.toml that can't be read:\n%s", broken)
		}
		if got := readFile(path); got != broken {
			t.Fatalf("written over:\n%s", got)
		}
	}
}

// The old kimi-cli (~/.kimi alone) has no tui.toml: no switch.
func TestKimiLegacyNoStatusLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("KIMI_CODE_HOME", "")
	t.Setenv("KIMI_SHARE_DIR", "")
	os.MkdirAll(filepath.Join(home, ".kimi"), 0o755)
	if f := kimi(home).Field("statusline"); f != nil {
		t.Fatalf("kimi-cli offered a status line: %+v", f)
	}
}

// Kimi Code runs the command through sh -c, and through cmd.exe /d /s /c
// "<command>" on Windows: a path with a space is one word in each, and
// what magpie wrote reads as magpie's.
func TestKimiStatusCommand(t *testing.T) {
	for _, c := range []struct{ exe, goos, want string }{
		{"/Applications/Magpie.app/Contents/MacOS/magpie", "darwin", "/Applications/Magpie.app/Contents/MacOS/magpie statusline"},
		{"/home/me/Jo's Apps/Magpie-x86_64.AppImage", "linux", `'/home/me/Jo'\''s Apps/Magpie-x86_64.AppImage' statusline`},
		{`C:\Users\Me Too\AppData\Local\Programs\magpie\magpie.exe`, "windows", `"C:/Users/Me Too/AppData/Local/Programs/magpie/magpie.exe" statusline`},
		{`C:\Users\me\magpie.exe`, "windows", `"C:/Users/me/magpie.exe" statusline`},
	} {
		got := kimiStatusCommand(c.exe, c.goos)
		if got != c.want {
			t.Errorf("kimiStatusCommand(%q, %s) = %q, want %q", c.exe, c.goos, got, c.want)
		}
		if !claudeStatusOurs(got) {
			t.Errorf("%q, written by magpie, isn't read as magpie's", got)
		}
	}
}

// A WSL distro's Kimi Code isn't offered magpie's status line, and on is
// refused there.
func TestWSLKimiNoStatusLine(t *testing.T) {
	syncHome(t)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "home", "me", ".kimi-code"), 0o755)
	d := distro{Name: "Ubuntu", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.kimi-code": true}, Gateway: "172.20.0.1"}
	a := wslAgent(wslKindOf("kimi"), d)
	f := a.Field("statusline")
	if f == nil {
		t.Fatal("distro: no statusline field")
	}
	if o := f.Options(nil); len(o) != 0 {
		t.Errorf("distro offers %v", o)
	}
	if err := f.Set("on"); err == nil {
		t.Error("on taken in a distro")
	}
	if _, err := os.Stat(filepath.Join(root, "home", "me", ".kimi-code", "tui.toml")); !os.IsNotExist(err) {
		t.Errorf("the distro's tui.toml was written: %v", err)
	}
}
