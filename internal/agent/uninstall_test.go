package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// The command an uninstall runs is the one that undoes what the CLI's
// updater would update, with the same manager in the same place, and none
// for an install magpie can't be sure how to undo.
func TestUninstallerCommand(t *testing.T) {
	for _, c := range []struct {
		name string
		u    *updater
		want []string
	}{
		{"npm", &updater{via: "npm", pkg: "@google/gemini-cli", prefix: "/p", cmd: []string{"/p/bin/npm", "install", "-g", "--prefix", "/p", "@google/gemini-cli@latest"}}, []string{"/p/bin/npm", "uninstall", "-g", "--prefix", "/p", "@google/gemini-cli"}},
		{"npm without its prefix", &updater{via: "npm", pkg: "x", cmd: []string{"npm", "install", "-g", "x@latest"}}, nil},
		{"bun", &updater{via: "bun", pkg: "@oh-my-pi/pi-coding-agent", cmd: []string{"/h/.bun/bin/bun", "add", "-g", "@oh-my-pi/pi-coding-agent@latest"}}, []string{"/h/.bun/bin/bun", "remove", "-g", "@oh-my-pi/pi-coding-agent"}},
		{"pnpm", &updater{via: "pnpm", pkg: "@anthropic-ai/claude-code", cmd: []string{"/b/pnpm", "add", "-g", "--allow-build=@anthropic-ai/claude-code", "@anthropic-ai/claude-code@latest"}}, []string{"/b/pnpm", "remove", "-g", "@anthropic-ai/claude-code"}},
		{"brew formula", &updater{via: "brew", pkg: "crush", brew: "/hb/bin/brew", cmd: []string{"/hb/bin/brew", "upgrade", "crush"}}, []string{"/hb/bin/brew", "uninstall", "crush"}},
		{"brew cask", &updater{via: "brew", pkg: "claude-code@latest", cask: true, brew: "/hb/bin/brew", cmd: []string{"/hb/bin/brew", "upgrade", "--cask", "claude-code@latest"}}, []string{"/hb/bin/brew", "uninstall", "--cask", "claude-code@latest"}},
		{"its vendor's installer", &updater{via: "self", pkg: "@anthropic-ai/claude-code", cmd: []string{"/h/.local/bin/claude", "update"}}, nil},
		{"in WSL", &updater{via: "npm", pkg: "@openai/codex", prefix: "/usr", wsl: "Ubuntu", cmd: []string{"npm", "install", "-g", "--prefix", "/usr", "@openai/codex@latest"}}, nil},
		{"no package", &updater{via: "npm", prefix: "/p", cmd: []string{"npm"}}, nil},
		{"nothing", nil, nil},
	} {
		got := uninstaller(c.u)
		if c.want == nil {
			if got != nil {
				t.Errorf("%s: %q, want none", c.name, got.cmd)
			}
			continue
		}
		if got == nil || !reflect.DeepEqual(got.cmd, c.want) {
			t.Errorf("%s: %+v, want %q", c.name, got, c.want)
		}
	}
}

// fakeNpmGemini is Gemini CLI installed by a fake npm under a temporary
// prefix, its link on PATH, connected to magpie through a stand-in config;
// nothing real is installed, uninstalled or rewritten.
func fakeNpmGemini(t *testing.T) (a *Agent, prefix, bin string, connected *bool) {
	t.Helper()
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	prefix = filepath.Join(tmp, "node")
	file(t, filepath.Join(prefix, "lib/node_modules/@google/gemini-cli/bundle/gemini.js"), "#!/bin/sh\necho 0.60.0\n")
	file(t, filepath.Join(prefix, "bin/npm"), "#!/bin/sh\nexit 1\n")
	bin = link(t, "../lib/node_modules/@google/gemini-cli/bundle/gemini.js", filepath.Join(prefix, "bin/gemini"))
	t.Setenv("PATH", filepath.Join(prefix, "bin"))
	// the newest version is never asked of the real registry
	reg := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(reg.Close)
	useRegistry(t, reg.URL)
	wasRun, wasAdmin := runUpdate, runAdmin
	versions, latests = memo{}, memo{}
	t.Cleanup(func() {
		runUpdate, runAdmin = wasRun, wasAdmin
		versions, latests = memo{}, memo{}
		Rescan()
	})
	Rescan()
	on := true
	a = &Agent{ID: "gemini", Name: "Gemini CLI", Bin: "gemini", Native: &NativeConnection{
		Read: func() NativeState {
			if on {
				return NativeState{Provider: "connected"}
			}
			return NativeState{}
		},
		Disconnect: func() (*DisconnectPlan, error) { return &DisconnectPlan{}, nil },
		Execute:    func(*DisconnectPlan) error { on = false; return nil },
	}}
	return a, prefix, bin, &on
}

