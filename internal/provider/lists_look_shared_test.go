package provider

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// The minute's look for lists due reads the providers ownStored keeps,
// shared until providers.json changes: putting them in the user's order
// for the look leaves the shared list as it was.
func TestListsLookLeavesSharedOrder(t *testing.T) {
	autolistHome(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := Save(Provider{ID: id, Name: id, Chat: "http://127.0.0.1:9/v1", Key: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetOrder([]string{"c", "b", "a"}); err != nil {
		t.Fatal(err)
	}
	ids := func() (out []string) {
		for _, p := range ownStored().own {
			out = append(out, p.ID)
		}
		return out
	}
	before := ids()
	refreshDueLists(context.Background(), time.Now())
	if after := ids(); !slices.Equal(before, after) {
		t.Fatalf("the look reordered the shared list: %v, was %v", after, before)
	}
}

// BenchmarkListsLook is KeepListsFresh's look, once a minute, at 30
// providers of 60 models with no list due.
func BenchmarkListsLook(b *testing.B) {
	isolate(b)
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("USERPROFILE", home)
	b.Setenv("XDG_CONFIG_HOME", home+"/.config")
	b.Setenv("XDG_CACHE_HOME", home+"/.cache")
	b.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	var models []string
	for i := range 60 {
		models = append(models, fmt.Sprintf("m%d", i))
	}
	var order []string
	for i := range 30 {
		id := fmt.Sprintf("p%d", i)
		order = append([]string{id}, order...)
		if err := Save(Provider{ID: id, Name: id, Key: "k", Models: models, Chat: "http://127.0.0.1:9/v1"}); err != nil {
			b.Fatal(err)
		}
	}
	if err := SetOrder(order); err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	b.ReportAllocs()
	for b.Loop() {
		refreshDueLists(context.Background(), now)
	}
}
