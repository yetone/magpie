//go:build windows && !nogui

package gui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// The messages a window gets as it goes behind another app's, is
// minimised, restored and shown, as Windows sends them, and which bring
// it back to be drawn again (frontdraw.go).
func TestFrontMsgDrawsOnlyALongTimeBehind(t *testing.T) {
	was := behindLong
	behindLong = time.Minute
	t.Cleanup(func() { behindLong = was; fronts = frontWatch{} })
	t0 := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	const hwnd = 0x1234
	minimisedFlag := uintptr(1 << 16)
	for _, c := range []struct {
		name   string
		msg    uint32
		wParam uintptr
		at     time.Duration
		want   bool
	}{
		{"activated first", wmActivate, w32.WA_ACTIVE, 0, false},
		{"behind another app", wmActivate, w32.WA_INACTIVE, 0, false},
		{"back after a glance", wmActivate, w32.WA_ACTIVE, 10 * time.Second, false},
		{"behind again", wmActivate, w32.WA_INACTIVE, 20 * time.Second, false},
		{"clicked back after long", wmActivate, w32.WA_CLICKACTIVE, 20*time.Second + time.Minute, true},
		{"behind once more", wmActivate, w32.WA_INACTIVE, 2 * time.Minute, false},
		{"switched back after long", wmActivate, w32.WA_ACTIVE, 4 * time.Minute, true},
		{"behind, then minimised", wmActivate, w32.WA_INACTIVE, 5 * time.Minute, false},
		{"minimised", wmSize, w32.SIZE_MINIMIZED, 5 * time.Minute, false},
		{"restored from the taskbar", wmActivate, w32.WA_CLICKACTIVE | minimisedFlag, time.Hour, false},
		{"up again", wmActivate, w32.WA_ACTIVE, time.Hour, false},
		{"behind, deactivated as minimised", wmActivate, w32.WA_INACTIVE | minimisedFlag, 2 * time.Hour, false},
		{"its restore", wmActivate, w32.WA_ACTIVE, 3 * time.Hour, false},
		{"behind, then hidden to the tray", wmActivate, w32.WA_INACTIVE, 4 * time.Hour, false},
		{"hidden", wmShowWindow, 0, 4 * time.Hour, false},
		{"shown from the tray", wmShowWindow, 1, 5 * time.Hour, false},
		{"activated as shown", wmActivate, w32.WA_ACTIVE, 5 * time.Hour, false},
		{"behind, then closed", wmActivate, w32.WA_INACTIVE, 6 * time.Hour, false},
		{"destroyed", w32.WM_DESTROY, 0, 6 * time.Hour, false},
		{"a new window on the same handle", wmActivate, w32.WA_ACTIVE, 7 * time.Hour, false},
	} {
		if got := frontMsg(hwnd, c.msg, c.wParam, t0.Add(c.at)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The app's interceptor hands a window brought back after behindLong on,
// with its handle, and still lets the screens' own handling see the
// message.
func TestAppWndProcSaysAWindowIsBack(t *testing.T) {
	was, wasLong := broughtBack.Load(), behindLong
	var got []uintptr
	f := func(hwnd uintptr) { got = append(got, hwnd) }
	broughtBack.Store(&f)
	behindLong = 0
	t.Cleanup(func() { broughtBack.Store(was); behindLong = wasLong; fronts = frontWatch{} })
	appWndProc(7, wmActivate, w32.WA_INACTIVE, 0)
	appWndProc(7, wmActivate, w32.WA_CLICKACTIVE, 0)
	appWndProc(8, wmActivate, w32.WA_ACTIVE, 0)
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("brought back %v, want [7]", got)
	}
}

// tuke and takomitkm (#6106): a window behind other apps' for a long
// while came back to the front in its own colour, its page not drawn.
// What stops WebView2 drawing a covered window isn't known, so here its
// controller is hidden by hand, the window's colour showing as in the
// reports. Brought back to the front with nothing to draw it, as before,
// it stays undrawn; brought back with frontMsg's redraw, its page shows.
// The windows are real, so this runs in the Windows box's signed-in
// session, not over ssh (session 0).
const testFrontEnv = "MAGPIE_TEST_FRONT_DRAW"

func TestCoveredWindowDrawnWhenBroughtBack(t *testing.T) {
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil || session == 0 {
		t.Skip("no interactive desktop (session 0): run it in the signed-in session")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^$")
	home, err := os.MkdirTemp("", "magpie-front-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	cmd.Env = append(os.Environ(), testFrontEnv+"=1", "XDG_CONFIG_HOME="+filepath.Join(home, "config"), "LOCALAPPDATA="+filepath.Join(home, "local"), "APPDATA="+filepath.Join(home, "roaming"))
	out, err := cmd.CombinedOutput()
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "webview (") || strings.Contains(l, "front: ") {
			t.Log(strings.TrimSpace(l))
		}
	}
	if err != nil || !strings.Contains(string(out), "front: ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// pageShare is the share of a grid of points over w's client area that
// the screen shows in the test page's blue (#2a6f97); on the main thread.
func pageShare(w *application.WebviewWindow) float64 {
	hwnd := uintptr(w.NativeWindow())
	var r struct{ L, T, R, B int32 }
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	var o struct{ X, Y int32 }
	procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&o)))
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	near := func(a, b uintptr) bool { return a+24 >= b && b+24 >= a }
	blue, all := 0, 0
	for i := 1; i < 10; i++ {
		for j := 1; j < 10; j++ {
			x := o.X + r.L + (r.R-r.L)*int32(i)/10
			y := o.Y + r.T + (r.B-r.T)*int32(j)/10
			c, _, _ := procGetPixel.Call(dc, uintptr(x), uintptr(y))
			if c == 0xFFFFFFFF {
				continue
			}
			all++
			if near(c&0xff, 0x2a) && near(c>>8&0xff, 0x6f) && near(c>>16&0xff, 0x97) {
				blue++
			}
		}
	}
	if all == 0 {
		return 0
	}
	return float64(blue) / float64(all)
}

func init() {
	if os.Getenv(testFrontEnv) == "" {
		return
	}
	fail := func(format string, a ...any) {
		fmt.Printf("front: "+format+"\n", a...)
		os.Exit(1)
	}
	behindLong = 500 * time.Millisecond
	loaded := make(chan struct{}, 16)
	app := application.New(application.Options{
		Name:    "magpie front draw regression",
		Windows: windowsOptions(), // magpie's, appWndProc with it
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/loaded":
				loaded <- struct{}{}
				return
			case "/cover":
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<html><body style="background:#999">another app</body></html>`)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body style="margin:0;background:#2a6f97;height:100vh">magpie<script>fetch("/loaded")</script></body></html>`)
		})},
	})
	h := &host{app: app}
	h.mendOnWake()
	hook := broughtBack.Load()
	onMain := func(f func() bool) (b bool) {
		application.InvokeSync(func() { b = f() })
		return
	}
	waitFor := func(what string, within time.Duration, ok func() bool) bool {
		for deadline := time.Now().Add(within); !onMain(ok); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				return false
			}
		}
		return true
	}
	must := func(what string, ok func() bool) {
		if !waitFor(what, 30*time.Second, ok) {
			fail("timed out waiting until %s", what)
		}
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			application.InvokeSync(func() { h.openMain("") })
			must("the window is made", func() bool { return h.main != nil })
			select {
			case <-loaded:
			case <-time.After(30 * time.Second):
				fail("the page didn't load")
			}
			must("the window is open", func() bool { return windowOpen(h.main) })
			time.Sleep(time.Second)
			main := h.main
			hwnd := uintptr(main.NativeWindow())
			// above the cover and the desktop's own windows, so the screen
			// shows main's pixels while it is behind in activation
			application.InvokeSync(func() { main.SetAlwaysOnTop(true); w32.SetForegroundWindow(w32.HWND(hwnd)) })
			must("the page is drawn", func() bool { return pageShare(main) > 0.5 })
			var cover *application.WebviewWindow
			application.InvokeSync(func() {
				cover = app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "cover", Title: "another app", Width: 320, Height: 240, URL: "/cover"})
				cover.Show()
			})
			for round, withFix := range []bool{false, true} {
				if withFix {
					broughtBack.Store(hook)
				} else {
					broughtBack.Store(nil) // as before: nothing draws a window brought back
				}
				// main goes behind the other app's window
				application.InvokeSync(func() { w32.SetForegroundWindow(w32.HWND(uintptr(cover.NativeWindow()))) })
				must("the cover is in front", func() bool { return w32.GetForegroundWindow() == w32.HWND(uintptr(cover.NativeWindow())) })
				// and its page stops being drawn, the window's colour showing
				onMain(func() bool { return webViewVisible(main, false) == nil })
				must("the page is no longer drawn", func() bool { return pageShare(main) < 0.1 })
				time.Sleep(2 * behindLong)
				application.InvokeSync(func() { w32.SetForegroundWindow(w32.HWND(hwnd)) })
				must("main is in front", func() bool { return w32.GetForegroundWindow() == w32.HWND(hwnd) })
				var share float64
				drawn := waitFor("the page is drawn again", 5*time.Second, func() bool { share = pageShare(main); return share > 0.5 })
				fmt.Printf("front: round %d (redraw on: %v): page share %.2f after main came back\n", round, withFix, share)
				if drawn != withFix {
					fail("redraw on: %v, but drawn: %v", withFix, drawn)
				}
			}
			fmt.Println("front: ok")
			app.Quit()
		}()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
