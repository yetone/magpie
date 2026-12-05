package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// Codex runs the commands its hook hands to rtk in its sandbox, and in
// workspace-write (Codex's default for a trusted project, and the Codex
// app's) only the project and the temp folders can be written. rtk keeps
// what it saved in its own folder (history.db), so every command it ran
// for Codex failed to be recorded ("unable to open database file") and the
// Library showed nothing saved for Codex while Pi's commands counted
// (zyh6036 on X). rtk's own installer prints the fix and leaves it to the
// user (src/hooks/init/codex.rs, codex_tracking_config, rtk 1.3.0): that
// folder in [sandbox_workspace_write] writable_roots, which Codex adds to
// the roots its sandbox may write (codex-rs/core/src/config/mod.rs). So
// switching RTK on for Codex adds it there, beside any roots the user has,
// and switching it off takes out only what magpie added.
//
// Not an RTK_DB_PATH pointing rtk at a folder the sandbox already writes:
// that is the project or a temp folder, so Codex's savings would be kept
// apart from every other agent's, where rtk gain (and the Library) doesn't
// read them, and rtk keeps more than its history in its folder.
//
// Only for a Codex on this Mac or Linux machine. On Windows Codex's own
// sandbox decides where rtk's history goes (codexSandbox, which the page
// says), and a Codex in a WSL distro has its rtk under the distro's home,
// whose path inside the distro magpie doesn't know here.

// rtkCodexRootsKey is where Codex reads the extra roots its sandbox writes.
const rtkCodexRootsKey = "sandbox_workspace_write.writable_roots"

// rtkCodexRoot is what magpie did to one config.toml's writable_roots when
// it switched RTK on for that Codex: Root is rtk's folder, and Added is
// whether magpie put it there (false: the user had it already, so it stays
// when RTK is switched off).
type rtkCodexRoot struct {
	Root  string `json:"root"`
	Added bool   `json:"added"`
}

func rtkCodexRootsFile() string { return filepath.Join(settings.Dir(), "rtk-codex-roots.json") }

// rtkRootOS is the system rtk's folder is found for; a var for tests.
var rtkRootOS = runtime.GOOS

// readRTKCodexRoots is the record by config.toml path; none when there is
// no record yet, and an error when it can't be read, which means unknown.
func readRTKCodexRoots() (map[string]rtkCodexRoot, error) {
	m := map[string]rtkCodexRoot{}
	b, err := os.ReadFile(rtkCodexRootsFile())
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", rtkCodexRootsFile(), err)
	}
	return m, nil
}

func writeRTKCodexRoots(m map[string]rtkCodexRoot) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(rtkCodexRootsFile()), 0o700); err != nil {
		return err
	}
	return edit.WriteAtomic(rtkCodexRootsFile(), b)
}

// rtkDataDir is the folder rtk keeps its history in, as rtk finds it: the
// parent of [tracking] database_path when its config.toml sets one, else
// its data folder (dirs::data_local_dir()/rtk, src/core/user_dirs.rs and
// tracking.rs get_db_path in rtk 1.3.0): ~/Library/Application Support/rtk
// on macOS, $XDG_DATA_HOME/rtk or ~/.local/share/rtk on Linux. "" where
// magpie doesn't give Codex a root for it (see above).
func rtkDataDir() string {
	var data, conf string
	switch rtkRootOS {
	case "darwin":
		data = filepath.Join(home(), "Library", "Application Support")
		conf = data
	case "linux":
		data = filepath.Join(home(), ".local", "share")
		if d := appdir.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
			data = d
		}
		conf = filepath.Join(home(), ".config")
		if d := appdir.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
			conf = d
		}
	default:
		return ""
	}
	if home() == "" {
		return ""
	}
	var c struct {
		Tracking struct {
			DatabasePath string `toml:"database_path"`
		} `toml:"tracking"`
	}
	if raw, err := os.ReadFile(filepath.Join(conf, "rtk", "config.toml")); err == nil && edit.UnmarshalTOML(raw, &c) == nil {
		if p := c.Tracking.DatabasePath; filepath.IsAbs(p) {
			return filepath.Dir(p)
		}
	}
	return filepath.Join(data, "rtk")
}

// codexRoots is writable_roots in Codex's config.toml at cfg: none when the
// file isn't there, an error when it can't be read or parsed.
func codexRoots(cfg string) ([]string, error) {
	raw, err := os.ReadFile(cfg)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c struct {
		W struct {
			Roots []string `toml:"writable_roots"`
		} `toml:"sandbox_workspace_write"`
	}
	if err := edit.UnmarshalTOML(edit.TOMLWithout(raw, "projects"), &c); err != nil {
		return nil, fmt.Errorf("%s: %w", cfg, err)
	}
	return c.W.Roots, nil
}

func sameRoot(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }

