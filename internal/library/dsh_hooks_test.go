package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// fakeDshPlugins stands in for `dsh plugin add`: it lays the two packages
// down in the profile as pnpm would, at the version asked for, and counts
// the runs. The CLI, "dsh" at version ver, refuses the desktop profile as
// the npm CLI does; no DeepSeek Harness Desktop is installed.
func fakeDshPlugins(t *testing.T, ver string, fail error) *[][]string {
	t.Helper()
	var runs [][]string
	was, wasRun, wasApp := dshTool, dshPluginRun, dshDesktopTool
	dshTool = func(*agent.Agent) (string, string) { return ver, "dsh" }
	dshDesktopTool = func() (string, string) { return "", "" }
	dshPluginRun = func(bin, dir, cwd string, args ...string) (string, error) {
		runs = append(runs, append([]string{cwd}, args...))
		if fail != nil {
			return "", fail
		}
		if bin == "dsh" && strings.Contains(strings.Join(args, " "), "--profile desktop ") {
			return "", errors.New(`dsh plugin --profile desktop add: error: profile "desktop" is managed exclusively by the Electron application`)
		}
		at := ver
		for _, a := range args {
			if v, ok := strings.CutPrefix(a, dshHooksPkg+"@"); ok {
				at = v
			}
		}
		for _, pkg := range []string{dshHooksPkg, dshHooksProtocol} {
			b, _ := json.Marshal(map[string]string{"name": pkg, "version": at})
			write(t, filepath.Join(cwd, "node_modules", filepath.FromSlash(pkg), "package.json"), string(b))
		}
		return "", nil
	}
	t.Cleanup(func() {
		dshTool, dshPluginRun, dshDesktopTool = was, wasRun, wasApp
		dshInstallMu.Lock()
		clear(dshInstallFailed)
		dshInstallMu.Unlock()
	})
	return &runs
}

// A hook given to DeepSeek Harness lands in magpie's Claude-shaped hooks
// file under dsh's own tool names, the plugin that runs it is installed in
// every profile at dsh's version, and each profile's patch list gets one
// marked row naming the file. The user's rows stay; taking the last hook
// away takes the row away and leaves the user's rows.
func TestHooksDsh(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	other := filepath.Join(h, ".dsh/profiles/other/cordis.patch.yml")
	write(t, web, "- id: some-plugin\n  disabled: false\n")
	write(t, other, "[]\n")
	runs := fakeDshPlugins(t, "0.2.2-rc.5", nil)

	ok(t)(SaveHook("", Hook{Name: "guard", Event: "before-tool", Matcher: "shell", Command: "check.sh", Timeout: 5, Agents: []string{"dsh"}}))
	ok(t)(SaveHook("", Hook{Name: "fmt", Event: "after-tool", Matcher: "edit", Command: "prettier --write .", Agents: []string{"dsh"}}))

	file := filepath.Join(h, ".dsh", "magpie-hooks.json")
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type, Command string
				Timeout       int
			}
		}
	}
	if err := json.Unmarshal([]byte(read(t, file)), &doc); err != nil {
		t.Fatalf("%v\n%s", err, read(t, file))
	}
	if g := doc.Hooks["PreToolUse"]; len(g) != 1 || g[0].Matcher != "bash|pwsh" || g[0].Hooks[0].Command != "check.sh" || g[0].Hooks[0].Timeout != 5 {
		t.Errorf("PreToolUse: %+v", doc.Hooks["PreToolUse"])
	}
	if g := doc.Hooks["PostToolUse"]; len(g) != 1 || g[0].Matcher != "write|edit|str_replace_editor" {
		t.Errorf("PostToolUse: %+v", doc.Hooks["PostToolUse"])
	}
	if len(*runs) != 2 {
		t.Errorf("the plugin was installed %d times, want once a profile: %v", len(*runs), *runs)
	}
	row := "- insert: # magpie\n    - id: magpie-hooks\n      name: \"@deepseek-ai/dsh-hooks-claude-code\"\n      config:\n        configPath: " + dshScalar(file) + "\n"
	for _, p := range []string{web, other} {
		if s := read(t, p); strings.Count(s, "id: magpie-hooks\n") != 1 || !strings.Contains(s, row) {
			t.Errorf("%s:\n%s", p, s)
		}
	}
	if s := read(t, web); !strings.HasPrefix(s, "- id: some-plugin\n  disabled: false\n") {
		t.Errorf("the user's row moved:\n%s", s)
	}

	// DeepSeek Desktop moves the comment below the insert key when it
	// saves the profile. The next sync keeps that equivalent layout.
	normalized := strings.Replace(read(t, web), "- insert: # magpie\n", "- insert:\n    # magpie\n", 1)
	write(t, web, normalized)
	ok(t)(SaveHook("", Hook{Name: "bark", Event: "turn-end", Command: "notify", Agents: []string{"dsh"}}))
	if len(*runs) != 2 || read(t, web) != normalized {
		t.Errorf("runs %d\n%s", len(*runs), read(t, web))
	}

	ok(t)(RemoveHooks([]string{"guard", "fmt", "bark"}))
	if s := read(t, web); strings.Contains(s, "id: magpie-hooks\n") || !strings.Contains(s, "some-plugin") {
		t.Errorf("after removing every hook:\n%s", s)
	}
	if s := read(t, other); strings.Contains(s, "id: magpie-hooks\n") {
		t.Errorf("after removing every hook:\n%s", s)
	}
}

