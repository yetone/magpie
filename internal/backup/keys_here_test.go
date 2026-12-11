package backup

import (
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// EKvan on Discord: a backup made on one computer and imported on the one
// sharing magpie took the keys made there away, and every model the other
// computer's remote-magpie provider sent through it answered 401 for its
// key. A file import keeps every key here the file has never seen, the
// default key included; Undo and sync still put the store in whole.
func TestFileImportKeepsKeysHere(t *testing.T) {
	type side struct {
		def, client string // secrets
		defID       string
	}
	// exporter: the computer the backup comes from, sharing or not
	export := func(t *testing.T, sharing bool) ([]byte, side) {
		t.Helper()
		home(t)
		var s side
		if sharing {
			if err := access.ConfigureLAN(true, false); err != nil {
				t.Fatal(err)
			}
			st := settings.Load()
			s.def, s.defID = st.LANKey, st.LANKeyID
		}
		var err error
		if s.client, err = access.Update("add-key", access.Change{Name: "Laptop"}); err != nil {
			t.Fatal(err)
		}
		if err := access.RestoreGroups([]access.AccountGroup{{ID: "g-there", Name: "There"}}); err != nil {
			t.Fatal(err)
		}
		b, err := Collect(true, "test")
		if err != nil {
			t.Fatal(err)
		}
		data, err := Seal(b, "pw")
		if err != nil {
			t.Fatal(err)
		}
		return data, s
	}
	// here: the computer it is imported on, sharing, with a key of its own
	// another computer sends
	here := func(t *testing.T) side {
		t.Helper()
		home(t)
		if err := access.ConfigureLAN(true, false); err != nil {
			t.Fatal(err)
		}
		st := settings.Load()
		s := side{def: st.LANKey, defID: st.LANKeyID}
		var err error
		if s.client, err = access.Update("add-key", access.Change{Name: "Remote"}); err != nil {
			t.Fatal(err)
		}
		if err := access.RestoreGroups([]access.AccountGroup{{ID: "g-here", Name: "Here"}}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	restore := func(t *testing.T, data []byte, parts Parts) {
		t.Helper()
		b, err := Open(data, "pw")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(b, parts); err != nil {
			t.Fatal(err)
		}
	}
	lets := func(t *testing.T, what, secret string) {
		t.Helper()
		if _, ok := access.Authenticate(secret); !ok {
			keys, _ := access.List()
			t.Fatalf("%s is no longer let in: %+v", what, keys)
		}
	}
	defaults := func(t *testing.T) []access.Key {
		t.Helper()
		keys, err := access.List()
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(keys, func(k access.Key) bool { return !k.LAN })
	}
	groups := func(t *testing.T, want ...string) {
		t.Helper()
		gs, err := access.AccountGroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range want {
			if !slices.ContainsFunc(gs, func(g access.AccountGroup) bool { return g.ID == id }) {
				t.Fatalf("account group %s lost: %+v", id, gs)
			}
		}
	}

	t.Run("the file brings its own default key", func(t *testing.T) {
		data, there := export(t, true)
		me := here(t)
		restore(t, data, All)
		parts := All
		parts.KeepKeysHere = true
		me = here(t)
		restore(t, data, parts)
		lets(t, "this computer's own key", me.client)
		lets(t, "this computer's default key", me.def)
		lets(t, "the backup's key", there.client)
		lets(t, "the backup's default key", there.def)
		if d := defaults(t); len(d) != 1 || d[0].ID != there.defID {
			t.Fatalf("one default key, the backup's: %+v", d)
		}
		if s := settings.Load(); s.LANKeyID != there.defID || s.LANKey != there.def {
			t.Fatalf("settings name the default %q, want the backup's %q", s.LANKeyID, there.defID)
		}
		groups(t, "g-there", "g-here")
	})

	t.Run("the file has no default key", func(t *testing.T) {
		data, there := export(t, false)
		me := here(t)
		parts := All
		parts.KeepKeysHere = true
		restore(t, data, parts)
		lets(t, "this computer's own key", me.client)
		lets(t, "this computer's default key", me.def)
		lets(t, "the backup's key", there.client)
		if d := defaults(t); len(d) != 1 || d[0].ID != me.defID {
			t.Fatalf("this computer's default stays its default: %+v", d)
		}
		if s := settings.Load(); s.LANKeyID != me.defID || s.LANKey != me.def {
			t.Fatalf("settings name the default %q, want this computer's %q", s.LANKeyID, me.defID)
		}
		groups(t, "g-there", "g-here")
	})

	t.Run("undo and sync still put the store in whole", func(t *testing.T) {
		data, there := export(t, true)
		me := here(t)
		restore(t, data, Parts{Settings: true})
		if _, ok := access.Authenticate(me.client); ok {
			t.Fatal("a store put in whole kept a key it doesn't have")
		}
		lets(t, "the backup's key", there.client)
	})

	t.Run("a store here that can't be read stops the import", func(t *testing.T) {
		data, _ := export(t, true)
		me := here(t)
		before := settings.Load()
		raw, err := os.ReadFile(access.Path())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(access.Path(), []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		b, err := Open(data, "pw")
		if err != nil {
			t.Fatal(err)
		}
		parts := All
		parts.KeepKeysHere = true
		if _, err := Restore(b, Parts{Settings: true, KeepKeysHere: true}); err == nil {
			t.Fatal("an unreadable store was read as none")
		}
		if got, _ := os.ReadFile(access.Path()); string(got) != "{not json" {
			t.Fatalf("the store was written over: %s", got)
		}
		if s := settings.Load(); s.LANKeyID != before.LANKeyID || s.LANKey != before.LANKey {
			t.Fatal("settings were written before the store was read")
		}
		if err := os.WriteFile(access.Path(), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		lets(t, "this computer's own key", me.client)
	})
}
