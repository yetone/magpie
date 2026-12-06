package gui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/update"
)

// The URL opener is the only platform operation these requests can reach
// Holding it stands in for an install request still running in another window
type heldUpdateWindow struct {
	Windows
	started chan struct{}
	release chan struct{}
}

// A click's asynchronous download must stay visible after its handler ends
// The downloaded fixture is only staged in the sandbox, never installed or run
func TestUpdateClickedDownloadStaysSharedBetweenWindows(t *testing.T) {
	for _, tc := range []struct {
		name   string
		manual bool
		fail   bool
	}{
		{"manual-ready", true, false},
		{"manual-error", true, true},
		{"automatic-ready", false, false},
		{"automatic-error", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandboxHome(t)
			oldV, oldU := Version, updates
			Version = "0.1.4759"
			t.Cleanup(func() { Version, updates = oldV, oldU })
			exe, err := update.Executable()
			if err != nil {
				t.Fatal(err)
			}
			u := &updater{state: "found", exe: exe, notesIn: "en", relangAt: time.Now()}
			u.self, err = os.Stat(exe)
			if err != nil {
				t.Fatal(err)
			}
			updates = u
			body := []byte("a staged fixture, never an executable")
			sum := sha256.Sum256(body)
			if tc.fail {
				sum = sha256.Sum256([]byte("different fixture bytes"))
			}
			started, release := make(chan struct{}), make(chan struct{})
			var entered, freed sync.Once
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/asset" {
					entered.Do(func() { close(started) })
					<-release
					_, _ = w.Write(body)
					return
				}
				_ = json.NewEncoder(w).Encode(update.Release{Version: "0.1.4760", Notes: "**Urgent release:** fixture", Assets: map[string]update.Asset{
					update.BinaryAsset(): {URL: "http://" + r.Host + "/asset", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])},
				}})
			}))
			t.Cleanup(srv.Close)
			t.Setenv("MAGPIE_UPDATE_FEED", srv.URL)
			settle := func() updateJSON {
				for range 1000 {
					if j := u.json(); j.State != "checking" && j.State != "downloading" {
						return j
					}
					time.Sleep(10 * time.Millisecond)
				}
				t.Errorf("fixture download did not stop: %+v", u.json())
				return u.json()
			}
			t.Cleanup(func() {
				freed.Do(func() { close(release) })
				settle()
			})
			mux := http.NewServeMux()
			updateRoutes(mux, &quitCount{})
			read := func() updateJSON {
				t.Helper()
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/update", nil))
				var j updateJSON
				if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &j) != nil {
					t.Fatalf("update state: %d %s", rec.Code, rec.Body)
				}
				return j
			}
			if tc.manual {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/update/install", strings.NewReader("{}")))
				if rec.Code != http.StatusOK {
					t.Fatalf("install click: %d %s", rec.Code, rec.Body)
				}
			} else {
				go u.checkByClock()
			}
			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("fixture did not start downloading")
			}
			if j := read(); j.State != "downloading" || j.Updating != tc.manual || j.Waiting {
				t.Fatalf("a completed install handler lost its click's download, or marked an automatic download: %+v", j)
			}
			freed.Do(func() { close(release) })
			settle()
			want := "ready"
			if tc.fail {
				want = "error"
			}
			if j := read(); j.State != want || j.Updating {
				t.Fatalf("a finished download stayed busy: %+v", j)
			}
		})
	}
}

func (w heldUpdateWindow) OpenURL(string) error {
	w.started <- struct{}{}
	<-w.release
	return errors.New("fixture browser refused")
}

func TestUpdateRequestIsSharedBetweenWindows(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_UPDATE_FEED", "http://127.0.0.1:1/")
	u := &updater{state: "available", latest: &update.Release{Version: "0.1.4760", URL: "https://example.invalid/release"}, asked: time.Now(), notesIn: "en", relangAt: time.Now()}
	old := updates
	updates = u
	t.Cleanup(func() { updates = old })
	w := heldUpdateWindow{started: make(chan struct{}, 2), release: make(chan struct{})}
	mux := http.NewServeMux()
	updateRoutes(mux, w)
	done := make(chan struct{}, 2)
	launched := 0
	defer func() {
		close(w.release)
		for i := 0; i < launched; i++ {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("fixture update request did not stop")
			}
		}
	}()
	read := func() map[string]any {
		t.Helper()
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest("GET", "/api/update?lang=en", nil))
		var body map[string]any
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &body) != nil {
			t.Fatalf("update state: %d %s", r.Code, r.Body)
		}
		return body
	}
	if got := read(); got["updating"] == true {
		t.Fatalf("idle update marked active: %+v", got)
	}
	for i := 0; i < 2; i++ {
		launched++
		go func() {
			r := httptest.NewRecorder()
			mux.ServeHTTP(r, httptest.NewRequest("POST", "/api/update/install", strings.NewReader("{}")))
			done <- struct{}{}
		}()
		select {
		case <-w.started:
		case <-time.After(5 * time.Second):
			t.Fatal("fixture update did not enter the URL opener")
		}
	}
	if got := read(); got["updating"] != true || got["state"] != "available" {
		t.Fatalf("another window cannot see the active update requests: %+v", got)
	}
	w.release <- struct{}{}
	<-done
	launched--
	if got := read(); got["updating"] != true {
		t.Fatalf("one completed request hid another still running: %+v", got)
	}
	w.release <- struct{}{}
	<-done
	launched--
	if got := read(); got["updating"] == true {
		t.Fatalf("failed requests left the update busy: %+v", got)
	}
	// Cancelling a restart is not itself a new install request
	u.mu.Lock()
	u.waiting, u.waitAsked = true, true
	u.mu.Unlock()
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest("POST", "/api/update/install", strings.NewReader(`{"when":"cancel"}`)))
	if got := read(); got["updating"] == true || got["waiting"] == true || r.Code != http.StatusOK {
		t.Fatalf("cancelling a restart left an update active: %+v (%d)", got, r.Code)
	}
}
