package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/appdir"
)

// With the temporary folder on a drive, where every account on the computer
// may write, Claude Code never runs in a folder another could have put a
// CLAUDE.md or settings in: the plain claude-work there is left alone, and
// magpie's own lets no one else in.
func TestClaudeWorkDirOnASharedDrive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TEMP", home)
	t.Setenv("TMP", home)
	if got, err := claudeWorkDir(); err != nil || got != filepath.Join(home, "claude-work") {
		t.Fatalf("in the profile: %s %v", got, err)
	}

	d := filepath.Join(home, "drive")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	// what Windows gives everyone on a drive other than the profile's
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;0x1301bf;;;AU)(A;OICIIO;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(d, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEMP", d)
	t.Setenv("TMP", d)
	if err := os.Mkdir(filepath.Join(d, "claude-work"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "claude-work", "CLAUDE.md"), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}

	work, err := claudeWorkDir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(work), "claude-work-") || appdir.Shared(work) {
		t.Errorf("runs work in %s, shared %v", work, appdir.Shared(work))
	}
	if again, err := claudeWorkDir(); again != work || err != nil {
		t.Errorf("the next run works in %s, not %s: %v", again, work, err)
	}
	run, done, err := oneOffDir()
	if err != nil || run != work {
		t.Fatalf("%s %v", run, err)
	}
	done()

	// another account made it first, for all to write in
	if err := os.Remove(work); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := claudeWorkDir(); err == nil {
		t.Errorf("%s is used, open to all", got)
	}
	run, done, err = oneOffDir()
	if err != nil || appdir.Shared(run) {
		t.Errorf("the run's own folder %s: %v, shared %v", run, err, appdir.Shared(run))
	}
	done()
}
