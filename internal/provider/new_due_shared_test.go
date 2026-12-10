package provider

import (
	"fmt"
	"path/filepath"
	"testing"
)

// The minute's look for new lists reads the providers as sharedAll keeps
// them, so a provider it fetches is fetched from a copy of its own: a
// fetch that changes its list, keys or headers changes nothing another
// reader of the shared list sees.
func TestDueFetchedFromACopy(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	ps := []Provider{{
		ID: "acct", Key: "k", Keys: []KeyAccount{{Key: "a"}}, Models: []string{"m1"},
		Headers: map[string]string{"x": "1"},
		Account: &Account{Agent: "codex", User: "u@example.com"},
	}}
	due, _ := newDueWaiting(ps, true)
	if len(due) != 1 {
		t.Fatalf("due = %d, want the account never listed", len(due))
	}
	due[0].p.Keys[0].Key = "changed"
	due[0].p.Models[0] = "changed"
	due[0].p.Headers["x"] = "changed"
	if ps[0].Keys[0].Key != "a" || ps[0].Models[0] != "m1" || ps[0].Headers["x"] != "1" {
		t.Fatalf("a due provider's fetch changed the shared list: %+v", ps[0])
	}
}

// BenchmarkNewListedLook is KeepNewListed's look, once a minute, at 30
// providers of 60 models each when none is due: from All's copies (all)
// and from the shared list (shared).
func BenchmarkNewListedLook(b *testing.B) {
	isolate(b)
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("USERPROFILE", home)
	b.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	b.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	b.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	var models []string
	for i := range 60 {
		models = append(models, fmt.Sprintf("m%d", i))
	}
	for i := range 30 {
		if err := Save(Provider{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("P%d", i), Key: "k", Models: models, Anthropic: "http://127.0.0.1:9"}); err != nil {
			b.Fatal(err)
		}
	}
	Changed()
	for _, c := range []struct {
		name string
		list func() []Provider
	}{{"all", All}, {"shared", sharedAll}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				newDueWaiting(c.list(), true)
			}
		})
	}
}
