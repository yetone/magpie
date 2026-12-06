package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// Recreating whatsNew is a new process: no notes or pending state is carried over
// The real Settings route must still ask for the upgrade's same release range
func TestWhatsNewSinceLastUpdateSurvivesRestart(t *testing.T) {
	for _, channel := range []string{"", settings.UpdateStable, settings.UpdateDaily} {
		for _, mode := range []struct{ inApp, quiet bool }{{}, {true, false}, {false, true}, {true, true}} {
			t.Run(channel+"/in-app="+strconv.FormatBool(mode.inApp)+"/quiet="+strconv.FormatBool(mode.quiet), func(t *testing.T) {
				sandboxHome(t)
				s := settings.Load()
				s.UpdateChannel = channel
				if err := settings.Save(s); err != nil {
					t.Fatal(err)
				}
				var notes []update.Note
				for i := 610; i >= 598; i-- {
					notes = append(notes, update.Note{Version: "0.1." + strconv.Itoa(i), Notes: "- fix " + strconv.Itoa(i)})
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					json.NewEncoder(w).Encode(map[string]any{"releases": notes})
				}))
				t.Cleanup(srv.Close)
				t.Setenv("MAGPIE_NOTES_FEED", srv.URL)
				t.Setenv("MAGPIE_UPDATE_FEED", "http://127.0.0.1:1/")
				oldVersion, oldNews, oldUpdates := Version, news, updates
				t.Cleanup(func() { Version, news, updates = oldVersion, oldNews, oldUpdates })
				updates = &updater{state: "latest", notesIn: "en"}
				mux := http.NewServeMux()
				whatsNewRoutes(mux)
				start := func(version string) {
					Version, news = version, &whatsNew{}
					news.start()
				}
				ask := func(query string) whatsNewJSON {
					t.Helper()
					rw := httptest.NewRecorder()
					mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/whatsnew?lang=en"+query, nil))
					var got whatsNewJSON
					if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &got) != nil {
						t.Fatalf("notes route: %d %s", rw.Code, rw.Body.String())
					}
					return got
				}
				check := func(want []string) {
					t.Helper()
					got := ask("&all=1")
					var versions []string
					for _, note := range got.Releases {
						versions = append(versions, note.Version)
					}
					if got.Error != "" || !slices.Equal(versions, want) {
						t.Fatalf("since last update on %s: %v, want %v (%s)", Version, versions, want, got.Error)
					}
				}
				start("0.1.600")
				if got := ask(""); got.Show {
					t.Fatal("a fresh install showed the update dialog")
				}
				if err := setQuietToday(mode.quiet); err != nil {
					t.Fatal(err)
				}
				if mode.inApp {
					updatedInApp("0.1.604") // only a local marker, no installer or restart
				}
				start("0.1.604")
				if got := ask(""); got.Show != (!mode.inApp && !mode.quiet) {
					t.Fatalf("first start: show=%v, in-app=%v quiet=%v", got.Show, mode.inApp, mode.quiet)
				}
				want := []string{"0.1.604", "0.1.603", "0.1.602", "0.1.601"}
				check(want)
				news.seen()
				for range 2 {
					start("0.1.604")
					if got := ask(""); got.Show || len(got.Releases) != 0 {
						t.Fatalf("restart reopens the update dialog: %+v", got)
					}
					check(want)
				}
				start("dev")
				if got := ask("&all=1"); got.Show || len(got.Releases) != 0 {
					t.Fatalf("a source build showed release notes: %+v", got)
				}
				start("0.1.604")
				check(want)
				start("0.1.606")
				check([]string{"0.1.606", "0.1.605"})
				start("0.1.606")
				check([]string{"0.1.606", "0.1.605"})
				// A downgrade starts no upgrade interval, including after a restart
				start("0.1.603")
				check([]string{"0.1.603"})
				start("0.1.603")
				check([]string{"0.1.603"})
			})
		}
	}
}

