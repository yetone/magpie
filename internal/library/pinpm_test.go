package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// realPiGlobalRoots is piGlobalRoots as magpie runs it; sandbox puts none
// in its place.
var realPiGlobalRoots = piGlobalRoots

// piGlobalRootsHere has piGlobalRoots read the sandbox's home and PATH as
// magpie does.
func piGlobalRootsHere(t *testing.T) {
	t.Helper()
	held := piGlobalRoots
	piGlobalRoots = realPiGlobalRoots
	t.Cleanup(func() { piGlobalRoots = held })
}

// node is a Node at prefix: its bin/node, the npm beside it, and the
// package name installed with that npm's npm install -g at version v.
func node(t *testing.T, prefix, name, v string) {
	t.Helper()
	testenv.Program(t, filepath.Join(prefix, "bin", "node"), "#!/bin/sh\n")
	write(t, filepath.Join(prefix, "lib", "node_modules", "npm", "package.json"), `{"name":"npm"}`)
	if name != "" {
		write(t, filepath.Join(prefix, "lib", "node_modules", filepath.FromSlash(name), "package.json"), `{"name":"`+name+`","version":"`+v+`"}`)
	}
}

// piPackage is the npm package name in this computer's Pi's packages.
func piPackage(t *testing.T, name string) PiPackage {
	t.Helper()
	for _, p := range piOf(t, ReadPiExtensions(), "pi").Packages {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no package %s", name)
	return PiPackage{}
}

// A package Pi loads from a version manager's Node is installed: `bili
// plugin install pi` writes npm:billion-context into Pi's settings, and Pi
// resolves it where `npm root -g` points, fnm's Node's global folder, so
// Pi has it while the Library said "not installed" (@wangdepan on X, fnm
// on macOS). Each manager's Nodes are read whether or not PATH reaches
// them: magpie opened from the Dock has no fnm on its PATH.
func TestPiPackageInAVersionManagersNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS and Linux managers' layouts")
	}
	for _, c := range []struct{ name, prefix string }{
		{"fnm", ".local/share/fnm/node-versions/v22.23.5/installation"},
		{"fnm on macOS", "Library/Application Support/fnm/node-versions/v22.23.5/installation"},
		{"fnm's old ~/.fnm", ".fnm/node-versions/v22.23.5/installation"},
		{"nvm", ".nvm/versions/node/v20.19.1"},
		{"mise", ".local/share/mise/installs/node/22.1.0"},
		{"asdf", ".asdf/installs/nodejs/20.11.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			piGlobalRootsHere(t)
			write(t, filepath.Join(h, ".pi", "agent", "settings.json"), `{"packages": ["npm:billion-context"]}`)
			if p := piPackage(t, "billion-context"); p.Installed {
				t.Fatalf("installed with no Node: %+v", p)
			}
			node(t, filepath.Join(h, filepath.FromSlash(c.prefix)), "billion-context", "0.4.2")
			if p := piPackage(t, "billion-context"); !p.Installed || p.Version != "0.4.2" {
				t.Errorf("billion-context in %s's Node = %+v, want installed at 0.4.2", c.name, p)
			}
		})
	}
}

