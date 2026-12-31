//go:build !nogui

package gui

import (
	"cmp"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/omarchy"
	"github.com/yetone/magpie/internal/settings"
)

// The windows, h.main and h.panel, are nil while lightweight mode has let
// them go (lightweight_rule.go). Both are read and set on the main thread
// only (application.InvokeSync, which runs at once when already on it), so
// a window is never used after it has gone. h.winMu is held, never on the
// main thread, around what has to reach a window from elsewhere and wait for
// the main thread itself (TintPanel's dispatch_sync), and around letting a
// window go.

// makeMain makes the main window, hidden, on url, with its hooks.
func (h *host) makeMain(url string) *application.WebviewWindow {
	z := h.zoom()
	// the window opens at the size it was last given, no smaller than its
	// page's least at the text size (window_rule.go); maximised again, if it
	// was: on Linux as it is made, elsewhere once it is first shown
	// (placeMain)
	minW, minH := windowMin(z, 0, 0)
	width, height := openSize(settings.Load().Window, minW, minH)
	state := application.WindowStateNormal
	if runtime.GOOS == "linux" && settings.Shared().WindowMaximised {
		state = application.WindowStateMaximised
	}
	// Windows' title bar in the page's colour from the first frame; the
	// page keeps it so as its theme changes (TintTitleBar)
	winOpts, winBg := windowChrome(cmp.Or(os.Getenv("MAGPIE_THEME"), settings.Shared().Theme))
	// pinned above other windows, as the title bar's pin left it (ontop.go)
	onTop := settings.Load().OnTop && canOnTop(runtime.GOOS, os.Getenv)
	w := h.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "magpie",
		URL:              url,
		Width:            width,
		Height:           height,
		MinWidth:         minW,
		MinHeight:        minH,
		Zoom:             z,
		Hidden:           true,
		StartState:       state,
		AlwaysOnTop:      onTop,
		Frameless:        mainFrameless(runtime.GOOS),
		Mac:              mainMacWindow(),
		Windows:          winOpts,
		BackgroundColour: winBg,
	})
	h.zoomWhenLoaded(w)
	lowWhileHidden(w)
	h.mendWebView(w)
	if mainFrameless(runtime.GOOS) {
		// resized from Windows' own border too, not the page's edge alone
		keepResizeFrame(w)
		// the page's caption buttons follow the window's maximised state
		// (captionJS); a resize that changes it says so, once
		var maxed atomic.Bool
		w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			m := w.IsMaximised()
			maxed.Store(m)
			w.ExecJS(captionJS(m))
		})
		w.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
			if m := w.IsMaximised(); maxed.Swap(m) != m {
				w.ExecJS(captionJS(m))
			}
		})
	}
	// A resize is kept once it settles (settle): the size, or that the
	// window is maximised. Nothing is kept of a window not placed and shown
	// yet (placeMain: a text size can resize it, unmaximised as yet), one
	// let go (0×0), or one full screen or minimised, which keeps what was
	// kept before it went so; nor, on Linux, of one hidden by then, since
	// X11 drops a hidden window's maximised state.
	var resized *time.Timer
	w.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
		if resized != nil {
			resized.Stop()
		}
		resized = time.AfterFunc(500*time.Millisecond, func() {
			if h.placed.Load() != w || w.IsFullscreen() || w.IsMinimised() || runtime.GOOS == "linux" && !w.IsVisible() {
				return
			}
			wd, ht := w.Size()
			if wd == 0 {
				return
			}
			sw, sh := fitScreen(w)
			maximised := w.IsMaximised()
			keepWindow(func(s *settings.Settings) bool { return settle(s, wd, ht, sw, sh, maximised) })
			h.keepAt(w) // a resize by the top or left edge moves it too
		})
	})
	// A move is kept once it settles too (keepAt), so the window opens
	// where it was left after a restart, an update's included.
	var moved *time.Timer
	w.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) {
		if moved != nil {
			moved.Stop()
		}
		moved = time.AfterFunc(500*time.Millisecond, func() { h.keepAt(w) })
	})
	// Closing the window keeps the tray alive; quitting is a menu action.
	// Any window no longer held as h.main (let go by lightweight mode,
	// remade after a WebView2 failure, or otherwise superseded) is closed
	// for good rather than cancelling and hiding the current h.main.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !mainClosingHides(h.gone.Load() == w, func() bool {
			return application.InvokeSyncWithResult(func() bool { return h.main == w })
		}) {
			return
		}
		e.Cancel()
		if closeStep(runtime.GOOS, w.IsFullscreen()) == closeLeaveFullscreen {
			h.leaveFullscreenThenHide()
			return
		}
		h.hideMain()
	})
	// Out of full screen, magpie leaves the Dock again if it was there only
	// for that (dockOnFullscreen).
	w.OnWindowEvent(events.Mac.WindowDidExitFullScreen, func(*application.WindowEvent) {
		if h.closing.Swap(false) {
			h.hideMain()
			return
		}
		h.dock(settings.Load(), true)
	})
	return w
}

