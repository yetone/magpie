package gui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// The window opens at the size it was last given, the default before
// that, and never smaller than its least.
func TestOpenSize(t *testing.T) {
	for _, c := range []struct {
		name       string
		saved      []int
		minW, minH int
		w, h       int
	}{
		{"default", nil, 560, 420, windowW, windowH},
		{"kept", []int{1713, 1084}, 560, 420, 1713, 1084},
		{"under the least", []int{300, 200}, 560, 420, windowW, windowH},
		{"malformed", []int{900}, 560, 420, windowW, windowH},
		{"least at a larger text size", []int{600, 450}, 840, 630, 840, 630},
	} {
		if w, h := openSize(c.saved, c.minW, c.minH); w != c.w || h != c.h {
			t.Errorf("%s: openSize = %d×%d, want %d×%d", c.name, w, h, c.w, c.h)
		}
	}
}

// A window larger than its screen's work area is fitted to it, so its
// title bar is in sight; one that fits, or on a screen not known, is left.
func TestFitRoom(t *testing.T) {
	for _, c := range []struct {
		name         string
		w, h, sw, sh int
		fw, fh       int
		changed      bool
	}{
		{"fits", 1200, 800, 1920, 1040, 1200, 800, false},
		{"kept on a larger screen", 2400, 1400, 1920, 1040, 1920, 1040, true},
		{"too tall only", 1200, 1300, 1920, 1040, 1200, 1040, true},
		{"screen unknown", 2400, 1400, 0, 0, 2400, 1400, false},
	} {
		if fw, fh, changed := fitRoom(c.w, c.h, c.sw, c.sh); fw != c.fw || fh != c.fh || changed != c.changed {
			t.Errorf("%s: fitRoom = %d×%d %v, want %d×%d %v", c.name, fw, fh, changed, c.fw, c.fh, c.changed)
		}
	}
}

// The window is kept as it settles: maximised or not, and the size it is
// restored to. Maximised, the size kept stays the one the user gave it, so
// it opens maximised and restores to that size (on a MacBook: zoomed last,
// it opened at an older size a few points short of the screen). Fitted to a
// smaller screen, it keeps the larger size for the larger screen.
func TestSettle(t *testing.T) {
	type step struct {
		w, h, sw, sh int
		maximised    bool
		changed      bool
		window       []int
		max          bool
	}
	for _, c := range []struct {
		name  string
		steps []step
	}{
		{"resized", []step{{900, 700, 0, 0, false, true, []int{900, 700}, false}}},
		{"maximised keeps its size", []step{
			{900, 700, 0, 0, false, true, []int{900, 700}, false},
			{1728, 1084, 0, 0, true, true, []int{900, 700}, true},
		}},
		{"restored", []step{
			{900, 700, 0, 0, false, true, []int{900, 700}, false},
			{1728, 1084, 0, 0, true, true, []int{900, 700}, true},
			{899, 699, 0, 0, false, true, []int{900, 700}, false},
		}},
		{"maximised again, nothing new", []step{
			{1728, 1084, 0, 0, true, true, nil, true},
			{1728, 1084, 0, 0, true, false, nil, true},
		}},
		{"a point short", []step{
			{900, 700, 0, 0, false, true, []int{900, 700}, false},
			{899, 699, 0, 0, false, false, []int{900, 700}, false},
		}},
		{"under the least", []step{{300, 200, 0, 0, false, false, nil, false}}},
		{"fitted to a smaller screen", []step{
			{2400, 1400, 0, 0, false, true, []int{2400, 1400}, false},
			{1920, 1040, 1920, 1040, false, false, []int{2400, 1400}, false},
		}},
		{"fitted, then made narrower", []step{
			{2400, 1400, 0, 0, false, true, []int{2400, 1400}, false},
			{1500, 1040, 1920, 1040, false, true, []int{1500, 1400}, false},
		}},
		{"as large as the screen, nothing larger kept", []step{
			{1920, 1040, 1920, 1040, false, true, []int{1920, 1040}, false},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s settings.Settings
			for i, st := range c.steps {
				changed := settle(&s, st.w, st.h, st.sw, st.sh, st.maximised)
				if changed != st.changed || !slices.Equal(s.Window, st.window) || s.WindowMaximised != st.max {
					t.Fatalf("step %d: changed %v, window %v, maximised %v; want %v, %v, %v",
						i, changed, s.Window, s.WindowMaximised, st.changed, st.window, st.max)
				}
			}
		})
	}
}

