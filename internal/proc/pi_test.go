package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// piHome is a home with no pi, and none on PATH either; it gives the
// folder Pi's install script keeps Pi in.
func piHome(t *testing.T) (home, agent string) {
	t.Helper()
	home = t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home, "PATH": t.TempDir(), "PI_CODING_AGENT_DIR": "", "XDG_DATA_HOME": "",
		"LOCALAPPDATA": filepath.Join(home, "AppData", "Local"), "APPDATA": filepath.Join(home, "AppData", "Roaming"),
	} {
		t.Setenv(k, v)
	}
	Forget()
	t.Cleanup(Forget)
	return home, filepath.Join(home, ".pi", "agent")
}

// huoxin on X: magpie didn't find a Pi installed by Pi's own script. With no
// better folder on PATH its pi is in ~/.pi/agent/bin alone, which only the
// user's terminal is told of.
func TestPiInstallersFoundOffPath(t *testing.T) {
	home, agent := piHome(t)
	if got := FindTool("pi"); got != "" {
		t.Fatalf("a pi before one is installed: %q", got)
	}
	ran := filepath.Join(home, "ran")
	bin := testenv.LayPi(t, agent, "1.11.0", "#!/bin/sh\ntouch '"+ran+"'\necho 0.1.0\n")
	Forget()
	if got := FindTool("pi"); got != bin {
		t.Fatalf("FindTool(pi) = %q, want the installer's %q", got, bin)
	}
	if got := Version(bin); got != "1.11.0" {
		t.Errorf("its version read as %q, want 1.11.0", got)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("pi was run to say its version")
	}
	// a release put in by pi update: the launcher is the same file
	testenv.LayPi(t, agent, "1.12.0", "#!/bin/sh\n")
	if got := Version(bin); got != "1.12.0" {
		t.Errorf("after pi update its version read as %q, want 1.12.0", got)
	}

	// Pi downloads its own fd and rg into the folder: they are Pi's
	for _, name := range []string{"rg", "fd"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(bin), name), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	Forget()
	for _, name := range []string{"rg", "fd"} {
		if got := FindTool(name); got != "" {
			t.Errorf("Pi's own %s taken for the user's: %q", name, got)
		}
		if got := FindTools(name); len(got) != 0 {
			t.Errorf("Pi's own %s taken for the user's: %q", name, got)
		}
	}
	UserPath()
	if slices.Contains(filepath.SplitList(os.Getenv("PATH")), filepath.Dir(bin)) {
		t.Error("Pi's folder was put on magpie's PATH")
	}

	// one the user installed comes before it, off PATH or on it
	name := filepath.Base(bin)
	mine := filepath.Join(home, ".local", "bin", name)
	testenv.Program(t, mine, "#!/bin/sh\necho 0.73.1\n")
	Forget()
	if got, want := FindTools("pi"), []string{mine, bin}; !slices.Equal(got, want) {
		t.Errorf("FindTools(pi) = %q, want %q", got, want)
	}
	if got := FindTool("pi"); got != mine {
		t.Errorf("FindTool(pi) = %q, want the user's own %q", got, mine)
	}
}

// PI_CODING_AGENT_DIR moves the folder; the folders Pi can't be kept in
// give nothing.
func TestPiInstallersFolder(t *testing.T) {
	home, _ := piHome(t)
	for _, c := range []struct{ dir, at string }{
		{filepath.Join(home, "work", "pi"), filepath.Join(home, "work", "pi")},
		{"~/pi two", filepath.Join(home, "pi two")},
		{"~", home},
		{"pi/agent", ""},
	} {
		t.Setenv("PI_CODING_AGENT_DIR", c.dir)
		bin := ""
		if c.at != "" {
			bin = testenv.LayPi(t, c.at, "1.11.0", "#!/bin/sh\n")
		}
		Forget()
		if got := FindTool("pi"); got != bin {
			t.Errorf("PI_CODING_AGENT_DIR=%q: %q, want %q", c.dir, got, bin)
		}
	}
}

