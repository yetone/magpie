package settingsapi

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// The Settings page's save is made over settings a request holds: what
// another magpie saved inside that second stays, where the page sent
// nothing of it or what it had.
func TestApplyKeepsWhatWasSavedElsewhere(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{Currency: "usd"}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	write := func(from, to string) {
		t.Helper()
		b, err := os.ReadFile(settings.Path())
		if err != nil || !strings.Contains(string(b), from) {
			t.Fatalf("%v: no %s in %s", err, from, b)
		}
		old = old.Add(time.Minute)
		if err := os.WriteFile(settings.Path(), []byte(strings.Replace(string(b), from, to, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(settings.Path(), old, old); err != nil {
			t.Fatal(err)
		}
	}
	write(`"currency": "usd"`, `"currency": "usd", "updateChannel": "stable"`)
	defer filememo.Hold()()
	if settings.Load().UpdateChannel != "stable" {
		t.Fatal("not read")
	}
	write(`"currency": "usd", "updateChannel": "stable"`, `"currency": "cny", "updateChannel": "daily"`)
	if settings.Load().Currency != "usd" {
		t.Fatal("not held: the test no longer holds what it is about")
	}
	if _, _, err := Apply([]byte(`{"theme":"dark","lang":"en","currency":"usd"}`), false); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.Theme != "dark" || s.Lang != "en" || s.Currency != "cny" || s.UpdateChannel != "daily" {
		t.Fatalf("theme %q, lang %q, currency %q, channel %q", s.Theme, s.Lang, s.Currency, s.UpdateChannel)
	}
}
