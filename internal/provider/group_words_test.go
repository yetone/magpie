package provider

import (
	"strings"
	"testing"
)

// A share says what it is in its description: the note is the user's own,
// and never goes out inside the group.
func TestPublicGroupLeavesTheNoteOut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	if err := SaveGroup(Group{ID: "mine", Name: "Mine", Note: "the boss's card", Members: []string{"claude/x"}}); err != nil {
		t.Fatal(err)
	}
	s, err := PublicGroup("mine")
	if err != nil || s.Group.Note != "" {
		t.Errorf("shared with the note %q, %v", s.Group.Note, err)
	}
}

// A group taken under its share's title keeps the id its own name makes:
// agents on the other computer already ask for that one.
func TestWordedKeepsTheID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	if err := Save(Provider{ID: "a", Name: "a", Key: "sk-k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	s := SharedGroup{Magpie: "routing-group", Version: 1, Group: Group{Name: "Night", Members: []string{"a/m"}}}
	res, err := ImportShared(s.Worded("For the night, everyone", "cheap"), nil, false)
	if err != nil || res.ID != "night" || res.Name != "For the night, everyone" {
		t.Fatalf("imported as %q, %q, %v", res.ID, res.Name, err)
	}
	if res, err = ImportShared(s.Worded("Another", ""), nil, false); err != nil || res.ID == "night" || res.Name != "Another" {
		t.Errorf("a second one: %q, %q, %v", res.ID, res.Name, err)
	}
}

// A note over what is kept is refused by who can say so, never cut short
// without a word.
func TestReadNoteRefusesALongerOne(t *testing.T) {
	long := strings.Repeat("备", NoteLongest)
	if n, err := ReadNote(" " + long + "\n"); err != nil || n != long {
		t.Errorf("%d characters: %v", NoteLongest, err)
	}
	if _, err := ReadNote(long + "注"); err == nil || !strings.Contains(err.Error(), "300") {
		t.Errorf("one more: %v", err)
	}
}