// The window opens where it was left (jorbenzhu on Discord: back in the
// middle after every update), moved whole onto a screen there now; with
// no place kept, or its screen gone, it is left to the system's centre.
func TestOpenAt(t *testing.T) {
	laptop := area{0, 25, 1512, 919}      // a Mac's work area under the menu bar
	left := area{-1920, -200, 1920, 1040} // a monitor to its left, higher
	right := area{1512, 0, 2560, 1400}    // one to its right
	for _, c := range []struct {
		name  string
		saved []int
		w, h  int
		areas []area
		x, y  int
		ok    bool
	}{
		{"nothing kept", nil, 800, 600, []area{laptop}, 0, 0, false},
		{"malformed", []int{40}, 800, 600, []area{laptop}, 0, 0, false},
		{"no screen known", []int{100, 100}, 800, 600, nil, 0, 0, false},
		{"where it was", []int{300, 140}, 800, 600, []area{laptop}, 300, 140, true},
		{"on the left monitor", []int{-1500, -100}, 800, 600, []area{laptop, left}, -1500, -100, true},
		{"its monitor gone", []int{-1500, -100}, 800, 600, []area{laptop}, 0, 0, false},
		{"its right monitor gone", []int{2400, 300}, 800, 600, []area{laptop}, 0, 0, false},
		{"over the edge, onto the screen with most of it", []int{1300, 200}, 800, 600, []area{laptop, right}, 1512, 200, true},
		{"hanging off the bottom", []int{900, 700}, 800, 600, []area{laptop}, 712, 344, true},
		{"under the menu bar", []int{100, 0}, 800, 600, []area{laptop}, 100, 25, true},
		{"larger than the screen", []int{-50, 10}, 1600, 1000, []area{laptop}, 0, 25, true},
		{"no size", []int{100, 100}, 0, 0, []area{laptop}, 0, 0, false},
	} {
		x, y, ok := openAt(c.saved, c.w, c.h, c.areas)
		if x != c.x || y != c.y || ok != c.ok {
			t.Errorf("%s: openAt = %d, %d, %v; want %d, %d, %v", c.name, x, y, ok, c.x, c.y, c.ok)
		}
	}
}

// Where the window was moved to is kept, and a move to the same place
// writes nothing.
func TestSettleAt(t *testing.T) {
	var s settings.Settings
	if !settleAt(&s, -1500, -100) || !slices.Equal(s.WindowAt, []int{-1500, -100}) {
		t.Fatalf("not kept: %v", s.WindowAt)
	}
	if settleAt(&s, -1500, -100) {
		t.Fatal("the same place counted as a change")
	}
	if !settleAt(&s, 0, 25) || !slices.Equal(s.WindowAt, []int{0, 25}) {
		t.Fatalf("a new place not kept: %v", s.WindowAt)
	}
}

// A Wayland session can't place a window, so no place is kept or put
// back there; X11, XWayland by GDK_BACKEND, the Mac and Windows can.
func TestKeepsPlace(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i+1 < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}
	for _, c := range []struct {
		name string
		goos string
		env  func(string) string
		want bool
	}{
		{"mac", "darwin", env("WAYLAND_DISPLAY", "wayland-0"), true},
		{"windows", "windows", env(), true},
		{"x11", "linux", env("XDG_SESSION_TYPE", "x11", "DISPLAY", ":0"), true},
		{"wayland", "linux", env("XDG_SESSION_TYPE", "wayland", "WAYLAND_DISPLAY", "wayland-0"), false},
		{"wayland by its display alone", "linux", env("WAYLAND_DISPLAY", "wayland-0"), false},
		{"xwayland by GDK_BACKEND", "linux", env("XDG_SESSION_TYPE", "wayland", "GDK_BACKEND", "x11"), true},
	} {
		if got := keepsPlace(c.goos, c.env); got != c.want {
			t.Errorf("%s: keepsPlace = %v, want %v", c.name, got, c.want)
		}
	}
}

