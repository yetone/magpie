package catalog

import (
	"path/filepath"
	"slices"
	"testing"
)

// The ids a vendor's list marks hidden are kept beside its models, not
// among them; a set that changed tells the agents. LiveKey, by which Usage
// keeps its index of a user's calls, is of what prices and names them, and
// stays.
func TestLiveHiddenKept(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	changed := 0
	old := Changed
	Changed = func() { changed++ }
	defer func() { Changed = old }()

	ms := []Model{{ID: "gpt-a", Context: 200000}, {ID: "gpt-b"}}
	save := func(ms []Model, hidden ...string) string {
		t.Helper()
		if err := SaveLiveHiding("acct", "https://a/v1", "1.0", ms, hidden); err != nil {
			t.Fatal(err)
		}
		key, ok := LiveKey("acct")
		if !ok {
			t.Fatal("no key")
		}
		return key
	}
	plain := save(ms)
	if got := LiveHidden("acct"); len(got) > 0 {
		t.Fatalf("none hidden, read %q", got)
	}
	key := save(ms, "gpt-old", "auto-review", "gpt-old")
	if got := LiveHidden("acct"); !slices.Equal(got, []string{"auto-review", "gpt-old"}) {
		t.Errorf("hidden: %q", got)
	}
	if got, _, _ := Live("acct"); len(got) != 2 {
		t.Errorf("the models are %v, want the two listed", got)
	}
	if changed != 2 {
		t.Errorf("agents told %d times, want 2", changed)
	}
	if key != plain {
		t.Errorf("LiveKey moved from %s to %s with the hidden ids alone", plain, key)
	}
	save(ms, "auto-review", "gpt-old")
	if changed != 2 {
		t.Error("the same ids in another order told the agents")
	}
	if save(ms[:1], "auto-review", "gpt-old") == key {
		t.Error("LiveKey stayed as a model left the list")
	}
}