// An older installation has no saved range, and a damaged or stale marker
// cannot tell which release the user last upgraded from
func TestWhatsNewRangeMarkerDoesNotGuess(t *testing.T) {
	for _, tc := range []struct {
		name, marker string
	}{
		{name: "missing"},
		{name: "malformed", marker: `{`},
		{name: "another release", marker: `{"version":"0.1.603","after":"0.1.600"}`},
		{name: "future lower bound", marker: `{"version":"0.1.604","after":"0.1.605"}`},
		{name: "source lower bound", marker: `{"version":"0.1.604","after":"dev"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandboxHome(t)
			dir := settings.Dir()
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, lastRunFile), []byte("0.1.604\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, "whatsnew-last-update.json"), []byte(tc.marker), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"releases": []update.Note{
					{Version: "0.1.604", Notes: "- current"}, {Version: "0.1.603", Notes: "- older"},
				}})
			}))
			t.Cleanup(srv.Close)
			t.Setenv("MAGPIE_NOTES_FEED", srv.URL)
			oldV, oldNews, oldUpdates := Version, news, updates
			t.Cleanup(func() { Version, news, updates = oldV, oldNews, oldUpdates })
			Version, news, updates = "0.1.604", &whatsNew{}, &updater{state: "latest", notesIn: "en"}
			news.start()
			mux := http.NewServeMux()
			whatsNewRoutes(mux)
			rw := httptest.NewRecorder()
			mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/whatsnew?all=1&lang=en", nil))
			var got whatsNewJSON
			if err := json.Unmarshal(rw.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if rw.Code != http.StatusOK || got.Show || got.Error != "" || len(got.Releases) != 1 || got.Releases[0].Version != "0.1.604" {
				t.Fatalf("an unknown update range: %d %+v", rw.Code, got)
			}
		})
	}
}

// A failed read is an unknown range and must not replace the saved files
func TestWhatsNewUnreadableRangeMarkerKeepsFiles(t *testing.T) {
	sandboxHome(t)
	dir := settings.Dir()
	marker := filepath.Join(dir, "whatsnew-last-update.json")
	if err := os.MkdirAll(marker, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(marker, "kept")
	if err := os.WriteFile(sentinel, []byte("unreadable range\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(marker); err == nil {
		t.Fatal("the range fixture must fail to read")
	}
	last := filepath.Join(dir, lastRunFile)
	if err := os.WriteFile(last, []byte("0.1.604\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keptTime := time.Unix(1000000000, 0)
	if err := os.Chtimes(last, keptTime, keptTime); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(last)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"releases": []update.Note{
			{Version: "0.1.604", Notes: "- current"}, {Version: "0.1.603", Notes: "- older"},
		}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MAGPIE_NOTES_FEED", srv.URL)
	oldV, oldNews, oldUpdates := Version, news, updates
	t.Cleanup(func() { Version, news, updates = oldV, oldNews, oldUpdates })
	Version, news, updates = "0.1.604", &whatsNew{}, &updater{state: "latest", notesIn: "en"}
	news.start()
	mux := http.NewServeMux()
	whatsNewRoutes(mux)
	rw := httptest.NewRecorder()
	mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/whatsnew?all=1&lang=en", nil))
	var got whatsNewJSON
	if err := json.Unmarshal(rw.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rw.Code != http.StatusOK || got.Show || got.Error != "" || len(got.Releases) != 1 || got.Releases[0].Version != "0.1.604" {
		t.Fatalf("an unreadable update range: %d %+v", rw.Code, got)
	}
	entries, err := os.ReadDir(marker)
	if err != nil || len(entries) != 1 || entries[0].Name() != "kept" {
		t.Fatalf("the unreadable marker changed: %v %v", entries, err)
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "unreadable range\n" {
		t.Fatalf("the marker's contents changed: %q %v", b, err)
	}
	if b, err := os.ReadFile(last); err != nil || string(b) != "0.1.604\n" {
		t.Fatalf("last-version changed: %q %v", b, err)
	}
	after, err := os.Stat(last)
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("last-version was rewritten: %v", err)
	}
}

// If saving the range fails, last-version must leave the old lower bound
// available for the next process instead of claiming the upgrade was recorded
func TestWhatsNewRangeWriteFailureKeepsLastVersion(t *testing.T) {
	sandboxHome(t)
	dir := settings.Dir()
	if err := os.MkdirAll(filepath.Join(dir, "whatsnew-last-update.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	last := filepath.Join(dir, lastRunFile)
	if err := os.WriteFile(last, []byte("0.1.600\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var notes []update.Note
		for i := 604; i >= 599; i-- {
			notes = append(notes, update.Note{Version: "0.1." + strconv.Itoa(i), Notes: "- fix"})
		}
		json.NewEncoder(w).Encode(map[string]any{"releases": notes})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MAGPIE_NOTES_FEED", srv.URL)
	old, oldNews, oldUpdates := Version, news, updates
	t.Cleanup(func() { Version, news, updates = old, oldNews, oldUpdates })
	Version = "0.1.604"
	n := &whatsNew{}
	n.start()
	b, err := os.ReadFile(last)
	if err != nil || strings.TrimSpace(string(b)) != "0.1.600" {
		t.Fatalf("lost the lower bound after saving the range failed: %q %v", b, err)
	}
	if err := os.Remove(filepath.Join(dir, "whatsnew-last-update.json")); err != nil {
		t.Fatal(err)
	}
	n = &whatsNew{}
	n.start()
	n = &whatsNew{}
	n.start()
	news, updates = n, &updater{state: "latest", notesIn: "en"}
	mux := http.NewServeMux()
	whatsNewRoutes(mux)
	rw := httptest.NewRecorder()
	mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/whatsnew?all=1&lang=en", nil))
	var got whatsNewJSON
	if err := json.Unmarshal(rw.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, note := range got.Releases {
		versions = append(versions, note.Version)
	}
	if rw.Code != http.StatusOK || got.Show || got.Error != "" || !slices.Equal(versions, []string{"0.1.604", "0.1.603", "0.1.602", "0.1.601"}) {
		t.Fatalf("the next start did not recover the saved range: %d %+v", rw.Code, got)
	}
}
