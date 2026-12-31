package gui

import (
	"errors"
	"math"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// The main window opens as it was last left: at the size it was last given
// (settings.Window), where it was last put (settings.WindowAt) and maximised
// again if it was (settings.WindowMaximised).

// windowW, windowH is the main window's size, in points, before it is first
// given one.
const windowW, windowH = 660, 600

// openSize is the size, in points, the main window opens at: the one it was
// last given (saved), else windowW×windowH; no smaller than its least (minW,
// minH).
func openSize(saved []int, minW, minH int) (int, int) {
	w, h := windowW, windowH
	if len(saved) == 2 && saved[0] >= windowMinW && saved[1] >= windowMinH {
		w, h = saved[0], saved[1]
	}
	return max(w, minW), max(h, minH)
}

// fitRoom is w×h no larger than the work area of the screen it is on (sw,
// sh; 0 when unknown), and whether that changed it: a size kept on a larger
// screen, or before the display was scaled up, still fits, title bar in
// sight.
func fitRoom(w, h, sw, sh int) (int, int, bool) {
	fw, fh := w, h
	if sw > 0 {
		fw = min(fw, sw)
	}
	if sh > 0 {
		fh = min(fh, sh)
	}
	return fw, fh, fw != w || fh != h
}

// settle keeps in s the main window as it has settled, w×h and maximised or
// not, on a screen whose work area is sw×sh (0s when unknown), and says
// whether s changed. A maximised window is the screen's size, not one the
// user gave it: the size it is restored to stays as it was. So does one
// under the least, or within 2 points of the size kept — macOS opens a
// window a point short of the size it was given, and kept as it is the
// window would shrink a point at every start. A side as long as the screen's
// keeps a longer one kept: the window was fitted to a smaller screen
// (fitRoom), and opens at its own size again on the larger one.
func settle(s *settings.Settings, w, h, sw, sh int, maximised bool) bool {
	changed := s.WindowMaximised != maximised
	s.WindowMaximised = maximised
	if maximised || w < windowMinW || h < windowMinH {
		return changed
	}
	if len(s.Window) == 2 {
		w, h = fitted(s.Window[0], w, sw), fitted(s.Window[1], h, sh)
		if abs(s.Window[0]-w) <= 2 && abs(s.Window[1]-h) <= 2 {
			return changed
		}
	}
	s.Window = []int{w, h}
	return true
}

// fitted is the side kept for one now as long as the screen's, room: the
// longer one kept before, if it was.
func fitted(kept, now, room int) int {
	if room > 0 && kept > now && abs(now-room) <= 2 {
		return kept
	}
	return now
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// area is a screen's work area, in the units and coordinates of the main
// window's Position: x, y of its top left corner, width and height.
type area struct{ x, y, w, h int }

// openAt is where the main window, w×h, opens: at the place it was last
// left (saved: x, y), moved as little as it takes to lie whole on the work
// area of the screen holding most of it now (areas). Not ok — left where the
// system puts it, the middle of the screen — when no place was kept, or
// no screen there now holds any of it: the screen it was on is gone, the
// screens were laid out again, or none is known. A window larger than the
// area keeps its top left corner in it, title bar in reach.
func openAt(saved []int, w, h int, areas []area) (x, y int, ok bool) {
	if len(saved) != 2 || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	x, y = saved[0], saved[1]
	on, ok := areaOf(area{x, y, w, h}, areas)
	if !ok {
		return 0, 0, false
	}
	return within(x, w, on.x, on.w), within(y, h, on.y, on.h), true
}

// areaOf is the one of areas that holds most of win, not ok when none holds
// any of it.
func areaOf(win area, areas []area) (on area, ok bool) {
	most := 0
	for _, a := range areas {
		if n := overlap(win.x, win.w, a.x, a.w) * overlap(win.y, win.h, a.y, a.h); n > most {
			on, most = a, n
		}
	}
	return on, most > 0
}

// overlap is how much of the span from p, n long, lies in the one from
// ap, an long.
func overlap(p, n, ap, an int) int {
	return max(0, min(p+n, ap+an)-max(p, ap))
}

// within is p moved as little as it takes for the span from it, n long, to
// lie in the one from ap, an long; ap when it is the longer.
func within(p, n, ap, an int) int {
	return max(ap, min(p, ap+an-n))
}

// flipped is the area of a rectangle in the Mac's coordinates, in which y is
// up from the bottom of the first screen, high points tall, to the bottom of
// the rectangle: in the main window's Position, y is down from the top of
// that screen to the top of the rectangle. Every screen is in points, whatever
// its scale.
func flipped(high, x, y, w, h float64) area {
	return area{int(math.Round(x)), int(math.Round(high - y - h)), int(math.Round(w)), int(math.Round(h))}
}

// systemPlace is where the system, and not the user, has put the main
// window: the middle of a screen as it opened with the place it was left at
// on no screen there, or another screen as its own went away. That is no
// place the user gave it, so the one kept isn't written over (keep), and the
// window opens there again once its screen is back (#2785).
type systemPlace struct {
	at    []int  // x, y; nil while the window is where the user has it
	next  bool   // not known until the window is seen next
	areas []area // the screens as last looked at
}

// opened notes how the window opens: put where it was left or, with that
// place on no screen there (areas), at x, y, where the system has it. Not
// known when only showing it gives it a place.
func (p *systemPlace) opened(put, known bool, x, y int, areas []area) {
	*p = systemPlace{areas: areas}
	switch {
	case put:
	case known:
		p.at = []int{x, y}
	default:
		p.next = true
	}
}

// keep is the place to keep for the window, come to rest at now, with the
// screens there now (areas); not ok to leave the one kept (saved) as it is.
// w×h is its size when it isn't maximised. A maximised window has its
// screen's place and not one of its own: its kept place goes with it to
// another screen, as far into it as it was into its own, so it opens
// maximised on the screen it was left on.
func (p *systemPlace) keep(saved []int, w, h int, now area, maximised bool, areas []area) (x, y int, ok bool) {
	was, held := area{}, false
	if len(saved) == 2 {
		was, held = areaOf(area{saved[0], saved[1], w, h}, areas)
	}
	// whether the screen it was on has gone since the last look
	gone, at := false, saved
	if len(p.at) == 2 {
		at = p.at
	}
	if len(areas) > 0 {
		if len(at) == 2 {
			_, before := areaOf(area{at[0], at[1], w, h}, p.areas)
			_, still := areaOf(area{at[0], at[1], w, h}, areas)
			gone = before && !still
		}
		p.areas = areas
	}
	if p.next || gone {
		p.at, p.next = []int{now.x, now.y}, false
		return 0, 0, false
	}
	on, known := areaOf(now, areas)
	if len(p.at) == 2 {
		there := abs(p.at[0]-now.x) <= 2 && abs(p.at[1]-now.y) <= 2
		if maximised && !there {
			a, ok := areaOf(area{p.at[0], p.at[1], w, h}, areas)
			there = ok && a == on
		}
		if there {
			return 0, 0, false
		}
		p.at = nil
	}
	switch {
	case !maximised:
		return now.x, now.y, true
	case !known || held && was == on:
		return 0, 0, false
	case !held:
		return on.x + max(0, on.w-w)/2, on.y + max(0, on.h-h)/2, true
	}
	return within(on.x+saved[0]-was.x, w, on.x, on.w), within(on.y+saved[1]-was.y, h, on.y, on.h), true
}

// settleAt keeps in s the place the main window was left at, x, y, and
// says whether s changed.
func settleAt(s *settings.Settings, x, y int) bool {
	if len(s.WindowAt) == 2 && s.WindowAt[0] == x && s.WindowAt[1] == y {
		return false
	}
	s.WindowAt = []int{x, y}
	return true
}

// keepsPlace says whether the main window's place can be read and set on
// goos: not in a Wayland session (unless GTK is made to speak X11 there,
// GDK_BACKEND=x11), where a window has no place it can know and the
// compositor puts it where it likes; Wails reads 0, 0 there.
func keepsPlace(goos string, getenv func(string) string) bool {
	return !waylandSession(goos, getenv) || strings.HasPrefix(getenv("GDK_BACKEND"), "x11")
}

// keepWindow saves the settings as edit leaves them, when it says it
// changed them, over what the file holds at this moment (settings.Edit).
// The window's size and place are kept half a second after it is shown, or
// moved, with nobody's press behind it: saved over a Settings read before,
// up to a second old while a page is answered (filememo.Hold), they put
// back a setting changed elsewhere meanwhile, the theme among them.
func keepWindow(edit func(*settings.Settings) bool) error {
	err := settings.Edit(func(s *settings.Settings) error {
		if !edit(s) {
			return errKept
		}
		return nil
	})
	if errors.Is(err, errKept) {
		return nil
	}
	return err
}

// errKept keeps keepWindow from writing what is kept already.
var errKept = errors.New("kept already")
