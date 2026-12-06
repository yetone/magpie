package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// What a host loaded is noted for the plugin list it loaded it for: a
// list changed since (another plugin picked to serve a provider, one
// turned off) is read as nothing noted, so magpie plugin list doesn't
// print the old list's rows (#8770).
func TestLastLoadedIsTheListsOwn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := LastLoaded(); ok {
		t.Fatal("nothing noted read as noted")
	}
	if err := os.WriteFile(listPath(), []byte(`{"plugins":[{"spec":"/p/a"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	noteLoaded([]Loaded{{Spec: "/p/a", Provides: []string{"aco"}}})
	ls, ok := LastLoaded()
	if !ok || len(ls) != 1 || ls[0].Spec != "/p/a" || len(ls[0].Provides) != 1 {
		t.Fatalf("noted: %+v %v", ls, ok)
	}
	if err := os.WriteFile(listPath(), []byte(`{"plugins":[{"spec":"/p/a","off":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if ls, ok := LastLoaded(); ok {
		t.Fatalf("a changed list read the old one's note: %+v", ls)
	}
	// a host loading no plugins notes none, which is noted
	noteLoaded(nil)
	if ls, ok := LastLoaded(); !ok || len(ls) != 0 {
		t.Fatalf("no plugins loaded: %+v %v", ls, ok)
	}
}
