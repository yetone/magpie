package provider

import (
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// The user's own providers are parsed and normalized once until
// providers.json changes, not at each build of the list; a change, saved
// here or written by another process, is in the next build, and what a
// caller of All changes stays its own.
func TestOwnProvidersParsedOncePerFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	plugin.UseCached(nil)
	if err := Save(Provider{ID: "own", Name: "Own", Chat: "https://own.example/v1", Key: "k", Models: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	allProviders()
	before := fileReads.Load()
	for range 3 {
		allProviders()
	}
	if n := fileReads.Load() - before; n != 0 {
		t.Fatalf("providers.json parsed %d times for 3 builds of an unchanged file, want 0", n)
	}

	ps := All()
	i := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == "own" })
	if i < 0 {
		t.Fatal("own provider missing")
	}
	ps[i].Name = "changed"
	ps[i].Models[0] = "changed"
	if p, _ := findIn(allProviders(), "own"); p.Name != "Own" || p.Models[0] != "a" {
		t.Fatalf("a caller's change reached the kept file: %q %v", p.Name, p.Models)
	}

	if err := Save(Provider{ID: "two", Name: "Two", Chat: "https://two.example/v1", Key: "k", Models: []string{"b"}}); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, testOwnProvidersSeeAnotherProcessWrite)
}

func testOwnProvidersSeeAnotherProcessWrite(t *testing.T) {
	now := time.Now()
	if err := os.Chtimes(Path(), now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := findIn(allProviders(), "two"); err != nil {
		t.Fatal("a provider saved is missing from the next build")
	}

	// another process's write, the same size and in the same second as
	// the last: told by its bytes
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	nb := []byte(string(b)) // "Two" → "Twx"
	for k := 0; k < len(nb)-2; k++ {
		if string(nb[k:k+3]) == "Two" {
			nb[k+2] = 'x'
			break
		}
	}
	if err := os.WriteFile(Path(), nb, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(Path(), time.Now(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if p, _ := findIn(allProviders(), "two"); p.Name != "Twx" {
		t.Fatalf("another process's write unseen: %q", p.Name)
	}
}
