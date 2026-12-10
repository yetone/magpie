package provider

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Settings' "Fetch pages in search turns" was what turned DeepSeek's
// native web tools on before #9689 gave the provider a switch of its own:
// a user who had it on keeps them on after the upgrade, once. A switch
// the user turns off after that stays off, a provider added after starts
// off, a user who never turned the setting on starts off, and settings
// that can't be read carry nothing.
func TestCarryNativeFetchOnce(t *testing.T) {
	// providers.json as a magpie before the switch wrote it: DeepSeek's own
	// Anthropic API, a DeepSeek reached over Chat only, and another
	// vendor's Anthropic API
	old := []byte(`{"providers": [
  {"id": "deepseek", "name": "DeepSeek", "key": "sk-ds", "chat": "https://api.deepseek.com/v1", "anthropic": "https://api.deepseek.com/anthropic"},
  {"id": "ds-chat", "name": "DeepSeek chat", "key": "sk-ds", "chat": "https://api.deepseek.com/v1"},
  {"id": "kimi", "name": "Kimi", "key": "sk-k", "anthropic": "https://api.moonshot.ai/anthropic"}
]}`)
	start := func(t *testing.T, searchFetch bool) {
		t.Helper()
		azureHome(t)
		if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(Path(), old, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := settings.Save(settings.Settings{SearchFetch: searchFetch}); err != nil {
			t.Fatal(err)
		}
	}
	on := func(t *testing.T, id string) bool {
		t.Helper()
		f, err := read()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range f.Providers {
			if p.ID == id {
				return p.NativeFetch
			}
		}
		t.Fatalf("no provider %s", id)
		return false
	}

	t.Run("carried once", func(t *testing.T) {
		start(t, true)
		if n, err := CarryNativeFetch(); err != nil || n != 1 {
			t.Fatalf("carry = %d, %v; want 1 provider turned on", n, err)
		}
		if !on(t, "deepseek") {
			t.Fatal("DeepSeek's own Anthropic API: native fetch off after the carry, want on")
		}
		if on(t, "ds-chat") || on(t, "kimi") {
			t.Fatal("a provider that doesn't take native fetch was turned on")
		}
		// the user turns it off: the next start leaves it off
		f, _ := read()
		for i := range f.Providers {
			if f.Providers[i].ID == "deepseek" {
				f.Providers[i].NativeFetch = false
				if err := Save(f.Providers[i]); err != nil {
					t.Fatal(err)
				}
			}
		}
		if n, err := CarryNativeFetch(); err != nil || n != 0 || on(t, "deepseek") {
			t.Fatalf("second start: carry = %d, %v, on=%v; want the user's off kept", n, err, on(t, "deepseek"))
		}
	})

	t.Run("provider added after", func(t *testing.T) {
		start(t, false)
		// a magpie with the switch writes the catalog (a provider added),
		// then the user turns Settings' fetch on
		if _, err := Add(Provider{Name: "DeepSeek 2", Key: "sk-2", Anthropic: "https://api.deepseek.com/anthropic"}); err != nil {
			t.Fatal(err)
		}
		if err := settings.Save(settings.Settings{SearchFetch: true}); err != nil {
			t.Fatal(err)
		}
		if n, err := CarryNativeFetch(); err != nil || n != 0 {
			t.Fatalf("carry after a write by this magpie = %d, %v; want nothing", n, err)
		}
		if on(t, "deepseek") {
			t.Fatal("native fetch turned on by a Settings choice made after the upgrade")
		}
	})

	t.Run("never set", func(t *testing.T) {
		start(t, false)
		if n, err := CarryNativeFetch(); err != nil || n != 0 {
			t.Fatalf("carry = %d, %v; want none", n, err)
		}
		if on(t, "deepseek") {
			t.Fatal("native fetch on for a user who never turned search fetch on")
		}
		// nothing to carry: providers.json is left as it was
		if b, _ := os.ReadFile(Path()); !bytes.Equal(b, old) {
			t.Fatalf("providers.json written with nothing carried:\n%s", b)
		}
	})

	t.Run("settings unreadable", func(t *testing.T) {
		start(t, true)
		if err := os.WriteFile(settings.Path(), []byte(`{"searchFetch": tr`), 0o600); err != nil {
			t.Fatal(err)
		}
		bak, _ := filepath.Glob(settings.Path() + "*")
		for _, b := range bak {
			if b != settings.Path() {
				os.Remove(b)
			}
		}
		if _, err := CarryNativeFetch(); err == nil {
			t.Fatal("carry with settings.json unreadable: no error")
		}
		if b, _ := os.ReadFile(Path()); !bytes.Equal(b, old) {
			t.Fatalf("providers.json written while settings were unknown:\n%s", b)
		}
	})
}
