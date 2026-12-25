package proc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// The Node.js installs on this computer, and the one to run a program that
// needs a version or newer with. A terminal's `node` is one of them, the
// default of whichever version manager set it up; magpie said that Node was
// too old with a new enough one installed beside it (999gml269557 on X).

// Node is a Node.js on this computer: its program, and the version it says
// ("24.15.0"), "" when it doesn't answer.
type Node struct{ Path, Version string }

// AtLeast reports whether n is version min ("24.15.0", "20") or newer.
func (n Node) AtLeast(min string) bool {
	return n.Version != "" && !nodeVersionLess(nodeNumber(n.Version), min)
}

// nodeNumber is a version without what follows its number: a nightly's
// 25.0.0-nightly2025… is 25.0.0.
func nodeNumber(v string) string {
	v, _, _ = strings.Cut(v, "-")
	return v
}

// NodeFor is the Node to run a program that needs min or newer with: the
// one a terminal runs for `node` when it is new enough, else the highest
// installed one. ok is false when none here is, and n is then the
// terminal's, the zero Node when there is none. The login shell isn't
// waited for unless nothing else is new enough.
func NodeFor(min string) (n Node, ok bool) {
	if n, _ = nodeOn(loginPathSaid()); n.AtLeast(min) {
		return n, true
	}
	if n, ok = nodeAmong(Nodes(), min); ok {
		return n, true
	}
	n, _ = TerminalNode()
	return n, n.AtLeast(min)
}

// nodeAmong is the first of ns, highest version first, when it is new
// enough.
func nodeAmong(ns []Node, min string) (Node, bool) {
	if len(ns) == 0 || !ns[0].AtLeast(min) {
		return Node{}, false
	}
	return ns[0], true
}

// TerminalNode is the Node a terminal opened now runs for `node`, the zero
// Node when its PATH has none. known is false when the login shell doesn't
// say its PATH; n is then the one magpie finds. It waits for the shell.
func TerminalNode() (n Node, known bool) { return nodeOn(LoginPath()) }

// LoginShellNode is the Node a command runs that a program started in a
// terminal hands to the login shell (HookPath), as TerminalNode is a
// terminal's.
func LoginShellNode() (n Node, known bool) { return nodeOn(HookPath()) }

// NodeOn is the Node that dirs, a PATH, give for `node`; the zero Node when
// they have none.
func NodeOn(dirs []string) Node {
	if len(dirs) == 0 {
		return Node{}
	}
	n, _ := nodeOn(dirs)
	return n
}

// nodeOn is the Node that dirs, a PATH, give for `node`. With no dirs,
// known is false and n is what FindTool finds.
func nodeOn(dirs []string) (n Node, known bool) {
	if SystemRoot() != "" {
		dirs = slices.Clone(dirs)
		for i, d := range dirs {
			dirs[i] = testDir(d)
		}
	}
	if len(dirs) == 0 {
		p := FindTool("node")
		if p == "" {
			return Node{}, false
		}
		return Node{Path: nodePath(p), Version: nodeVersion(p)}, false
	}
	hung := hungDirs(dirs)
	for _, d := range dirs {
		if d == "" || d == "." || hung[d] {
			continue
		}
		if p, err := execLookPath(filepath.Join(d, "node")); err == nil {
			p = nodePath(Unwrap("node", p))
			return Node{Path: p, Version: nodeVersion(p)}, true
		}
	}
	return Node{}, true
}

// testDir is where dir, a folder of the login shell's PATH, lies in an
// isolated test: one of the machine's own in the test's home (SystemDirs),
// one of the test's as it is.
func testDir(dir string) string {
	home, _ := os.UserHomeDir()
	for _, r := range []string{SystemRoot(), home} {
		if rel, err := filepath.Rel(r, dir); r != "" && err == nil && filepath.IsLocal(rel) {
			return dir
		}
	}
	if d := SystemDirs(dir); len(d) > 0 {
		return d[0]
	}
	return ""
}

// nodePath is where to run the Node found at p from: p itself, a link
// included (Homebrew's /opt/homebrew/bin/node leads to the next version
// after an upgrade), but not through the folder fnm makes for one shell
// (fnm_multishells), which that shell's end may take away.
func nodePath(p string) string {
	if strings.Contains(p, "fnm_multishells") {
		if real, err := RealPath(p); err == nil {
			return real
		}
	}
	return p
}

// Nodes are the Nodes installed on this computer that answer, highest
// version first: those a terminal or magpie finds by name, and every one a
// version manager keeps, whichever its default is. A manager's stand-in for
// node (nodeShim) isn't one: which Node it runs depends on the folder it is
// started in.
func Nodes() []Node {
	paths := FindTools("node")
	for _, d := range nodeDirs() {
		if p := toolIn("node", runtime.GOOS, []string{d}); p != "" {
			paths = append(paths, p)
		}
	}
	var ns []Node
	seen := map[string]bool{}
	for _, p := range paths {
		p = nodePath(p)
		real, err := RealPath(p)
		if err != nil || seen[real] || nodeShim(p, real) {
			continue
		}
		seen[real] = true
		ns = append(ns, Node{Path: p})
	}
	var wg sync.WaitGroup
	for i := range ns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ns[i].Version = nodeVersion(ns[i].Path)
		}()
	}
	wg.Wait()
	ns = slices.DeleteFunc(ns, func(n Node) bool { return n.Version == "" })
	slices.SortStableFunc(ns, func(a, b Node) int {
		av, bv := nodeNumber(a.Version), nodeNumber(b.Version)
		switch {
		case nodeVersionLess(bv, av):
			return -1
		case nodeVersionLess(av, bv):
			return 1
		}
		return 0
	})
	return ns
}

