package access

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// keyLimits is the key's limits as List reads them.
func keyLimits(t *testing.T, id string) []Limit {
	t.Helper()
	k := keyByID(t, id)
	return k.limitList()
}

// Firefox on Discord: a key for each person, set up once. A key joining a
// group takes the group's settings; a change to one key of the group is
// made on every key of it; what is the key's own (its name, switch,
// read-only and management grants) stays its own; leaving keeps what the
// key had and stops the sharing.
func TestGroupedKeysShare(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))
	a, _ := addKey(t, "Alice")
	b, bSecret := addKey(t, "Bob")
	other, _ := addKey(t, "Other")
	for _, c := range []struct {
		action string
		in     Change
	}{
		{"models-key", Change{Key: a, Models: []string{"anthropic/*"}}},
		{"quotas-key", Change{Key: a, Quotas: true}},
		{"sessions-key", Change{Key: a, MaxSessions: 3}},
		{"skydive-key", Change{Key: a, SkydiveMinutes: 30}},
		{"limit-key", Change{Key: a, Limit: &Limit{Period: "day", Tokens: 1000}}},
		{"aliases-key", Change{Key: a, Aliases: map[string]string{"fast": "anthropic/haiku"}}},
	} {
		if _, err := Update(c.action, c.in); err != nil {
			t.Fatal(c.action, err)
		}
	}
	if _, err := Update("group-key", Change{Key: a, Group: "  Team  "}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, a); k.Group != "Team" || !slices.Equal(k.Models, []string{"anthropic/*"}) {
		t.Fatal("joining an empty group changed the key:", k.Group, k.Models)
	}
	if _, err := Update("group-key", Change{Key: b, Group: "Team"}); err != nil {
		t.Fatal(err)
	}
	kb := keyByID(t, b)
	if !slices.Equal(kb.Models, []string{"anthropic/*"}) || !kb.Quotas || kb.MaxSessions != 3 || kb.SkydiveMinutes != 30 ||
		kb.Aliases["fast"] != "anthropic/haiku" || len(keyLimits(t, b)) != 1 || keyLimits(t, b)[0].Tokens != 1000 {
		t.Fatalf("joining didn't take the group's settings: %+v", kb)
	}
	if kb.Name != "Bob" {
		t.Fatal("joining took a name:", kb.Name)
	}
	if who, ok := Authenticate(bSecret); !ok || who.MaxSessions != 3 {
		t.Fatal("the gateway doesn't hold the joined key:", who.MaxSessions, ok)
	}

	// a change on either key is made on both, never on a key outside
	if _, err := Update("sessions-key", Change{Key: b, MaxSessions: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("models-key", Change{Key: b, Models: []string{"openai/*"}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b} {
		if k := keyByID(t, id); k.MaxSessions != 5 || !slices.Equal(k.Models, []string{"openai/*"}) {
			t.Fatalf("%s: not shared: %d %v", id, k.MaxSessions, k.Models)
		}
	}
	if k := keyByID(t, other); k.MaxSessions != 0 || len(k.Models) != 0 {
		t.Fatal("a key outside the group was changed:", k.MaxSessions, k.Models)
	}
	// what is a key's own stays its own
	if _, err := Update("rename-key", Change{Key: b, Name: "Bobby"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("memory-key", Change{Key: b, Memory: true}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, a); k.Name != "Alice" || k.Memory {
		t.Fatal("a key's own setting went to its group:", k.Name, k.Memory)
	}
	// the shared values are copies: changing one key's later doesn't
	// write through to another's slice
	ka, kb := keyByID(t, a), keyByID(t, b)
	ka.Models[0] = "x/*"
	if kb.Models[0] != "openai/*" {
		t.Fatal("the keys share a slice")
	}

	// leaving keeps what the key had, and stops the sharing
	if _, err := Update("group-key", Change{Key: b}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("sessions-key", Change{Key: a, MaxSessions: 7}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, b); k.Group != "" || k.MaxSessions != 5 {
		t.Fatal("after leaving:", k.Group, k.MaxSessions)
	}
}

// Each key of a group counts its own usage: a limit the key already had
// in the same window keeps when it began or was last reset, a new limit
// starts now, and resetting one key's limit resets no other.
func TestGroupedKeysCountApart(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t0 := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	move := clockAt(t, t0)
	a, _ := addKey(t, "Alice")
	b, _ := addKey(t, "Bob")
	days := &Limit{Period: "days", Days: 7, Tokens: 1000}
	if _, err := Update("limit-key", Change{Key: b, Limit: days}); err != nil {
		t.Fatal(err)
	}
	move(48 * time.Hour)
	if _, err := Update("limit-key", Change{Key: a, Limit: &Limit{Period: "days", Days: 7, Tokens: 5000}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b} {
		if _, err := Update("group-key", Change{Key: id, Group: "Team"}); err != nil {
			t.Fatal(err)
		}
	}
	// b joined from a: a's cap, b's own cycle
	ls := keyLimits(t, b)
	if len(ls) != 1 || ls[0].Tokens != 5000 || !ls[0].Since.Equal(t0) {
		t.Fatalf("b's limit: %+v", ls)
	}
	if ls := keyLimits(t, a); !ls[0].Since.Equal(t0.Add(48 * time.Hour)) {
		t.Fatalf("a's cycle moved: %+v", ls)
	}
	// a new limit, set on one, starts now on both
	move(time.Hour)
	one := 1
	if _, err := Update("limit-key", Change{Key: a, Index: &one, Limit: &Limit{Period: "day", Cost: 3}}); err != nil {
		t.Fatal(err)
	}
	if ls := keyLimits(t, b); len(ls) != 2 || ls[1].Cost != 3 || !ls[0].Since.Equal(t0) {
		t.Fatalf("b after a's new limit: %+v", ls)
	}
	// resetting is each key's own
	move(time.Hour)
	if _, err := Update("reset-limit-key", Change{Key: a}); err != nil {
		t.Fatal(err)
	}
	if ls := keyLimits(t, b); !ls[0].Since.Equal(t0) {
		t.Fatalf("resetting a reset b: %+v", ls)
	}
	if ls := keyLimits(t, a); !ls[0].Since.Equal(t0.Add(50 * time.Hour)) {
		t.Fatalf("a not reset: %+v", ls)
	}
	// a's later change to its cap keeps b's own cycle
	zero := 0
	if _, err := Update("limit-key", Change{Key: a, Index: &zero, Limit: &Limit{Period: "days", Days: 7, Tokens: 9000}}); err != nil {
		t.Fatal(err)
	}
	if ls := keyLimits(t, b); ls[0].Tokens != 9000 || !ls[0].Since.Equal(t0) {
		t.Fatalf("b after a's cap: %+v", ls)
	}
}

// A key that uses no model, the sharing key and an issued key can't be in
// a group, and a key in one can't be made read-only; a refused group
// leaves the key as it was. A bad name is refused.
func TestGroupedKeyRefusals(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))
	a, _ := addKey(t, "Alice")
	if _, err := Update("add-key", Change{Name: "Stats", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	keys, _ := List()
	ro := keys[len(keys)-1].ID
	if _, err := Update("group-key", Change{Key: ro, Group: "Team"}); err == nil || !strings.Contains(err.Error(), "uses no model") {
		t.Fatal("read-only:", err)
	}
	if _, err := Update("issuer-key", Change{Key: a, Issues: true}); err != nil {
		t.Fatal(err)
	}
	child, err := IssueKey(Issue{TTL: time.Hour, Issuer: a})
	if err != nil {
		t.Fatal(err)
	}
	keys, _ = List()
	issued := keys[slices.IndexFunc(keys, func(k Key) bool { return k.Issuer == a })].ID
	_ = child
	if _, err := Update("group-key", Change{Key: issued, Group: "Team"}); err == nil || !strings.Contains(err.Error(), "issued") {
		t.Fatal("issued:", err)
	}
	for _, bad := range []string{strings.Repeat("名", MaxGroupName+1), "a\nb", "a\x00b"} {
		if _, err := Update("group-key", Change{Key: a, Group: bad}); err == nil {
			t.Fatalf("took %q", bad)
		}
	}
	if k := keyByID(t, a); k.Group != "" {
		t.Fatal("a refused name was kept:", k.Group)
	}
	if _, err := Update("group-key", Change{Key: a, Group: strings.Repeat("名", MaxGroupName)}); err != nil {
		t.Fatal("60 characters:", err)
	}
	if _, err := Update("access-key", Change{Key: a, ReadOnly: true}); err == nil || !strings.Contains(err.Error(), "group") {
		t.Fatal("made read-only in a group:", err)
	}
	// the sharing key
	if _, err := Update("sessions-key", Change{Key: a, MaxSessions: 6}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{LAN: true, LANKeyID: a}); err != nil {
		t.Fatal(err)
	}
	b, _ := addKey(t, "Bob")
	if _, err := Update("group-key", Change{Key: a, Group: "Team"}); err == nil || !strings.Contains(err.Error(), "sharing key") {
		t.Fatal("sharing key:", err)
	}
	// one made the sharing key since is left as it is by its group, and
	// gives it nothing: a key joining doesn't take its settings, and a
	// change to it stays its own
	if _, err := Update("group-key", Change{Key: b, Group: strings.Repeat("名", MaxGroupName)}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, b); k.MaxSessions != 0 {
		t.Fatal("joining took the sharing key's setting:", k.MaxSessions)
	}
	if _, err := Update("sessions-key", Change{Key: b, MaxSessions: 9}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, a); k.MaxSessions != 6 {
		t.Fatal("the sharing key took its group's setting:", k.MaxSessions)
	}
	if _, err := Update("sessions-key", Change{Key: a, MaxSessions: 11}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, b); k.MaxSessions != 9 {
		t.Fatal("the sharing key's setting went to its group:", k.MaxSessions)
	}
}

// A key added in a group takes its settings; one added in a group no key
// is in starts it.
func TestGroupedKeyAdded(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))
	a, _ := addKey(t, "Alice")
	if _, err := Update("group-key", Change{Key: a, Group: "Team"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("sessions-key", Change{Key: a, MaxSessions: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("add-key", Change{Name: "Carol", Group: "Team"}); err != nil {
		t.Fatal(err)
	}
	keys, _ := List()
	if c := keys[len(keys)-1]; c.Group != "Team" || c.MaxSessions != 2 {
		t.Fatalf("added in the group: %+v", c)
	}
	if _, err := Update("add-key", Change{Name: "Dan", Group: "Solo"}); err != nil {
		t.Fatal(err)
	}
	keys, _ = List()
	if d := keys[len(keys)-1]; d.Group != "Solo" || d.MaxSessions != 0 {
		t.Fatalf("added in a new group: %+v", d)
	}
	if _, err := Update("add-key", Change{Name: "Eve", ReadOnly: true, Group: "Team"}); err == nil {
		t.Fatal("a read-only key was added in a group")
	}
	if keys2, _ := List(); len(keys2) != len(keys) {
		t.Fatal("a refused add left a key")
	}
}

// Ticking a provider for one key of a group, on the provider's page, ticks
// it for the whole group.
func TestGroupedKeysProviderPage(t *testing.T) {
	providerKeysFixture(t)
	for _, id := range []string{"other", "whole"} {
		if _, err := Update("group-key", Change{Key: id, Group: "Team"}); err != nil {
			t.Fatal(err)
		}
	}
	if k := keyByID(t, "whole"); !slices.Equal(k.Models, []string{"anthropic/*"}) || !slices.Equal(k.Accounts, []string{"anthropic/acct"}) {
		t.Fatal("joining:", k.Models, k.Accounts)
	}
	if err := SetProviderKeys("openai", []string{"other"}, nil, provs, testGroups); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"other", "whole"} {
		if k := keyByID(t, id); !slices.Equal(k.Models, []string{"anthropic/*", "openai/*"}) {
			t.Fatalf("%s: %v", id, k.Models)
		}
	}
	if k := keyByID(t, "some"); !slices.Equal(k.Models, []string{"OpenAI/gpt-5", "anthropic/*"}) {
		t.Fatal("a key outside the group:", k.Models)
	}
}
