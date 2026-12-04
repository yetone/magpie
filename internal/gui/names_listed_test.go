package gui

import (
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The Routing page's group editor and Providers' model editor say what
// the agents' lists show. Under Off a name the lists show twice keeps its
// suffix (provider.LabelsFor), so /api/groups counts the names listed and a
// model whose name another model has is flagged Twin (an X user: the editor
// said "GPT 6.1 Sol" while the lists said "GPT 6.1 Sol · routing group").
func TestNamesListedReachTheEditors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id) + " Cloud", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.Save(provider.Provider{ID: "c", Name: "C Cloud", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"y"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetSuffixMode(provider.SuffixOff); err != nil {
		t.Fatal(err)
	}
	if got, want := groupsState().Names["x"], (provider.NameCount{Models: 2, Groups: 1}); got != want {
		t.Fatalf("names[x]: %+v, want %+v", got, want)
	}
	twin := map[string]bool{}
	for _, p := range providersState().Providers {
		for _, m := range p.Models {
			if m.On {
				twin[p.ID+"/"+m.ID] = m.Twin
			}
		}
	}
	if want := map[string]bool{"a/x": true, "b/x": true, "c/y": false}; !maps.Equal(twin, want) {
		t.Fatalf("twins: %v, want %v", twin, want)
	}
}
