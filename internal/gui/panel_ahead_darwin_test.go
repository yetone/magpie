//go:build darwin && cgo && !nogui

package gui

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/settings"
)

// The Mac's panel, once opened on this computer, is made a moment after
// start with nothing clicked, and the first click shows the page already
// drawn: made by the click, the panel came up blank for the seconds its
// page took to load, on the first click after every start and update
// (FakeshadowzZ on X). On a computer where it was never opened, nothing is
// made until the click, which notes it for the next start.
func TestPanelMadeAhead(t *testing.T) {
	for _, used := range []string{"used", "new"} {
		out, err := runAppKit(t, 30*time.Second, []string{"MAGPIE_TEST_PANEL_AHEAD=" + used})
		if err != nil || !strings.Contains(string(out), "panel ahead: ok") {
			t.Fatalf("panel ahead (%s): %v\n%s", used, err, out)
		}
	}
}

func init() {
	used := os.Getenv("MAGPIE_TEST_PANEL_AHEAD")
	if used == "" {
		return
	}
	var pages, drawn atomic.Int32
	app := application.New(application.Options{
		Name: "magpie panel ahead regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/drawn":
				drawn.Add(1)
				return
			case "/":
				pages.Add(1)
			}
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<p>magpie</p><script>fetch("/drawn")</script>`)
		})},
	})
	h := &host{app: app, tray: app.SystemTray.New(), ready: make(chan struct{})}
	fail := func(format string, a ...any) {
		fmt.Printf("panel ahead: "+format+"\n", a...)
		os.Exit(1)
	}
	waitFor := func(what string, ok func() bool) {
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				fail("timed out waiting until %s", what)
			}
		}
	}
	made := func() bool { return application.InvokeSyncWithResult(func() bool { return h.panel != nil }) }
	open := func() bool { return application.InvokeSyncWithResult(func() bool { return windowOpen(h.panel) }) }
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		fail("%v", err)
	}
	if used == "used" {
		if err := os.WriteFile(panelUsed(), nil, 0o600); err != nil {
			fail("%v", err)
		}
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			h.makePanelAhead(100 * time.Millisecond)
			close(h.ready)
			if used == "used" {
				waitFor("the panel is made with nothing clicked", made)
				waitFor("its page has loaded with nothing clicked", func() bool { return drawn.Load() > 0 })
				if open() {
					fail("the panel made ahead is shown before it is clicked")
				}
				before := pages.Load()
				application.InvokeSync(h.togglePanelNow) // the icon clicked
				waitFor("the panel shows", open)
				if pages.Load() != before {
					fail("the click loaded the page again (%d loads, %d before it)", pages.Load(), before)
				}
			} else {
				time.Sleep(time.Second)
				if made() {
					fail("the panel was made ahead on a computer where it was never opened")
				}
				application.InvokeSync(h.togglePanelNow) // the icon clicked
				waitFor("the panel shows", open)
				waitFor("the open is noted for the next start", func() bool { _, err := os.Stat(panelUsed()); return err == nil })
			}
			fmt.Println("panel ahead: ok")
			app.Quit()
		}()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
