//go:build !windows

package proc

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// nodeHome is a home with no Node, no version manager's variable and
// launchd's PATH.
func nodeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, k := range []string{"NVM_DIR", "FNM_DIR", "MISE_DATA_DIR", "XDG_DATA_HOME", "ASDF_DATA_DIR", "VOLTA_HOME", "NODENV_ROOT", "NODEBREW_ROOT", "N_PREFIX", "BUN_INSTALL", "PNPM_HOME"} {
		t.Setenv(k, "")
	}
	t.Setenv(sandboxVar, home)
	t.Setenv("PATH", "/usr/bin:/bin")
	testenv.LoginShell(t, home, nil, nil)
	return home
}

// putNode writes a node that says version at home's path.
func putNode(t *testing.T, home, path, version string) string {
	t.Helper()
	p := filepath.Join(home, filepath.FromSlash(path))
	testenv.Program(t, p, "#!/bin/sh\necho v"+version+"\n")
	return p
}

// Every Node a manager keeps is found, though none is on any PATH: the
// report's case (999gml269557 on X) is one manager with an old default.
func TestNodesOfEachManager(t *testing.T) {
	for _, c := range []struct{ name, path string }{
		{"nvm", ".nvm/versions/node/v24.15.0/bin/node"},
		{"fnm", ".local/share/fnm/node-versions/v24.15.0/installation/bin/node"},
		{"fnm on macOS", "Library/Application Support/fnm/node-versions/v24.15.0/installation/bin/node"},
		{"old fnm", ".fnm/node-versions/v24.15.0/installation/bin/node"},
		{"mise", ".local/share/mise/installs/node/24.15.0/bin/node"},
		{"asdf", ".asdf/installs/nodejs/24.15.0/bin/node"},
		{"volta", ".volta/tools/image/node/24.15.0/bin/node"},
		{"nodenv", ".nodenv/versions/24.15.0/bin/node"},
		{"nodebrew", ".nodebrew/node/v24.15.0/bin/node"},
		{"n", "system/usr/local/n/versions/node/24.15.0/bin/node"},
		{"Homebrew's node@24, not linked", "system/opt/homebrew/opt/node@24/bin/node"},
		{"Homebrew on an Intel Mac", "system/usr/local/opt/node@24/bin/node"},
		{"Homebrew on Linux", "system/home/linuxbrew/.linuxbrew/opt/node@24/bin/node"},
		{"nodejs.org's installer", "system/usr/local/bin/node"},
		{"MacPorts", "system/opt/local/bin/node"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := nodeHome(t)
			old := putNode(t, home, "old/bin/node", "22.22.0")
			testenv.LoginShell(t, home, []string{filepath.Dir(old)}, nil)
			p := putNode(t, home, c.path, "24.15.0")
			if n, known := TerminalNode(); !known || n != (Node{old, "22.22.0"}) {
				t.Fatalf("the terminal's Node = %+v, %v", n, known)
			}
			if n, ok := NodeFor("24.15.0"); !ok || n != (Node{p, "24.15.0"}) {
				t.Fatalf("NodeFor(24.15.0) = %+v, %v; want %s", n, ok, p)
			}
			// the terminal's is taken wherever it will do
			if n, ok := NodeFor("20"); !ok || n.Path != old {
				t.Fatalf("NodeFor(20) = %+v, %v; want the terminal's", n, ok)
			}
			// a version the user removes is gone from the next answer
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if n, ok := NodeFor("24.15.0"); ok || n.Path != old {
				t.Fatalf("with it removed NodeFor = %+v, %v; want the terminal's, not new enough", n, ok)
			}
		})
	}
}

// The highest is by number, a broken install is none, and a prerelease
// counts as its number.
func TestNodesHighestFirst(t *testing.T) {
	home := nodeHome(t)
	for _, v := range []string{"9.11.2", "24.9.0", "24.15.0", "26.1.0"} {
		putNode(t, home, ".nvm/versions/node/v"+v+"/bin/node", v)
	}
	testenv.Program(t, filepath.Join(home, ".nvm/versions/node/v30.0.0/bin/node"), "#!/bin/sh\nexit 1\n")
	putNode(t, home, ".local/share/mise/installs/node/27.0.0/bin/node", "27.0.0-nightly20261001")
	var got []string
	for _, n := range Nodes() {
		got = append(got, n.Version)
	}
	want := []string{"27.0.0-nightly20261001", "26.1.0", "24.15.0", "24.9.0", "9.11.2"}
	if !slices.Equal(got, want) {
		t.Fatalf("Nodes = %v, want %v", got, want)
	}
	if n, ok := NodeFor("27"); !ok || n.Version != want[0] {
		t.Fatalf("NodeFor(27) = %+v, %v", n, ok)
	}
}

