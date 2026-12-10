package clientapp

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExecWords(t *testing.T) {
	for exec, want := range map[string][]string{
		`"/opt/Cherry Studio/cherry-studio" --no-sandbox %U`: {"/opt/Cherry Studio/cherry-studio", "--no-sandbox", "%U"},
		`/opt/a\ b/app %F`:                      {"/opt/a b/app", "%F"},
		`env BAMF=1 GDK_BACKEND=x11 chatbox %U`: {"env", "BAMF=1", "GDK_BACKEND=x11", "chatbox", "%U"},
	} {
		if got := execWords(exec); !reflect.DeepEqual(got, want) {
			t.Errorf("execWords(%q) = %q, want %q", exec, got, want)
		}
	}
	if got := execProgram(`env BAMF=1 GDK_BACKEND=x11 chatbox %U`); got != "chatbox" {
		t.Errorf("execProgram past env = %q, want chatbox", got)
	}
	if got := execProgram(`/usr/bin/env A=1 "/opt/x y/z"`); got != "/opt/x y/z" {
		t.Errorf("execProgram past /usr/bin/env = %q", got)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopApp(t *testing.T) {
	root := t.TempDir()
	user := filepath.Join(root, "home", "applications")
	sys := filepath.Join(root, "usr", "applications")
	icons := filepath.Join(root, "usr", "icons")
	pix := filepath.Join(root, "pixmaps")
	opt := filepath.Join(root, "opt", "Cherry Studio")
	cherry := filepath.Join(opt, "cherry-studio")
	write(t, cherry, "")
	write(t, filepath.Join(opt, "chrome_crashpad_handler"), "")
	bin := filepath.Join(root, "bin")
	write(t, filepath.Join(bin, "chatbox-real"), "")
	if err := os.Symlink(filepath.Join(bin, "chatbox-real"), filepath.Join(bin, "chatbox")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(sys, "cherry.desktop"), "[Desktop Entry]\nType=Application\nName=Cherry Studio\nIcon=cherry\nExec=\""+cherry+"\" --no-sandbox %U\n\n[Desktop Action New]\nName=New Window\nExec=other\n")
	write(t, filepath.Join(sys, "nested", "chatbox.desktop"), "[Desktop Entry]\nType=Application\nName=Chatbox\nIcon="+filepath.Join(root, "chatbox.svg")+"\nExec=env A=1 chatbox %U\n")
	write(t, filepath.Join(root, "chatbox.svg"), "<svg/>")
	write(t, filepath.Join(icons, "hicolor", "128x128", "apps", "cherry.png"), "png128")
	write(t, filepath.Join(icons, "hicolor", "48x48", "apps", "cherry.png"), "png48")
	write(t, filepath.Join(pix, "tool.png"), "pixpng")
	write(t, filepath.Join(sys, "tool.desktop"), "[Desktop Entry]\nType=Application\nName=Tool\nIcon=tool\nExec=tool\n")
	write(t, filepath.Join(sys, "hidden.desktop"), "[Desktop Entry]\nType=Application\nName=Hidden\nHidden=true\nExec=hiddenapp\n")
	write(t, filepath.Join(sys, "link.desktop"), "[Desktop Entry]\nType=Link\nName=Site\nExec=linkapp\n")
	write(t, filepath.Join(user, "mine.desktop"), "[Desktop Entry]\nType=Application\nName=My Tool\nExec=tool\n")
	look := func(name string) string {
		if p := filepath.Join(bin, name); fileThere(p) {
			return p
		}
		return ""
	}
	dirs, iconDirs := []string{user, sys}, []string{icons, pix}
	for exe, want := range map[string]App{
		cherry: {Name: "Cherry Studio", Icon: []byte("png128")},
		filepath.Join(opt, "chrome_crashpad_handler"): {Name: "Cherry Studio", Icon: []byte("png128")}, // a program of the app's own folder
		filepath.Join(bin, "chatbox-real"):            {Name: "Chatbox", Icon: []byte("<svg/>")},       // through the link PATH has
		"/usr/bin/tool":                               {Name: "My Tool"},                               // the user's own entry first
		"/usr/bin/hiddenapp":                          {},
		"/usr/bin/linkapp":                            {},
		"/usr/bin/other":                              {},
	} {
		a, ok := desktopApp(exe, dirs, iconDirs, look)
		if a.Name != want.Name || string(a.Icon) != string(want.Icon) || ok != (want.Name != "") {
			t.Errorf("desktopApp(%q) = %q %q %v, want %q %q", exe, a.Name, a.Icon, ok, want.Name, want.Icon)
		}
	}
	if a, _ := desktopApp("/usr/bin/tool", []string{sys}, iconDirs, look); a.Name != "Tool" || string(a.Icon) != "pixpng" {
		t.Errorf("an icon in pixmaps: %q %q", a.Name, a.Icon)
	}
	// a program beside another app's in a shared folder isn't that app
	write(t, filepath.Join(sys, "shared.desktop"), "[Desktop Entry]\nType=Application\nName=Shared\nExec=/usr/bin/shared\n")
	if a, ok := desktopApp("/usr/bin/curl", []string{sys}, nil, look); ok {
		t.Errorf("/usr/bin/curl named %q by an entry beside it", a.Name)
	}
}

func fileThere(p string) bool { _, err := os.Stat(p); return err == nil }
