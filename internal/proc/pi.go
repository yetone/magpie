package proc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
)

// Pi's install script (pi.dev/install.sh, install.ps1) keeps Pi in its
// agent folder, $PI_CODING_AGENT_DIR or ~/.pi/agent (read on 2026-12-25):
// install/releases/<version> is each release, install/current-version names
// the one in use, install/managed-install.json says the script put them
// there, and bin/pi (pi.cmd) starts the one in use. A link to that goes in
// ~/.local/bin or another folder of the home's, only when PATH has one;
// otherwise the script offers to add bin itself to ~/.bashrc or the like,
// which a terminal reads and magpie, or a login shell with no terminal,
// doesn't. So magpie looks in bin too (huoxin on X).

// piBin is Pi's bin folder under home, where its install script puts pi;
// "" when PI_CODING_AGENT_DIR is relative, which is Pi's working folder's.
// The folder also holds the fd and rg Pi downloads for itself, so it is
// only looked in for pi (findDirsFor) and never put on a PATH.
func piBin(home string) string {
	d := appdir.Getenv("PI_CODING_AGENT_DIR")
	switch {
	case d == "":
		if home == "" {
			return ""
		}
		d = filepath.Join(home, ".pi", "agent")
	case d == "~", strings.HasPrefix(d, "~/"), runtime.GOOS == "windows" && strings.HasPrefix(d, `~\`):
		d = filepath.Join(home, d[1:])
	}
	if !filepath.IsAbs(d) {
		return ""
	}
	return filepath.Join(d, "bin")
}

// PiOffPath is the pi of Pi's own bin folder when PATH has none and it is
// the one FindTool gives: a terminal that hasn't that folder on its PATH
// either starts it by this path only. "" otherwise.
func PiOffPath() string {
	if _, err := Look("pi"); err == nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	if p := FindTool("pi"); p != "" && filepath.Dir(p) == piBin(home) {
		return p
	}
	return ""
}

// PiManagedVersion is the version of the pi at real, where a link to it
// leads, when Pi's install script put it there: what current-version
// names, as the launcher reads it, while that release is there. "" for any
// other pi. The launcher stays the same file when Pi updates itself.
func PiManagedVersion(real string) string {
	v, _ := piManaged(real)
	return v
}

// PiManagedModules is the node_modules of the release PiManagedVersion
// names, which npm ci put Pi and all it needs in; "" for any other pi.
func PiManagedModules(real string) string {
	_, modules := piManaged(real)
	return modules
}

func piManaged(real string) (version, modules string) {
	name := "pi"
	if runtime.GOOS == "windows" {
		name = "pi.cmd"
	}
	dir := filepath.Dir(real)
	if !strings.EqualFold(filepath.Base(real), name) || filepath.Base(dir) != "bin" {
		return "", ""
	}
	root := filepath.Join(filepath.Dir(dir), "install")
	b, err := os.ReadFile(filepath.Join(root, "managed-install.json"))
	if err != nil {
		return "", ""
	}
	var by struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &by) != nil || by.Kind != "pi-managed-install" {
		return "", ""
	}
	if b, err = os.ReadFile(filepath.Join(root, "current-version")); err != nil {
		return "", ""
	}
	v := strings.TrimSpace(string(b))
	if v == "" || v == "." || v == ".." || strings.ContainsFunc(v, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || strings.ContainsRune("._+-", r))
	}) {
		return "", ""
	}
	modules = filepath.Join(root, "releases", v, "node_modules")
	if st, err := os.Stat(filepath.Join(modules, ".bin", name)); err != nil || st.IsDir() {
		return "", ""
	}
	return v, modules
}