// A manager's stand-in for node is the terminal's Node, but never the one
// picked over it: in another folder it can run another version.
func TestNodeShimIsOnlyTheTerminals(t *testing.T) {
	for _, dir := range []string{".asdf/shims", ".local/share/mise/shims", ".nodenv/shims", ".volta/bin"} {
		t.Run(dir, func(t *testing.T) {
			home := nodeHome(t)
			shim := putNode(t, home, dir+"/node", "24.15.0")
			testenv.LoginShell(t, home, []string{filepath.Dir(shim)}, nil)
			if n, known := TerminalNode(); !known || n != (Node{shim, "24.15.0"}) {
				t.Fatalf("the terminal's Node = %+v, %v", n, known)
			}
			if ns := Nodes(); len(ns) != 0 {
				t.Fatalf("Nodes = %+v, want none", ns)
			}
			// its default changed, the stand-in itself did not
			st, err := os.Stat(shim)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(shim, []byte("#!/bin/sh\necho v22.22.0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(shim, st.ModTime(), st.ModTime()); err != nil {
				t.Fatal(err)
			}
			if n, _ := TerminalNode(); n.Version != "22.22.0" {
				t.Fatalf("the terminal's Node = %+v after its default changed", n)
			}
		})
	}
}

// Homebrew's link stays the path, so an upgrade keeps it; fnm's folder for
// one shell doesn't.
func TestNodePathThatStays(t *testing.T) {
	home := nodeHome(t)
	real := putNode(t, home, ".local/share/fnm/node-versions/v24.15.0/installation/bin/node", "24.15.0")
	shell := filepath.Join(home, ".local/state/fnm_multishells/123_456")
	if err := os.MkdirAll(filepath.Dir(shell), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(filepath.Dir(real)), shell); err != nil {
		t.Fatal(err)
	}
	testenv.LoginShell(t, home, []string{filepath.Join(shell, "bin")}, nil)
	real, err := RealPath(real)
	if err != nil {
		t.Fatal(err)
	}
	if n, known := TerminalNode(); !known || n.Path != real {
		t.Fatalf("fnm's terminal Node = %+v, %v; want %s", n, known, real)
	}

	home = nodeHome(t)
	putNode(t, home, "system/opt/homebrew/Cellar/node/24.15.0/bin/node", "24.15.0")
	link := filepath.Join(home, "system/opt/homebrew/bin/node")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../Cellar/node/24.15.0/bin/node", link); err != nil {
		t.Fatal(err)
	}
	// the login shell names it by its own path, outside the test's home
	testenv.LoginShell(t, home, []string{"/opt/homebrew/bin"}, nil)
	if n, known := TerminalNode(); !known || n != (Node{link, "24.15.0"}) {
		t.Fatalf("Homebrew's terminal Node = %+v, %v; want %s", n, known, link)
	}
}

// A shell that doesn't say its PATH leaves the terminal's Node unknown,
// never none; one that says a PATH without a Node says there is none.
func TestTerminalNodeUnknown(t *testing.T) {
	home := nodeHome(t)
	testenv.Program(t, filepath.Join(home, "mute"), "#!/bin/sh\nexit 0\n")
	t.Setenv("SHELL", filepath.Join(home, "mute"))
	p := putNode(t, home, ".nvm/versions/node/v22.22.0/bin/node", "22.22.0")
	if n, known := TerminalNode(); known || n.Path != p {
		t.Fatalf("with a mute shell: %+v, %v", n, known)
	}
	testenv.LoginShell(t, home, []string{filepath.Join(home, "bin")}, nil)
	if n, known := TerminalNode(); !known || n != (Node{}) {
		t.Fatalf("with no Node on its PATH: %+v, %v", n, known)
	}
}

// The login shell without a terminal can find another Node first: macOS's
// path_helper puts nodejs.org's in /usr/local/bin before nvm's.
func TestLoginShellNode(t *testing.T) {
	home := nodeHome(t)
	nvm := putNode(t, home, ".nvm/versions/node/v24.15.0/bin/node", "24.15.0")
	old := putNode(t, home, "system/usr/local/bin/node", "22.22.0")
	testenv.LoginShell(t, home, []string{filepath.Dir(nvm), "/usr/local/bin"}, []string{"/usr/local/bin"})
	if n, known := TerminalNode(); !known || n.Path != nvm {
		t.Fatalf("the terminal's Node = %+v, %v", n, known)
	}
	if n, known := LoginShellNode(); !known || n != (Node{old, "22.22.0"}) {
		t.Fatalf("the login shell's Node = %+v, %v; want %s", n, known, old)
	}
	if ns := NodesFound(); len(ns) != 2 || ns[0].Path != nvm || ns[1].Path != old {
		t.Fatalf("NodesFound = %+v", ns)
	}
}
