package budget

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A row whose provider counted fewer than no tokens gives nothing back of
// what a key and a provider used, in tokens or in cost, and rows of more
// than any call could use don't run the sums over.
func TestCountsAreHeld(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	Forget()
	t.Cleanup(Forget)
	one := 1.0
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"p/m": {Input: &one, Output: &one, CacheRead: &one, CacheWrite: &one},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("add-key", access.Change{Name: "Held"}); err != nil {
		t.Fatal(err)
	}
	ks, _ := access.List()
	if _, err := access.Update("limit-key", access.Change{Key: ks[0].ID, Limit: &access.Limit{Period: "day", Tokens: 1000}}); err != nil {
		t.Fatal(err)
	}
	ks, _ = access.List()
	now := time.Now()
	day, _ := access.Window("day", now)
	add := func(n int) {
		Append(usage.Record{Time: now, Provider: "p", Model: "m", Status: 200, CallerKeyID: ks[0].ID,
			Input: n, Output: n, CacheRead: n, CacheWrite: n, CacheWrite1h: n, Reasoning: n})
	}
	held := func() bool {
		release, refused := Reserve(access.Identity{KeyID: ks[0].ID, Limit: ks[0].Limit, More: ks[0].More}, -1, "", now)
		if release != nil {
			release()
		}
		return refused != nil
	}
	used := func(when string, from, to int64) {
		t.Helper()
		use, err := usage.ProviderUsed("p", day, day.AddDate(0, 0, 1))
		if err != nil {
			t.Fatal(err)
		}
		if n := use.Tokens(false); n < from || n > to || use.USD < 0 {
			t.Errorf("%s: the provider used %d tokens at $%v, want %d to %d", when, n, use.USD, from, to)
		}
	}
	add(1000)
	if !held() {
		t.Fatal("a key over its limit was let through before any odd row")
	}
	add(-1_000_000)
	used("after a row of fewer than none", 3000, 3000)
	if !held() {
		t.Error("a row of fewer than no tokens gave the key its limit back")
	}
	add(math.MaxInt64)
	add(math.MaxInt64)
	used("after two rows of all an int64 holds", 6*tokensMost, 6*tokensMost+3000)
	if !held() {
		t.Error("two rows of all an int64 holds gave the key its limit back")
	}
}
