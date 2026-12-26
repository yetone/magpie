package tuidrive

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The console beside a portable magpie is run as the user: one another
// account of the computer put there, on a drive everyone may write to, or
// put a file of its own in, isn't.
func TestProgramConsoleFromAnotherAccount(t *testing.T) {
	made := func() (exe, dir, dll string) {
		top := t.TempDir()
		testenv.AsOnADrive(t, top)
		exe, dir = filepath.Join(top, "magpie.exe"), filepath.Join(top, "conpty")
		dll = filepath.Join(dir, "conpty.dll")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{exe, dll, filepath.Join(dir, "OpenConsole.exe")} {
			if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return exe, dir, dll
	}
	exe, dir, dll := made()
	if got := besideConPTY(exe); got != dir {
		t.Fatalf("the user's own console isn't used: %q", got)
	}
	testenv.GiveToGuest(t, dll)
	if got := besideConPTY(exe); got != "" {
		t.Errorf("another account's conpty.dll is loaded from %s", got)
	}
	exe, dir, _ = made()
	testenv.GiveToGuest(t, dir)
	if got := besideConPTY(exe); got != "" {
		t.Errorf("another account's folder is loaded from: %s", got)
	}
}
