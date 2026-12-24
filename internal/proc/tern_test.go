package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// Tern's omp folder on each system, as Root::locate_in puts it
// (stencil-hq/tern app/tern/src/managed.rs). #11351, TomXPRIME: on Windows,
// %LOCALAPPDATA%\Tern\omp.
func TestTernOmpFolder(t *testing.T) {
	home := t.TempDir()
	at := func(elem ...string) string { return filepath.Join(append([]string{home}, elem...)...) }
	for _, c := range []struct {
		name, goos string
		env        map[string]string
		want       string
	}{
		{"Windows", "windows", map[string]string{"LOCALAPPDATA": at("AppData", "Local")}, at("AppData", "Local", "Tern", "omp")},
		{"Windows, no LOCALAPPDATA", "windows", nil, ""},
		{"macOS", "darwin", map[string]string{"XDG_DATA_HOME": at("data")}, at("Library", "Application Support", "Tern", "omp")},
		{"Linux", "linux", nil, at(".local", "share", "tern", "omp")},
		{"Linux, XDG_DATA_HOME", "linux", map[string]string{"XDG_DATA_HOME": at("data")}, at("data", "tern", "omp")},
		{"TERN_CONFIG_DIR", "windows", map[string]string{"TERN_CONFIG_DIR": at("t"), "LOCALAPPDATA": at("AppData", "Local")}, at("t", "omp")},
		{"TERN_CONFIG_DIR on Linux", "linux", map[string]string{"TERN_CONFIG_DIR": at("t"), "XDG_DATA_HOME": at("data")}, at("t", "omp")},
		{"a relative one", "linux", map[string]string{"XDG_DATA_HOME": "data"}, ""},
	} {
		if got := ternOmp(c.goos, home, func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// layTern lays out Tern's omp folder root with version v in use, as
// Root::activate leaves it: a link, or with exe the copy Windows has.
func layTern(t *testing.T, root, v string, exe bool, script string) (bin string) {
	t.Helper()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "manager.json"), `{"manager":"tern","name":"Tern"}`)
	write(filepath.Join(root, "state.json"), `{"managed":true,"checked":1766500000,"installed":{"version":"`+v+`","sha256":"00"},"path_entry":true}`)
	bin = filepath.Join(root, "bin", "omp")
	if exe {
		bin += ".exe"
		write(filepath.Join(root, "versions", v+".exe"), script)
		write(bin, script)
		return bin
	}
	write(filepath.Join(root, "versions", v), script)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "versions", v), bin); err != nil {
		t.Fatal(err)
	}
	return bin
}

// The omp Tern installed is found though Tern's folder isn't on PATH, and
// its version is read from the folder, with nothing run.
func TestTernOmpFoundOffPath(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home, "PATH": t.TempDir(),
		"LOCALAPPDATA": filepath.Join(home, "AppData", "Local"), "XDG_DATA_HOME": "", "TERN_CONFIG_DIR": "",
	} {
		t.Setenv(k, v)
	}
	Forget()
	t.Cleanup(Forget)
	if got := FindTool("omp"); got != "" {
		t.Fatalf("an omp before Tern installs one: %q", got)
	}
	ran := filepath.Join(home, "ran")
	bin := layTern(t, ternOmp(runtime.GOOS, home, os.Getenv), "19.8.14", runtime.GOOS == "windows", "#!/bin/sh\ntouch '"+ran+"'\necho omp/1.2.3\n")
	Forget()
	if got := FindTool("omp"); got != bin {
		t.Fatalf("FindTool(omp) = %q, want Tern's %q", got, bin)
	}
	if got := Version(bin); got != "19.8.14" {
		t.Errorf("its version read as %q, want 19.8.14", got)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("omp was run to say its version")
	}
	// one the user installed comes before it
	mine := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "omp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	testenv.Program(t, filepath.Join(mine, name), "#!/bin/sh\necho omp/16.3.5\n")
	Forget()
	if got, want := FindTools("omp"), []string{filepath.Join(mine, name), bin}; !slices.Equal(got, want) {
		t.Errorf("FindTools(omp) = %q, want %q", got, want)
	}
	// PATH a terminal gets isn't added to: Tern does that itself
	UserPath()
	if slices.Contains(filepath.SplitList(os.Getenv("PATH")), filepath.Dir(bin)) {
		t.Error("Tern's folder was put on magpie's PATH")
	}
}

// What Tern's folder says is taken only while it is Tern's and whole: on
// Windows, where bin\omp.exe is a copy, state.json's version while the copy
// is the size of that build.
func TestTernVersion(t *testing.T) {
	const old, now = "an omp of 16.3.5", "an omp of 19.8.14, larger"
	for _, c := range []struct {
		name string
		exe  bool
		do   func(root string) string // changes it, and gives the program asked
		want string
	}{
		{"a link's build", false, func(root string) string { return filepath.Join(root, "versions", "19.8.14") }, "19.8.14"},
		{"Windows' copy", true, func(root string) string { return filepath.Join(root, "bin", "omp.exe") }, "19.8.14"},
		{"Windows' build", true, func(root string) string { return filepath.Join(root, "versions", "19.8.14.exe") }, "19.8.14"},
		{"the copy of before, state.json written", true, func(root string) string {
			bin := filepath.Join(root, "bin", "omp.exe")
			os.WriteFile(bin, []byte(old), 0o755)
			return bin
		}, ""},
		{"no state.json", true, func(root string) string {
			os.Remove(filepath.Join(root, "state.json"))
			return filepath.Join(root, "bin", "omp.exe")
		}, ""},
		{"state.json cut short", true, func(root string) string {
			os.WriteFile(filepath.Join(root, "state.json"), []byte(`{"managed":true,"inst`), 0o644)
			return filepath.Join(root, "bin", "omp.exe")
		}, ""},
		{"a version that is a path", true, func(root string) string {
			os.WriteFile(filepath.Join(root, "state.json"), []byte(`{"installed":{"version":"../bin/omp"}}`), 0o644)
			return filepath.Join(root, "bin", "omp.exe")
		}, ""},
		{"another manager's", false, func(root string) string {
			os.WriteFile(filepath.Join(root, "manager.json"), []byte(`{"manager":"other"}`), 0o644)
			return filepath.Join(root, "versions", "19.8.14")
		}, ""},
		{"no manager.json", false, func(root string) string {
			os.Remove(filepath.Join(root, "manager.json"))
			return filepath.Join(root, "versions", "19.8.14")
		}, ""},
		{"a file elsewhere in it", false, func(root string) string {
			p := filepath.Join(root, "tmp", "19.8.14")
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(now), 0o755)
			return p
		}, ""},
	} {
		if !c.exe && runtime.GOOS == "windows" {
			continue // a link needs a right there
		}
		root := filepath.Join(t.TempDir(), "omp")
		layTern(t, root, "19.8.14", c.exe, now)
		if got := ternVersion(c.do(root)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
