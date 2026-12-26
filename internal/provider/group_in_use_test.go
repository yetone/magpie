package provider

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func inUseHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Pool", "Spare"} {
		if err := SaveGroup(Group{Name: name, Members: []string{"a/x", "b/y"}}); err != nil {
			t.Fatal(err)
		}
	}
}

func groupHere(id string) bool {
	for _, g := range Groups() {
		if g.ID == id && !g.Hidden {
			return true
		}
	}
	return false
}

// A routing group a setting names went and left the setting on a group that
// wasn't there (QingLong-C, #11568). Every setting a rename follows holds
// its group, named by the words its row has, until another model is picked
// there; removed with others, none of them goes.
func TestDeleteGroupASettingIsOn(t *testing.T) {
	for _, j := range jobModels {
		t.Run(j.says+" "+j.label, func(t *testing.T) {
			inUseHome(t)
			s := settings.Load()
			s.Redact = true // masking's route has a row while it masks
			*j.at(&s) = "group/pool"
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			for what, err := range map[string]error{"one": DeleteGroup("pool"), "several": DeleteGroups([]string{"spare", "pool"})} {
				var used *InUse
				if !errors.As(err, &used) || len(used.Of) != 1 || used.Of[0].ID != "pool" || used.Of[0].Name != "Pool" ||
					len(used.Of[0].Places) != 1 || used.Of[0].Places[0].Label != j.label || used.Of[0].Places[0].Agent != j.says {
					t.Fatalf("%s: %v", what, err)
				}
				if want := inPage(t, j); !strings.Contains(err.Error(), "Pool is used by "+want+": pick another model there first") {
					t.Errorf("%s: %v", what, err)
				}
			}
			if !groupHere("pool") || !groupHere("spare") {
				t.Fatal("refused, yet a group went")
			}
			s = settings.Load()
			*j.at(&s) = "a/x"
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			if err := DeleteGroup("pool"); err != nil || groupHere("pool") {
				t.Fatalf("not on it any more: %v", err)
			}
		})
	}
}

// However the setting spells the group, it is that group; and one nobody
// can see or change now doesn't hold it.
func TestDeleteGroupInUseSpellings(t *testing.T) {
	inUseHome(t)
	set := func(ref string, more func(*settings.Settings)) {
		t.Helper()
		s := settings.Settings{Vision: ref}
		if more != nil {
			more(&s)
		}
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	for ref, id := range map[string]string{
		"group/pool": "pool", "group/pool:high": "pool", "magpie/group/pool": "pool",
		"auto/x": "auto-x", "group/auto-x": "auto-x",
	} {
		set(ref, nil)
		if err := DeleteGroup(id); err == nil || !strings.Contains(err.Error(), "Image recognition") || !groupHere(id) {
			t.Errorf("%s: %v", ref, err)
		}
	}
	// the route of requests while nothing is masked has no row
	set("", func(s *settings.Settings) { s.RedactRouteTo = "group/pool" })
	if err := groupsInUse([]string{"pool"}); err != nil {
		t.Errorf("masking off: %v", err)
	}
	// nor has a setting of an agent that isn't on this computer
	was := AgentHere
	t.Cleanup(func() { AgentHere = was })
	AgentHere = func(id string) bool { return id != "dsh" }
	set("", func(s *settings.Settings) { s.DshCompactModel = "group/pool" })
	if err := groupsInUse([]string{"pool"}); err != nil {
		t.Errorf("an agent not here: %v", err)
	}
	set("", func(s *settings.Settings) { s.CodexCompactModel, s.Translate = "group/pool", "group/pool" })
	if err := groupsInUse([]string{"pool"}); err == nil || !strings.Contains(err.Error(), "used by Settings › Models › Advanced › Translation, Agents › Codex compaction model:") {
		t.Errorf("two places: %v", err)
	}
	// settings that can't be read name nothing magpie knows of: not "none"
	for _, f := range []string{settings.Path(), settings.Path() + ".bak"} {
		if err := os.WriteFile(f, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := DeleteGroup("pool"); err == nil || !groupHere("pool") {
		t.Errorf("unreadable settings: %v", err)
	}
}

// Removing a provider left the settings on its models naming one that was
// gone (#11601). It is refused as a group's removal is, by every setting a
// rename follows, and takes no setting on another provider's model for its
// own.
func TestDeleteProviderASettingIsOn(t *testing.T) {
	for _, j := range jobModels {
		t.Run(j.says+" "+j.label, func(t *testing.T) {
			inUseHome(t)
			s := settings.Load()
			s.Redact = true
			*j.at(&s) = "a/x"
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			err := Delete("a")
			var used *InUse
			if !errors.As(err, &used) || len(used.Of) != 1 || used.Of[0].ID != "a" || len(used.Of[0].Places) != 1 ||
				used.Of[0].Places[0].Label != j.label || used.Of[0].Places[0].Agent != j.says {
				t.Fatalf("removed under it: %v", err)
			}
			if want := "a is used by " + inPage(t, j) + ": pick another model there first"; err.Error() != want {
				t.Errorf("%v; want %s", err, want)
			}
			if _, err := Find("a"); err != nil {
				t.Fatalf("refused, yet it went: %v", err)
			}
			s = settings.Load()
			*j.at(&s) = "b/y"
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			if err := Delete("a"); err != nil {
				t.Fatalf("not on it any more: %v", err)
			}
			if _, err := Find("a"); err == nil {
				t.Error("still there")
			}
		})
	}
}

// However the setting spells the provider, it is that provider; a group
// with its model in it isn't, for the group picks another member.
func TestDeleteProviderInUseSpellings(t *testing.T) {
	inUseHome(t)
	set := func(ref string) {
		t.Helper()
		if err := settings.Save(settings.Settings{Vision: ref}); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"a/x", "a/x:high", "magpie/a/x", "a/gone"} {
		set(ref)
		if err := providerInUse("a"); err == nil || !strings.Contains(err.Error(), "Image recognition") {
			t.Errorf("%s: %v", ref, err)
		}
		if err := providerInUse("b"); err != nil {
			t.Errorf("%s holds b: %v", ref, err)
		}
	}
	for _, ref := range []string{"", "off", "group/pool", "auto/x", "nobody/x"} {
		set(ref)
		if err := providerInUse("a"); err != nil {
			t.Errorf("%q: %v", ref, err)
		}
	}
	// renamed: a setting on the id it had is on it still
	if err := Rename("a", "relay"); err != nil {
		t.Fatal(err)
	}
	set("a/x")
	if err := Delete("relay"); err == nil {
		t.Error("removed under a setting on the id it had")
	}
	// no such provider is Delete's own to say
	if err := Delete("nobody"); err == nil || strings.Contains(err.Error(), "used by") {
		t.Errorf("no such provider: %v", err)
	}
	for _, f := range []string{settings.Path(), settings.Path() + ".bak"} {
		if err := os.WriteFile(f, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Delete("relay"); err == nil {
		t.Error("removed with settings that can't be read")
	}
}

// inPage is how a refusal says a setting: the way to its row, as the page
// has it, then the row's name.
func inPage(t *testing.T, j jobModel) string {
	t.Helper()
	page := "Settings › Models"
	switch j.label {
	case "Translation", "Group drafting":
		page = "Settings › Models › Advanced"
	case "Instead of masking, send to":
		page = "Settings › Privacy & Security"
	}
	if j.agent != "" {
		page = "Agents"
	}
	return page + " › " + strings.TrimSpace(j.says+" "+j.label)
}
