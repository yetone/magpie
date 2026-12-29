package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
)

// toldOf stands in for the running app: what it is told of the settings, in
// order, each hook by its name.
func toldOf(t *testing.T) (told func() []string) {
	t.Helper()
	sandboxHome(t)
	ch := make(chan string, 100)
	say := func(what string) func() { return func() { ch <- what } }
	fonts, dock, busy, usage, alerts, lang, light, key := onFonts, onDock, onTrayBusy, onTrayUsage, onAlerts, onLang, onLight, onPanelShortcut
	onFonts, onTrayBusy, onTrayUsage, onAlerts, onLang, onLight = say("fonts"), say("bird"), say("usage"), say("alerts"), say("lang"), say("light")
	onDock = func(s settings.Settings) { ch <- "dock" }
	onPanelShortcut = func(s string) error { ch <- "key " + s; return nil }
	t.Cleanup(func() {
		onFonts, onDock, onTrayBusy, onTrayUsage, onAlerts, onLang, onLight, onPanelShortcut = fonts, dock, busy, usage, alerts, lang, light, key
		settingsFollowed.last = nil
	})
	settingsFollowed.last = nil
	return func() (got []string) {
		for {
			select {
			case s := <-ch:
				got = append(got, s)
			default:
				return got
			}
		}
	}
}

// setOutside saves one setting as `magpie settings set` and an agent's MCP
// call do.
func setOutside(t *testing.T, key string, v any) {
	t.Helper()
	value, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	body, err := settingsapi.Body(settings.Load(), key, value)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := settingsapi.Apply(body, false); err != nil {
		t.Fatalf("%s: %v", key, err)
	}
}

