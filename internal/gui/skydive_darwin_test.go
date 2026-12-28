//go:build darwin && cgo && !nogui

package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/gui/windowshape"
)

// The Skydive window is dark or light as its page is: as the query says,
// else as Settings do, else as the Mac is.
func TestSkydiveDark(t *testing.T) {
	for _, c := range []struct {
		query, set string
		want       int
	}{
		{"", "dark", 1}, {"", "light", 0}, {"", "", -1}, {"", "system", -1},
		{"theme=dark", "light", 1}, {"theme=light&x=1", "dark", 0}, {"x=1", "dark", 1},
	} {
		if got := skydiveDark(c.query, c.set); got != c.want {
			t.Errorf("%q with %q set: %d, not %d", c.query, c.set, got, c.want)
		}
	}
}

// Its page is told of the glass there is, which goes in place of the frosted
// panel Wails lays there; and draws its corners as the window's are cut.
func TestSkydiveGlass(t *testing.T) {
	plain, glass := skydiveOptions("theme=dark", false), skydiveOptions("theme=dark", true)
	if plain.Mac.Backdrop != application.MacBackdropTranslucent || strings.Contains(plain.URL, "glass") {
		t.Errorf("without glass: %v %s", plain.Mac.Backdrop, plain.URL)
	}
	if glass.Mac.Backdrop != application.MacBackdropTransparent || glass.URL != plain.URL+"&glass=1" {
		t.Errorf("with glass: %v %s", glass.Mac.Backdrop, glass.URL)
	}
	css, err := os.ReadFile("assets/plugins/skydive/window.css")
	if err != nil {
		t.Fatal(err)
	}
	for sel, want := range map[string]int{"#sky": skydiveCorner, "body::before": skydiveCorner, "body:not(.glass)::after": skydiveCorner,
		".glass::before": skydiveCorner - 1, ".glass::after": skydiveCorner - 1} {
		if m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(sel) + ` \{[^}]*border-radius: (\d+)px`).FindSubmatch(css); m == nil || string(m[1]) != fmt.Sprint(want) {
			t.Errorf("%s isn't cut to %d: %q", sel, want, m)
		}
	}
}

type skydiveGrounds struct {
	Dark, Light, Tall, Shown windowshape.Ground
	Told                     bool   // an input method, where the window is (#11305)
	Left                     string // windows of ours once it is let go
}

// The window itself, measured: nothing is drawn under the page's own veil
// but the glass, which is as large as the window whatever its page's height,
// and all of it is cut to the window's corners: uncut, the glass's own shadow
// fills them. The window's shadow is in a window of its own round it, which
// the pointer goes through.
func TestSkydiveWindowGround(t *testing.T) {
	out, err := runAppKit(t, 60*time.Second, []string{"MAGPIE_TEST_SKYDIVE_GROUND=1"})
	_, line, ok := strings.Cut(string(out), "skydive ground: ")
	if err != nil || !ok {
		t.Fatalf("no window was measured: %v\n%s", err, out)
	}
	var g skydiveGrounds
	if err := json.NewDecoder(strings.NewReader(line)).Decode(&g); err != nil {
		t.Fatal(err)
	}
	glass, cut := macOSMajor(t) >= 26, float64(skydiveCorner)
	if glass {
		cut--
	}
	for what, c := range map[string]struct {
		windowshape.Ground
		dark bool
		high float64
	}{"dark": {g.Dark, true, skydiveStart}, "light": {g.Light, false, skydiveStart}, "taller": {g.Tall, false, 112}, "shown": {g.Shown, false, 112}} {
		size := [2]float64{skydiveWidth, c.high}
		if c.Ground.Dark != c.dark {
			t.Errorf("%s: dark %v", what, c.Ground.Dark)
		}
		if c.Drawn {
			t.Errorf("%s: the page draws a ground over what is behind it", what)
		}
		if c.Content != size || c.Page != size {
			t.Errorf("%s: the window is %v and its page %v, not %v", what, c.Content, c.Page, size)
		}
		if c.Cut != cut {
			t.Errorf("%s: cut to %v, not %v", what, c.Cut, cut)
		}
		if c.Glass != glass || glass && (c.Radius != skydiveCorner || c.Sheet != size) {
			t.Errorf("%s: glass %v, corners of %v, %v", what, c.Glass, c.Radius, c.Sheet)
		}
		if c.Shadow || !c.Shade || !c.Through || c.Spread != [4]float64{48, 48, 48, 48} {
			t.Errorf("%s: macOS's shadow %v, its own %v, clear and out of the way %v, %v round it", what, c.Shadow, c.Shade, c.Through, c.Spread)
		}
	}
	if !g.Told {
		t.Error("an input method isn't told the window's level, so its candidates are drawn under it")
	}
	if g.Left != "" {
		t.Errorf("left once it is let go: %s", g.Left)
	}
}

func init() {
	if os.Getenv("MAGPIE_TEST_SKYDIVE_GROUND") != "1" {
		return
	}
	app := application.New(application.Options{
		Name: "magpie skydive window regression",
		Mac:  application.MacOptions{ActivationPolicy: application.ActivationPolicyProhibited},
		Assets: application.AssetOptions{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<!doctype html>")
		})},
	})
	h := &host{app: app}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			var g skydiveGrounds
			as := func(theme string, out *windowshape.Ground) {
				application.InvokeSync(func() {
					h.query = "theme=" + theme
					h.zoomSkydive()
					*out = windowshape.Behind(h.sky.win.NativeWindow())
				})
			}
			application.InvokeSync(func() { h.skydiveWin() })
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if application.InvokeSyncWithResult(func() bool { return h.sky.win.NativeWindow() != nil }) {
					break
				}
			}
			as("dark", &g.Dark)
			as("light", &g.Light)
			h.FitSkydive(112)
			application.InvokeSync(func() { g.Tall = windowshape.Behind(h.sky.win.NativeWindow()) })
			application.InvokeSync(func() {
				setPanelLevel(h.sky.win) // as showSkydive does
				g.Told = inputLevelOK(h.sky.win)
				showWebview(h.sky.win)
				g.Shown = windowshape.Behind(h.sky.win.NativeWindow())
				hideWebview(h.sky.win)
			})
			application.InvokeSync(h.dropSkydive)
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if application.InvokeSync(func() { g.Left = windowshape.Windows() }); g.Left == "" {
					break
				}
			}
			b, _ := json.Marshal(g)
			fmt.Printf("skydive ground: %s\n", b)
			os.Exit(0)
		}()
	})
	if err := app.Run(); err != nil {
		panic(err)
	}
	os.Exit(0)
}
