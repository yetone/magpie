package proc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// npxHome is a home with no npm settings of its own.
func npxHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, k := range []string{"LOCALAPPDATA", "NPM_CONFIG_CACHE", "npm_config_cache", "NPM_CONFIG_USERCONFIG", "npm_config_userconfig"} {
		t.Setenv(k, "")
	}
	return home
}

func putNpx(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// putNpxRun lays out what `npx <pkg>` leaves in cache: the folder's own
// package.json naming what was asked for, the package, and its command as
// goos's npm links it.
func putNpxRun(t *testing.T, cache, hash, pkg, version, cmd, goos string) string {
	t.Helper()
	dir := filepath.Join(cache, "_npx", hash)
	putNpx(t, filepath.Join(dir, "package.json"), `{"dependencies":{"`+pkg+`":"^`+version+`"}}`)
	putNpx(t, filepath.Join(dir, "node_modules", filepath.FromSlash(pkg), "package.json"),
		`{"name":"`+pkg+`","version":"`+version+`","bin":{"`+cmd+`":"lib/bin.js"}}`)
	bin := filepath.Join(dir, "node_modules", ".bin", cmd)
	if goos == "windows" {
		putNpx(t, bin, "sh shim")
		bin += ".cmd"
	}
	putNpx(t, bin, "not to be run")
	return bin
}

// A command only npx ran is found where each system's npm keeps its cache.
func TestNpxToolsWhereNpmCaches(t *testing.T) {
	for _, c := range []struct {
		name, goos string
		cache      func(t *testing.T, home string) string
	}{
		{"mac", "darwin", func(t *testing.T, home string) string { return filepath.Join(home, ".npm") }},
		{"linux", "linux", func(t *testing.T, home string) string { return filepath.Join(home, ".npm") }},
		{"windows", "windows", func(t *testing.T, home string) string {
			local := filepath.Join(home, "AppData", "Local")
			t.Setenv("LOCALAPPDATA", local)
			return filepath.Join(local, "npm-cache")
		}},
		{"windows without LOCALAPPDATA", "windows", func(t *testing.T, home string) string { return filepath.Join(home, "npm-cache") }},
		{"$npm_config_cache", "linux", func(t *testing.T, home string) string {
			d := filepath.Join(home, "mine")
			t.Setenv("npm_config_cache", d)
			return d
		}},
		{".npmrc", "windows", func(t *testing.T, home string) string {
			t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
			d := filepath.Join(home, "D", "npm cache")
			putNpx(t, filepath.Join(home, ".npmrc"), "; mine\nregistry=https://npm.example/\ncache = \""+d+"\"\r\n")
			return d
		}},
		{".npmrc under ~", "darwin", func(t *testing.T, home string) string {
			putNpx(t, filepath.Join(home, ".npmrc"), "cache=~/x/npm\n")
			return filepath.Join(home, "x", "npm")
		}},
		{"another npmrc, with a variable", "linux", func(t *testing.T, home string) string {
			t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(home, "rc"))
			t.Setenv("MAGPIE_TEST_NPX", filepath.Join(home, "v"))
			putNpx(t, filepath.Join(home, ".npmrc"), "cache="+filepath.Join(home, "not")+"\n")
			putNpx(t, filepath.Join(home, "rc"), "cache=${MAGPIE_TEST_NPX}/npm\n")
			return filepath.Join(home, "v", "npm")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := npxHome(t)
			cache := c.cache(t, home)
			if got := NPMCache(c.goos); got != cache {
				t.Fatalf("npm's cache: %s, want %s", got, cache)
			}
			if got := NpxTools(c.goos, "dsh", "@deepseek-ai/dsh"); got != nil {
				t.Fatalf("no cache yet, found %v", got)
			}
			bin := putNpxRun(t, cache, "0123456789abcdef", "@deepseek-ai/dsh", "0.4.0-alpha.2", "dsh", c.goos)
			got := NpxTools(c.goos, "dsh", "@deepseek-ai/dsh")
			if len(got) != 1 || got[0] != (NpxTool{"@deepseek-ai/dsh", "0.4.0-alpha.2", bin}) {
				t.Fatalf("got %v, want 0.4.0-alpha.2 at %s", got, bin)
			}
		})
	}
}

// What only looks like the package in npx's cache isn't it.
func TestNpxToolsNotALookalike(t *testing.T) {
	const pkg = "@deepseek-ai/dsh"
	for name, spoil := range map[string]func(t *testing.T, dir string){
		"another package's dsh": func(t *testing.T, dir string) {
			putNpx(t, filepath.Join(dir, "node_modules", pkg, "package.json"), `{"name":"dsh","version":"9.9.9","bin":{"dsh":"x.js"}}`)
		},
		"brought by another package": func(t *testing.T, dir string) {
			putNpx(t, filepath.Join(dir, "package.json"), `{"dependencies":{"some-wrapper":"^1.0.0"}}`)
		},
		"no such command": func(t *testing.T, dir string) {
			putNpx(t, filepath.Join(dir, "node_modules", pkg, "package.json"), `{"name":"`+pkg+`","version":"0.4.0","bin":{"other":"x.js"}}`)
		},
		"no version": func(t *testing.T, dir string) {
			putNpx(t, filepath.Join(dir, "node_modules", pkg, "package.json"), `{"name":"`+pkg+`","bin":{"dsh":"x.js"}}`)
		},
		"npx cut short": func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "package.json")) },
		"package half written": func(t *testing.T, dir string) {
			putNpx(t, filepath.Join(dir, "node_modules", pkg, "package.json"), `{"name":"`+pkg+`","vers`)
		},
		"no command file": func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "node_modules", ".bin", "dsh")) },
		"a folder of that name": func(t *testing.T, dir string) {
			bin := filepath.Join(dir, "node_modules", ".bin", "dsh")
			os.Remove(bin)
			os.Mkdir(bin, 0o755)
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := npxHome(t)
			putNpxRun(t, filepath.Join(home, ".npm"), "aa", pkg, "0.4.0", "dsh", "linux")
			spoil(t, filepath.Join(home, ".npm", "_npx", "aa"))
			if got := NpxTools("linux", "dsh", pkg); got != nil {
				t.Fatalf("taken for %s: %v", pkg, got)
			}
		})
	}
	// a single command, which has the package's own name
	home := npxHome(t)
	putNpxRun(t, filepath.Join(home, ".npm"), "bb", pkg, "0.4.0", "dsh", "linux")
	putNpx(t, filepath.Join(home, ".npm", "_npx", "bb", "node_modules", pkg, "package.json"), `{"name":"`+pkg+`","version":"0.4.0","bin":"x.js"}`)
	if got := NpxTools("linux", "dsh", pkg); len(got) != 1 || !strings.HasSuffix(filepath.ToSlash(got[0].Bin), "/_npx/bb/node_modules/.bin/dsh") {
		t.Fatalf("a package with one command: %v", got)
	}
}
