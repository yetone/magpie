package proc

import (
	"strings"

	"golang.org/x/sys/windows"
)

// RealPath is where the file at p really is, its links followed: the path
// Windows itself opens, so a junction is followed as well as a symlink.
// filepath.EvalSymlinks leaves junctions as they are (Go 1.23), and Codex's
// install.ps1 reaches its binary through two of them:
// %LOCALAPPDATA%\Programs\OpenAI\Codex\bin → ~\.codex\packages\standalone\current\bin,
// current → releases\<version>-<target>.
func RealPath(p string) (string, error) {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	// no access asked for: only the handle's path is read; BACKUP_SEMANTICS
	// opens a folder as well as a file
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	return HandlePath(h)
}

// HandlePath is where the file open as h is, as RealPath gives it.
func HandlePath(h windows.Handle) (string, error) {
	// the longest path there is; flags 0 is VOLUME_NAME_DOS, normalized
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	s := windows.UTF16ToString(buf[:n])
	// \\?\C:\… and \\?\UNC\server\share\…
	if rest, ok := strings.CutPrefix(s, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(s, `\\?\`), nil
}

// ShortPath is path's short (8.3) name, which has no spaces where the
// volume keeps short names; path where it has none.
func ShortPath(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return path
	}
	return windows.UTF16ToString(buf[:n])
}
