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

// StringKe on X: a restart by itself brings the main window back when it
// was open, and eating_dream on X: not over what the user was doing. The
// window a restart by itself opens (quietShow) is open, behind the window
// in front (here one covering it whole, as the app the user is in), and
// magpie doesn't come to the front. makeKeyAndOrderFront alone put it in
// front of that window.
func TestQuietShowStaysBehind(t *testing.T) {
	out, err := runAppKit(t, 60*time.Second, []string{"MAGPIE_TEST_QUIET_BEHIND=1"})
	if strings.Contains(string(out), "quiet behind: skip") {
		t.Skipf("this session draws no windows:\n%s", out)
	}
	if err != nil || !strings.Contains(string(out), "quiet behind: ok") {
		t.Fatalf("quiet behind: %v\n%s", err, out)
	}
}

func init() {
	if os.Getenv("MAGPIE_TEST_QUIET_BEHIND") != "1" {
		return
	}
	app := application.New(application.Options{
		Name: "magpie quiet behind regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<p>magpie</p>`)
		})},
	})
	h := &host{app: app, ready: make(chan struct{})}
	fail := func(format string, a ...any) {
		fmt.Printf("quiet behind: "+format+"\n", a...)
		os.Exit(1)
	}
	onMain := func(f func() bool) (b bool) {
		application.InvokeSync(func() { b = f() })
		return
	}
	waitFor := func(what string, ok func() bool) bool {
		for deadline := time.Now().Add(10 * time.Second); !onMain(ok); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				fmt.Printf("quiet behind: timed out waiting until %s\n", what)
				return false
			}
		}
		return true
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			// the main window made and placed as a start makes it, not shown
			var cover *application.WebviewWindow
			application.InvokeSync(func() {
				h.main = h.makeMain("/")
				h.placeMain(h.main)
				x, y := h.main.Position()
				wd, ht := h.main.Size()
				// the app the user is in, in front, covering where the
				// window comes back
				cover = app.Window.NewWithOptions(application.WebviewWindowOptions{
					Name: "cover", Width: wd + 200, Height: ht + 200, Frameless: true,
					BackgroundColour: application.NewRGB(0, 128, 128),
				})
				cover.SetPosition(x-100, y-100)
				cover.Show()
			})
			if !waitFor("the cover is drawn", func() bool { return cover.IsVisible() }) {
				// asleep or locked: every window is occluded, in front or not
				fmt.Println("quiet behind: skip")
				os.Exit(0)
			}
			front := onMain(appFrontmost)

			// what the old magpie left as it restarted by itself, read as a
			// start reads it (app.go)
			markQuietRestart(false)
			quiet, _ := takeQuietRestart()
			quietShow.Store(quiet)
			application.InvokeSync(func() { h.openMain("") })
			if !waitFor("the window is open", func() bool { return windowOpen(h.main) }) {
				fail("the window didn't come back")
			}
			// open, and behind the window in front
			if onMain(func() bool { return inFrontOf(h.main, cover) }) {
				fail("the window came back in front of the app the user is in")
			}
			if onMain(appFrontmost) && !front {
				fail("magpie came to the front")
			}
			// and drawn: see-through only while it was put back (showBehind),
			// brought up as the tray icon brings it
			var a float64
			application.InvokeSync(func() { a = windowAlpha(h.main) })
			if a != 1 {
				fail("the window was left at alpha %v", a)
			}
			// through openMain, as the tray's ShowMain(""): it makes magpie
			// the active app, so the window comes over whatever else is
			// on the screen (#11663). A bare Show from an app that isn't
			// active leaves it behind the active app's windows, and one
			// that covers the spot never lets it be in view
			application.InvokeSync(func() { cover.Close(); h.openMain("") })
			if !waitFor("the window is in view once brought up", func() bool { return h.main.IsVisible() }) {
				fail("the window isn't drawn")
			}
			fmt.Println("quiet behind: ok")
			app.Quit()
		}()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