// npm's global folder is where its prefix setting says, read as npm reads
// it, before the Node's own: the user's ~/.npmrc (~/ and ${VAR} expanded),
// and the npmrc npm itself ships with, which Homebrew's Node sets to
// Homebrew's prefix while node is in its Cellar.
func TestPiPackageWhereNpmsPrefixSays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS and Linux layouts")
	}
	t.Run("user npmrc", func(t *testing.T) {
		h := sandbox(t)
		piGlobalRootsHere(t)
		write(t, filepath.Join(h, ".pi", "agent", "settings.json"), `{"packages": ["npm:@x/pi-a", "npm:@x/pi-b"]}`)
		write(t, filepath.Join(h, ".npmrc"), "registry=https://r.example/\n; prefix=/nowhere\nprefix = \"~/.npm-packages\"\n")
		write(t, filepath.Join(h, ".npm-packages", "lib", "node_modules", "@x", "pi-a", "package.json"), `{"version":"1.0.0"}`)
		if p := piPackage(t, "@x/pi-a"); !p.Installed || p.Version != "1.0.0" {
			t.Errorf("@x/pi-a under ~/.npmrc's prefix = %+v", p)
		}
		// a Node's own folder is not npm's global one when the user set it
		node(t, filepath.Join(h, ".nvm", "versions", "node", "v20.0.0"), "@x/pi-b", "2.0.0")
		if p := piPackage(t, "@x/pi-b"); p.Installed {
			t.Errorf("@x/pi-b in a Node's folder npm doesn't use = %+v", p)
		}
		t.Setenv("MAGPIE_TEST_NPM", filepath.Join(h, "elsewhere"))
		write(t, filepath.Join(h, ".npmrc"), "prefix=${MAGPIE_TEST_NPM}\n")
		write(t, filepath.Join(h, "elsewhere", "lib", "node_modules", "@x", "pi-b", "package.json"), `{"version":"2.1.0"}`)
		if p := piPackage(t, "@x/pi-b"); !p.Installed || p.Version != "2.1.0" {
			t.Errorf("@x/pi-b under ${MAGPIE_TEST_NPM} = %+v", p)
		}
	})
	t.Run("Homebrew", func(t *testing.T) {
		h := sandbox(t)
		piGlobalRootsHere(t)
		write(t, filepath.Join(h, ".pi", "agent", "settings.json"), `{"packages": ["npm:@x/pi-brew"]}`)
		brew := filepath.Join(t.TempDir(), "brew")
		cellar := filepath.Join(brew, "Cellar", "node", "25.1.0")
		node(t, cellar, "", "")
		write(t, filepath.Join(cellar, "lib", "node_modules", "npm", "npmrc"), "prefix = "+brew+"\n")
		if err := os.MkdirAll(filepath.Join(brew, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(cellar, "bin", "node"), filepath.Join(brew, "bin", "node")); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Join(brew, "bin"))
		write(t, filepath.Join(brew, "lib", "node_modules", "@x", "pi-brew", "package.json"), `{"version":"3.0.0"}`)
		if p := piPackage(t, "@x/pi-brew"); !p.Installed || p.Version != "3.0.0" {
			t.Errorf("@x/pi-brew under Homebrew's prefix = %+v", p)
		}
	})
}

// A manager's shim is no Node: mise's shims/node is a link to mise, and
// the folder above it is no Node's prefix.
func TestPiGlobalRootsSkipShims(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS and Linux layouts")
	}
	h := sandbox(t)
	mise := filepath.Join(h, ".local", "share", "mise")
	testenv.Program(t, filepath.Join(h, "tools", "mise"), "#!/bin/sh\n")
	if err := os.MkdirAll(filepath.Join(mise, "shims"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h, "tools", "mise"), filepath.Join(mise, "shims", "node")); err != nil {
		t.Fatal(err)
	}
	testenv.Program(t, filepath.Join(h, "tools", "node"), "#!/bin/sh\n") // a node in no bin folder
	if got := npmRootsIn([]string{filepath.Join(mise, "shims"), filepath.Join(h, "tools")}, h, false, func(string) string { return "" }, func(p string) string { return p }); len(got) != 0 {
		t.Errorf("roots of shims = %v, want none", got)
	}
}

