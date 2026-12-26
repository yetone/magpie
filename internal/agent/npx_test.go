package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// npxRan lays out what `npx <pkg>` leaves in npm's cache for goos and gives
// the command's path. Running it would leave a mark (npxNotRun).
func npxRan(t *testing.T, home, goos, hash, pkg, version, cmd string) string {
	t.Helper()
	cache := filepath.Join(home, ".npm")
	if goos == "windows" {
		cache = filepath.Join(home, "AppData", "Local", "npm-cache")
	}
	dir := filepath.Join(cache, "_npx", hash)
	put := func(v any, at ...string) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		writeT(t, filepath.Join(append([]string{dir}, at...)...), string(b))
	}
	put(map[string]any{"dependencies": map[string]string{pkg: "^" + version}}, "package.json")
	put(map[string]any{"name": pkg, "version": version, "bin": map[string]string{cmd: "lib/bin.js"}}, "node_modules", filepath.FromSlash(pkg), "package.json")
	bin := filepath.Join(dir, "node_modules", ".bin", cmd)
	if goos == "windows" {
		bin += ".cmd"
	}
	writeT(t, bin, "#!/bin/sh\ntouch \""+filepath.Join(home, "npx-was-run")+"\"\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// npxNotRun fails the test when a program was asked its version or npx's
// copy was started.
func npxNotRun(t *testing.T, home string) {
	t.Helper()
	was := runVersion
	runVersion = func(bin string) string { t.Errorf("%s was asked its version", bin); return "" }
	t.Cleanup(func() {
		runVersion = was
		if _, err := os.Stat(filepath.Join(home, "npx-was-run")); err == nil {
			t.Error("a program in npx's cache was run")
		}
	})
}

// DeepSeek Harness only ever run with npx (npx @deepseek-ai/dsh@alpha web)
// is here: its row said "CLI not found" with no model to pick (#3303,
// Moody-Sin; Dazzle_sys on X). The newest copy counts, its version is read,
// not asked for, nothing is offered to update or uninstall, and with npx's
// cache cleaned the CLI is not found again.
func TestCLIOfDshRunByNpxAlone(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			home := syncHome(t)
			t.Setenv("PATH", t.TempDir())
			t.Setenv("npm_config_cache", "")
			standApps(t)
			judgeFor(t, goos)
			npxNotRun(t, home)
			dir := filepath.Join(home, ".dsh")
			const cmd = "magpie-test-npx-dsh"
			dsh := &Agent{ID: "dsh", Name: "DeepSeek Harness", Bin: cmd, Dir: dir, Path: filepath.Join(dir, "profiles", "web", "cordis.patch.yml")}

			const pkg = "@deepseek-ai/dsh"
			npxRan(t, home, goos, "a1", pkg, "0.4.0-alpha.1", cmd)
			want := npxRan(t, home, goos, "b2", pkg, "0.4.0-alpha.2", cmd)
			npxRan(t, home, goos, "c3", pkg, "0.3.9", cmd)
			npxRan(t, home, goos, "d4", "dsh", "9.0.0", cmd) // another package's
			if dsh.Detected() {
				t.Fatal("npx's cache alone, with no ~/.dsh, listed dsh")
			}
			writeT(t, dsh.Path, dshDesktopPatch)
			if !dsh.Detected() || dsh.CLIMissing() {
				t.Fatalf("detected %v, CLI not found %v; dsh was run by npx", dsh.Detected(), dsh.CLIMissing())
			}
			if v := dsh.InstalledVersion(); v != "0.4.0-alpha.2" {
				t.Errorf("version %q, want the newest copy's", v)
			}
			if bin := dsh.BinPath(); bin != want {
				t.Errorf("program %s, want %s", bin, want)
			}
			c, ok := dsh.CLI()
			if !ok || c.Version != "0.4.0-alpha.2" || c.Path != want {
				t.Errorf("CLI %+v, %v", c, ok)
			}
			if c.Via != "" || c.Command != "" || c.Uninstall != "" || c.Update || c.Latest != "" || c.OffPath {
				t.Errorf("npx's copy offered an update or uninstall: %+v", c)
			}
			if bin, _ := dsh.cliBin(); bin != "" {
				t.Errorf("an updater would take npx's copy %s", bin)
			}

			// one installed is the CLI, whatever npx has
			path := t.TempDir()
			own := filepath.Join(path, exe(cmd))
			writeT(t, own, "#!/bin/sh\n")
			os.Chmod(own, 0o755)
			t.Setenv("PATH", path)
			if bin := dsh.BinPath(); bin != own {
				t.Errorf("program %s, want the installed %s", bin, own)
			}
			t.Setenv("PATH", t.TempDir())

			for _, c := range []string{".npm", "AppData"} {
				os.RemoveAll(filepath.Join(home, c))
			}
			if !dsh.CLIMissing() || dsh.BinPath() != "" || dsh.InstalledVersion() != "" {
				t.Errorf("npx's cache cleaned: CLI not found %v, program %q, version %q", dsh.CLIMissing(), dsh.BinPath(), dsh.InstalledVersion())
			}
		})
	}
}