// What is told of the settings follows one changed outside the page: with
// `magpie settings set trayNoActivity on` the bird went on showing requests
// until a restart (huipeng on Discord).
func TestSettingsChangedOutsideReachTheApp(t *testing.T) {
	told := toldOf(t)
	settingsFollowed.look() // what the app runs with
	if got := told(); len(got) != 0 {
		t.Fatalf("the settings the app was made with were told again: %q", got)
	}
	for _, c := range []struct {
		key  string
		v    any
		want []string
	}{
		{"trayNoActivity", true, []string{"bird"}},
		{"dock", true, []string{"dock"}},
		{"trayNoLogos", true, []string{"usage"}},
		{"usageAlert", 80, []string{"alerts"}},
		{"lang", "zh", []string{"usage", "lang"}},
		{"lightweight", true, []string{"light"}},
		{"theme", "dark", nil}, // the page reads it itself
	} {
		setOutside(t, c.key, c.v)
		settingsFollowed.look()
		if got := told(); !slices.Equal(got, c.want) {
			t.Errorf("%s set outside: told %q, want %q", c.key, got, c.want)
		}
		settingsFollowed.look()
		if got := told(); len(got) != 0 {
			t.Errorf("%s told again by the next look: %q", c.key, got)
		}
	}
	// written by hand, a key the settings page doesn't save
	s := settings.Load()
	s.PanelShortcut = "ctrl+shift+m"
	s.UsageCardsHidden = []string{"codex"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	settingsFollowed.look()
	if got, want := told(), []string{"usage", "key " + settings.Load().PanelShortcut}; !slices.Equal(got, want) {
		t.Errorf("a file saved by hand: told %q, want %q", got, want)
	}
}

// The page's save is followed before it is answered, and once: the look
// that comes after it has nothing left to tell. A change made outside just
// before it is told with it.
func TestSettingsSavedOnThePageAreToldOnce(t *testing.T) {
	told := toldOf(t)
	settingsFollowed.look()
	h := Handler(nil, nil)
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	post("/api/settings", `{"trayNoActivity":true}`)
	if got := told(); !slices.Equal(got, []string{"bird"}) {
		t.Errorf("the page's save: told %q", got)
	}
	settingsFollowed.look()
	post("/api/settings/quota-left", `{"on":true}`)
	if got := told(); !slices.Equal(got, []string{"usage"}) {
		t.Errorf("used or left: told %q", got)
	}
	setOutside(t, "dock", true)
	post("/api/usage/arrange", `{"CardsHidden":["codex"]}`)
	if got := told(); !slices.Equal(got, []string{"dock", "usage"}) {
		t.Errorf("a card hidden after a change outside: told %q", got)
	}
	settingsFollowed.look()
	if got := told(); len(got) != 0 {
		t.Errorf("told again by the look: %q", got)
	}
}

// Settings that don't read whole, as an editor halfway through its save
// leaves them, are unknown: not the defaults, nor the save before, which
// reading them gives (lastgood). Nothing is told until they read again, and
// then only what changed.
func TestSettingsHalfWrittenTellNothing(t *testing.T) {
	told := toldOf(t)
	setOutside(t, "lang", "zh")
	setOutside(t, "trayNoActivity", true)
	settingsFollowed.look()
	path := settings.Path()
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for what, b := range map[string][]byte{"cut short": whole[:len(whole)/2], "empty": {}} {
		write(b)
		settingsFollowed.look()
		if got := told(); len(got) != 0 {
			t.Errorf("a settings.json %s told %q", what, got)
		}
		write(whole)
		settingsFollowed.look()
		if got := told(); len(got) != 0 {
			t.Errorf("the same settings back after one %s told %q", what, got)
		}
	}
	setOutside(t, "trayNoActivity", false)
	settingsFollowed.look()
	if got := told(); !slices.Equal(got, []string{"bird"}) {
		t.Fatalf("the change after it told %q", got)
	}
}

// The app looks by itself, and no more once a handover began: the new
// magpie has the tray by then.
func TestSettingsLookedAtUntilHandover(t *testing.T) {
	told := toldOf(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { keepSettingsFollowed(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	following := func() bool {
		settingsFollowed.mu.Lock()
		defer settingsFollowed.mu.Unlock()
		return settingsFollowed.last != nil
	}
	for end := time.Now().Add(30 * time.Second); !following(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first look never came")
		}
	}
	setOutside(t, "trayNoActivity", true)
	var got []string
	for end := time.Now().Add(30 * time.Second); len(got) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a setting changed outside was never told")
		}
		got = told()
	}
	if !slices.Equal(got, []string{"bird"}) {
		t.Fatalf("told %q", got)
	}
	cancel()
	<-done
	setOutside(t, "trayNoActivity", false)
	if got := told(); len(got) != 0 {
		t.Fatalf("told %q after the handover began", got)
	}
}

// The tray menu's Lightweight mode saves the setting alone, and what follows
// it is told once. Settings that can't be read are left as they are.
func TestTrayLightweightSaves(t *testing.T) {
	told := toldOf(t)
	if err := settings.Save(settings.Settings{Lang: "zh", TrayNoActivity: true}); err != nil {
		t.Fatal(err)
	}
	settingsFollowed.look()
	for _, on := range []bool{true, false} {
		if err := setLightweight(on); err != nil {
			t.Fatal(err)
		}
		if s := settings.Load(); s.LightweightOn() != on || s.Lang != "zh" || !s.TrayNoActivity {
			t.Fatalf("set to %v: lightweight %v, lang %q, tray activity off %v", on, s.LightweightOn(), s.Lang, s.TrayNoActivity)
		}
		if got := told(); !slices.Equal(got, []string{"light"}) {
			t.Errorf("set to %v: told %q", on, got)
		}
		settingsFollowed.look()
		if got := told(); len(got) != 0 {
			t.Errorf("set to %v: told again by the next look: %q", on, got)
		}
	}
	broken := []byte(`{"lang": "zh", `)
	if err := os.WriteFile(settings.Path(), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := setLightweight(true); err == nil {
		t.Error("saved over settings that can't be read")
	}
	if b, _ := os.ReadFile(settings.Path()); string(b) != string(broken) {
		t.Errorf("the settings that can't be read were written over: %q", b)
	}
	if got := told(); len(got) != 0 {
		t.Errorf("nothing saved, but told %q", got)
	}
}
