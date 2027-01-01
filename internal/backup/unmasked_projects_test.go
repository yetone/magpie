package backup

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The projects sent unmasked (#10565) are folders of one computer: a backup
// doesn't carry them, and one that names a folder all the same (made by hand,
// or by another version) unmasks nothing where it is put back and takes
// nothing off the list there.
func TestUnmaskedProjectsStayOnTheirComputer(t *testing.T) {
	home(t)
	list := func(dirs ...string) {
		t.Helper()
		if err := settings.Edit(func(s *settings.Settings) error {
			s.Redact, s.UnmaskedProjects = true, dirs
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	list("/work/theirs")
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	if b.Settings == nil || !b.Settings.Redact {
		t.Fatalf("the backup holds no settings: %+v", b.Settings)
	}
	if raw, err := json.Marshal(b); err != nil || strings.Contains(string(raw), "/work/theirs") {
		t.Fatalf("the backup names the folder: %v", err)
	}
	b.Settings.UnmaskedProjects = []string{"/work/theirs"}

	home(t) // another computer, with nothing listed
	if _, err := Restore(b, Parts{Settings: true}); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); !s.Redact || len(s.UnmaskedProjects) != 0 {
		t.Fatalf("after the restore: masking %v, unmasked %q", s.Redact, s.UnmaskedProjects)
	}
	list("/work/mine") // and with one of its own
	if _, err := Restore(b, Parts{Settings: true}); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().UnmaskedProjects; !slices.Equal(got, []string{"/work/mine"}) {
		t.Fatalf("the restore made the list %q", got)
	}
}
