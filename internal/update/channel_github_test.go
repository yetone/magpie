package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// pickWorld is fallbackWorld with 0.1.4000, the one signed there, as
// Stable's and Daily's pick on GitHub, and 0.1.4001 out after it: the
// newest, which neither channel may be handed.
func pickWorld(t *testing.T) *fallbackWorld {
	t.Helper()
	w := newFallbackWorld(t, "0.1.4000")
	w.newest = "v0.1.4001"
	w.picks[settings.UpdateStable] = `{"version":"0.1.4000","urgent":false}`
	w.picks[settings.UpdateDaily] = `{"version":"0.1.4000","urgent":false}`
	return w
}

// siteDown has the site's feed and notes answer nothing, counted.
func siteDown(t *testing.T, w *fallbackWorld) (feed *atomic.Int32) {
	t.Helper()
	feed, _ = liveFeed(t, w, "0.1.4001")
	notes := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		notes.Add(1)
		rw.Write([]byte(`{"releases":[]}`))
	}))
	t.Setenv("MAGPIE_NOTES_FEED", "")
	old := notesFeed
	notesFeed = srv.URL + "/api/notes"
	t.Cleanup(func() {
		notesFeed = old
		srv.Close()
		if notes.Load() != 0 {
			t.Errorf("the site's notes were asked %d times", notes.Load())
		}
	})
	return feed
}

// GitHub only on Stable or Daily (coldin04 on X): the site is never asked,
// the channel's pick is read from GitHub, and its release (not the
// newest) is read, verified and downloaded from GitHub.
func TestGitHubOnlyReadsTheChannelFromGitHub(t *testing.T) {
	for _, ch := range []string{settings.UpdateStable, settings.UpdateDaily} {
		for _, limited := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s api limited %v", ch, limited), func(t *testing.T) {
				w := pickWorld(t)
				w.limited = limited
				feed := siteDown(t, w)
				sourceFor(t, settings.UpdateSourceGitHub)
				stableFor(t, ch)
				rel, err := LatestIn(context.Background(), "zh")
				if err != nil {
					t.Fatal(err)
				}
				if feed.Load() != 0 {
					t.Fatalf("the site's feed was asked %d times", feed.Load())
				}
				if rel.Version != "0.1.4000" || rel.Signed == nil {
					t.Fatalf("release %+v", rel)
				}
				if w.latestHits.Load() != 0 {
					t.Fatal("GitHub's newest release was asked for on a channel")
				}
				if limited && w.pickRawHits.Load() == 0 {
					t.Fatal("a limited API didn't go on to github.com for the pick")
				}
				staged, err := stageBinaryFor(context.Background(), rel.Assets[w.asset], filepath.Join(t.TempDir(), "magpie"))
				if err != nil {
					t.Fatal(err)
				}
				if b, _ := os.ReadFile(staged); string(b) != string(w.body) || w.dlHits.Load() != 1 {
					t.Fatalf("staged %q, GitHub asked %d", b, w.dlHits.Load())
				}
			})
		}
	}
}

// GitHub only with no pick GitHub can give: an error, never the newest
// release, and never the site.
func TestGitHubOnlyWithoutAPickIsAnError(t *testing.T) {
	for _, body := range []string{"", "{}", `{"version":"soon"}`, "not json"} {
		t.Run(body, func(t *testing.T) {
			w := pickWorld(t)
			if body == "" {
				delete(w.picks, settings.UpdateDaily)
			} else {
				w.picks[settings.UpdateDaily] = body
			}
			feed := siteDown(t, w)
			sourceFor(t, settings.UpdateSourceGitHub)
			stableFor(t, settings.UpdateDaily)
			if rel, err := Latest(context.Background()); err == nil {
				t.Fatalf("got %+v", rel)
			} else if !strings.Contains(err.Error(), "daily channel") {
				t.Fatalf("error %v doesn't say what failed", err)
			}
			if feed.Load() != 0 || w.latestHits.Load() != 0 || w.dlHits.Load() != 0 {
				t.Fatalf("feed %d, newest %d, files %d", feed.Load(), w.latestHits.Load(), w.dlHits.Load())
			}
		})
	}
}

