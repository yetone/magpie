package clientapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// appOfExe on Linux: the desktop entry that starts exe, in the user's
// applications folder first, then the system's, Flatpak's and Snap's
// (XDG_DATA_HOME, XDG_DATA_DIRS).
func appOfExe(exe string) (App, bool) {
	var data []string
	home, _ := os.UserHomeDir()
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		data = append(data, d)
	} else if home != "" {
		data = append(data, filepath.Join(home, ".local", "share"))
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	data = append(data, strings.Split(dirs, ":")...)
	if home != "" {
		data = append(data, filepath.Join(home, ".local", "share", "flatpak", "exports", "share"))
	}
	data = append(data, "/var/lib/flatpak/exports/share", "/var/lib/snapd/desktop")
	var apps, icons []string
	for _, d := range data {
		if d != "" {
			apps = append(apps, filepath.Join(d, "applications"))
			icons = append(icons, filepath.Join(d, "icons"))
		}
	}
	icons = append(icons, "/usr/share/pixmaps")
	return desktopApp(exe, apps, icons, func(name string) string {
		p, _ := exec.LookPath(name)
		return p
	})
}