// Every agent published on npm is found the same way, by each of its
// packages.
func TestCLIOfAgentsRunByNpxAlone(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("npm_config_cache", "")
	standApps(t)
	judgeFor(t, "linux")
	npxNotRun(t, home)
	n := 0
	for id, spec := range cliSpecs {
		for i, pkg := range spec.npm {
			cmd := "magpie-test-npx-" + id
			a := &Agent{ID: id, Name: id, Bin: cmd, Dir: filepath.Join(home, "."+cmd)}
			if held, _ := a.cliHeld(); held {
				t.Errorf("%s held with nothing here", id)
			}
			bin := npxRan(t, home, "linux", id+string(rune('a'+i)), pkg, "1.2.3", cmd)
			if held, known := a.cliHeld(); !held || !known {
				t.Errorf("%s run by npx %s: held %v, known %v", id, pkg, held, known)
			}
			if a.BinPath() != bin || id != "omp" && a.InstalledVersion() != "1.2.3" {
				t.Errorf("%s: program %s, version %s", id, a.BinPath(), a.InstalledVersion())
			}
			os.RemoveAll(filepath.Join(home, ".npm"))
			n++
		}
	}
	if n < 15 || !slices.Contains(cliSpecs["dsh"].npm, "@deepseek-ai/dsh") {
		t.Fatalf("only %d packages tried", n)
	}
}

// ~/.claude and ~/.codex are Cindy's alone only while nothing else runs the
// agent: with a copy npx fetched beside Cindy's own, the folder is the
// user's and the agent is listed.
func TestNpxCopyBesideCindyIsDetected(t *testing.T) {
	for _, id := range []string{"claude", "codex"} {
		t.Run(id, func(t *testing.T) {
			home, cindyDir := cindyDetectHome(t)
			t.Setenv("CODEX_HOME", "")
			t.Setenv("npm_config_cache", "")
			npxNotRun(t, home)
			var a *Agent
			if id == "claude" {
				writeT(t, filepath.Join(home, ".claude", "settings.json"), "{}")
				writeT(t, filepath.Join(cindyDir, "claude-code", "2.1.321", exe(id)), "")
				a = claude(home)
			} else {
				writeT(t, filepath.Join(home, ".codex", "config.toml"), "")
				writeT(t, filepath.Join(cindyDir, "codex-package", "0.130.0", "bin", exe(id)), "")
				a = codex(home)
			}
			if a.Detected() {
				t.Fatal("listed for Cindy's copy alone")
			}
			npxRan(t, home, goneOS, "a1", cliSpecs[id].npm[0], "9.9.9", a.Bin)
			if !a.Detected() || a.CLIMissing() {
				t.Fatalf("run by npx too: detected %v, CLI not found %v", a.Detected(), a.CLIMissing())
			}
		})
	}
}
