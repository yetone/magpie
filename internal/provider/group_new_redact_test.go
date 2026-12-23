package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// newRedactHome is a magpie where a and b both serve x, so magpie finds a
// group of it, and only a serves y.
func newRedactHome(t *testing.T) {
	t.Helper()
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []Provider{
		{ID: "a", Name: "a", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}},
		{ID: "b", Name: "b", Key: "k", Chat: "http://127.0.0.1:2/v1", Models: []string{"x"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
}

func newGroupsMasked(t *testing.T, on bool) {
	t.Helper()
	s := settings.Load()
	s.RedactNewGroups = on
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// redactOf is group id's masking as it is stored, never as it is read.
func redactOf(t *testing.T, id string) string {
	t.Helper()
	gs, err := StoredGroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		if g.ID == id && !g.Hidden {
			return g.Redact
		}
	}
	t.Fatalf("no stored group %s", id)
	return ""
}

func saveOf(t *testing.T, g Group) {
	t.Helper()
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}

// A routing group starts as Settings say new ones do (RedactNewGroups,
// bxgz233 on X) and only as it is made: one that says how it is masked is
// saved as it says, Follow providers included, and the groups there are
// don't change with the setting, nor when saved by a caller that says
// nothing of masking.
func TestNewGroupStartsMasked(t *testing.T) {
	newRedactHome(t)
	saveOf(t, Group{ID: "before", Members: []string{"a/y"}})
	if got := redactOf(t, "before"); got != "" {
		t.Fatalf("made with the setting off: %q", got)
	}

	newGroupsMasked(t, true)
	if got := redactOf(t, "before"); got != "" {
		t.Fatalf("turning the setting on changed a group there was: %q", got)
	}
	saveOf(t, Group{ID: "before", Name: "Edited", Members: []string{"a/x"}})
	if got := redactOf(t, "before"); got != "" {
		t.Fatalf("an edit of a group there was took the setting: %q", got)
	}

	for _, tc := range []struct{ id, says, want string }{
		{"silent", "", RedactOn},
		{"follows", RedactFollow, ""},
		{"masked", RedactOn, RedactOn},
		{"written", RedactOff, RedactOff},
	} {
		saveOf(t, Group{ID: tc.id, Members: []string{"a/y"}, Redact: tc.says})
		if got := redactOf(t, tc.id); got != tc.want {
			t.Errorf("made saying %q: %q, want %q", tc.says, got, tc.want)
		}
	}
	// the pick stays through the saves after it
	saveOf(t, Group{ID: "follows", Name: "Follows", Members: []string{"a/x"}})
	if got := redactOf(t, "follows"); got != "" {
		t.Errorf("Follow providers, picked as it was made, came back as %q", got)
	}
	// one named and given no id, as the TUI makes it
	saveOf(t, Group{Name: "From the TUI", Members: []string{"a/y"}})
	if got := redactOf(t, "from-the-tui"); got != RedactOn {
		t.Errorf("made by name alone: %q", got)
	}

	newGroupsMasked(t, false)
	if got := redactOf(t, "silent"); got != RedactOn {
		t.Errorf("turning the setting off changed a group there was: %q", got)
	}
}

// What a check of a group says is what saving it does.
func TestCheckGroupSaysHowANewGroupIsMasked(t *testing.T) {
	newRedactHome(t)
	newGroupsMasked(t, true)
	g, err := CheckGroup(Group{ID: "new", Members: []string{"a/y"}})
	if err != nil || g.Redact != RedactOn {
		t.Fatalf("%q %v", g.Redact, err)
	}
}

// A group magpie found is there already: changed by the user, it goes on
// following its providers. One removed and made again is a new one.
func TestFoundGroupKeepsFollowingProviders(t *testing.T) {
	newRedactHome(t)
	newGroupsMasked(t, true)
	var found Group
	for _, g := range Groups() {
		if g.Auto {
			found = g
		}
	}
	if found.ID == "" || found.Redact != "" {
		t.Fatalf("found %+v", found)
	}
	mine := found
	mine.Auto, mine.Name = false, "Mine"
	saveOf(t, mine)
	if got := redactOf(t, found.ID); got != "" {
		t.Fatalf("a found group changed by the user: %q", got)
	}

	if err := DeleteGroup(found.ID); err != nil { // the user's, then the found one
		t.Fatal(err)
	}
	for _, g := range Groups() {
		if g.ID == found.ID {
			if err := DeleteGroup(found.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	saveOf(t, Group{ID: found.ID, Name: "Again", Members: []string{"a/y"}})
	if got := redactOf(t, found.ID); got != RedactOn {
		t.Fatalf("made again after it was removed: %q", got)
	}
}

// A copy, an earlier version, a rename and a backup carry what the group
// had, whatever new groups start as.
func TestCarriedGroupsKeepTheirMasking(t *testing.T) {
	newRedactHome(t)
	saveOf(t, Group{ID: "plain", Name: "Plain", Members: []string{"a/y"}})
	saveOf(t, Group{ID: "written", Name: "Written", Members: []string{"a/y"}, Redact: RedactOff})
	newGroupsMasked(t, true)

	for from, want := range map[string]string{"plain": "", "written": RedactOff} {
		c, err := CopyGroup(from, "Copy of "+from)
		if err != nil {
			t.Fatal(err)
		}
		if got := redactOf(t, c.ID); got != want {
			t.Errorf("a copy of %s: %q, want %q", from, got, want)
		}
	}

	saveOf(t, Group{ID: "plain", Name: "Plain", Members: []string{"a/x"}, Redact: RedactOn})
	if err := RestoreGroup("plain", 1); err != nil {
		t.Fatal(err)
	}
	if got := redactOf(t, "plain"); got != "" {
		t.Errorf("its first version restored: %q", got)
	}
	if err := RenameGroup("plain", "renamed"); err != nil {
		t.Fatal(err)
	}
	if got := redactOf(t, "renamed"); got != "" {
		t.Errorf("renamed: %q", got)
	}
	if err := RestoreGroups([]Group{{ID: "backed-up", Name: "Backed up", Members: []string{"a/y"}}}); err != nil {
		t.Fatal(err)
	}
	if got := redactOf(t, "backed-up"); got != "" {
		t.Errorf("from a backup: %q", got)
	}
}

// A shared text never says how a group is masked and a template doesn't
// either: added, they are new groups. Put over one of the user's, a
// shared group leaves how that one is masked.
func TestImportedAndTemplateGroupsStartMasked(t *testing.T) {
	newRedactHome(t)
	saveOf(t, Group{ID: "team", Name: "Team", Members: []string{"a/y"}, Redact: RedactOff})
	text, err := ShareGroup("team")
	if err != nil {
		t.Fatal(err)
	}
	saveOf(t, Group{ID: "team", Name: "Team", Members: []string{"a/y"}, Redact: RedactFollow})
	newGroupsMasked(t, true)

	over, err := ImportGroupOver(text)
	if err != nil {
		t.Fatal(err)
	}
	if got := redactOf(t, over.ID); over.ID != "team" || got != "" {
		t.Errorf("over the user's: %s %q", over.ID, got)
	}
	added, err := ImportGroup(text)
	if err != nil {
		t.Fatal(err)
	}
	if got := redactOf(t, added.ID); added.ID == "team" || got != RedactOn {
		t.Errorf("imported beside it: %s %q", added.ID, got)
	}
}

func TestTemplateGroupStartsMasked(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	newGroupsMasked(t, true)
	g, err := AddTemplate(TemplateSmart, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := redactOf(t, g.ID); got != RedactOn {
		t.Errorf("made from a template: %q", got)
	}
}

// Settings that can't be read don't say the setting is off: a group that
// says nothing of masking isn't made, rather than made to go as written.
// One that says, and a change to one there is, need no settings.
func TestNewGroupNeedsSettingsItCanRead(t *testing.T) {
	newRedactHome(t)
	saveOf(t, Group{ID: "there", Members: []string{"a/y"}})
	file := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "magpie", "settings.json")
	if err := os.WriteFile(file, []byte(`{"redactNewGroups": tru`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "silent", Members: []string{"a/y"}}); err == nil {
		t.Errorf("made as %q with settings.json unreadable", redactOf(t, "silent"))
	}
	saveOf(t, Group{ID: "says", Members: []string{"a/y"}, Redact: RedactOn})
	saveOf(t, Group{ID: "there", Name: "There", Members: []string{"a/x"}})
}
