package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
)

// A build without magpie's Google client (davsync's gdriveClientID unset,
// as every build is until one is registered) offers no Google Drive:
// magpie drive refuses before anything is asked or saved, the main help
// leaves it out, and the other kinds' messages don't send anyone to it.
func TestDriveCmdWithoutClient(t *testing.T) {
	webdavHome(t)
	if davsync.GDriveAvailable() {
		t.Skip("a build with a Google client")
	}
	for _, args := range [][]string{nil, {"on"}, {"on", "folder=Backups"}, {"set", "keys=no"}, {"now"}, {"off"}, {"preview"}} {
		if err := driveCmd(args); err == nil || !strings.Contains(err.Error(), "can't sign in to Google Drive") {
			t.Errorf("magpie drive %v: %v", args, err)
		}
	}
	if _, ok := davsync.Load(); ok {
		t.Fatal("sync turned on")
	}
	if out, err := printed(t, func() error { return driveCmd([]string{"help"}) }); err != nil || !strings.Contains(out, "magpie drive on [folder=…]") {
		t.Fatalf("help: %v %q", err, out)
	}
	if strings.Contains(mainUsage(), "magpie drive") || !strings.Contains(mainUsage(), "magpie azure [on") {
		t.Fatalf("the main help offers Drive:\n%s", mainUsage())
	}
	if !strings.Contains(usage, "  magpie drive [on") {
		t.Fatal("the usage line mainUsage leaves out isn't there to leave out")
	}
	// a gdrive:// address given to another kind
	if err := webdavCmd([]string{"on", "gdrive://ada@example.com/Backups"}); err == nil || !strings.Contains(err.Error(), "magpie drive on") {
		t.Fatalf("a Drive address to magpie webdav: %v", err)
	}
}