// makePanel makes the tray panel, at the height it last had, and hangs it
// on the tray icon.
func (h *host) makePanel() *application.WebviewWindow {
	z := h.zoom()
	po := panelOptions(runtime.GOOS, h.query)
	po.Width, po.Height, po.Zoom = h.panelW(), cmp.Or(h.panelHeight, zoomed(panelStart, z)), z
	sayInputLevel()
	w := h.app.Window.NewWithOptions(po)
	h.zoomWhenLoaded(w)
	lowWhileHidden(w)
	h.mendWebView(w)
	if h.tray != nil {
		h.tray.AttachWindow(w).WindowOffset(6)
	}
	// the icon stays lit while the panel is open (the Mac's)
	w.OnWindowEvent(events.Mac.WindowShow, func(*application.WindowEvent) { trayHighlight(true) })
	w.OnWindowEvent(events.Mac.WindowHide, func(*application.WindowEvent) { trayHighlight(false) })
	sayWailsHides(w)
	// The system's close hides the panel, as Escape does: a title bar's X
	// (KWin's, #1283), Alt+F4 or the window manager's close key. Closed, it
	// was gone while the tray still opened it, and the icon did nothing
	// until magpie restarted. One lightweight mode let go (no longer
	// h.panel by then) is closed.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !application.InvokeSyncWithResult(func() bool { return h.panel == w }) {
			return
		}
		e.Cancel()
		hideWebview(w)
		if omarchy.Hyprland() {
			go omarchy.StopClicks()
		}
	})
	return w
}

// zoomWhenLoaded puts the text size on w's page each time the page has
// come, where the window's Zoom option doesn't reach it (zoomsAfterLoad:
// Windows on ARM, #2212). A size picked before then is put on it here too.
func (h *host) zoomWhenLoaded(w *application.WebviewWindow) {
	if !zoomsAfterLoad {
		return
	}
	w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		application.InvokeAsync(func() { setPageZoom(w, h.zoom()) })
	})
}

// madeAgain gives a window made again after lightweight mode let it go
// what the start gave the first: the Mac's text size (Windows' and
// Linux's took it with the options), the main window's title bar
// (plainTitlebar) or the panel's name for Hyprland.
func (h *host) madeAgain(w *application.WebviewWindow) {
	if runtime.GOOS == "darwin" && h.zoom() != 1 {
		setPageZoom(w, h.zoom())
	}
	if w.Name() == "panel" {
		nameWindow(w, panelTitle)
		ownFrame(w)
	} else {
		plainTitlebar(w)
	}
}

// whenLoaded runs fn on the main thread once w can be shown: at once, but on
// Windows only once its page has come, since Wails shows a WebView2 window
// 3 s after Show whether or not its controller is made (see markReady).
func (h *host) whenLoaded(w *application.WebviewWindow, fn func()) {
	if runtime.GOOS != "windows" {
		fn()
		return
	}
	// until then it isn't shown by anything else (openMain, togglePanelNow):
	// a WebView2 window shown before its page has come is drawn black, and
	// on a slow start can crash
	if h.loading == nil {
		h.loading = map[*application.WebviewWindow]bool{}
	}
	h.loading[w] = true
	var once sync.Once
	w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		once.Do(func() {
			application.InvokeAsync(func() {
				delete(h.loading, w)
				fn()
			})
		})
	})
}

// lighten looks at the closed windows every lightEvery and lets go of one
// closed long enough while lightweight mode is on (#580).
func (h *host) lighten() {
	<-h.ready
	var ticks [2]int // the main window's, the panel's
	for range time.Tick(lightEvery) {
		// a magpie that handed the gateway to the new version lets its
		// hidden pages go as lightweight mode does: their polls kept it
		// asking for usage beside the new one while it drained (#4938)
		on := settings.Load().LightweightOn() || handedOver.Load()
		var let []*application.WebviewWindow
		h.winMu.Lock()
		application.InvokeSync(func() {
			for i, wp := range []**application.WebviewWindow{&h.main, &h.panel} {
				w := *wp
				if w == nil || h.loading[w] {
					ticks[i] = 0
					continue
				}
				var release bool
				if ticks[i], release = lightStep(on, h.lightShown(w), ticks[i]); !release {
					continue
				}
				ticks[i] = 0
				dropWebView(w)
				*wp = nil
				if i == 0 {
					h.gone.Store(w) // its closing hook lets it close
				} else if h.tray != nil {
					h.tray.AttachWindow(nil) // the untyped nil: no window
				}
				let = append(let, w)
			}
		})
		h.winMu.Unlock()
		for _, w := range let {
			log.Printf("lightweight: the %s window's webview let go", w.Name())
			w.Close()
		}
	}
}