// A screen's area on the Mac, as the window's Position has it: in points
// down from the top of the first screen, whatever the screen's scale.
func TestFlipped(t *testing.T) {
	const high = 1080 // the first screen's height
	for _, c := range []struct {
		name       string
		x, y, w, h float64
		want       area
	}{
		{"the first screen, under the menu bar, over the Dock", 0, 70, 1920, 980, area{0, 30, 1920, 980}},
		{"one of twice the scale to its right, their bottoms level", 1920, 0, 1512, 944, area{1920, 136, 1512, 944}},
		{"one to its left, their tops level", -2560, -360, 2560, 1410, area{-2560, 30, 2560, 1410}},
		{"one above it", 100, 1080, 1440, 870, area{100, -870, 1440, 870}},
		{"one under it", 0, -900, 1440, 875, area{0, 1105, 1440, 875}},
		{"between two points", 0.4, 69.6, 1919.6, 980.2, area{0, 30, 1920, 980}},
	} {
		if a := flipped(high, c.x, c.y, c.w, c.h); a != c.want {
			t.Errorf("%s: flipped = %v, want %v", c.name, a, c.want)
		}
	}
}

// pluo in #2785: the window, left on the second display, comes back in the
// middle of the first. The place it was left at isn't written over by one
// the system gave the window, as it opens or as its display goes away, so it
// opens there again once the display is back. What the user moves is kept.
func TestSystemPlace(t *testing.T) {
	main := area{0, 30, 1920, 980}
	right := area{1920, 136, 1512, 944} // of twice the scale
	left := area{-2560, 30, 2560, 1410}
	const w, h = 900, 640
	centre := area{510, 200, w, h}
	type step struct {
		now       area
		maximised bool
		areas     []area
		want      []int // the place kept after it
	}
	for _, c := range []struct {
		name  string
		saved []int
		put   bool
		known bool
		areas []area
		steps []step
	}{
		{"its screen gone as it opens, in the middle of the other", []int{2100, 300}, false, true, []area{main}, []step{
			{centre, false, []area{main}, []int{2100, 300}},
			{area{510, 201, w, h - 1}, false, []area{main}, []int{2100, 300}}, // a point short, as macOS shows it
			{area{510, 200, 1000, 700}, false, []area{main}, []int{2100, 300}},
			{area{300, 120, w, h}, false, []area{main}, []int{300, 120}}, // the user moves it
			{centre, false, []area{main}, []int{510, 200}},               // and back to the middle
		}},
		{"the same, the place seen only once it is shown", []int{2100, 300}, false, false, []area{main}, []step{
			{centre, false, []area{main}, []int{2100, 300}},
			{area{300, 120, w, h}, false, []area{main}, []int{300, 120}},
		}},
		{"opened where it was left, then moved", []int{-1500, 400}, true, true, []area{main, left}, []step{
			{area{-1500, 400, w, h}, false, []area{main, left}, []int{-1500, 400}},
			{area{-1200, 90, w, h}, false, []area{main, left}, []int{-1200, 90}},
			{area{40, 90, w, h}, false, []area{main, left}, []int{40, 90}},
		}},
		{"its display unplugged and plugged in again", []int{2100, 300}, true, true, []area{main, right}, []step{
			{area{1020, 300, w, h}, false, []area{main}, []int{2100, 300}},
			{area{1020, 300, w, h - 40}, false, []area{main}, []int{2100, 300}},
			{area{2100, 300, w, h}, false, []area{main, right}, []int{2100, 300}},
			{area{2200, 320, w, h}, false, []area{main, right}, []int{2200, 320}},
		}},
		{"unplugged, then moved", []int{-1500, 400}, true, true, []area{main, left}, []step{
			{area{0, 400, w, h}, false, []area{main}, []int{-1500, 400}},
			{area{60, 90, w, h}, false, []area{main}, []int{60, 90}},
		}},
		{"another display plugged in, then moved onto it", []int{2100, 300}, false, true, []area{main}, []step{
			{area{-1500, 400, w, h}, false, []area{main, left}, []int{-1500, 400}},
		}},
		{"both of its displays unplugged, one after the other", []int{2100, 300}, true, true, []area{main, left, right}, []step{
			{area{-1500, 300, w, h}, false, []area{main, left}, []int{2100, 300}},
			{area{0, 300, w, h}, false, []area{main}, []int{2100, 300}},
			{area{40, 300, w, h}, false, []area{main}, []int{40, 300}},
		}},
		{"the Dock come up, its screen still there", []int{300, 120}, true, true, []area{main}, []step{
			{area{310, 120, w, h}, false, []area{{0, 30, 1920, 900}}, []int{310, 120}},
		}},
		{"no screen known", []int{300, 120}, true, true, nil, []step{
			{area{310, 120, w, h}, false, nil, []int{310, 120}},
		}},
	} {
		var p systemPlace
		p.opened(c.put, c.known, centre.x, centre.y, c.areas)
		saved := c.saved
		for i, s := range c.steps {
			if x, y, ok := p.keep(saved, w, h, s.now, s.maximised, s.areas); ok {
				saved = []int{x, y}
			}
			if !slices.Equal(saved, s.want) {
				t.Errorf("%s: step %d: kept %v, want %v", c.name, i+1, saved, s.want)
				break
			}
		}
	}
}