// rtkCodexOwnsRoot says whether a is a Codex magpie gives rtk's folder to.
func rtkCodexOwnsRoot(a *agent.Agent) bool {
	return (a == nil || a.WSL == "") && rtkDataDir() != ""
}

// giveCodexRTKRoot adds rtk's folder to Codex's writable_roots, after the
// roots the user has, and records whether magpie added it.
func giveCodexRTKRoot(a *agent.Agent) error {
	if !rtkCodexOwnsRoot(a) {
		return nil
	}
	cfg := filepath.Join(rtkCodexDir(a), "config.toml")
	roots, err := codexRoots(cfg)
	if err != nil {
		return err
	}
	m, err := readRTKCodexRoots()
	if err != nil {
		return err
	}
	root, err := rtkCodexRootPath(rtkDataDir())
	if err != nil {
		return err
	}
	if rtkRootTooWide(root, a) {
		// one given before, by a magpie without this check, goes too
		return takeCodexRTKRoot(a)
	}
	prev, had := m[cfg]
	rec := rtkCodexRoot{Root: root, Added: had && prev.Added && sameRoot(prev.Root, root)}
	if !slices.ContainsFunc(roots, func(r string) bool { return sameRoot(r, root) || sameRoot(r, rtkDataDir()) }) {
		if err := edit.SetTOML(cfg, edit.KV{Path: rtkCodexRootsKey, Value: append(slices.Clone(roots), root)}); err != nil {
			return err
		}
		rec.Added = true
	}
	m[cfg] = rec
	return writeRTKCodexRoots(m)
}

// rtkCodexRootPath is dir as Codex can take it for a root: made, since
// Codex's Linux sandbox passes over a root that isn't there when it starts
// and rtk couldn't make it from inside, and with its links followed, since
// Codex's macOS sandbox refuses a root with a link in its path and runs no
// command at all ("symlinked writable roots are not supported", Codex
// 0.172; rtk's advice gives the canonical folder too).
func rtkCodexRootPath(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

// takeCodexRTKRoot takes out of Codex's writable_roots the root magpie
// added for rtk, and nothing else; the key goes with it when it was the
// only one.
func takeCodexRTKRoot(a *agent.Agent) error {
	if a != nil && a.WSL != "" {
		return nil
	}
	cfg := filepath.Join(rtkCodexDir(a), "config.toml")
	m, err := readRTKCodexRoots()
	if err != nil {
		return err
	}
	rec, ok := m[cfg]
	if !ok {
		return nil
	}
	if rec.Added {
		roots, err := codexRoots(cfg)
		if err != nil {
			return err
		}
		rest := slices.DeleteFunc(slices.Clone(roots), func(r string) bool { return sameRoot(r, rec.Root) })
		if len(rest) != len(roots) {
			var v any = rest
			if len(rest) == 0 {
				v = nil
			}
			if err := edit.SetTOML(cfg, edit.KV{Path: rtkCodexRootsKey, Value: v}); err != nil {
				return err
			}
		}
	}
	delete(m, cfg)
	return writeRTKCodexRoots(m)
}

// keepCodexRTKRoot gives rtk's folder to a Codex that had RTK switched on
// before magpie did so, once: from KeepLinked's loop, for a Codex with
// rtk's hook and no record. A root the user takes out by hand afterwards
// stays out, as the record is there.
func keepCodexRTKRoot() {
	if !rtkCodexOwnsRoot(nil) || !rtkMu.TryLock() {
		return
	}
	defer rtkMu.Unlock()
	m, err := readRTKCodexRoots()
	if err != nil {
		return
	}
	if rec, ok := m[filepath.Join(rtkCodexDir(nil), "config.toml")]; ok {
		// a root magpie gave before rtkRootTooWide is taken back
		if rec.Added && rtkRootTooWide(rec.Root, nil) {
			_ = takeCodexRTKRoot(nil)
		}
		return
	}
	if !rtkSpecs["codex"].has(nil) {
		return
	}
	_ = giveCodexRTKRoot(nil)
}

// rtkRootTooWide says root opens more than rtk's own folder to Codex's
// sandbox: rtk's tracking.database_path is the user's to set, and one
// right in the home folder (or at "/") made its folder the home, so a
// sandboxed command could write anywhere in it, Codex's own config.toml
// and hooks.json included, and turn the sandbox off for the next turn.
// The home, Codex's folder and magpie's are each kept out, links
// followed; rtk's savings then go uncounted in that sandbox, as before
// magpie gave it a root.
func rtkRootTooWide(root string, a *agent.Agent) bool {
	if root == "" || !filepath.IsAbs(root) {
		return true
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	for _, p := range []string{home(), rtkCodexDir(a), settings.Dir()} {
		if p == "" {
			continue
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		if within(p, root) {
			return true
		}
	}
	return false
}
