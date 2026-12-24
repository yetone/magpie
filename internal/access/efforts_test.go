package access

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// Yi_timeL on X: a gateway key can be held to a range of thinking levels.
// efforts-key sets both ends together, any leaves one open, and a range that
// isn't one is refused with the key left as it was.
func TestKeyEfforts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC))
	id, secret := addKey(t, "Team")
	if who, _ := Authenticate(secret); !who.Efforts.Open() {
		t.Fatalf("a new key is held to %+v", who.Efforts)
	}
	set := func(lowest, highest string) error {
		_, err := Update("efforts-key", Change{Key: id, EffortMin: lowest, EffortMax: highest})
		return err
	}
	for _, c := range [][4]string{{"low", "high", "low", "high"}, {"", "Medium", "", "medium"}, {"high", "any", "high", ""}, {"any", "any", "", ""}, {"off", "low", "", "low"}} {
		if err := set(c[0], c[1]); err != nil {
			t.Fatal(c, err)
		}
		if who, ok := Authenticate(secret); !ok || who.Efforts != (catalog.EffortRange{Min: c[2], Max: c[3]}) {
			t.Fatalf("%v: held to %+v", c, who.Efforts)
		}
	}
	for _, c := range [][2]string{{"high", "low"}, {"turbo", ""}, {"", "turbo"}} {
		if set(c[0], c[1]) == nil {
			t.Fatal("taken:", c)
		}
	}
	who, _ := Authenticate(secret)
	if who.Efforts != (catalog.EffortRange{Max: "low"}) {
		t.Fatalf("a refused range changed the key: %+v", who.Efforts)
	}
	// what narrows an identity on its way keeps it
	for name, on := range map[string]Identity{"agent": who.HeldToAgent("claude", nil), "group": who.HeldToGroup("g", nil), "judged": who.AsJudged(), "elsewhere": who.FromElsewhere()} {
		if on.Efforts != who.Efforts {
			t.Errorf("held to its %s: %+v", name, on.Efforts)
		}
	}
}

// A key issued under another uses no level its issuer may not, when the
// issuer is held later too, and the keys of a group share the range.
func TestKeyEffortsIssuedAndGrouped(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC))
	boss, bossSecret := addKey(t, "Boss")
	if _, err := Update("issuer-key", Change{Key: boss, Issues: true}); err != nil {
		t.Fatal(err)
	}
	issued, err := IssueKey(Issue{Name: "One", Issuer: boss, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	set := func(id, lowest, highest string) {
		t.Helper()
		if _, err := Update("efforts-key", Change{Key: id, EffortMin: lowest, EffortMax: highest}); err != nil {
			t.Fatal(err)
		}
	}
	is := func(secret string, want catalog.EffortRange) {
		t.Helper()
		if got, ok := Authenticate(secret); !ok || got.Efforts != want {
			t.Fatalf("held to %+v, want %+v", got.Efforts, want)
		}
	}
	is(issued.Key, catalog.EffortRange{})
	set(boss, "low", "high")
	is(issued.Key, catalog.EffortRange{Min: "low", Max: "high"})
	set(issued.ID, "medium", "max")
	is(issued.Key, catalog.EffortRange{Min: "medium", Max: "high"})
	is(bossSecret, catalog.EffortRange{Min: "low", Max: "high"})

	a, _ := addKey(t, "A")
	b, bSecret := addKey(t, "B")
	set(a, "", "medium")
	for _, id := range []string{a, b} {
		if _, err := Update("group-key", Change{Key: id, Group: "Team"}); err != nil {
			t.Fatal(err)
		}
	}
	is(bSecret, catalog.EffortRange{Max: "medium"})
	set(b, "low", "low")
	keys, _ := List()
	for _, k := range keys {
		if k.ID == a && (k.EffortMin != "low" || k.EffortMax != "low") {
			t.Fatalf("a group's other key: %q to %q", k.EffortMin, k.EffortMax)
		}
	}
}
