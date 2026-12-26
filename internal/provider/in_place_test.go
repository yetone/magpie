package provider

import (
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
)

// filled is v's type with something in every slice, map and pointer of it,
// and nil for what can't be made.
func filled(typ reflect.Type, depth int) reflect.Value {
	v := reflect.New(typ).Elem()
	if depth == 0 {
		return v
	}
	switch typ.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(typ.Elem()))
	case reflect.Slice:
		v.Set(reflect.MakeSlice(typ, 1, 1))
		v.Index(0).Set(filled(typ.Elem(), depth-1))
	case reflect.Map:
		v.Set(reflect.MakeMap(typ))
		v.SetMapIndex(reflect.Zero(typ.Key()), filled(typ.Elem(), depth-1))
	}
	return v
}

// Providers read in place are handed out as their own by unshare: a slice,
// map or pointer it leaves out is one a caller writes into the stored file's
// own list through. A new field of Provider has to be in it. Account isn't
// stored, and the raw JSON of ExtraBody's values is only read.
func TestUnshareLeavesNothingShared(t *testing.T) {
	var held Provider
	hv := reflect.ValueOf(&held).Elem()
	for i := range hv.NumField() {
		if f := hv.Type().Field(i); f.IsExported() && f.Name != "Account" {
			hv.Field(i).Set(filled(f.Type, 2))
		}
	}
	own := held
	own.unshare()
	ov := reflect.ValueOf(&own).Elem()
	seen := 0
	for i := range hv.NumField() {
		f := hv.Type().Field(i)
		if !f.IsExported() || f.Name == "Account" {
			continue
		}
		a, b := hv.Field(i), ov.Field(i)
		switch f.Type.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice:
			seen++
			if a.Pointer() == b.Pointer() {
				t.Errorf("%s is still the held provider's", f.Name)
				continue
			}
		}
		if f.Type.Kind() == reflect.Map && f.Name != "ExtraBody" {
			switch f.Type.Elem().Kind() {
			case reflect.Map, reflect.Slice, reflect.Pointer:
				k := reflect.Zero(f.Type.Key())
				if a.MapIndex(k).Pointer() == b.MapIndex(k).Pointer() {
					t.Errorf("%s[…] is still the held provider's", f.Name)
				}
			}
		}
		if !reflect.DeepEqual(a.Interface(), b.Interface()) {
			t.Errorf("%s = %v, want %v", f.Name, b, a)
		}
	}
	if seen < 30 {
		t.Errorf("only %d fields looked at", seen)
	}
}

// The stored providers are parsed once and read where they are, until their
// file changes.
func TestStoredProvidersReadInPlace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const chat = "http://127.0.0.1:9/v1"
	if err := Save(Provider{ID: "box", Name: "Box", Key: "k1", Chat: chat, Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	first := storedProviders()
	if len(first) != 1 || first[0].ID != "box" {
		t.Fatalf("stored %v", first)
	}
	if again := storedProviders(); again[0] != first[0] {
		t.Error("an unchanged file's providers were made anew")
	}
	if p, ok := storedPicks("box"); !ok || p != first[0] {
		t.Error("storedPicks didn't give the stored provider in place")
	}
	if p, ok := storedPicks("none"); ok || p == nil || !reflect.DeepEqual(*p, Provider{}) {
		t.Errorf("storedPicks(none) = %v, %v; want an empty provider", p, ok)
	}
	// what a caller is given is the caller's to change
	for _, p := range All() {
		if p.ID == "box" {
			p.Models[0], p.Name = "changed", "Changed"
		}
	}
	if p := storedProviders()[0]; p.Models[0] != "m" || p.Name != "Box" {
		t.Errorf("a change of All's provider reached the stored one: %s %v", p.Name, p.Models)
	}
	if err := Save(Provider{ID: "box", Name: "Box 2", Key: "k1", Chat: chat, Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if p := storedProviders()[0]; p.Name != "Box 2" {
		t.Errorf("after a save the stored provider is still %q", p.Name)
	}
}

// Whether a model takes images is asked for every request that has one: the
// provider's list is built once for all of them, not again each time.
func TestListedImageInputKeepsTheList(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const chat = "http://127.0.0.1:9/v1"
	if err := Save(Provider{ID: "box", Name: "Box", Key: "k1", Chat: chat}); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	if err := catalog.SaveLive("box", chat, []catalog.Model{{ID: "sees", ImageInput: &yes}, {ID: "blind", ImageInput: &no}, {ID: "unsaid"}}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("box")
	if err != nil {
		t.Fatal(err)
	}
	request := func() int64 {
		defer Hold()()
		defer filememo.Hold()()
		n := availableBuilt.Load()
		if got := ListedImageInput(p, "sees"); got == nil || !*got {
			t.Errorf("sees: %v", got)
		}
		if got := ListedImageInput(p, "blind"); got == nil || *got {
			t.Errorf("blind: %v", got)
		}
		for _, id := range []string{"unsaid", "unlisted"} {
			if got := ListedImageInput(p, id); got != nil {
				t.Errorf("%s: %v", id, *got)
			}
		}
		return availableBuilt.Load() - n
	}
	if n := request(); n != 1 {
		t.Errorf("the first request built %d lists, want 1", n)
	}
	if n := request(); n != 0 {
		t.Errorf("the second request built %d lists, want none", n)
	}
}

// ResolveTo writes what Resolve returns into the caller's provider.
func TestResolveToGivesWhatResolveGives(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const chat = "http://127.0.0.1:9/v1"
	for _, id := range []string{"box", "crate"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: chat, Models: []string{"m-" + id, "both"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"box/m-box", "crate/both", "m-crate", "box/none", "none/m", "nothing", ""} {
		want, model, ok := Resolve(id)
		got := Provider{ID: "left over", Models: []string{"x"}}
		m, k := ResolveTo(&got, id)
		if m != model || k != ok || !reflect.DeepEqual(got, want) {
			t.Errorf("ResolveTo(%q) = %s %q %v, Resolve %s %q %v", id, got.ID, m, k, want.ID, model, ok)
		}
		if !k || len(got.Models) == 0 {
			continue
		}
		was := slices.Clone(got.Models)
		got.Models[0] = "changed"
		if again, _, _ := Resolve(id); !slices.Equal(again.Models, was) {
			t.Errorf("Resolve(%q) shares its models with ResolveTo's", id)
		}
	}
}

// A model two of a provider's fallbacks reach is listed once, where it was
// met first, and an entry that reaches nothing is left out.
func TestFallbackModelsListsAModelOnce(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const chat = "http://127.0.0.1:9/v1"
	for _, id := range []string{"box", "crate"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: chat, Models: []string{"m1", "m2"}}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, m := range FallbackModels(Provider{ID: "own", Fallback: []string{"box/m2", "crate/m1", "none/m", "box/m2", "box/m1", "crate/m1"}}) {
		got = append(got, m.Provider.ID+"/"+m.Model)
	}
	if want := []string{"box/m2", "crate/m1", "box/m1"}; !slices.Equal(got, want) {
		t.Errorf("FallbackModels = %q, want %q", got, want)
	}
}