// NodesFound are Nodes, the terminal's own first, for a message that says
// which are here.
func NodesFound() []Node {
	ns := Nodes()
	n, _ := nodeOn(loginPathSaid())
	if n.Version == "" {
		return ns
	}
	real, _ := RealPath(n.Path)
	return append([]Node{n}, slices.DeleteFunc(ns, func(x Node) bool {
		r, _ := RealPath(x.Path)
		return x.Path == n.Path || r == real && r != ""
	})...)
}

// nodeShim reports whether the node at p, whose own file is real, is a
// version manager's stand-in that picks the Node to run as it starts:
// asdf's, mise's, nodenv's and scoop's in a folder named shims, volta's in
// its bin, or a link to a program of another name.
func nodeShim(p, real string) bool {
	for _, f := range []string{p, real} {
		d := filepath.Dir(f)
		if filepath.Base(d) == "shims" {
			return true
		}
		up := strings.TrimPrefix(filepath.Base(filepath.Dir(d)), ".")
		if filepath.Base(d) == "bin" && strings.EqualFold(up, "volta") {
			return true
		}
	}
	return !IsNode(real)
}

// IsNode reports whether path names a Node.js program: node, node.exe, or
// Debian's nodejs. It reads / and \ on any system.
func IsNode(path string) bool {
	switch strings.ToLower(path[strings.LastIndexAny(path, `/\`)+1:]) {
	case "node", "node.exe", "nodejs":
		return true
	}
	return false
}

// nodeSaid is what each node said its version is, by the program's own
// file, for the size and time it had then. A stand-in's (nodeShim) isn't
// kept: the Node it runs changes with no change to it.
var nodeSaid = struct {
	sync.Mutex
	m map[string]nodeAnswer
}{m: map[string]nodeAnswer{}}

type nodeAnswer struct{ stamp, version string }

// NodeAt is the Node at path, "" for its version when there is none there
// or it doesn't answer.
func NodeAt(path string) Node { return Node{Path: path, Version: nodeVersion(path)} }

// nodeVersion is what the node at p says its version is, run in the home
// folder as a terminal opens there; "" when it doesn't say.
func nodeVersion(p string) string {
	real, err := RealPath(p)
	if err != nil {
		return ""
	}
	st, err := os.Stat(real)
	if err != nil {
		return ""
	}
	stamp := fmt.Sprint(st.Size(), " ", st.ModTime().UnixNano())
	keep := !nodeShim(p, real)
	if keep {
		nodeSaid.Lock()
		a := nodeSaid.m[real]
		nodeSaid.Unlock()
		if a.stamp == stamp {
			return a.version
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), nodeAsk)
	defer cancel()
	cmd := ProbeContext(ctx, p, "--version")
	cmd.Stdin = nil
	if home, err := os.UserHomeDir(); err == nil && isDir(home) {
		cmd.Dir = home
	}
	out, err := OutputOf(cmd)
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	if _, parts, ok := parseNodeVersion(nodeNumber(v)); err != nil || !ok || parts != 3 {
		return ""
	}
	if keep {
		nodeSaid.Lock()
		nodeSaid.m[real] = nodeAnswer{stamp, v}
		nodeSaid.Unlock()
	}
	return v
}

// nodeAsk is how long a node may take to say its version.
const nodeAsk = 5 * time.Second

// linkedNodes are the bin folders of the Nodes a package manager keeps
// under root as node and node@24 (Homebrew's opt, scoop's apps' nodejs*),
// each one's programs in its folder bin.
func linkedNodes(root, name, bin string) []string {
	if !filepath.IsAbs(root) {
		return nil
	}
	es, _ := os.ReadDir(root)
	var dirs []string
	for _, e := range es {
		if strings.HasPrefix(e.Name(), name) {
			dirs = append(dirs, filepath.Join(root, e.Name(), bin))
		}
	}
	return dirs
}

// winNodeDirs are the folders a Windows user's Nodes are in, node.exe in
// each: every version nvm-windows, fnm, volta and mise keep, scoop's, and
// the installer's own (Program Files\nodejs). env is the environment.
func winNodeDirs(home string, env func(string) string) []string {
	or := func(k string, def ...string) string {
		if d := env(k); d != "" && filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(def...)
	}
	appdata, local := env("APPDATA"), env("LOCALAPPDATA")
	mise := or("MISE_DATA_DIR", or("XDG_DATA_HOME", local), "mise")
	var dirs []string
	keep := func(root, bin string) {
		if filepath.IsAbs(root) {
			for _, n := range nodeVersions(root, bin) {
				dirs = append(dirs, filepath.Join(root, n, bin))
			}
		}
	}
	keep(or("NVM_HOME", appdata, "nvm"), "")
	keep(filepath.Join(appdata, "nvm"), "")
	keep(filepath.Join(local, "nvm"), "")
	for _, r := range fnmWinRoots(home, appdata, env("FNM_DIR")) {
		keep(filepath.Join(r, "node-versions"), "installation")
	}
	keep(filepath.Join(or("VOLTA_HOME", local, "Volta"), "tools", "image", "node"), "")
	keep(filepath.Join(mise, "installs", "node"), "")
	dirs = append(dirs, linkedNodes(filepath.Join(or("SCOOP", home, "scoop"), "apps"), "nodejs", "current")...)
	return append(dirs, SystemDirs(filepath.Join(or("ProgramFiles", `C:\Program Files`), "nodejs"))...)
}
