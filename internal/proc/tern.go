package proc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
)

// ternOmp is the folder the Tern terminal keeps the omp it installs in
// (stencil-hq/tern, app/tern/src/managed.rs, Root::locate_in at 47310ef):
// omp in $TERN_CONFIG_DIR, else in Tern's data folder, which is
// %LOCALAPPDATA%\Tern on Windows, ~/Library/Application Support/Tern on a
// Mac and $XDG_DATA_HOME/tern (~/.local/share/tern) elsewhere. "" when the
// variable it starts from isn't set. Tern installs no other agent.
//
// In it, versions/<version> (.exe on Windows) is each build as downloaded,
// and bin/omp, which Tern puts first on the PATH of its own panes, is a
// link to the one in use, or on Windows a copy of it, bin\omp.exe.
//
// Tern also puts omp on the PATH of every terminal: a link in a folder of
// the login shell's PATH, or its bin first on the user's Path on Windows.
// It doesn't always (a file of the user's own is there, the registry
// wouldn't be written, a magpie started before), so the folder is looked in
// too (TomXPRIME on #11351: an omp 19.8.14 Tern installed on Windows had
// xhigh for its top level).
func ternOmp(goos, home string, getenv func(string) string) string {
	var at string
	switch d := getenv("TERN_CONFIG_DIR"); {
	case d != "":
		at = filepath.Join(d, "omp")
	case goos == "windows":
		if d := getenv("LOCALAPPDATA"); d != "" {
			at = filepath.Join(d, "Tern", "omp")
		}
	case goos == "darwin":
		if home != "" {
			at = filepath.Join(home, "Library", "Application Support", "Tern", "omp")
		}
	default:
		if d := getenv("XDG_DATA_HOME"); d != "" {
			at = filepath.Join(d, "tern", "omp")
		} else if home != "" {
			at = filepath.Join(home, ".local", "share", "tern", "omp")
		}
	}
	if !filepath.IsAbs(at) {
		return ""
	}
	return at
}

// ternBin is the folder with the omp Tern installed (ternOmp), "" for none.
func ternBin(home string) string {
	if d := ternOmp(runtime.GOOS, home, appdir.Getenv); d != "" {
		return filepath.Join(d, "bin")
	}
	return ""
}

// ternVersion is the version of the program at real when it is one Tern
// installed (ternOmp), read from its folder, "" when it isn't one or the
// folder doesn't say. What says so is the manager.json Tern writes there
// before the first program, which omp itself goes by to leave its updates
// to Tern. A link leads to versions/<version>; the copy on Windows is the
// version state.json names, as long as it is the size of that build: Tern
// writes the one after the other.
func ternVersion(real string) string {
	folder := filepath.Dir(real)
	root := filepath.Dir(folder)
	in := filepath.Base(folder)
	if in != "versions" && in != "bin" {
		return ""
	}
	var by struct {
		Manager string `json:"manager"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "manager.json")); err != nil || json.Unmarshal(b, &by) != nil || by.Manager != "tern" {
		return ""
	}
	name := filepath.Base(real)
	ext := ""
	if strings.EqualFold(filepath.Ext(name), ".exe") {
		ext = filepath.Ext(name)
	}
	if in == "versions" {
		return strings.TrimSuffix(name, ext)
	}
	var state struct {
		Installed struct {
			Version string `json:"version"`
		} `json:"installed"`
	}
	b, err := os.ReadFile(filepath.Join(root, "state.json"))
	if err != nil || json.Unmarshal(b, &state) != nil {
		return ""
	}
	v := state.Installed.Version
	if v == "" || v != filepath.Base(v) {
		return ""
	}
	is, err := os.Stat(real)
	if err != nil {
		return ""
	}
	if of, err := os.Stat(filepath.Join(root, "versions", v+ext)); err != nil || of.Size() != is.Size() {
		return ""
	}
	return v
}