// A WSL distro's Pi finds its packages in the distro's own managers'
// Nodes and ~/.npmrc prefix, read through the folder magpie opens its
// home at.
func TestWSLPiRootsReadTheDistrosNodes(t *testing.T) {
	d, err := filepath.EvalSymlinks(t.TempDir()) // macOS's /var is /private/var
	if err != nil {
		t.Fatal(err)
	}
	h := filepath.Join(d, "home", "u")
	node(t, filepath.Join(h, ".local", "share", "fnm", "node-versions", "v22.0.0", "installation"), "", "")
	node(t, filepath.Join(h, ".nvm", "versions", "node", "v20.0.0"), "", "")
	got := wslPiRoots(h)
	for _, want := range []string{
		filepath.Join(h, ".local", "share", "fnm", "node-versions", "v22.0.0", "installation", "lib", "node_modules"),
		filepath.Join(h, ".nvm", "versions", "node", "v20.0.0", "lib", "node_modules"),
		filepath.Join(h, ".npm-global", "lib", "node_modules"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("wslPiRoots = %v, want %s among them", got, want)
		}
	}
	write(t, filepath.Join(h, ".npmrc"), "prefix=~/.npm-packages\n")
	if got := wslPiRoots(h); got[0] != filepath.Join(h, ".npm-packages", "lib", "node_modules") {
		t.Errorf("wslPiRoots with ~/.npmrc's prefix = %v", got)
	}
	// a folder named as the distro names it, where magpie can't map it,
	// is no root, and never the Node's own
	write(t, filepath.Join(h, ".npmrc"), "prefix=/opt/npm\n")
	if got := wslPiRoots(h); slices.Contains(got, filepath.Join(h, ".nvm", "versions", "node", "v20.0.0", "lib", "node_modules")) {
		t.Errorf("wslPiRoots with an unmapped prefix = %v", got)
	}
}

// npm's prefix setting comes in npm's order, and on Windows its global
// folder is <prefix>\node_modules, the npmrc Node's installer ships
// setting it to %APPDATA%\npm.
func TestNpmGlobalRoot(t *testing.T) {
	d := t.TempDir()
	same := func(p string) string { return p }
	vars := map[string]string{"APPDATA": filepath.Join(d, "Roaming")}
	env := func(k string) string { return vars[k] }
	nodejs := filepath.Join(d, "nodejs")
	write(t, filepath.Join(nodejs, "node_modules", "npm", "npmrc"), "prefix=${APPDATA}"+string(filepath.Separator)+"npm\n")
	if got, want := npmGlobalRoot(nodejs, filepath.Join(d, "home"), true, env, same), filepath.Join(d, "Roaming", "npm", "node_modules"); got != want {
		t.Errorf("Windows installer's Node: %s, want %s", got, want)
	}
	// the global npmrc comes before npm's own
	write(t, filepath.Join(nodejs, "etc", "npmrc"), "prefix="+filepath.Join(d, "global")+"\n")
	if got, want := npmGlobalRoot(nodejs, filepath.Join(d, "home"), true, env, same), filepath.Join(d, "global", "node_modules"); got != want {
		t.Errorf("with a global npmrc: %s, want %s", got, want)
	}
	// the user's before both, and the environment before every file
	write(t, filepath.Join(d, "home", ".npmrc"), "prefix="+filepath.Join(d, "user")+"\n")
	if got, want := npmGlobalRoot(nodejs, filepath.Join(d, "home"), false, env, same), filepath.Join(d, "user", "lib", "node_modules"); got != want {
		t.Errorf("with the user's npmrc: %s, want %s", got, want)
	}
	vars["NPM_CONFIG_PREFIX"] = filepath.Join(d, "env")
	if got, want := npmGlobalRoot(nodejs, filepath.Join(d, "home"), false, env, same), filepath.Join(d, "env", "lib", "node_modules"); got != want {
		t.Errorf("with NPM_CONFIG_PREFIX: %s, want %s", got, want)
	}
	// none set: the Node's own prefix
	if got, want := npmGlobalRoot(filepath.Join(d, "n"), filepath.Join(d, "nohome"), false, func(string) string { return "" }, same), filepath.Join(d, "n", "lib", "node_modules"); got != want {
		t.Errorf("no prefix set: %s, want %s", got, want)
	}
}