// panelUsed is the file that says the tray panel has been opened on this
// computer (panelAhead).
func panelUsed() string { return filepath.Join(settings.Dir(), "panel-opened") }

// usedPanel notes that the panel has been opened, once a run; on any thread.
func (h *host) usedPanel() {
	h.panelUsedOnce.Do(func() {
		go func() {
			if _, err := os.Stat(panelUsed()); os.IsNotExist(err) {
				os.WriteFile(panelUsed(), nil, 0o600)
			}
		}()
	})
}

// makePanelAhead makes the panel, hidden, after magpie is ready and
// waits after, so the click that opens it finds its page drawn
// (panelAhead). Nothing is made when a click made it first, or once this
// magpie has handed the gateway over: it is about to end.
func (h *host) makePanelAhead(after time.Duration) {
	_, err := os.Stat(panelUsed())
	s := settings.Load()
	if !panelAhead(runtime.GOOS, err == nil, s.Tray, s.LightweightOn()) {
		return
	}
	h.whenReady(func() {
		time.Sleep(after)
		if handedOver.Load() {
			return
		}
		application.InvokeSync(func() {
			if h.panel == nil && !h.makingPanel {
				h.panelWin()
			}
		})
	})
}

// panelWin is the panel, made again if lightweight mode let it go; on the
// main thread. again says it was. Returns nil while another creation is
// already in flight inside WebView2's nested message pump.
func (h *host) panelWin() (w *application.WebviewWindow, again bool) {
	if h.panel == nil {
		if h.makingPanel {
			return nil, false
		}
		h.makingPanel = true
		defer func() { h.makingPanel = false }()
		w := h.makePanel()
		h.panel = w
		h.madeAgain(w)
		return w, true
	}
	return h.panel, false
}

// lightShown says whether lightweight mode keeps w: it is up (windowUp),
// or it is the main window leaving full screen to be closed; on the main
// thread. A window open under another app's was let go as closed, and
// Command-Tab back to magpie found it blank or gone (#1381).
func (h *host) lightShown(w *application.WebviewWindow) bool {
	return windowUp(w) || w == h.main && h.closing.Load()
}

// mainShown says whether the main window is up (windowUp), covered or not;
// on the main thread.
func (h *host) mainShown() bool { return h.main != nil && windowUp(h.main) }

// mainAsLeft is the main window as a restart by itself finds it
// (restartBySelf): open (shown on any Space, covered or not, and not
// minimised) or minimised, read together on the main thread. One closed,
// or hidden with magpie (Command-H), is neither.
func (h *host) mainAsLeft() (open, minimised bool) {
	application.InvokeSync(func() {
		if h.main == nil {
			return
		}
		open = windowOpen(h.main)
		minimised = !open && windowUp(h.main) && h.main.IsMinimised()
	})
	return open, minimised
}

// mainFullscreen is whether the main window is full screen; a restart by
// itself waits until it isn't (heldAt).
func (h *host) mainFullscreen() bool {
	return application.InvokeSyncWithResult(func() bool { return h.main != nil && h.main.IsFullscreen() })
}

// openMain shows the main window on url ("" where it is), making it again
// if lightweight mode let it go; on the main thread.
func (h *host) openMain(url string) {
	h.mainOpens++
	h.closing.Store(false) // opened again while leaving full screen: it stays
	hideWebview(h.panel)
	// the window a restart by itself brings back: up, not in front
	quiet := quietShow.Swap(false)
	// and minimised, on the taskbar, if it was (#3495)
	minimised := quietMinimised.Swap(false) && quiet
	h.dockFront(settings.Load(), true, !quiet)
	if h.main == nil {
		if !h.mainMake.begin(url, quiet, minimised) {
			return
		}
		defer h.mainMake.cancel()
		initialURL := cmp.Or(url, "/?"+h.query)
		w := h.makeMain(initialURL)
		nextURL, quiet, minimised := h.mainMake.finish()
		h.main = w
		h.madeAgain(w)
		h.whenLoaded(w, func() {
			if h.main == w {
				h.reveal(w, quiet, minimised)
			}
		})
		if nextURL != "" && nextURL != initialURL {
			w.SetURL(nextURL)
		}
		return
	}
	if url != "" && h.loading[h.main] {
		h.main.SetURL(url) // nothing on it yet to keep
	} else if url != "" {
		// its page goes there itself, or keeps a sheet being filled in (goJS)
		h.main.ExecJS(goJS(url))
	}
	if h.loading[h.main] {
		return // made again, it is shown once its page has come
	}
	h.reveal(h.main, quiet, minimised)
}