// A pi is by its path only while no PATH has it: from Pi's own folder.
func TestPiOffPath(t *testing.T) {
	home, agent := piHome(t)
	if got := PiOffPath(); got != "" {
		t.Fatalf("with no pi: %q", got)
	}
	bin := testenv.LayPi(t, agent, "1.11.0", "#!/bin/sh\n")
	Forget()
	if got := PiOffPath(); got != bin {
		t.Fatalf("PiOffPath() = %q, want %q", got, bin)
	}
	was := os.Getenv("PATH")
	t.Setenv("PATH", was+string(os.PathListSeparator)+filepath.Dir(bin))
	Forget()
	if got := PiOffPath(); got != "" {
		t.Errorf("with its folder on PATH: %q", got)
	}
	t.Setenv("PATH", was)
	testenv.Program(t, filepath.Join(home, ".bun", "bin", filepath.Base(bin)), "#!/bin/sh\n")
	Forget()
	if got := PiOffPath(); got != "" {
		t.Errorf("with the user's own in ~/.bun/bin: %q", got)
	}
}

// The version is current-version's while the folder is the installer's and
// whole, as the launcher and pi update take it.
func TestPiManagedVersion(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(agent, bin string) string // changes it, and gives the pi asked
		want string
	}{
		{"as installed", func(_, bin string) string { return bin }, "1.11.0"},
		{"a marker with a BOM", func(agent, bin string) string {
			at := filepath.Join(agent, "install", "managed-install.json")
			b, _ := os.ReadFile(at)
			os.WriteFile(at, append([]byte("\xef\xbb\xbf"), b...), 0o644)
			return bin
		}, "1.11.0"},
		{"no marker", func(agent, bin string) string {
			os.Remove(filepath.Join(agent, "install", "managed-install.json"))
			return bin
		}, ""},
		{"another's marker", func(agent, bin string) string {
			os.WriteFile(filepath.Join(agent, "install", "managed-install.json"), []byte(`{"kind":"other"}`), 0o644)
			return bin
		}, ""},
		{"no current-version", func(agent, bin string) string {
			os.Remove(filepath.Join(agent, "install", "current-version"))
			return bin
		}, ""},
		{"a version that is a path", func(agent, bin string) string {
			os.WriteFile(filepath.Join(agent, "install", "current-version"), []byte("../releases/1.11.0\n"), 0o644)
			return bin
		}, ""},
		{"the folder above", func(agent, bin string) string {
			os.WriteFile(filepath.Join(agent, "install", "current-version"), []byte("..\n"), 0o644)
			return bin
		}, ""},
		{"a release that is gone", func(agent, bin string) string {
			os.WriteFile(filepath.Join(agent, "install", "current-version"), []byte("1.12.0\n"), 0o644)
			return bin
		}, ""},
		{"another program of the folder", func(_, bin string) string {
			return filepath.Join(filepath.Dir(bin), "rg")
		}, ""},
	} {
		agent := filepath.Join(t.TempDir(), "agent")
		bin := testenv.LayPi(t, agent, "1.11.0", "#!/bin/sh\n")
		if got := PiManagedVersion(c.do(agent, bin)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The other agents whose install script puts the command in a folder of its
// own, which a magpie started before the install, or by a service, has on
// no PATH: each is found there, for its own command only, after one the
// user put elsewhere.
func TestInstallersOwnFolders(t *testing.T) {
	home, _ := piHome(t)
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	for name, dir := range map[string]string{"opencode": ".opencode", "mimo": ".mimocode", "kimi": ".kimi-code", "ante": ".ante"} {
		at := filepath.Join(home, dir, "bin", name+exe)
		if got := FindTool(name); got != "" {
			t.Fatalf("%s before it is installed: %q", name, got)
		}
		testenv.Program(t, at, "#!/bin/sh\n")
		other := filepath.Join(filepath.Dir(at), "other-"+name+exe)
		testenv.Program(t, other, "#!/bin/sh\n")
		Forget()
		if got := FindTool(name); got != at {
			t.Errorf("FindTool(%s) = %q, want its installer's %q", name, got, at)
		}
		if got := FindTool("other-" + name); got != "" {
			t.Errorf("another command was looked for in %s's folder: %q", name, got)
		}
		UserPath()
		if slices.Contains(filepath.SplitList(os.Getenv("PATH")), filepath.Dir(at)) {
			t.Errorf("%s's folder was put on magpie's PATH", name)
		}
		mine := filepath.Join(home, ".bun", "bin", name+exe)
		testenv.Program(t, mine, "#!/bin/sh\n")
		Forget()
		if got := FindTool(name); got != mine {
			t.Errorf("FindTool(%s) = %q, want the user's own %q", name, got, mine)
		}
	}
}
