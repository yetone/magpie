package provider

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// Each profile's in-use check on a state poll asks for the renames; with
// providers.json unchanged they are worked out once, not parsed from the
// whole file again, and a rename after still shows at once.
func TestUsageRenamesParsedOnceAChange(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for i := range 60 {
		if err := Save(Provider{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("P %d", i), Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"a", "b", "c"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Rename("p1", "one"); err != nil {
		t.Fatal(err)
	}
	if got := UsageRenames().Of("p1", time.Now()); got != "one" {
		t.Fatalf("p1 went to %q", got)
	}
	if n := testenv.AllocsPerRun(20, func() { UsageRenames() }); n > 10 {
		t.Errorf("renames of an unchanged file: %.0f allocations, want a few", n)
	}
	if err := Rename("p2", "two"); err != nil {
		t.Fatal(err)
	}
	if got := UsageRenames().Of("p2", time.Now()); got != "two" {
		t.Errorf("a rename since: p2 went to %q", got)
	}
}

// Two reads that name every id alike are Equal, though not the Same, and
// a difference in any field at all makes them not: Key leaves out the
// hosts, sites and deleted providers.
func TestRenamesEqualHoldsEveryField(t *testing.T) {
	all := func() Renames {
		return Renames{
			now:    map[string]string{"a": "b"},
			gave:   map[string][]gaveTo{"a": {{}}},
			hosts:  map[string]string{"api.example.com": "a"},
			sites:  map[string]string{"example.com": "a"},
			gone:   map[string]Deleted{"g": {}},
			into:   map[string]string{"g": "a"},
			merged: map[string][]string{"a": {"g"}},
		}
	}
	if a, b := all(), all(); !a.Equal(b) || a.Same(b) {
		t.Fatalf("two like reads: Equal %v, Same %v", a.Equal(b), a.Same(b))
	}
	for name, change := range map[string]func(*Renames){
		"now":    func(r *Renames) { r.now["a"] = "c" },
		"gave":   func(r *Renames) { delete(r.gave, "a") },
		"hosts":  func(r *Renames) { r.hosts["api.example.org"] = "a" },
		"sites":  func(r *Renames) { r.sites["example.com"] = "" },
		"gone":   func(r *Renames) { delete(r.gone, "g") },
		"into":   func(r *Renames) { r.into["g"] = "c" },
		"merged": func(r *Renames) { r.merged["a"] = nil },
	} {
		r := all()
		change(&r)
		if r.Equal(all()) {
			t.Errorf("a change of %s went unseen", name)
		}
	}
	if n := reflect.TypeFor[Renames]().NumField(); n != 7 {
		t.Errorf("Renames has %d fields; add the new one here", n)
	}
}
