package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

// #10954: after DSH NEXT relocates its data directory in Settings,
// <appData>/DSH NEXT/home/desktop-next-location.json names the new home.
// dsh(home) wires that moved directory rather than ~/.dsh.
func TestDshFollowsDSHNextMovedDataDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DSH_HOME", "")
	t.Setenv("DSH_DESKTOP_NEXT_HOME", "")
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	moved := filepath.Join(home, "custom-dsh-data")
	desktopPatch := filepath.Join(moved, "profiles", "desktop", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(desktopPatch), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(desktopPatch, []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	appData := sessions.PIDesktopAppData(runtime.GOOS, home)
	locPath := filepath.Join(appData, "DSH NEXT", "home", "desktop-next-location.json")
	if err := os.MkdirAll(filepath.Dir(locPath), 0o700); err != nil {
		t.Fatal(err)
	}
	// JSON-escape backslashes on Windows
	escaped := strings.ReplaceAll(moved, `\`, `\\`)
	if err := os.WriteFile(locPath, []byte(`{"home":"`+escaped+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	a := dsh(home)
	if a.Dir != moved {
		t.Fatalf("dsh.Dir = %q, want moved dir %q", a.Dir, moved)
	}
	if a.Path != desktopPatch {
		t.Fatalf("dsh.Path = %q, want %q", a.Path, desktopPatch)
	}
}

// A wiring round and a settings read may see different roots. A hit must
// return a path for the caller's root, even as the other root replaces it.
func TestDshPathUnderConcurrentRoots(t *testing.T) {
	path := dshPathUnder("locations.json")
	var wg sync.WaitGroup
	for _, root := range []string{t.TempDir(), t.TempDir()} {
		wg.Go(func() {
			want := filepath.Join(root, "locations.json")
			for range 100 {
				if got := path(root); got != want {
					t.Errorf("got %q, want %q", got, want)
					return
				}
			}
		})
	}
	wg.Wait()
}
