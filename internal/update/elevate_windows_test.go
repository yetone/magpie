package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"

	"golang.org/x/sys/windows"
)

// While Windows asks the user, nothing can put another script in place of
// the one that will run as administrator (#8048), and cmd.exe still runs
// it.
func TestHeldScript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "magpie-elevated-1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "run.cmd")
	h, err := heldScript(script, "@echo off\r\necho mine\r\necho still mine\r\n")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(dir), "other.cmd")
	if err := os.WriteFile(other, []byte("@echo theirs\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.WriteFile(script, []byte("@echo theirs\r\n"), 0o600) == nil {
		t.Error("written over")
	}
	if os.Rename(other, script) == nil {
		t.Error("replaced")
	}
	if os.Remove(script) == nil {
		t.Error("removed")
	}
	if os.Rename(dir, dir+"-was") == nil {
		t.Error("its folder was taken away")
	}
	out, err := proc.Command(proc.ComSpec(), "/d", "/s", "/c", script).CombinedOutput()
	if got := strings.Fields(string(out)); err != nil || strings.Join(got, " ") != "mine still mine" {
		t.Errorf("cmd.exe said %q (%v)", out, err)
	}
	windows.CloseHandle(h)
	if err := os.RemoveAll(dir); err != nil {
		t.Errorf("left behind: %v", err)
	}
}
