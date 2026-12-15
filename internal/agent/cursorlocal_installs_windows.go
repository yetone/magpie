//go:build windows

package agent

import (
	"path/filepath"
	"strings"
)

// cursorLocalInstalls are the folders Windows' list of installed programs
// says Cursor Private Inference is in ("Cursor Private Inference (User)"):
// its installer takes any folder the user picks, not only
// %LOCALAPPDATA%\Programs\cursor (#1254). 3.33.38's installer names its
// entry "Grok Build Private Inference (User)", the build's new name, so
// that one is taken too (#9776).
func cursorLocalInstalls() []string {
	var dirs []string
	for _, p := range windowsPrograms() {
		if !cursorLocalProgram(p.Name) {
			continue
		}
		if dir := p.dir(); filepath.IsAbs(dir) {
			dirs = append(dirs, filepath.Clean(dir))
		}
	}
	return dirs
}

// cursorLocalProgram says a list of installed programs entry named name is
// the build's: its own name, or the one its 3.33.38 installer gave it, each
// as the installer writes it — "Cursor Private Inference (User)", "Grok
// Build Private Inference (User)", a version beside it, or without either
// for an install for all users — and nothing else: Grok Build's own entry,
// and a name that goes on in words after one of these, isn't it.
func cursorLocalProgram(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
		name = strings.TrimSpace(name[:i])
	}
	for _, n := range []string{cursorLocalName, "Grok Build Private Inference"} {
		n = strings.ToLower(n)
		rest, ok := strings.CutPrefix(name, n)
		if !ok {
			continue
		}
		// what follows is a version (a digit first), the bracket the
		// installer puts before one ("(User) 3.24.9"), or nothing, not a
		// word ("Grok Build Private Inference Helper")
		rest = strings.TrimLeft(rest, " ")
		if strings.HasPrefix(rest, "(") {
			if j := strings.IndexByte(rest, ')'); j > 0 {
				rest = strings.TrimLeft(rest[j+1:], " ")
			}
		}
		if rest == "" || (rest[0] >= '0' && rest[0] <= '9') {
			return true
		}
	}
	return false
}
