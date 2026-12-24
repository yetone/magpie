//go:build linux

package awake

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// A helper refused by polkit holds nothing and must be reaped before
// takeHold reports the refusal (#8482), ported from ggbdpq's issue patch
func TestTakeHoldReportsARefusedHelper(t *testing.T) {
	dir := t.TempDir()
	pidf := filepath.Join(dir, "pid")
	script := "#!/bin/sh\necho $$ > '" + pidf + "'\necho 'Failed to inhibit: Access denied' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	nobodyTells(t)

	release, err := takeHold(false)
	if release != nil {
		defer release()
	}
	if err == nil {
		t.Fatal("takeHold took a hold though the helper quit at once")
	}
	if !strings.Contains(err.Error(), "Access denied") {
		t.Fatalf("the error doesn't say why the helper quit: %v", err)
	}
	b, rerr := os.ReadFile(pidf)
	if rerr != nil {
		t.Fatal(rerr)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		t.Fatalf("invalid helper pid %q: %v", b, err)
	}
	var ws syscall.WaitStatus
	if got, werr := syscall.Wait4(pid, &ws, syscall.WNOHANG, nil); werr != syscall.ECHILD {
		t.Fatalf("the refused helper was not reaped: Wait4 = %d, %v", got, werr)
	}
}
