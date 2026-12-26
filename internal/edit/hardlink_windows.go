package edit

import (
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/appdir"
)

// hardLinked reports whether the file at path has other names too.
func hardLinked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var fi windows.ByHandleFileInformation
	return windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &fi) == nil && fi.NumberOfLinks > 1
}

// keepGroup: Windows files have no Unix group to keep.
func keepGroup(*os.File, os.FileInfo) {}

// Who may read a file on Windows is its permissions, not its mode. In the
// user's profile a file has the profile's, which are its user's alone. On
// another drive (CODEX_HOME=D:\codex, a portable agent, a project) it has
// the drive's, and those let every account on the computer read it.

// ownMode is the mode as it is: it says nothing of who may read.
func ownMode(st os.FileInfo) fs.FileMode { return st.Mode().Perm() }

// othersRead reports whether others may read the user's own file at path.
func othersRead(path string, _ os.FileInfo) bool { return appdir.OpenToOthers(path) }

// tighten takes the file at path from everyone but its user, and the
// accounts they gave it to by name. One that isn't this user's can't be,
// and stays.
func tighten(path string, _ os.FileInfo) { appdir.KeepFile(path) }

// createTemp makes the temp file that is renamed over path: who may read it
// is who may read path, or its user alone.
func createTemp(path string, mine bool) (*os.File, error) {
	return appdir.CreateBeside(path, tempPattern(path), mine)
}

// makeDir makes dir, a private one its user's alone to open.
func makeDir(dir string, private bool) error {
	if _, err := os.Stat(dir); err == nil || !private {
		return os.MkdirAll(dir, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	return appdir.MkdirPrivate(dir)
}