// Automatic on Stable or Daily: the site's feed first; when it can't be
// reached, the pick GitHub keeps, not the newest release.
func TestChannelFallsBackToGitHubsPick(t *testing.T) {
	for _, ch := range []string{settings.UpdateStable, settings.UpdateDaily} {
		t.Run(ch, func(t *testing.T) {
			w := pickWorld(t) // the site's feed refuses connections
			stableFor(t, ch)
			rel, err := Latest(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if rel.Version != "0.1.4000" || w.latestHits.Load() != 0 || w.pickAPIHits.Load() == 0 {
				t.Fatalf("release %s, newest asked %d, pick asked %d", rel.Version, w.latestHits.Load(), w.pickAPIHits.Load())
			}
		})
	}
}

// Automatic on a channel with the site up: the feed's answer, and GitHub
// isn't asked.
func TestChannelUsesTheSiteWhileItAnswers(t *testing.T) {
	w := pickWorld(t)
	feed, _ := liveFeed(t, w, "0.1.4000")
	stableFor(t, settings.UpdateDaily)
	rel, err := Latest(context.Background())
	if err != nil || rel.Version != "0.1.4000" || feed.Load() != 1 {
		t.Fatalf("err %v, release %+v, feed %d", err, rel, feed.Load())
	}
	if w.pickAPIHits.Load()+w.pickRawHits.Load()+w.apiHits.Load() != 0 {
		t.Fatal("GitHub was asked")
	}
}

// A fresh install's Stable check (LatestStable) follows GitHub only too.
func TestGitHubOnlyLatestStable(t *testing.T) {
	w := pickWorld(t)
	feed := siteDown(t, w)
	sourceFor(t, settings.UpdateSourceGitHub)
	stableFor(t, "") // every version: LatestStable asks Stable whatever the channel
	rel, err := LatestStable(context.Background())
	if err != nil || rel.Version != "0.1.4000" {
		t.Fatalf("err %v, release %+v", err, rel)
	}
	if feed.Load() != 0 || w.latestHits.Load() != 0 {
		t.Fatalf("feed %d, newest %d", feed.Load(), w.latestHits.Load())
	}
}

// GitHub only: the notes What's new and the urgent check read come from
// GitHub's release list, and the site isn't asked.
func TestGitHubOnlyReadsNotesFromGitHub(t *testing.T) {
	w := pickWorld(t)
	siteDown(t, w)
	sourceFor(t, settings.UpdateSourceGitHub)
	// five pages of three releases, newest first: 0.1.4014 down to 0.1.4000
	v := 4014
	for p := 0; p < 5; p++ {
		var page []ghRelease
		for i := 0; i < 3; i++ {
			page = append(page, ghRelease{Tag: fmt.Sprintf("v0.1.%d", v), Body: fmt.Sprintf("en %d\n\n<!-- lang:zh -->\nzh %d", v, v), Page: fmt.Sprintf("https://github.com/x/releases/tag/v0.1.%d", v)})
			v--
		}
		page = append(page, make([]ghRelease, 97)...) // a full page: a hundred
		w.notes = append(w.notes, page)
	}
	notes, err := NotesBetween(context.Background(), "0.1.4005", "0.1.4009", "zh")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range notes {
		got = append(got, n.Version+"="+n.Notes)
	}
	if want := "0.1.4009=zh 4009 0.1.4008=zh 4008 0.1.4007=zh 4007 0.1.4006=zh 4006"; strings.Join(got, " ") != want {
		t.Fatalf("notes %v", got)
	}
	if w.listHits.Load() != 4 {
		t.Fatalf("pages asked %d, want 4 (it stops at after)", w.listHits.Load())
	}
	back, err := NotesBack(context.Background(), "0.1.4010", 2, "en")
	if err != nil || len(back) != 3 || back[0].Version != "0.1.4010" || back[2].Notes != "en 4008" {
		t.Fatalf("err %v, back %+v", err, back)
	}
	// past notesPages the list is cut, not read to its end
	old := notesPages
	notesPages = 2
	t.Cleanup(func() { notesPages = old })
	w.listHits.Store(0)
	if notes, err := NotesBetween(context.Background(), "0.1.3000", "0.1.4014", "en"); err != nil || len(notes) != 6 || w.listHits.Load() != 2 {
		t.Fatalf("err %v, %d notes, %d pages", err, len(notes), w.listHits.Load())
	}
	// a list GitHub refuses is an error
	w.limited = true
	if _, err := NotesBetween(context.Background(), "0.1.4002", "0.1.4009", "en"); err == nil {
		t.Fatal("a refused list read as no notes")
	}
}

// Automatic (#8225): the site's notes failing goes on to GitHub's release
// list; while the site answers, or with a notes feed of one's own, GitHub
// isn't asked.
func TestAutomaticNotesFallBackToGitHub(t *testing.T) {
	w := pickWorld(t)
	w.notes = [][]ghRelease{{
		{Tag: "v0.1.4003", Body: "en 4003"},
		{Tag: "v0.1.4002", Body: "en 4002"},
		{Tag: "v0.1.4001", Body: "en 4001"},
	}}
	status := new(atomic.Int32)
	status.Store(503)
	site := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(int(status.Load()))
		rw.Write([]byte(`{"releases":[{"version":"0.1.4003","notes":"site 4003"}]}`))
	}))
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_NOTES_FEED", "")
	old := notesFeed
	notesFeed = site.URL + "/api/notes"
	t.Cleanup(func() { notesFeed = old })

	notes, err := NotesBetween(context.Background(), "0.1.4001", "0.1.4003", "en")
	if err != nil || len(notes) != 2 || notes[0].Notes != "en 4003" || w.listHits.Load() == 0 {
		t.Fatalf("site down: err %v, notes %+v, GitHub asked %d", err, notes, w.listHits.Load())
	}

	// both down: an error that says both
	w.limited = true
	if _, err := NotesBetween(context.Background(), "0.1.4001", "0.1.4003", "en"); err == nil || !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), "GitHub") {
		t.Fatalf("both down: %v", err)
	}
	w.limited = false

	// the site up: its notes, GitHub not asked
	status.Store(200)
	w.listHits.Store(0)
	notes, err = NotesBetween(context.Background(), "0.1.4001", "0.1.4003", "en")
	if err != nil || len(notes) != 1 || notes[0].Notes != "site 4003" || w.listHits.Load() != 0 {
		t.Fatalf("site up: err %v, notes %+v, GitHub asked %d", err, notes, w.listHits.Load())
	}

	// a notes feed of one's own doesn't fall back
	t.Setenv("MAGPIE_NOTES_FEED", site.URL+"/own")
	status.Store(503)
	if _, err := NotesBetween(context.Background(), "0.1.4001", "0.1.4003", "en"); err == nil || w.listHits.Load() != 0 {
		t.Fatalf("own feed: err %v, GitHub asked %d", err, w.listHits.Load())
	}
}
