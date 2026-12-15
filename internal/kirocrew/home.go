// Package kirocrew reads the local format shared by Kiro Crew's backends.
package kirocrew

import (
	"path/filepath"
	"strings"
)

// Home is Kiro Crew's home, as config_dir finds it.
func Home(home string, getenv func(string) string, goos string) string {
	if o := getenv("KIROCREW_HOME"); o != "" {
		if strings.HasPrefix(o, "~") && (len(o) == 1 || o[1] == '/' || o[1] == filepath.Separator) {
			o = filepath.Join(home, o[1:])
		}
		if p, err := filepath.Abs(o); err == nil {
			if r, err := filepath.EvalSymlinks(p); err == nil {
				p = r
			}
			if !unsafeHome(p, goos) {
				return p
			}
		}
	}
	return filepath.Join(home, ".kiro", "crew")
}

// unsafeHome is a home Kiro Crew refuses (_is_unsafe_home): a root, or
// a folder in /usr, /System or /etc (/private/etc, as a Mac resolves it).
func unsafeHome(p, goos string) bool {
	p = filepath.Clean(p)
	if filepath.Dir(p) == p {
		return true
	}
	if goos == "windows" {
		return false
	}
	for _, d := range []string{"/usr", "/System", "/etc", "/private/etc"} {
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}
