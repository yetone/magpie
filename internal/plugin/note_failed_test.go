package plugin

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// A plugin that doesn't load once keeps what the load before noted of it:
// its tools and its search APIs are unknown then, not gone (#11878: a host
// that couldn't load the plugin wiped its search API from the note, so
// Settings and the page reader no longer had it). One that loads and gives
// none, or is no longer among the plugins, is taken out.
func TestFailedLoadKeepsWhatWasNoted(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	was := ToolsNoted
	t.Cleanup(func() { ToolsNoted = was })
	ToolsNoted = nil
	const crawl, other = "@acme/opencode-crawl@1.0.0", "@acme/opencode-other@1.0.0"
	if err := os.WriteFile(listPath(), []byte(`{"plugins":[{"spec":"`+crawl+`"},{"spec":"`+other+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	gives := func(spec, name string) Loaded {
		return Loaded{Spec: spec, Tools: []Tool{{Name: name}}, Searches: []SearchDef{{ID: name, Name: name}}}
	}
	for _, c := range []struct {
		what   string
		loaded []Loaded
		want   []string
	}{
		{"both load", []Loaded{gives(crawl, "crawl"), gives(other, "other")}, []string{crawl, other}},
		{"one fails", []Loaded{{Spec: crawl, Error: "no such plugin: " + crawl}, gives(other, "other")}, []string{crawl, other}},
		{"it fails again, the other gives nothing now", []Loaded{{Spec: crawl, Error: "timed out"}, {Spec: other}}, []string{crawl}},
		{"both load again", []Loaded{gives(crawl, "crawl"), gives(other, "other")}, []string{crawl, other}},
		{"one is no longer loaded at all", []Loaded{gives(other, "other")}, []string{other}},
		{"one that was never noted fails", []Loaded{{Spec: crawl, Error: "timed out"}, gives(other, "other")}, []string{other}},
	} {
		noteTools(c.loaded)
		noteSearches(c.loaded)
		searches, err := NotedSearches()
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		var got []string
		for _, s := range searches {
			got = append(got, s.Spec)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: search APIs noted of %q, want %q", c.what, got, c.want)
		}
		if n, err := ToolsOn(); err != nil || n != len(c.want) {
			t.Errorf("%s: %d plugins noted with tools (%v), want %d", c.what, n, err, len(c.want))
		}
	}
}
