package sessions

import (
	"os"
	"path/filepath"
	"testing"
)

// #10954: DSH NEXT and DSH Desktop let users relocate their data directory
// outside ~/.dsh via desktop-next-location.json (or DSH_DESKTOP_NEXT_HOME) and
// data-directory/state.json. DshDirIn follows those records while keeping an
// explicit DSH_HOME highest priority.
func TestDshDirInCustomDataDirectory(t *testing.T) {
	home := t.TempDir()
	appData := t.TempDir()
	noEnv := func(string) string { return "" }

	// Default: ~/.dsh
	if got := DshDirIn("darwin", home, appData, noEnv); got != filepath.Join(home, ".dsh") {
		t.Fatalf("default = %q", got)
	}

	// DSH_DESKTOP_NEXT_HOME fallback when no location file exists
	nextEnvDir := filepath.Join(home, "env-dsh")
	if got := DshDirIn("darwin", home, appData, func(k string) string {
		if k == "DSH_DESKTOP_NEXT_HOME" {
			return nextEnvDir
		}
		return ""
	}); got != nextEnvDir {
		t.Fatalf("DSH_DESKTOP_NEXT_HOME = %q, want %q", got, nextEnvDir)
	}

	// DSH Desktop stable state.json (version 1)
	// The files live on the test host, but their contents name macOS paths.
	const desktopDir = "/Users/test/desktop-dsh"
	statePath := filepath.Join(appData, "DSH Desktop", "data-directory", "state.json")
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte(`{"version":1,"activeHome":"`+desktopDir+`","previousHome":null,"generation":2,"updatedAt":"2026-12-21T00:00:00.000Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := DshDirIn("darwin", home, appData, noEnv); got != desktopDir {
		t.Fatalf("DSH Desktop state.json = %q, want %q", got, desktopDir)
	}

	// DSH NEXT desktop-next-location.json wins over DSH_DESKTOP_NEXT_HOME and default
	nextLocPath := filepath.Join(appData, "DSH NEXT", "home", "desktop-next-location.json")
	if err := os.MkdirAll(filepath.Dir(nextLocPath), 0o700); err != nil {
		t.Fatal(err)
	}
	const nextChosen = "/Users/test/moved-next-dsh"
	if err := os.WriteFile(nextLocPath, []byte(`{"home":"`+nextChosen+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := DshDirIn("darwin", home, appData, func(k string) string {
		if k == "DSH_DESKTOP_NEXT_HOME" {
			return nextEnvDir
		}
		return ""
	}); got != nextChosen {
		t.Fatalf("DSH NEXT location = %q, want %q", got, nextChosen)
	}

	// Windows drive-letter path in desktop-next-location.json
	if err := os.WriteFile(nextLocPath, []byte(`{"home":"D:\\MyData\\.dsh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := DshDirIn("windows", home, appData, noEnv); got != `D:\MyData\.dsh` {
		t.Fatalf("Windows DSH NEXT location = %q, want D:\\MyData\\.dsh", got)
	}

	// Explicit DSH_HOME still overrides everything
	explicit := filepath.Join(home, "explicit-dsh")
	if got := DshDirIn("windows", home, appData, func(k string) string {
		if k == "DSH_HOME" {
			return explicit
		}
		return ""
	}); got != explicit {
		t.Fatalf("explicit DSH_HOME = %q, want %q", got, explicit)
	}

	// Relative / invalid location falls through cleanly to DSH Desktop state.json
	if err := os.WriteFile(nextLocPath, []byte(`{"home":"relative/path"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := DshDirIn("darwin", home, appData, noEnv); got != desktopDir {
		t.Fatalf("invalid next location should fall through to desktop state.json: got %q, want %q", got, desktopDir)
	}
}