// reveal places the main window and shows it; on the main thread. One a
// restart by itself brings back minimised goes onto the taskbar as it was,
// to restore at its place and size, maximised if it was, where the system
// can do that without showing it first (showsMinimised); elsewhere it is
// shown quietly, as any window a restart by itself brings back.
func (h *host) reveal(w *application.WebviewWindow, quiet, minimised bool) {
	if runtime.GOOS == "darwin" {
		plainTitlebar(w) // the Mac's, not shown yet; not at start (app.go)
	}
	if minimised && showsMinimised {
		showMinimised(w, h.placeAt(w))
		return
	}
	h.placeMain(w)
	showHere(w, !quiet)
}

// reopenMain answers a click on magpie's Dock icon (#1252). A window that is
// open, on whichever Space, is left there, and magpie is activated as any
// app is: the Mac takes the user to the window's Space. One closed or
// minimised is shown as openMain shows it, on the Space the user is on.
func (h *host) reopenMain() {
	if h.main == nil || h.loading[h.main] || !windowOpen(h.main) {
		h.openMain("")
		return
	}
	h.closing.Store(false) // reopened while leaving full screen: it stays
	hideWebview(h.panel)
	activateApp()
}

// spaceSettle is how long a window just shown keeps moving to the active
// Space: the Mac moves it once the order to the front is committed, after
// Show has returned, and not at all if the flag is gone by then.
const spaceSettle = 500 * time.Millisecond

// isFullscreen is whether w is full screen; a variable for the tests, as a
// locked Mac lets no window go there.
var isFullscreen = (*application.WebviewWindow).IsFullscreen

// showHere shows w and makes it key on the Space the user is on, wherever it
// was last; on the main thread. It moves only while being shown: left on,
// activating magpie in any way (the Dock, Command-Tab) would pull the open
// window off its own Space onto the user's (#1252). Without focus, it is
// shown and left behind the app the user is in (a restart by itself),
// asking nothing of the user (showQuietly).
//
// A full-screen window is never moved: it is a Space of its own, which
// would be left behind blank as the window came onto the user's (zzstar101
// on X). Shown where it is, it takes the user there, as the Dock icon does.
func showHere(w *application.WebviewWindow, focus bool) {
	setMovesToActiveSpace(w, !isFullscreen(w))
	if focus {
		showWebview(w)
		w.Focus()
	} else {
		showQuietly(w)
	}
	time.AfterFunc(spaceSettle, func() {
		application.InvokeAsync(func() { setMovesToActiveSpace(w, false) })
	})
}

// placeMain puts the main window, made and not shown yet, as it was last
// left; on the main thread, before its first Show. It goes back where it
// was put (putBack). On Windows, a size kept
// on a larger screen is fitted to this one's work area and centred: Windows
// doesn't, and the title bar would be out of reach. Then, if it was
// maximised, it is maximised again; on Linux it was made so (StartState),
// since GTK can't be asked about a window not shown yet.
//
// StartState can't do it elsewhere: on the Mac the window is centred after
// it is zoomed, and so isn't zoomed when shown; on Windows it shows the
// window before its page has come. Maximised while hidden, it zooms as it
// appears on the Mac, and Show (SW_SHOW) keeps it so on Windows. Restored,
// it goes back to the size it opened at. Wails' Maximise lets go of the
// window's least size until its own UnMaximise, which a restore from the
// Mac's title bar isn't; the least is put back at once. Before, too: the Mac
// makes a window a point short, under its least when its size is the
// least, and the resize to it then would stop the zoom.
//
// A Mac window larger than its screen is left to the Mac, which shows it
// fitted to the screen, and zoomed: zoomed here as well, it would restore
// to its own size, which the Mac fits to the screen again, so it couldn't
// be restored at all.
func (h *host) placeMain(w *application.WebviewWindow) {
	if h.placeAt(w) {
		w.EnableSizeConstraints()
		w.Maximise()
		w.EnableSizeConstraints()
	}
}

