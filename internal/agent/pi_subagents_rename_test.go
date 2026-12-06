package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// #9115 (ManTouMT): a sync moved Pi's subagents off first/small, deselected,
// onto second/small and remembered the pick. Renaming second, the
// provider the sync left them on, forgot the pick: the field's own move
// read as the user's, and a Left still on the old id would have at the
// next sync too. Once first/small is back, the pick is put back. Renaming
// the pick's own provider moves the pick with it.
func TestPiRenameKeepsTheSubagentPickTakenOff(t *testing.T) {
	sub := func(settings string) string { v, _ := edit.GetJSON(settings, piSubagentKey); return v }
	gone := func(home string) string { return pi(home).Field("subagent").Gone() }
	first := func(models ...string) provider.Provider {
		return provider.Provider{ID: "first", Name: "First", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}
	}
	setUp := func(t *testing.T) (home, settings string) {
		t.Helper()
		home, dir := piSubagentsHome(t, `{"packages":["npm:pi-subagents"]}`)
		settings = filepath.Join(dir, "settings.json")
		// the helper's own provider would serve small too
		if err := provider.Delete("p"); err != nil {
			t.Fatal(err)
		}
		mustSave(t, first("lead", "small"))
		mustSave(t, provider.Provider{ID: "second", Name: "Second", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"small"}})
		a := pi(home)
		mustApply(t, a, "model", "magpie/first/lead")
		mustApply(t, a, "subagent", "magpie/first/small:high")
		mustSave(t, first("lead"))
		if err := pi(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if v, g := sub(settings), gone(home); v != "magpie/second/small:high" || g != "magpie/first/small:high" {
			t.Fatalf("the sync left %q, gone %q", v, g)
		}
		return home, settings
	}

	t.Run("the fallback's provider", func(t *testing.T) {
		home, settings := setUp(t)
		if _, err := RenameProvider("second", "backup"); err != nil {
			t.Fatal(err)
		}
		if v, g := sub(settings), gone(home); v != "magpie/backup/small:high" || g != "magpie/first/small:high" {
			t.Fatalf("after the rename: %q, gone %q", v, g)
		}
		mustSave(t, first("lead", "small"))
		if err := pi(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if v, g := sub(settings), gone(home); v != "magpie/first/small:high" || g != "" {
			t.Fatalf("not put back once first/small is there again: %q, gone %q\n%s", v, g, readFile(settings))
		}
	})

	t.Run("the pick's provider", func(t *testing.T) {
		home, settings := setUp(t)
		if _, err := RenameProvider("first", "lead"); err != nil {
			t.Fatal(err)
		}
		if v, g := sub(settings), gone(home); v != "magpie/second/small:high" || g != "magpie/lead/small:high" {
			t.Fatalf("after the rename: %q, gone %q", v, g)
		}
		p, err := provider.Find("lead")
		if err != nil {
			t.Fatal(err)
		}
		p.Models = []string{"lead", "small"}
		mustSave(t, *p)
		if err := pi(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if v := sub(settings); v != "magpie/lead/small:high" {
			t.Fatalf("not put back under the new id: %q", v)
		}
	})

	t.Run("a pick since still holds", func(t *testing.T) {
		home, settings := setUp(t)
		mustApply(t, pi(home), "subagent", "magpie/first/lead")
		if g := gone(home); g != "" {
			t.Fatalf("Gone after a pick: %q", g)
		}
		mustSave(t, first("lead", "small"))
		if err := pi(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if v := sub(settings); v != "magpie/first/lead" {
			t.Fatalf("the pick since was undone: %q", v)
		}
	})
}
