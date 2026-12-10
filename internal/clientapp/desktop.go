package clientapp

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// entry is a Linux desktop entry (a .desktop file) of an app.
type entry struct {
	name, icon string
	// prog is the program its Exec line starts, as written there: a path
	// or a name looked up on PATH.
	prog string
}

// readEntry reads a desktop entry's [Desktop Entry] group: an application
// that isn't Hidden, with a Name and an Exec.
func readEntry(b []byte) (entry, bool) {
	var e entry
	var exec string
	group, app := "", true
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "[") {
			group = l
			continue
		}
		if group != "[Desktop Entry]" {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		switch k, v = strings.TrimSpace(k), strings.TrimSpace(v); k {
		case "Name":
			e.name = v
		case "Icon":
			e.icon = v
		case "Exec":
			exec = v
		case "Type":
			app = v == "Application"
		case "Hidden":
			app = app && v != "true"
		}
	}
	e.prog = execProgram(exec)
	return e, app && e.name != "" && e.prog != ""
}

// execProgram is the program an Exec line starts: its first word, quotes
// and escapes read, past `env` and the variables it sets.
func execProgram(exec string) string {
	words := execWords(exec)
	for len(words) > 0 && (words[0] == "env" || filepath.Base(words[0]) == "env" || strings.Contains(words[0], "=") && !strings.Contains(words[0], "/")) {
		words = words[1:]
	}
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

// execWords splits an Exec line as the Desktop Entry spec says: words
// apart by spaces, a double-quoted one whole, a backslash keeping the
// character after it.
func execWords(s string) []string {
	var out []string
	var b strings.Builder
	in, quoted := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
			in = true
		case c == '"':
			quoted = !quoted
			in = true
		case c == ' ' && !quoted:
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		default:
			b.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

// sharedBins hold the programs of many apps: a program there and the one
// an entry starts there are not the same app for being side by side.
var sharedBins = set("/usr/bin", "/bin", "/usr/sbin", "/sbin", "/usr/local/bin", "/usr/games", "/snap/bin", "/usr/libexec", "/usr/lib")

// matches says entry e starts exe: its program is exe, by path (links
// followed) or, for a bare name, by exe's own name; or its program is a
// launcher beside exe in a folder of the app's own (an Electron app in
// /opt/<app>/).
func (e entry) matches(exe string, look func(string) string) bool {
	prog := e.prog
	if !strings.Contains(prog, "/") {
		if filepath.Base(exe) == prog {
			return true
		}
		if prog = look(prog); prog == "" {
			return false
		}
	}
	p := resolved(prog)
	if p == exe {
		return true
	}
	dir := filepath.Dir(p)
	return dir == filepath.Dir(exe) && !sharedBins[dir]
}

func resolved(p string) string {
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	return filepath.Clean(p)
}

// desktopApp is the app whose desktop entry, in one of dirs (each an
// "applications" folder, the first the user's own), starts exe; its icon
// from iconDirs (each an "icons" folder or a "pixmaps" one).
func desktopApp(exe string, dirs, iconDirs []string, look func(string) string) (App, bool) {
	exe = resolved(exe)
	for _, dir := range dirs {
		var found *entry
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(p, ".desktop") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil || len(b) > 256<<10 {
				return nil
			}
			if e, ok := readEntry(b); ok && e.matches(exe, look) {
				found = &e
				return filepath.SkipAll
			}
			return nil
		})
		if found != nil {
			return App{Name: found.name, Icon: themeIcon(found.icon, iconDirs)}, true
		}
	}
	return App{}, false
}

// themeIcon is the picture an entry's Icon names: a file by its path, or
// a name looked up in the hicolor theme, largest first up to 256 pixels,
// then in pixmaps. PNG and SVG only.
func themeIcon(icon string, dirs []string) []byte {
	if icon == "" {
		return nil
	}
	read := func(p string) []byte {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Size() > maxIcon {
			return nil
		}
		b, _ := os.ReadFile(p)
		return b
	}
	if filepath.IsAbs(icon) {
		if e := strings.ToLower(filepath.Ext(icon)); e == ".png" || e == ".svg" {
			return read(icon)
		}
		return nil
	}
	for _, d := range dirs {
		var tries []string
		if filepath.Base(d) == "pixmaps" {
			tries = []string{filepath.Join(d, icon+".png"), filepath.Join(d, icon+".svg")}
		} else {
			for _, size := range []string{"256x256", "128x128", "192x192", "96x96", "64x64", "48x48"} {
				tries = append(tries, filepath.Join(d, "hicolor", size, "apps", icon+".png"))
			}
			tries = append(tries, filepath.Join(d, "hicolor", "scalable", "apps", icon+".svg"))
		}
		for _, p := range tries {
			if b := read(p); b != nil {
				return b
			}
		}
	}
	return nil
}
