package appdir

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Linux and macOS keep the runtimes out of the cache (#8376, #11615).
func TestRuntimeMigration(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) { checkRuntimeMigration(t, goos) })
	}
}

// Windows keeps them in the cache: a folder whose .exe runs can't be moved.
func TestRuntimesStayInWindowsCache(t *testing.T) {
	t.Cleanup(UseRuntimesOS("windows"))
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	UseExecutable("")
	t.Cleanup(func() { UseExecutable("") })
	p := touch(t, filepath.Join(Cache(), "bun", "runtime"))
	if got := Runtime("bun"); got != filepath.Dir(p) {
		t.Fatalf("folder = %s, want %s", got, filepath.Dir(p))
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}

func checkRuntimeMigration(t *testing.T, goos string) {
	t.Helper()
	t.Cleanup(UseRuntimesOS(goos))
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	UseExecutable("")
	t.Cleanup(func() { UseExecutable("") })
	t.Run("existing destination", func(t *testing.T) {
		old := touch(t, filepath.Join(Cache(), "existing", "old"))
		want := filepath.Join(Runtimes(), "existing")
		touch(t, filepath.Join(want, "new"))
		if got := Runtime("existing"); got != want {
			t.Fatalf("folder = %s", got)
		}
		if _, err := os.Stat(old); err != nil {
			t.Fatalf("old copy removed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(want, "old")); !os.IsNotExist(err) {
			t.Fatal("existing destination was merged over")
		}
	})
	t.Run("blocked destination", func(t *testing.T) {
		old := filepath.Join(Cache(), "blocked")
		touch(t, filepath.Join(old, "runtime"))
		touch(t, filepath.Join(Runtimes(), "parent"))
		if err := moveRuntime(old, filepath.Join(Runtimes(), "parent", "blocked")); err == nil {
			t.Fatal("blocked parent accepted")
		}
		if _, err := os.Stat(filepath.Join(old, "runtime")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("file destination", func(t *testing.T) {
		old := filepath.Join(Cache(), "file-destination", "runtime")
		touch(t, old)
		touch(t, filepath.Join(Runtimes(), "file-destination"))
		if got := Runtime("file-destination"); got != filepath.Dir(old) {
			t.Fatalf("file destination selected %s", got)
		}
		if _, err := os.Stat(old); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("relative config", func(t *testing.T) {
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("XDG_CONFIG_HOME", "relative")
		if got := Runtimes(); got != filepath.Join(home, ".config", "magpie", "runtimes") {
			t.Fatalf("relative config used: %s", got)
		}
	})
	t.Run("failed migration uses old copy", func(t *testing.T) {
		old := filepath.Join(Cache(), "fallback")
		touch(t, filepath.Join(old, "runtime"))
		blocked := touch(t, filepath.Join(home, "blocked-config"))
		t.Setenv("XDG_CONFIG_HOME", blocked)
		if got := Runtime("fallback"); got != old {
			t.Fatalf("failed migration selected %s, want %s", got, old)
		}
		if _, err := os.Stat(filepath.Join(old, "runtime")); err != nil {
			t.Fatal(err)
		}
		// a failed move, a ~100MB copy across disks, isn't tried again on
		// every call: this magpie keeps the old folder until it starts again
		if err := os.Remove(blocked); err != nil {
			t.Fatal(err)
		}
		if got := Runtime("fallback"); got != old {
			t.Fatalf("second call selected %s, want the old %s until the next start", got, old)
		}
		if _, err := os.Stat(filepath.Join(old, "runtime")); err != nil {
			t.Fatalf("second call moved the runtime: %v", err)
		}
	})
	t.Run("portable", func(t *testing.T) {
		if runtime.GOOS != "linux" || goos != "linux" {
			t.Skip("where a portable magpie keeps its data is judged by each system (Resolve): this one checks Linux's")
		}
		exe := filepath.Join(home, "portable", "magpie")
		touch(t, exe)
		touch(t, filepath.Join(filepath.Dir(exe), MarkerName))
		UseExecutable(exe)
		defer UseExecutable("")
		want := filepath.Join(home, "portable", "data", "cache")
		if got := Runtimes(); got != want {
			t.Fatalf("portable root = %s", got)
		}
	})
}

func TestRuntimeMigrationAcrossFilesystems(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux cross-filesystem migration")
	}
	other, err := os.MkdirTemp("/dev/shm", "magpie-runtime-test-*")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(other)
	from := filepath.Join(t.TempDir(), "old")
	p := touch(t, filepath.Join(from, "1.4.2", "magpie-bun"))
	if err := os.Symlink("magpie-bun", filepath.Join(filepath.Dir(p), "bun")); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(other, "bun")
	if err := moveRuntime(from, to); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(to, "1.4.2", "magpie-bun")
	if b, err := os.ReadFile(got); err != nil || string(b) != "x" {
		t.Fatalf("copied runtime = %q, %v", b, err)
	}
	if fi, err := os.Stat(got); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("executable mode lost: %v", err)
	}
	if link, err := os.Readlink(filepath.Join(filepath.Dir(got), "bun")); err != nil || link != "magpie-bun" {
		t.Fatalf("symlink = %q, %v", link, err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("old copy left after migration: %v", err)
	}
}
