//go:build !darwin && !windows && !android

package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A terminal build on Linux can't tell which program elsewhere is the app,
// so `magpie autostart on` from it says so and writes nothing; a package's
// own entry, which starts the app, still counts (#5308).
func TestTerminalBuildOnLinuxWritesNoTray(t *testing.T) {
	sys := sandbox(t)
	t.Setenv("APPIMAGE", "")
	cli := filepath.Join(t.TempDir(), "magpie")
	writeEntry(t, cli, "")
	was, wasGUI := executable, guiBuild
	t.Cleanup(func() { executable, guiBuild = was, wasGUI })
	executable = func() (string, error) { return cli, nil }
	guiBuild = false

	if err := Set(true); !errors.Is(err, ErrNoApp) {
		t.Fatalf("on from a terminal build: %v; want ErrNoApp", err)
	}
	if _, err := os.Stat(record()); !os.IsNotExist(err) {
		t.Fatal("on from a terminal build wrote an entry")
	}
	writeEntry(t, filepath.Join(sys, "autostart", "magpie.desktop"), shipped)
	if err := Set(true); err != nil {
		t.Fatalf("on with the package's entry: %v", err)
	}
	if Enabled() != On {
		t.Fatal("the package's entry reads off")
	}
	if _, err := os.Stat(record()); !os.IsNotExist(err) {
		t.Fatal("on from a terminal build wrote its own path over the package's entry")
	}
}
