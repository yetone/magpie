package provider

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Usage's price key is kept across a page's polls while nothing it is
// built from moved, not built again from every provider at each; a
// provider saved, or one added, gives another key at the next poll.
func TestUsagePriceKeyKeptAcrossPolls(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	defer func(d, k time.Duration) { heldFor, keptFor = d, k }(heldFor, keptFor)
	heldFor = 0           // each poll after the last one's hold has gone
	keptFor = time.Minute // a loaded machine's pause isn't the bound
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	key, ids := UsagePriceKey()
	if !slices.Contains(ids, "relay") {
		t.Fatalf("ids %v, want relay among them", ids)
	}
	before := AllBuilt.Load()
	for range 20 {
		if k, _ := UsagePriceKey(); k != key {
			t.Fatalf("nothing changed, and the key went from %s to %s", key, k)
		}
	}
	if n := AllBuilt.Load() - before; n != 0 {
		t.Fatalf("20 polls with nothing changed built the providers %d times, want 0", n)
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	k2, _ := UsagePriceKey()
	if k2 == key {
		t.Fatal("the relay's key taken away, and the key is the same")
	}
	if err := Save(Provider{ID: "other", Name: "Other", Key: "k", Chat: "http://127.0.0.1:2/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if k3, ids := UsagePriceKey(); k3 == k2 || !slices.Contains(ids, "other") {
		t.Fatalf("a provider added: key changed %t, ids %v", k3 != k2, ids)
	}
}
