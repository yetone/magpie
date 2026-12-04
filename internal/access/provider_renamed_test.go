package access

import (
	"maps"
	"slices"
	"testing"
)

// A provider renamed (relay4 → relay5) takes the keys that name it along
// (#8934): their models, aliases, accounts, limits and account groups. A
// key held to one account of relay4 and left on the old id named no
// provider there is, and so let every account of relay5 through.
func TestMoveProviderMovesKeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	limit := Limit{Hours: 5, Tokens: 1000, Models: []string{"relay4/m1", "other/m1"}, Account: "relay4/acct-a"}
	if err := Restore([]Key{
		{
			ID: "k1", Name: "CI", Secret: "sk-1",
			Models:   []string{"relay4/m1", "Relay4/*", "relay5/m1", "re:^relay4/", "other/m1", "group/fast"},
			Aliases:  map[string]string{"fast": "relay4/m2", "else": "other/m2"},
			Accounts: []string{"relay4/acct-a", "relay4/!acct-c", "@team", "other/acct-b"},
			Limit:    &limit,
			More:     []Limit{{Hours: 24, Models: []string{"relay4/*"}}},
		},
		{ID: "k2", Name: "Untouched", Secret: "sk-2", Models: []string{"other/m1"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := RestoreGroups([]AccountGroup{
		{ID: "team", Name: "Team", Accounts: []string{"relay4/acct-a", "other/acct-b"}},
	}); err != nil {
		t.Fatal(err)
	}
	stale, _ := Export()
	if !(Identity{Accounts: stale[0].Accounts}).AllowsAccount("relay5", "acct-z") {
		t.Fatal("the gap this is about: a key on the old id lets the new id's every account through")
	}

	if err := MoveProvider("relay4", "relay5"); err != nil {
		t.Fatal(err)
	}
	keys, err := Export()
	if err != nil {
		t.Fatal(err)
	}
	k := keys[0]
	if want := []string{"relay5/m1", "relay5/*", "re:^relay4/", "other/m1", "group/fast"}; !slices.Equal(k.Models, want) {
		t.Errorf("models = %v, want %v", k.Models, want)
	}
	if want := map[string]string{"fast": "relay5/m2", "else": "other/m2"}; !maps.Equal(k.Aliases, want) {
		t.Errorf("aliases = %v, want %v", k.Aliases, want)
	}
	if want := []string{"relay5/acct-a", "relay5/!acct-c", "@team", "other/acct-b"}; !slices.Equal(k.Accounts, want) {
		t.Errorf("accounts = %v, want %v", k.Accounts, want)
	}
	if k.Limit == nil || !slices.Equal(k.Limit.Models, []string{"relay5/m1", "other/m1"}) || k.Limit.Account != "relay5/acct-a" || k.Limit.Tokens != 1000 {
		t.Errorf("limit = %+v", k.Limit)
	}
	if len(k.More) != 1 || !slices.Equal(k.More[0].Models, []string{"relay5/*"}) {
		t.Errorf("more limits = %+v", k.More)
	}
	if !slices.Equal(keys[1].Models, []string{"other/m1"}) {
		t.Errorf("a key that names another provider moved: %v", keys[1].Models)
	}
	who := Identity{Accounts: k.Accounts}
	if who.AllowsAccount("relay5", "acct-z") || !who.AllowsAccount("relay5", "acct-a") || who.AllowsAccount("relay5", "acct-c") {
		t.Error("the key isn't held to relay5's account under its new id")
	}
	gs, err := AccountGroups()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"relay5/acct-a", "other/acct-b"}; len(gs) != 1 || !slices.Equal(gs[0].Accounts, want) {
		t.Errorf("account group = %+v, want accounts %v", gs, want)
	}
}
