package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/library"
)

// TheMist016 on X: a skill changed on one server didn't reach the other,
// and magpie webdav said only "synced". Settings names the skills whose
// files are too big to sync; a computer with no window has only this.
func TestWebdavCmdSkillTooBig(t *testing.T) {
	webdavHome(t)
	srv := newDAVServer(t, "pw")
	for _, name := range []string{"small", "mine"} {
		if _, err := library.CreateSkill(name, "my own", nil); err != nil {
			t.Fatal(err)
		}
	}
	big := filepath.Join(library.Dir(), "skills", "mine", "big.bin")
	if err := os.WriteFile(big, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, 17<<20); err != nil { // past a file's 16 MiB
		t.Fatal(err)
	}
	piped(t, "pw", "correct horse")
	if err := webdavCmd([]string{"on", srv.url, "user=me"}); err != nil {
		t.Fatal(err)
	}
	status := func() string {
		t.Helper()
		if err := webdavCmd([]string{"now"}); err != nil {
			t.Fatal(err)
		}
		out, err := stdoutOf(t, func() error { return webdavCmd(nil) })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := status(); !strings.Contains(out, "files too big to sync stay on this computer only, in: mine\n") {
		t.Errorf("the status doesn't name the skill left behind:\n%s", out)
	}
	// it fits now: nothing to say, nothing said
	if err := os.Truncate(big, 1<<10); err != nil {
		t.Fatal(err)
	}
	if out := status(); strings.Contains(out, "too big") {
		t.Errorf("every file went, and the status still says:\n%s", out)
	}
}

// A skill the other computer has from its source and this one couldn't
// fetch is said too, one that would break the line quoted.
func TestWebdavLibraryLines(t *testing.T) {
	out, err := stdoutOf(t, func() error {
		libraryLines(davsync.View{
			LibraryLeft:     []string{"mine", "two\nlines"},
			LibraryProblems: []string{"pdf: not fetched from its source on this computer yet (Update tries again): no git"},
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "  files too big to sync stay on this computer only, in: mine, \"two\\nlines\"\n" +
		"  skill pdf: not fetched from its source on this computer yet (Update tries again): no git\n"
	if out != want {
		t.Errorf("said\n%swant\n%s", out, want)
	}
}
