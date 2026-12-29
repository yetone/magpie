//go:build darwin && cgo && !nogui

package gui

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Opening magpie from the menu bar with its window full screen on another
// Space takes the user to that Space. The window was moved onto the
// user's instead, and its own was left blank (zzstar101 on X). A second
// window, on the desktop, says which of the two happened: it is off the
// user's Space only once the user was taken away from it. A locked Mac lets
// no window go full screen; there only the first half is checked, with a
// window that is said to be.
func TestOpenGoesToTheFullScreenWindow(t *testing.T) {
	out, err := runAppKit(t, 60*time.Second, []string{"MAGPIE_TEST_FULLSCREEN_SPACE=1"})
	if err == nil && strings.Contains(string(out), "full screen: no Spaces") {
		t.Skipf("this session doesn't go full screen: %s", out)
	}
	if err != nil || !strings.Contains(string(out), "full screen: ok") {
		t.Fatalf("full screen: %v\n%s", err, out)
	}
}

func init() {
	if os.Getenv("MAGPIE_TEST_FULLSCREEN_SPACE") != "1" {
		return
	}
	app := application.New(application.Options{
		Name: "magpie full screen regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyRegular},
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<p>magpie</p>`)
		})},
	})
	h := &host{app: app}
	quit := func(code int, format string, a ...any) {
		fmt.Printf("full screen: "+format+"\n", a...)
		os.Exit(code)
	}
	main := func(ok func() bool) bool { return application.InvokeSyncWithResult(ok) }
	within := func(d time.Duration, ok func() bool) bool {
		for deadline := time.Now().Add(d); ; time.Sleep(20 * time.Millisecond) {
			if main(ok) {
				return true
			}
			if time.Now().After(deadline) {
				return false
			}
		}
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			var desk *application.WebviewWindow
			application.InvokeSync(func() {
				desk = app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "desk", Width: 300, Height: 200})
				desk.Show()
				h.openMain("")
			})
			if !within(10*time.Second, func() bool { return windowOpen(h.main) && !movesToActiveSpace(h.main) }) {
				quit(1, "the window didn't open")
			}
			// said to be full screen, it isn't moved
			application.InvokeSync(func() {
				isFullscreen = func(*application.WebviewWindow) bool { return true }
				h.openMain("")
				isFullscreen = (*application.WebviewWindow).IsFullscreen
			})
			if main(func() bool { return movesToActiveSpace(h.main) }) {
				quit(1, "a window said to be full screen is set to move to the user's Space")
			}
			// full screen, and the user back on the desktop
			application.InvokeSync(func() { h.main.Fullscreen() })
			if !within(15*time.Second, func() bool {
				return h.main.IsFullscreen() && onActiveSpace(h.main) && !onActiveSpace(desk)
			}) {
				quit(0, "no Spaces: the window went to none of its own (full screen=%v, here=%v, desktop still here=%v)",
					main(h.main.IsFullscreen), main(func() bool { return onActiveSpace(h.main) }), main(func() bool { return onActiveSpace(desk) }))
			}
			time.Sleep(time.Second) // the Mac's own animation ends
			application.InvokeSync(func() { desk.Focus() })
			if !within(15*time.Second, func() bool { return onActiveSpace(desk) && !onActiveSpace(h.main) }) {
				quit(0, "no Spaces: the user wasn't taken back to the desktop")
			}
			time.Sleep(time.Second)

			application.InvokeSync(func() { h.openMain("") })
			if main(func() bool { return movesToActiveSpace(h.main) }) {
				quit(1, "a full-screen window is set to move to the user's Space")
			}
			if !within(15*time.Second, func() bool { return onActiveSpace(h.main) && !onActiveSpace(desk) }) {
				quit(1, "the user wasn't taken to the full-screen window's Space: window here=%v, desktop still here=%v, full screen=%v",
					main(func() bool { return onActiveSpace(h.main) }), main(func() bool { return onActiveSpace(desk) }), main(h.main.IsFullscreen))
			}
			quit(0, "ok")
		}()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
