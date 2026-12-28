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

	"github.com/yetone/magpie/internal/settings"
)

// #2785: a start placed the main window before the Screen manager had any
// screen, so it opened in the middle of the first one each time, and that
// place was then kept over the user's. Here it is made and placed before the
// app has finished launching: it is where it was left before it is shown,
// and that place is still the one kept once it has come to rest.
func TestStartPutsTheWindowBack(t *testing.T) {
	for _, c := range []struct{ name, at, want string }{
		{"where it was left", "120,90", "at 120,90 kept 120,90"},
		{"its screen gone", "9000,9000", "centred kept 9000,9000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := runAppKit(t, 60*time.Second, []string{"MAGPIE_TEST_START_PLACE=" + c.at})
			if err != nil || !strings.Contains(string(out), "start place: "+c.want) {
				t.Fatalf("want %q: %v\n%s", c.want, err, out)
			}
		})
	}
}

func init() {
	at := os.Getenv("MAGPIE_TEST_START_PLACE")
	if at == "" {
		return
	}
	die := func(format string, a ...any) {
		fmt.Printf("start place: "+format+"\n", a...)
		os.Exit(1)
	}
	s := settings.Load()
	s.Window, s.WindowAt = []int{700, 610}, make([]int, 2)
	if _, err := fmt.Sscanf(at, "%d,%d", &s.WindowAt[0], &s.WindowAt[1]); err != nil {
		die("%v", err)
	}
	if err := settings.Save(s); err != nil {
		die("%v", err)
	}
	app := application.New(application.Options{
		Name: "magpie start place regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyAccessory},
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<p>magpie</p>`)
		})},
	})
	h := &host{app: app, ready: make(chan struct{})}
	h.main = h.makeMain("/")
	go func() {
		// as soon as the window is there: the app is still launching
		for deadline := time.Now().Add(20 * time.Second); h.main.NativeWindow() == nil; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				die("no window")
			}
		}
		var x, y, cx, cy, n int
		application.InvokeSync(func() {
			n = len(app.Screen.GetAll())
			cx, cy = h.main.Position()
			h.placeMain(h.main)
			x, y = h.main.Position()
			h.main.Show()
		})
		where := fmt.Sprintf("at %d,%d", x, y)
		if x == cx && y == cy {
			where = "centred"
		}
		// at rest, as the timers of its moves see it, drawn or not (a locked
		// screen draws no window, and keepAt keeps none that isn't)
		time.Sleep(time.Second)
		h.keepAt(h.main)
		s, err := settings.LoadChecked()
		if err != nil {
			die("%v", err)
		}
		fmt.Printf("start place: %s kept %d,%d (screens %d, visible %v)\n", where, s.WindowAt[0], s.WindowAt[1], n, h.main.IsVisible())
		os.Exit(0)
	}()
	if err := app.Run(); err != nil {
		die("%v", err)
	}
	os.Exit(1)
}