// placeAt is placeMain short of maximising: it puts the window where and at
// the size it was left, and says whether it is to be maximised.
func (h *host) placeAt(w *application.WebviewWindow) (maximise bool) {
	if h.placed.Swap(w) == w {
		return false
	}
	screensNow() // as they are now, not as the last display change left them
	// where it was left, on a screen there now (putBack)
	put := h.putBack(w)
	defer func() { h.noteOpened(w, put) }()
	if runtime.GOOS == "linux" || w.IsMaximised() {
		return false
	}
	wd, ht := w.Size()
	sw, sh := h.mainRoom(w)
	fw, fh, fitted := fitRoom(wd, ht, sw, sh)
	if fitted && runtime.GOOS == "windows" {
		w.SetSize(fw, fh)
		if put = put && h.putBack(w); !put {
			w.Center()
		}
		fitted = false
	}
	return settings.Shared().WindowMaximised && !fitted
}

// putBack moves the main window, not shown yet, to where it was last left
// (settings.WindowAt), whole on a screen there now (openAt), and says
// whether it did; on the main thread. Nothing kept, or no screen there now
// holding any of it, leaves it where the system put it, centred.
func (h *host) putBack(w *application.WebviewWindow) bool {
	s, err := settings.LoadChecked()
	if err != nil || len(s.WindowAt) != 2 || !keepsPlace(runtime.GOOS, os.Getenv) {
		return false // an unreadable file is no place known
	}
	wd, ht := w.Size()
	x, y, ok := openAt(s.WindowAt, wd, ht, mainAreas(h.app))
	if ok {
		w.SetPosition(x, y)
	}
	return ok
}

// noteOpened notes the place the main window opens at, not shown yet (put:
// where it was left), so that one the system gave it isn't kept over the
// one the user did (systemPlace); on the main thread. With none kept there
// is nothing to write over, and its place is kept as any other. On Linux
// the window manager places the window as it is shown.
func (h *host) noteOpened(w *application.WebviewWindow, put bool) {
	if s, err := settings.LoadChecked(); err == nil && len(s.WindowAt) != 2 {
		put = true
	}
	x, y := w.Position()
	areas := mainAreas(h.app)
	h.systemMu.Lock()
	defer h.systemMu.Unlock()
	h.system.opened(put, runtime.GOOS != "linux", x, y, areas)
}

// keepAt keeps where the main window has been moved to (settleAt): only a
// window placed and shown (placeMain), up, and not full screen or
// minimised, which is no place the user gave it (Windows puts a minimised
// window at -32000, -32000); nor one the system gave it, and of a maximised
// window the screen only (systemPlace).
func (h *host) keepAt(w *application.WebviewWindow) {
	if h.placed.Load() != w || !keepsPlace(runtime.GOOS, os.Getenv) || w.IsFullscreen() || w.IsMinimised() || !w.IsVisible() {
		return
	}
	now, maximised := area{}, w.IsMaximised()
	if now.w, now.h = w.Size(); now.w == 0 {
		return // let go by lightweight mode
	}
	now.x, now.y = w.Position()
	areas := mainAreas(h.app)
	s, err := settings.LoadChecked()
	if err != nil {
		return // unreadable: left as it is, not written over
	}
	wd, ht := now.w, now.h
	if maximised {
		wd, ht = openSize(s.Window, 0, 0) // the size it restores to
	}
	h.systemMu.Lock()
	x, y, ok := h.system.keep(s.WindowAt, wd, ht, now, maximised, areas)
	h.systemMu.Unlock()
	if ok {
		if err := keepWindow(func(s *settings.Settings) bool { return settleAt(s, x, y) }); err != nil {
			log.Println("window: keeping its place:", err)
		}
	}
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

// mainRoom is the work area of the screen the main window is on, in the
// units of its Size, 0s when unknown: DIPs on Windows, points on the Mac,
// where GetScreen gives it in pixels (Wails' cScreenToScreen; the Screen
// manager's copy is laid out only once the app has finished launching,
// after the window may first be shown).
func (h *host) mainRoom(w *application.WebviewWindow) (int, int) {
	switch runtime.GOOS {
	case "windows":
		return screenRoom(w)
	case "darwin":
		if s, err := w.GetScreen(); err == nil && s != nil && s.ScaleFactor > 0 {
			return int(float32(s.WorkArea.Width) / s.ScaleFactor), int(float32(s.WorkArea.Height) / s.ScaleFactor)
		}
	}
	return 0, 0
}

// fitScreen is the work area the main window is fitted to, in the units of
// its Size: Windows' (DIPs), 0s elsewhere — the Mac fits a window to its
// screen itself, and GTK's window manager does.
func fitScreen(w *application.WebviewWindow) (int, int) {
	if runtime.GOOS != "windows" {
		return 0, 0
	}
	return screenRoom(w)
}
