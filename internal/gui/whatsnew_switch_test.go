package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/internal/update"
)

// Settings' When to show what's new on Off (the old switch off): after an update the
// release notes don't open by themselves, in a window or magpie web, as
// GET /api/whatsnew says show false; Settings' What's new row still opens
// them, and a save from a page that doesn't send the switch keeps it (Alex
// on Discord). Settings that can't be read show nothing by themselves
// either, as the switch may be off in them.
func TestWhatsNewSwitchOffKeepsItShut(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"releases": []update.Note{
			{Version: "0.1.606", Notes: "- six"},
			{Version: "0.1.605", Notes: "- five"},
		}})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_NOTES_FEED", srv.URL)
	t.Setenv("MAGPIE_UPDATE_FEED", "http://127.0.0.1:1/")
	oldV, oldNews := Version, news
	t.Cleanup(func() { Version, news = oldV, oldNews })
	save := func(body string) {
		t.Helper()
		if _, _, err := settingsapi.Apply([]byte(body), false); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	whatsNewRoutes(mux)
	get := func(q string) whatsNewJSON {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/whatsnew?lang=en"+q, nil))
		var j whatsNewJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return j
	}
	upgrade := func() {
		Version = "0.1.604"
		(&whatsNew{}).start()
		Version = "0.1.606"
		news = &whatsNew{}
		news.start()
	}

	save(`{"theme":"dark","noWhatsNew":true}`)
	if !settings.Load().NoWhatsNew {
		t.Fatal("the switch wasn't saved")
	}
	upgrade()
	if j := get(""); j.Show || len(j.Releases) != 0 {
		t.Fatalf("switch off, after an update: %+v", j)
	}
	if j := get("&all=1"); j.Show || len(j.Releases) != 2 || j.Releases[0].Version != "0.1.606" {
		t.Fatalf("switch off, Settings' What's new: %+v", j)
	}
	// a page or CLI that doesn't send it leaves it as it was
	save(`{"theme":"light"}`)
	if s := settings.Load(); !s.NoWhatsNew || s.Theme != "light" {
		t.Fatalf("a save without the switch: off %v theme %q", s.NoWhatsNew, s.Theme)
	}
	if j := get(""); j.Show {
		t.Fatalf("switch off after another save: %+v", j)
	}

	// settings that can't be read: unknown, so nothing by itself
	f := filepath.Join(settings.Dir(), "settings.json")
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(f)
	if err := os.Mkdir(f, 0o755); err != nil { // there, and unreadable as a file
		t.Fatal(err)
	}
	if _, err := settings.LoadChecked(); err == nil {
		t.Fatal("a folder in settings.json's place read as settings")
	}
	if j := get(""); j.Show {
		t.Fatalf("unreadable settings: %+v", j)
	}
	os.Remove(f)
	os.WriteFile(f, b, 0o644)

	// on again (the default): shown once, as before
	save(`{"theme":"light","noWhatsNew":false}`)
	if j := get(""); !j.Show || len(j.Releases) != 2 {
		t.Fatalf("switch on: %+v", j)
	}
	// and from a fresh setup, with no switch saved at all
	os.Remove(f)
	upgrade()
	if j := get(""); !j.Show {
		t.Fatalf("default: %+v", j)
	}
}

// Settings' "When to show what's new" (humorce on Discord: on, the notes
// never came after a restart to update; they came before it, and that
// couldn't be turned off). After a restart to update: Before updating, the
// default, shows nothing by itself, the ask before it had them; After
// updating shows them once; Off shows nothing. An update put in outside
// magpie, with no ask, shows them on Before too, as it always did. The old
// switch turned off reads as Off, never touched as Before.
func TestWhatsNewWhenAfterARestartToUpdate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"releases": []update.Note{
			{Version: "0.1.606", Notes: "- six"},
			{Version: "0.1.605", Notes: "- five"},
		}})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_NOTES_FEED", srv.URL)
	t.Setenv("MAGPIE_UPDATE_FEED", "http://127.0.0.1:1/")
	oldV, oldNews := Version, news
	t.Cleanup(func() { Version, news = oldV, oldNews })
	mux := http.NewServeMux()
	whatsNewRoutes(mux)
	get := func(q string) whatsNewJSON {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/whatsnew?lang=en"+q, nil))
		var j whatsNewJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return j
	}
	// inApp: the update came by Settings' or the header's Restart to update
	upgrade := func(inApp bool) {
		Version = "0.1.604"
		(&whatsNew{}).start()
		Version = "0.1.606"
		if inApp {
			updatedInApp(Version)
		}
		news = &whatsNew{}
		news.start()
	}
	f := filepath.Join(settings.Dir(), "settings.json")
	write := func(body string) {
		t.Helper()
		if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, file  string
		inApp, show bool
	}{
		{"never set, restart to update", `{}`, true, false},
		{"never set, updated outside magpie", `{}`, false, true},
		{"before, restart to update", `{"whatsNew":"before"}`, true, false},
		{"before, updated outside magpie", `{"whatsNew":"before"}`, false, true},
		{"after, restart to update", `{"whatsNew":"after"}`, true, true},
		{"after, updated outside magpie", `{"whatsNew":"after"}`, false, true},
		{"off, restart to update", `{"whatsNew":"off"}`, true, false},
		{"off, updated outside magpie", `{"whatsNew":"off"}`, false, false},
		{"old switch off", `{"noWhatsNew":true}`, false, false},
		{"old switch off, restart to update", `{"noWhatsNew":true}`, true, false},
		{"old switch on", `{"noWhatsNew":false}`, true, false},
		{"after over the old switch off", `{"whatsNew":"after","noWhatsNew":true}`, true, true},
	} {
		write(c.file)
		upgrade(c.inApp)
		j := get("")
		if j.Show != c.show || c.show && len(j.Releases) != 2 {
			t.Errorf("%s: show %v, %d releases; want show %v", c.name, j.Show, len(j.Releases), c.show)
		}
		// Settings' What's new opens them, whatever it says
		if j := get("&all=1"); len(j.Releases) != 2 {
			t.Errorf("%s: Settings' What's new: %+v", c.name, j)
		}
		if c.show {
			news.seen()
			if j := get(""); j.Show {
				t.Errorf("%s: shown twice", c.name)
			}
		}
	}
}