// With the plugin not installed, no row is written: dsh would warn of the
// row, leave it out, and run no hook, so a deny hook would allow everything.
// The failure is said, and the next sync installs it.
func TestHooksDshNeedsItsPlugin(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	write(t, web, "[]\n")
	fakeDshPlugins(t, "0.2.2-rc.5", errors.New("pnpm: no network"))

	res, err := SaveHook("", Hook{Name: "guard", Event: "before-tool", Command: "check.sh", Agents: []string{"dsh"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) == 0 || !strings.Contains(res.Problems[0].Error, "no network") {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if s := read(t, web); strings.Contains(s, "id: magpie-hooks\n") {
		t.Fatalf("a row for a plugin that isn't there:\n%s", s)
	}
}

// A plugin of another version than dsh's is installed again: its peer
// dependencies are pinned to dsh's exact version.
func TestHooksDshReinstallsOnVersion(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	write(t, web, "[]\n")
	for _, pkg := range []string{dshHooksPkg, dshHooksProtocol} {
		write(t, filepath.Join(h, ".dsh/profiles/web/node_modules", filepath.FromSlash(pkg), "package.json"), `{"version":"0.2.1-rc.2"}`)
	}
	runs := fakeDshPlugins(t, "0.2.2-rc.5", nil)
	ok(t)(SaveHook("", Hook{Name: "guard", Event: "before-tool", Command: "check.sh", Agents: []string{"dsh"}}))
	if len(*runs) != 1 || !strings.Contains(strings.Join((*runs)[0], " "), dshHooksPkg+"@0.2.2-rc.5") {
		t.Fatalf("runs: %v", *runs)
	}
}

// A user's own row for the plugin is left as it is.
func TestHooksDshLeavesUsersRow(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	mine := "- insert:\n    - id: magpie-hooks\n      name: \"@deepseek-ai/dsh-hooks-claude-code\"\n      config:\n        configPath: /x/hooks.json\n"
	write(t, web, mine)
	fakeDshPlugins(t, "0.2.2-rc.5", nil)
	res, err := SaveHook("", Hook{Name: "guard", Event: "before-tool", Command: "check.sh", Agents: []string{"dsh"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) == 0 {
		t.Fatal("no problem said")
	}
	if s := read(t, web); s != mine {
		t.Fatalf("the user's row was changed:\n%s", s)
	}
	ok(t)(RemoveHooks([]string{"guard"}))
	if s := read(t, web); s != mine {
		t.Fatalf("the user's row was changed on removal:\n%s", s)
	}
}

// dsh has the Claude Code events its bridge runs and no more: a hook under
// another event is refused, not written where nothing reads it.
func TestHooksDshEvents(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml"), "[]\n")
	fakeDshPlugins(t, "0.2.2-rc.5", nil)
	res, err := SaveHook("", Hook{Name: "n", Event: "dsh:Notification", Command: "x", Agents: []string{"dsh"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) == 0 || !strings.Contains(res.Problems[0].Error, "no event called Notification") {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if read(t, filepath.Join(h, ".dsh", "magpie-hooks.json")) != "" && strings.Contains(read(t, filepath.Join(h, ".dsh", "magpie-hooks.json")), "Notification") {
		t.Fatal("written")
	}
}

// A user who removes the plugin from a profile finds no row of magpie's left
// pointing at it: the next sync can't install it again, and takes the row out.
func TestHooksDshRemovedPluginLeavesNoRow(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	write(t, web, "- id: some-plugin\n  disabled: false\n")
	fakeDshPlugins(t, "0.2.2-rc.5", nil)
	ok(t)(SaveHook("", Hook{Name: "guard", Event: "before-tool", Command: "check.sh", Agents: []string{"dsh"}}))
	if !strings.Contains(read(t, web), "id: magpie-hooks\n") {
		t.Fatal("no row to start from")
	}
	// the user removes the plugin, and the network is down
	if err := os.RemoveAll(filepath.Join(h, ".dsh/profiles/web/node_modules")); err != nil {
		t.Fatal(err)
	}
	fakeDshPlugins(t, "0.2.2-rc.5", errors.New("pnpm: no network"))
	res, err := SaveHook("guard", Hook{Name: "guard", Event: "before-tool", Command: "check2.sh", Agents: []string{"dsh"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) == 0 {
		t.Fatal("no problem said")
	}
	if s := read(t, web); strings.Contains(s, "id: magpie-hooks\n") || !strings.Contains(s, "some-plugin") {
		t.Fatalf("a row left pointing at a plugin that isn't there:\n%s", s)
	}
}

// eiyuuzaki2333 on X: a hook given to dsh never ran in DeepSeek Harness
// Desktop. magpie installed the plugin that runs hooks with the npm CLI,
// which answers `plugin --profile desktop` with "managed exclusively by
// the Electron application", so the app's profile got neither the plugin
// nor the row, and only magpie-hooks.json was written. The app's profile
// now takes the plugin from the dsh the app carries, at the app's version,
// and its row once that is there; the CLI's profile keeps the CLI's.
func TestHooksDshDesktopProfileTakesTheAppsDsh(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	desktop := filepath.Join(h, ".dsh/profiles/desktop/cordis.patch.yml")
	write(t, web, "[]\n")
	write(t, desktop, "[]\n")
	runs := fakeDshPlugins(t, "0.2.2-rc.5", nil)
	carrier := "/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh"
	dshDesktopTool = func() (string, string) { return carrier, "0.2.3-alpha.4" }
	fake := dshPluginRun
	bins := map[string]string{}
	dshPluginRun = func(bin, dir, cwd string, args ...string) (string, error) {
		bins[filepath.Base(cwd)] = bin
		return fake(bin, dir, cwd, args...)
	}

	res := ok(t)(SaveHook("", Hook{Name: "guard", Event: "before-tool", Matcher: "shell", Command: "echo nope >&2; exit 2", Agents: []string{"dsh"}}))
	if len(res.Problems) != 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if bins["desktop"] != carrier || bins["web"] != "dsh" {
		t.Fatalf("installed by %v", bins)
	}
	if v := dshInstalled(filepath.Dir(desktop), dshHooksPkg); v != "0.2.3-alpha.4" {
		t.Fatalf("the app's profile has the plugin at %q, not the app's dsh's", v)
	}
	if v := dshInstalled(filepath.Dir(web), dshHooksPkg); v != "0.2.2-rc.5" {
		t.Fatalf("the CLI's profile has the plugin at %q", v)
	}
	for _, p := range []string{web, desktop} {
		if s := read(t, p); strings.Count(s, "id: magpie-hooks\n") != 1 {
			t.Fatalf("%s:\n%s", p, s)
		}
	}
	if len(*runs) != 2 {
		t.Fatalf("runs: %v", *runs)
	}
}

// With no app that carries a dsh (a community shell's profile, or the app
// gone), the app's profile can't take the plugin: that is said, no row
// points at a plugin that isn't there, and the CLI's profile is wired. A
// plugin already there keeps its row. With no CLI, the app's dsh installs
// into the other profiles too.
func TestHooksDshDesktopProfileWithoutTheApp(t *testing.T) {
	h := sandbox(t)
	web := filepath.Join(h, ".dsh/profiles/web/cordis.patch.yml")
	desktop := filepath.Join(h, ".dsh/profiles/desktop/cordis.patch.yml")
	write(t, web, "[]\n")
	write(t, desktop, "[]\n")
	fakeDshPlugins(t, "0.2.2-rc.5", nil)

	res, err := SaveHook("", Hook{Name: "guard", Event: "before-tool", Command: "check.sh", Agents: []string{"dsh"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Error, "profile desktop: this is DeepSeek Harness Desktop's profile") {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if s := read(t, desktop); strings.Contains(s, "id: magpie-hooks\n") {
		t.Fatalf("a row for a plugin that isn't there:\n%s", s)
	}
	if s := read(t, web); !strings.Contains(s, "id: magpie-hooks\n") {
		t.Fatalf("the CLI's profile not wired:\n%s", s)
	}

	// the plugin added there before (by the app's dsh): its row is kept
	for _, pkg := range []string{dshHooksPkg, dshHooksProtocol} {
		write(t, filepath.Join(filepath.Dir(desktop), "node_modules", filepath.FromSlash(pkg), "package.json"), `{"version":"0.2.3-alpha.4"}`)
	}
	res = ok(t)(SaveHook("guard", Hook{Name: "guard", Event: "before-tool", Command: "check2.sh", Agents: []string{"dsh"}}))
	if len(res.Problems) != 0 || !strings.Contains(read(t, desktop), "id: magpie-hooks\n") {
		t.Fatalf("problems %+v\n%s", res.Problems, read(t, desktop))
	}

	// the app alone, no CLI: its dsh installs everywhere, at its version
	if err := os.RemoveAll(filepath.Join(h, ".dsh/profiles/web/node_modules")); err != nil {
		t.Fatal(err)
	}
	dshTool = func(*agent.Agent) (string, string) { return "", "" }
	dshDesktopTool = func() (string, string) {
		return "/Apps/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh", "0.2.3-alpha.4"
	}
	res = ok(t)(SaveHook("guard", Hook{Name: "guard", Event: "before-tool", Command: "check3.sh", Agents: []string{"dsh"}}))
	if len(res.Problems) != 0 || dshInstalled(filepath.Dir(web), dshHooksPkg) != "0.2.3-alpha.4" || !strings.Contains(read(t, web), "id: magpie-hooks\n") {
		t.Fatalf("problems %+v, web at %q\n%s", res.Problems, dshInstalled(filepath.Dir(web), dshHooksPkg), read(t, web))
	}
}
