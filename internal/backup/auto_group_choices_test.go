package backup

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// huipeng on Discord: a backup or sync of the providers carried them
// unlisted, but not "of one" (nor found groups off, nor the providers kept
// out), so a model only that provider serves had no auto/* group on the
// other computer. The choices go with the providers now.
func TestBackupCarriesAutoGroupChoices(t *testing.T) {
	home(t)
	for _, id := range []string{"one", "two"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Chat: "https://" + id + ".example.com/v1", Key: "k-" + id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetAutoGroupsOfOne(true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroupSkip([]string{"two"}); err != nil {
		t.Fatal(err)
	}
	b, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, err := Seal(b, "auto groups passphrase")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := Open(data, "auto groups passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if opened.AutoGroups == nil || !opened.AutoGroups.OfOne || opened.AutoGroups.Off || !slices.Equal(opened.AutoGroups.Skip, []string{"two"}) {
		t.Fatalf("collected choices: %+v", opened.AutoGroups)
	}

	home(t) // another computer, as magpie comes
	if provider.AutoGroupsOfOneOn() || len(provider.AutoGroupSkip()) != 0 {
		t.Fatal("the new computer doesn't start at the defaults")
	}
	if _, err := Restore(opened, Parts{Providers: true}); err != nil {
		t.Fatal(err)
	}
	if !provider.AutoGroupsOfOneOn() || !provider.AutoGroupsOn() || !slices.Equal(provider.AutoGroupSkip(), []string{"two"}) {
		t.Fatalf("after restore: ofOne=%v on=%v skip=%v", provider.AutoGroupsOfOneOn(), provider.AutoGroupsOn(), provider.AutoGroupSkip())
	}

	// a backup where they are the defaults puts the defaults back
	opened.AutoGroups = &provider.AutoGroupChoices{}
	if _, err := Restore(opened, Parts{Providers: true}); err != nil {
		t.Fatal(err)
	}
	if provider.AutoGroupsOfOneOn() || len(provider.AutoGroupSkip()) != 0 {
		t.Fatalf("defaults not put back: ofOne=%v skip=%v", provider.AutoGroupsOfOneOn(), provider.AutoGroupSkip())
	}
}

// A backup from a magpie before them says nothing about the choices: the
// ones here stay. A provider kept on this computer, which a backup never
// names, stays kept out of found groups.
func TestBackupWithoutAutoGroupChoicesKeepsThem(t *testing.T) {
	home(t)
	if err := provider.Save(provider.Provider{ID: "one", Name: "one", Chat: "https://one.example.com/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "mine", Name: "mine", Chat: "https://mine.example.com/v1", Key: "k", ThisDevice: true}); err != nil {
		t.Fatal(err)
	}
	b, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroupSkip([]string{"mine"}); err != nil {
		t.Fatal(err)
	}
	old := b
	old.AutoGroups = nil
	if _, err := Restore(old, Parts{Providers: true}); err != nil {
		t.Fatal(err)
	}
	if provider.AutoGroupsOn() || !slices.Equal(provider.AutoGroupSkip(), []string{"mine"}) {
		t.Fatalf("an older backup changed them: on=%v skip=%v", provider.AutoGroupsOn(), provider.AutoGroupSkip())
	}
	// the other computer's say found groups on, none kept out: "mine",
	// which it never has, stays out here
	if _, err := Restore(b, Parts{Providers: true}); err != nil {
		t.Fatal(err)
	}
	if !provider.AutoGroupsOn() || !slices.Equal(provider.AutoGroupSkip(), []string{"mine"}) {
		t.Fatalf("after restore: on=%v skip=%v", provider.AutoGroupsOn(), provider.AutoGroupSkip())
	}
}
