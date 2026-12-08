package memdistill

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

func TestModelIDMovesMemoryReader(t *testing.T) {
	for _, tc := range []struct{ model, want string }{
		{"relay/old", "relay/new"},
		{"magpie/relay/old", "magpie/relay/new"},
		{"other/old", "other/old"},
		{"relay/old-extra", "relay/old-extra"},
		{"group/old", "group/old"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			newSandbox(t)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("APPDATA", t.TempDir())
			if err := provider.Save(provider.Provider{ID: "relay", Key: "fake", Chat: "http://127.0.0.1:1/v1", Models: []string{"old"}}); err != nil {
				t.Fatal(err)
			}
			if _, err := Set(false, tc.model); err != nil {
				t.Fatal(err)
			}
			secret, err := access.Update("add-key", access.Change{Name: "Model reader"})
			if err != nil {
				t.Fatal(err)
			}
			keys, err := access.List()
			if err != nil || len(keys) != 1 {
				t.Fatalf("keys = %v: %v", keys, err)
			}
			if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"relay/old", "other/*"}}); err != nil {
				t.Fatal(err)
			}
			if _, changed, err := provider.SetModelID("relay/old", "new"); err != nil || !changed {
				t.Fatalf("SetModelID: changed=%v err=%v", changed, err)
			}
			if got, err := Load(); err != nil || got.Model != tc.want {
				t.Fatalf("memory model = %q, want %q: %v", got.Model, tc.want, err)
			}
			if who, ok := access.Authenticate(secret); !ok || !slices.Equal(who.Models, []string{"relay/new", "other/*"}) {
				t.Fatalf("key restriction after the memory model moved: %v, authenticated=%v", who.Models, ok)
			}
		})
	}
}
