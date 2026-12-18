package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 噜噜噜~ on Discord: with Download updates automatically off, the pill's
// click downloaded 0.1.11 and asked; Later left it, and once 0.1.12 was out
// the pill and the ask still named 0.1.11, which the restart put in, so
// every update left one more to do. A version downloaded and left gives
// way, as found, to a newer one out since: the ask names 0.1.12 with
// nothing downloaded, and its Restart to update downloads 0.1.12. The
// clock's check does the same; a restart waiting to go into the one
// downloaded keeps it, and so does a check just after its download came
// in (the click's restart follows at once).
func TestLaterGivesWayToTheNewest(t *testing.T) {
	f := newFreshFeed(t)
	t.Setenv("MAGPIE_NOTES_FEED", "http://127.0.0.1:1/")
	downloadsOnClick(t)
	u := freshUpdater(t, true)
	now := time.Now()
	oldNow := updateNow
	updateNow = func() time.Time { return now }
	t.Cleanup(func() { updateNow = oldNow })
	mux := http.NewServeMux()
	updateRoutes(mux, &quitCount{})
	notes := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/update/notes?lang=en", nil))
		var out struct {
			Latest string `json:"latest"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("notes: %d %s", rec.Code, rec.Body)
		}
		return out.Latest
	}
	// the feed last asked over freshAfter ago, as after a while with the
	// ask's Later
	asked := func() {
		u.mu.Lock()
		u.asked = time.Now().Add(-2 * freshAfter)
		u.mu.Unlock()
	}

	u.check()
	postInstall(t, &quitCount{}) // the pill's click: 0.1.11 downloaded
	if j := settled(t, u); j.State != "ready" || j.Latest != "0.1.11" || f.downloads.Load() != 1 {
		t.Fatalf("the click's download: %+v, %d downloads", j, f.downloads.Load())
	}
	f.latest.Store("0.1.12")

	// just in: a check (one that came during the download) keeps it
	u.checkByClock()
	if j := u.json(); j.State != "ready" || j.Latest != "0.1.11" {
		t.Fatalf("a check just after the download: %+v", j)
	}

	// a restart waiting for the gateway to go into it keeps it too
	now = now.Add(2 * freshAfter)
	u.mu.Lock()
	u.waiting = true
	u.mu.Unlock()
	u.checkByClock()
	u.mu.Lock()
	u.waiting = false
	u.mu.Unlock()
	if j := u.json(); j.State != "ready" || j.Latest != "0.1.11" {
		t.Fatalf("a restart waiting into it: %+v", j)
	}

	// Later, and 0.1.12 out a while: the ask names it, found, downloads nothing
	asked()
	if v := notes(); v != "0.1.12" {
		t.Fatalf("the ask names %q, not the newest", v)
	}
	if j := settled(t, u); j.State != "found" || j.Latest != "0.1.12" || f.downloads.Load() != 1 {
		t.Fatalf("after the ask: %+v, %d downloads", j, f.downloads.Load())
	}
	u.mu.Lock()
	staged := u.staged
	u.mu.Unlock()
	if staged != "" {
		t.Fatalf("0.1.11 is still to be put in: %s", staged)
	}
	// its Restart to update: 0.1.12 downloaded, and restarted into
	postInstall(t, &quitCount{})
	if j := settled(t, u); j.State != "ready" || j.Latest != "0.1.12" || f.downloads.Load() != 2 {
		t.Fatalf("Restart to update: %+v, %d downloads", j, f.downloads.Load())
	}

	// the clock's check, 0.1.13 out a while after: found, nothing downloaded
	f.latest.Store("0.1.13")
	now = now.Add(2 * freshAfter)
	u.checkByClock()
	if j := u.json(); j.State != "found" || j.Latest != "0.1.13" || f.downloads.Load() != 2 {
		t.Fatalf("the clock's check: %+v, %d downloads", j, f.downloads.Load())
	}
	// found, a while later with 0.1.14 out: the ask names 0.1.14
	f.latest.Store("0.1.14")
	asked()
	if v := notes(); v != "0.1.14" {
		t.Fatalf("a found update's ask names %q, not the newest", v)
	}
	if f.downloads.Load() != 2 {
		t.Fatalf("the ask downloaded: %d", f.downloads.Load())
	}
}