// #2785: a window left maximised on another screen than the one it was last
// put on by itself opens maximised there, not on that one.
func TestMaximisedKeepsItsScreen(t *testing.T) {
	main := area{0, 30, 1920, 980}
	right := area{1920, 136, 1512, 944}
	left := area{-2560, 30, 2560, 1410}
	both := []area{left, main, right}
	const w, h = 900, 640
	for _, c := range []struct {
		name  string
		saved []int
		now   area
		areas []area
		x, y  int
		ok    bool
	}{
		{"on its own screen", []int{300, 120}, main, both, 0, 0, false},
		{"over the edges, as on Windows", []int{300, 120}, area{-8, 22, 1936, 996}, both, 0, 0, false},
		{"on the right one", []int{300, 120}, right, both, 2220, 226, true},
		{"on the left one", []int{300, 120}, left, both, -2260, 120, true},
		{"on a smaller one, near its corner", []int{1000, 360}, right, both, 2532, 440, true},
		{"none kept", nil, right, both, 2226, 288, true},
		{"on no screen known", []int{300, 120}, right, nil, 0, 0, false},
	} {
		var p systemPlace
		p.opened(true, true, 0, 0, c.areas)
		x, y, ok := p.keep(c.saved, w, h, c.now, true, c.areas)
		if x != c.x || y != c.y || ok != c.ok {
			t.Errorf("%s: keep = %d, %d, %v; want %d, %d, %v", c.name, x, y, ok, c.x, c.y, c.ok)
		}
		if ok {
			if on, _ := areaOf(area{x, y, w, h}, c.areas); on != c.now {
				t.Errorf("%s: %d, %d opens on %v, not on the one it filled", c.name, x, y, on)
			}
		}
	}

	// maximised by itself in the middle of the first as its screen is away:
	// still the system's place, until it is maximised on another
	var p systemPlace
	p.opened(false, true, 510, 200, []area{main})
	saved := []int{2100, 300}
	if x, y, ok := p.keep(saved, w, h, main, true, []area{main}); ok {
		t.Errorf("its screen away: keep = %d, %d, want what was kept", x, y)
	}
	if x, y, ok := p.keep(saved, w, h, left, true, []area{main, left}); !ok || x >= 0 {
		t.Errorf("moved to the left one: keep = %d, %d, %v", x, y, ok)
	}
}

// Keeping the window's size and place leaves a setting changed elsewhere a
// moment before: a page being answered holds what the file said up to a
// second ago, and the theme set by another magpie was put back to that. In
// a bubble, so that a slow disk doesn't use up the held second; the file is
// a minute old, as one written just now is read each time.
func TestKeepingTheWindowKeepsTheRest(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		if err := settings.Save(settings.Load()); err != nil {
			t.Fatal(err)
		}
		path, old := settings.Path(), time.Now().Add(-time.Minute)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		defer filememo.Hold()()
		if s := settings.Load(); s.Theme != "system" {
			t.Fatalf("the theme is %q at first", s.Theme)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		light := strings.Replace(string(b), `"system"`, `"light"`, 1)
		if light == string(b) {
			t.Fatalf("no theme in %s", b)
		}
		if err := os.WriteFile(path, []byte(light), 0o600); err != nil {
			t.Fatal(err)
		}
		if s := settings.Load(); s.Theme != "system" {
			t.Fatalf("the theme is %q while the page is answered: nothing is held", s.Theme)
		}
		if err := keepWindow(func(s *settings.Settings) bool { return settleAt(s, 630, 211) }); err != nil {
			t.Fatal(err)
		}
		if s := settings.Load(); s.Theme != "light" || !slices.Equal(s.WindowAt, []int{630, 211}) {
			t.Errorf("theme %q, window at %v", s.Theme, s.WindowAt)
		}
		was, _ := os.Stat(path)
		if err := keepWindow(func(s *settings.Settings) bool { return settleAt(s, 630, 211) }); err != nil {
			t.Errorf("the same place again: %v", err)
		}
		if now, _ := os.Stat(path); !os.SameFile(was, now) || !was.ModTime().Equal(now.ModTime()) {
			t.Error("the same place again was written")
		}
	})
}