// haha1897 on X: an agent's CLI installed with npm is uninstalled from
// magpie with npm, and magpie is taken out of its config once it is gone.
func TestUninstallCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	a, prefix, bin, on := fakeNpmGemini(t)
	want := []string{filepath.Join(prefix, "bin/npm"), "uninstall", "-g", "--prefix", prefix, "@google/gemini-cli"}
	shown := "npm uninstall -g --prefix " + prefix + " @google/gemini-cli"

	c, ok := a.CLI()
	if !ok || c.Via != "npm" || c.Uninstall != shown {
		t.Fatalf("offered: %+v", c)
	}

	var ran [][]string
	runUpdate = func(_ context.Context, u *updater) ([]byte, error) {
		ran = append(ran, u.cmd)
		os.Remove(bin)
		return []byte("\x1b[1mremoved 1 package\x1b[0m in 120ms\n"), nil
	}
	res, err := a.UninstallCLI()
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || !reflect.DeepEqual(ran[0], want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
	if res.Command != shown || res.Output != "removed 1 package in 120ms" || res.Still != "" {
		t.Errorf("said %+v", res)
	}
	if *on || !res.Disconnected || res.DisconnectError != "" {
		t.Errorf("magpie left in its config: connected %v, %+v", *on, res)
	}
	// what npm installed went with npm; nothing of the prefix by path
	if _, err := os.Stat(filepath.Join(prefix, "lib/node_modules/@google/gemini-cli/bundle/gemini.js")); err != nil {
		t.Errorf("magpie removed a file itself: %v", err)
	}
	if _, ok := a.CLI(); ok {
		t.Error("the CLI is still offered after it went")
	}
	if _, err := a.UninstallCLI(); err == nil || !strings.Contains(err.Error(), "can't find") {
		t.Errorf("again: %v", err)
	}
}

// A failed uninstall says what ran and what it printed, and leaves the
// agent on what it is on.
func TestUninstallCLIFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	a, _, _, on := fakeNpmGemini(t)
	runUpdate = func(context.Context, *updater) ([]byte, error) {
		return []byte("npm ERR! code EACCES\nnpm ERR! path /usr/local/lib/node_modules\nnpm ERR! errno -13\n"), errors.New("exit status 243")
	}
	res, err := a.UninstallCLI()
	var ue *UninstallError
	if !errors.As(err, &ue) || !strings.Contains(ue.Output, "EACCES") || !strings.Contains(err.Error(), "errno -13") || !strings.HasPrefix(err.Error(), res.Command) {
		t.Fatalf("failed: %v (%+v)", err, res)
	}
	if !*on || res.Disconnected {
		t.Errorf("disconnected after a failed uninstall: %+v", res)
	}
	if _, ok := a.CLI(); !ok {
		t.Error("the CLI is gone after a failed uninstall")
	}
}

// Another copy of the CLI left on PATH (installed some other way) is said,
// and the agent stays on what it is on.
func TestUninstallCLIAnotherCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	a, prefix, bin, on := fakeNpmGemini(t)
	other := file(t, filepath.Join(filepath.Dir(prefix), "opt/bin/gemini"), "#!/bin/sh\necho 0.50.0\n")
	t.Setenv("PATH", filepath.Join(prefix, "bin")+string(os.PathListSeparator)+filepath.Dir(other))
	Rescan()
	runUpdate = func(context.Context, *updater) ([]byte, error) {
		os.Remove(bin)
		return []byte("removed 1 package"), nil
	}
	res, err := a.UninstallCLI()
	if err != nil || res.Still != other || res.Disconnected || !*on {
		t.Fatalf("another copy: %+v, %v (connected %v)", res, err, *on)
	}
}

// A CLI magpie can't tell how was installed is never uninstalled.
func TestUninstallCLIUnknownInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	a, _, _, _ := fakeNpmGemini(t)
	home := os.Getenv("HOME")
	bin := file(t, filepath.Join(home, ".local/bin/gemini"), "#!/bin/sh\necho 0.60.0\n")
	t.Setenv("PATH", filepath.Dir(bin))
	Rescan()
	runUpdate = func(context.Context, *updater) ([]byte, error) {
		t.Error("ran a command for an install magpie can't tell")
		return nil, nil
	}
	if c, ok := a.CLI(); !ok || c.Uninstall != "" {
		t.Errorf("offered: %+v", c)
	}
	if _, err := a.UninstallCLI(); err == nil || !strings.Contains(err.Error(), "can't tell how") {
		t.Errorf("unknown: %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Errorf("the CLI was touched: %v", err)
	}
	// nor one in a WSL distro
	if _, err := (&Agent{ID: "codex", Name: "Codex", Bin: "codex", WSL: "Ubuntu"}).UninstallCLI(); err == nil {
		t.Error("uninstalled a WSL CLI")
	}
}

// An uninstall that needs an administrator, which the user declines, says
// so the way any but npm's is said.
func TestUninstallCLIAdminDeclined(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	a, prefix, _, on := fakeNpmGemini(t)
	wasCan, wasNPM := canWrite, adminNPM
	canWrite = func(string) bool { return false }
	adminNPM = true // Node.js's own folder on Windows, C:\Program Files\nodejs
	t.Cleanup(func() { canWrite, adminNPM = wasCan, wasNPM })
	runUpdate = func(context.Context, *updater) ([]byte, error) {
		t.Error("ran without an administrator")
		return nil, nil
	}
	runAdmin = func(_ context.Context, u *updater) ([]byte, error) {
		if u.cmd[1] != "uninstall" {
			t.Errorf("as administrator: %q", u.cmd)
		}
		return nil, update.ErrCanceled
	}
	if c, ok := a.CLI(); !ok || !c.Admin || c.Uninstall == "" {
		t.Fatalf("offered: %+v", c)
	}
	_, err := a.UninstallCLI()
	var ae *AdminError
	if !errors.As(err, &ae) || ae.Via != "uninstall" || !ae.Canceled || !*on {
		t.Fatalf("declined: %v", err)
	}
	if strings.Contains(err.Error(), "npm config") || !strings.Contains(err.Error(), "uninstall -g --prefix "+prefix) {
		t.Errorf("said %q", err)
	}
}
