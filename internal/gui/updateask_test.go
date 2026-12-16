package gui

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// updateAskHost is a host that opens the window on the update's question,
// as the app's does.
type updateAskHost struct {
	webHost
	asked chan struct{}
}

func (h updateAskHost) AskUpdate() { h.asked <- struct{}{} }

// The panel's Update on Before updating (Kelen_Yc on X): the window comes
// up and asks; a browser's page (magpie web) has no window to open, and
// is told so, so it restarts as before.
func TestWindowAskUpdate(t *testing.T) {
	asked := make(chan struct{}, 2)
	r := httptest.NewRecorder()
	webPageHandler(t, updateAskHost{webHost{}, asked}, nil).ServeHTTP(r, httptest.NewRequest("POST", "/api/window/askupdate", nil))
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"asked":true`) {
		t.Fatalf("POST /api/window/askupdate = %d %s, want asked", r.Code, r.Body)
	}
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the panel's Update didn't open the window on the question (AskUpdate never ran)")
	}

	r = httptest.NewRecorder()
	webPageHandler(t, webHost{}, nil).ServeHTTP(r, httptest.NewRequest("POST", "/api/window/askupdate", nil))
	if r.Code != 204 {
		t.Fatalf("a browser's page: POST /api/window/askupdate = %d %s, want 204 (not asked)", r.Code, r.Body)
	}
}

// The tray's Restart to Update opens the window on what changed only on
// Before updating, for an update downloaded; After updating and Off
// restart, as does a second click while a restart waits for the gateway
// and a restart that failed.
func TestTrayAsksFirst(t *testing.T) {
	ready := updateJSON{State: "ready", Latest: "0.1.605"}
	for _, c := range []struct {
		name    string
		u       updateJSON
		waiting bool
		when    string
		want    bool
	}{
		{"before, ready", ready, false, settings.WhatsNewBefore, true},
		{"after, ready", ready, false, settings.WhatsNewAfter, false},
		{"off, ready", ready, false, settings.WhatsNewOff, false},
		{"before, waiting for the gateway", ready, true, settings.WhatsNewBefore, false},
		{"before, restart failed", updateJSON{State: "ready", Latest: "0.1.605", Error: "swap failed"}, false, settings.WhatsNewBefore, false},
		{"before, nothing downloaded", updateJSON{State: "latest"}, false, settings.WhatsNewBefore, false},
	} {
		if got := trayAsksFirst(c.u, c.waiting, c.when); got != c.want {
			t.Errorf("%s: trayAsksFirst = %v, want %v", c.name, got, c.want)
		}
	}
	// nothing chosen reads as Before updating
	if got := trayAsksFirst(ready, false, settings.Settings{}.WhatsNewWhen()); !got {
		t.Error("with nothing chosen the tray restarted without asking")
	}
}
