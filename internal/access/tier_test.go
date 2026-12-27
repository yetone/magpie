package access

import (
	"testing"
	"time"
)

// JackyFill on X: a gateway key can be set to a service tier. tier-key sets
// it (from the words people use too), Authenticate tells it, "follow" takes
// it off, and a word it doesn't know is refused with the key left as it was.
func TestKeyServiceTier(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC))
	id, secret := addKey(t, "Team")
	if who, _ := Authenticate(secret); who.ServiceTier != "" {
		t.Fatal("a new key has a tier:", who.ServiceTier)
	}
	for in, want := range map[string]string{"fast": "priority", "Ultra_Fast": "ultrafast", "normal": "default", "priority": "priority", "follow": "", "": ""} {
		if _, err := Update("tier-key", Change{Key: id, ServiceTier: in}); err != nil {
			t.Fatal(in, err)
		}
		if who, ok := Authenticate(secret); !ok || who.ServiceTier != want {
			t.Fatalf("%q: tier %q, want %q", in, who.ServiceTier, want)
		}
	}
	Update("tier-key", Change{Key: id, ServiceTier: "fast"})
	if _, err := Update("tier-key", Change{Key: id, ServiceTier: "turbo"}); err == nil {
		t.Fatal("turbo was taken")
	}
	if who, _ := Authenticate(secret); who.ServiceTier != "priority" {
		t.Fatal("a refused word changed the key:", who.ServiceTier)
	}
}

// A key issued under another goes at its issuer's tier, when the issuer is
// set to one later too: one held to standard can't issue itself a key that
// goes Fast. A slower tier the user set on the issued key itself stays.
func TestIssuedKeyServiceTier(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC))
	boss, bossSecret := addKey(t, "Boss")
	if _, err := Update("issuer-key", Change{Key: boss, Issues: true}); err != nil {
		t.Fatal(err)
	}
	issued, err := IssueKey(Issue{Name: "One", Issuer: boss, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ boss, own, want string }{
		{"follow", "follow", ""},
		{"standard", "follow", "default"},
		{"fast", "follow", "priority"},
		{"standard", "ultrafast", "default"},
		{"fast", "ultrafast", "priority"},
		{"ultrafast", "fast", "priority"},
		{"fast", "standard", "default"},
		{"follow", "fast", "priority"},
	} {
		for id, tier := range map[string]string{boss: c.boss, issued.ID: c.own} {
			if _, err := Update("tier-key", Change{Key: id, ServiceTier: tier}); err != nil {
				t.Fatal(err)
			}
		}
		if who, ok := Authenticate(issued.Key); !ok || who.ServiceTier != c.want {
			t.Errorf("issuer %s, own %s: tier %q, want %q", c.boss, c.own, who.ServiceTier, c.want)
		}
	}
	if who, _ := Authenticate(bossSecret); who.ServiceTier != "" {
		t.Error("the issued key's tier reached its issuer:", who.ServiceTier)
	}
}
