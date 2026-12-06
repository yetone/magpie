package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

func everyHome(t *testing.T) {
	t.Helper()
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
}

func setEvery(t *testing.T, ids ...string) {
	t.Helper()
	s := settings.Load()
	s.Fallback = ids
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// Fallbacks are a provider's own, then the ones every provider falls back
// to (GoldenLoaf12h on X) that its own doesn't name; a copy made Alone
// has none, and the provider it was made from keeps its own.
func TestFallbacksOwnFirstThenShared(t *testing.T) {
	everyHome(t)
	setEvery(t, "b/x", "group/g", "a/x")
	p := Provider{ID: "p", Fallback: []string{"a/x", "c/x"}}
	if got, want := Fallbacks(p), []string{"a/x", "c/x", "b/x", "group/g"}; !slices.Equal(got, want) {
		t.Fatalf("Fallbacks %v, want %v", got, want)
	}
	if got, want := Fallbacks(Provider{ID: "q"}), []string{"b/x", "group/g", "a/x"}; !slices.Equal(got, want) {
		t.Fatalf("with none of its own: %v, want %v", got, want)
	}
	if got := Fallbacks(p.Alone()); got != nil {
		t.Fatalf("Alone: %v", got)
	}
	if !slices.Equal(p.Fallback, []string{"a/x", "c/x"}) {
		t.Fatalf("Alone changed the provider's own: %v", p.Fallback)
	}
	setEvery(t)
	if got := Fallbacks(p); !slices.Equal(got, p.Fallback) {
		t.Fatalf("none shared: %v", got)
	}
}

// The fallbacks every provider goes on to follow a provider's rename and
// a routing group's, as a provider's own fallbacks do; the rest stay.
func TestSharedFallbackFollowsRenames(t *testing.T) {
	everyHome(t)
	for _, id := range []string{"relay", "other"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveGroup(Group{ID: "top", Name: "Top", Members: []string{"relay/m1", "other/m1"}}); err != nil {
		t.Fatal(err)
	}
	setEvery(t, "relay/m1", "group/top", "other/m2", "relay/m2")
	if err := Rename("relay", "fresh"); err != nil {
		t.Fatal(err)
	}
	if got, want := settings.Load().Fallback, []string{"fresh/m1", "group/top", "other/m2", "fresh/m2"}; !slices.Equal(got, want) {
		t.Fatalf("after the provider's rename: %v, want %v", got, want)
	}
	if err := RenameGroup("top", "zeta"); err != nil {
		t.Fatal(err)
	}
	if got, want := settings.Load().Fallback, []string{"fresh/m1", "group/zeta", "other/m2", "fresh/m2"}; !slices.Equal(got, want) {
		t.Fatalf("after the group's rename: %v, want %v", got, want)
	}
}
