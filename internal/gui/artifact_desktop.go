//go:build !nogui

package gui

import (
	"context"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// Native Wails v3 standalone window host & OS bridge for `claude.use("desktop")`.
// Each installed/launched desktop artifact opens in its own WebviewWindow and
// exposes full window, screen, menu, tray, dock, notification, and global
// shortcut control backed by Wails v3 and native OS APIs.

type wailsArtifactWindow struct {
	mu         sync.Mutex
	app        *application.App
	artID      string
	title, url string // what its window is made with
	w          *application.WebviewWindow
	tray       *application.SystemTray
	options    map[string]any
	bounds     map[string]any
	ignore     bool             // clicks go through it
	regions    []map[string]any // what drags it
	everywhere bool             // on every workspace
	held       bool             // plain, for a question of a shell's
}

// win is the window, nil once it is closed.
func (a *wailsArtifactWindow) win() *application.WebviewWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.w
}

func (a *wailsArtifactWindow) SetOptions(opts map[string]any) map[string]any {
	a.mu.Lock()
	for k, v := range opts {
		if _, had := a.options[k]; had || len(a.options) < 64 {
			a.options[k] = v
		}
	}
	w := a.w
	snap := maps.Clone(a.options)
	a.mu.Unlock()

	if w != nil {
		application.InvokeAsync(func() {
			if a.isHeld() {
				opts = artifactPlainOptions(opts)
			}
			applyArtifactOptions(w, opts)
		})
	}
	return snap
}

func (a *wailsArtifactWindow) isHeld() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.held
}

// applyArtifactOptions gives w the options opts names, on the main thread.
func applyArtifactOptions(w *application.WebviewWindow, opts map[string]any) {
	if title, _ := opts["title"].(string); title != "" {
		w.SetTitle(title)
	}
	if top, ok := opts["alwaysOnTop"].(bool); ok {
		w.SetAlwaysOnTop(top)
	}
	if res, ok := opts["resizable"].(bool); ok {
		w.SetResizable(res)
	}
	if frame, ok := opts["frameless"].(bool); ok {
		w.SetFrameless(frame)
	}
	if trans, ok := opts["transparent"].(bool); ok {
		if trans {
			w.SetBackgroundColour(application.NewRGBA(0, 0, 0, 0))
		}
		setArtifactWindowTransparent(w.NativeWindow(), trans)
	}
	if bg, ok := opts["backgroundColor"].(string); ok {
		if r, g, b, al, ok := parseHexColor(bg); ok {
			w.SetBackgroundColour(application.NewRGBA(r, g, b, al))
			if al < 255 {
				setArtifactWindowTransparent(w.NativeWindow(), true)
			}
		}
	}
	if opacity, ok := opts["opacity"].(float64); ok {
		setArtifactWindowOpacity(w.NativeWindow(), artifactOpacity(opacity))
	}
	minW, hasMinW := opts["minWidth"].(float64)
	minH, hasMinH := opts["minHeight"].(float64)
	if hasMinW || hasMinH {
		w.SetMinSize(max(int(minW), artifactWindowMinWidth), max(int(minH), artifactWindowMinHeight))
	}
	maxW, hasMaxW := opts["maxWidth"].(float64)
	maxH, hasMaxH := opts["maxHeight"].(float64)
	if hasMaxW || hasMaxH {
		w.SetMaxSize(int(maxW), int(maxH))
	}
	width, _ := opts["width"].(float64)
	height, _ := opts["height"].(float64)
	if width > 0 && height > 0 {
		w.SetSize(int(width), int(height))
	}
}

// Hold has the window be plain while a shell asks the viewer something: what
// the question says is read through nothing, under nothing, and its buttons
// are where they are seen. A window that was kept on top and isn't the one
// in use goes behind the rest, where it covers no question of another's.
// Changes on their way are the main thread's, before this one or held.
func (a *wailsArtifactWindow) Hold(on bool) {
	a.mu.Lock()
	a.held = on
	w := a.w
	opts := maps.Clone(a.options)
	regions, ignore, everywhere := a.regions, a.ignore, a.everywhere
	a.mu.Unlock()
	if w == nil {
		return
	}
	if !on {
		application.InvokeAsync(func() {
			if a.isHeld() || a.win() == nil {
				return
			}
			applyArtifactOptions(w, artifactPageLook(opts))
			if everywhere {
				a.applyEverywhere(w)
			}
			setArtifactWindowDragRegions(w.NativeWindow(), regions)
			if ignore {
				w.SetIgnoreMouseEvents(true)
			}
		})
		return
	}
	application.InvokeSync(func() {
		if a.win() == nil {
			return
		}
		top, _ := opts["alwaysOnTop"].(bool)
		if everywhere && everywhereOnTop {
			top = true
			a.applyEverywhere(w)
		}
		applyArtifactOptions(w, artifactPlainOptions(artifactPageLook(opts)))
		clearArtifactWindowDragRegions(w.NativeWindow())
		w.SetIgnoreMouseEvents(false)
		if top && !w.IsFocused() {
			artifactWindowToBack(w.NativeWindow())
		}
		if !w.IsVisible() || w.IsFullscreen() || w.IsMinimised() {
			return
		}
		scr, err := w.GetScreen()
		if err != nil || scr == nil {
			return
		}
		x, y := w.Position()
		ww, hh := w.Size()
		was := desktopRect{X: x, Y: y, Width: ww, Height: hh}
		if in := windowInside(was, desktopRect(scr.WorkArea)); in != was {
			if in.Width != ww || in.Height != hh {
				w.SetSize(in.Width, in.Height)
			}
			w.SetPosition(in.X, in.Y)
		}
	})
}

func (a *wailsArtifactWindow) GetOptions() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.options)
}

func (a *wailsArtifactWindow) SetBounds(b map[string]any) map[string]any {
	a.mu.Lock()
	if a.held {
		defer a.mu.Unlock()
		return maps.Clone(a.bounds)
	}
	maps.Copy(a.bounds, b)
	w := a.w
	ww, _ := a.bounds["width"].(float64)
	hh, _ := a.bounds["height"].(float64)
	xx, hasX := a.bounds["x"].(float64)
	yy, hasY := a.bounds["y"].(float64)
	snap := maps.Clone(a.bounds)
	a.mu.Unlock()

	if w != nil {
		application.InvokeAsync(func() {
			if a.isHeld() {
				return
			}
			if ww > 0 && hh > 0 {
				w.SetSize(int(ww), int(hh))
			}
			if hasX && hasY {
				w.SetPosition(int(xx), int(yy))
			}
		})
	}
	return snap
}

// GetBounds asks the window outside the lock: the main thread takes it when
// the window closes.
func (a *wailsArtifactWindow) GetBounds() map[string]any {
	w := a.win()
	var ww, hh, xx, yy int
	if w != nil {
		application.InvokeSync(func() {
			ww, hh = w.Size()
			xx, yy = w.Position()
		})
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if w != nil {
		// float64, as the page's own are
		a.bounds["x"], a.bounds["y"] = float64(xx), float64(yy)
		a.bounds["width"], a.bounds["height"] = float64(ww), float64(hh)
	}
	return maps.Clone(a.bounds)
}

func (a *wailsArtifactWindow) Place(pos string) {
	w := a.win()
	if w == nil {
		return
	}
	pos = strings.TrimSpace(pos)
	if pos == "" || strings.EqualFold(pos, "center") || strings.EqualFold(pos, "centre") {
		application.InvokeAsync(func() { w.Center() })
		return
	}
	application.InvokeAsync(func() {
		var scr *application.Screen
		if s, err := w.GetScreen(); err == nil && s != nil {
			scr = s
		} else if a.app != nil {
			scr = a.app.Screen.GetPrimary()
		}
		if scr == nil {
			w.Center()
			return
		}
		ww, hh := w.Size()
		wa := desktopRect{
			X:      scr.WorkArea.X,
			Y:      scr.WorkArea.Y,
			Width:  scr.WorkArea.Width,
			Height: scr.WorkArea.Height,
		}
		if wa.Width <= 0 || wa.Height <= 0 {
			wa = desktopRect{X: scr.Bounds.X, Y: scr.Bounds.Y, Width: scr.Bounds.Width, Height: scr.Bounds.Height}
		}
		x, y := computeWindowPlacement(pos, wa, ww, hh)
		w.SetPosition(x, y)
	})
}

func (a *wailsArtifactWindow) Show() {
	if w := a.win(); w != nil {
		application.InvokeAsync(func() { showHere(w, true) })
	}
}

func (a *wailsArtifactWindow) Hide() {
	if w := a.win(); w != nil {
		application.InvokeAsync(func() { w.Hide() })
	}
}

func (a *wailsArtifactWindow) Print() error {
	w := a.win()
	if w == nil {
		return nil
	}
	var err error
	application.InvokeSync(func() {
		err = w.Print()
	})
	return err
}

func (a *wailsArtifactWindow) SetIgnoreMouseEvents(ignore bool) {
	a.mu.Lock()
	a.ignore = ignore
	w := a.w
	a.mu.Unlock()
	if w != nil {
		application.InvokeAsync(func() { w.SetIgnoreMouseEvents(ignore && !a.isHeld()) })
	}
}

func (a *wailsArtifactWindow) SetVisibleOnAllWorkspaces(on bool) {
	a.mu.Lock()
	a.everywhere = on
	w := a.w
	a.mu.Unlock()
	if w != nil {
		application.InvokeAsync(func() { a.applyEverywhere(w) })
	}
}

// everywhereOnTop is whether a window on every workspace is over every other
// window too, as on Windows, which has no other way to it.
var everywhereOnTop = runtime.GOOS == "windows"

// isEverywhere is whether the window is on every workspace now: as its page
// asked, but over no question of a shell's.
func (a *wailsArtifactWindow) isEverywhere() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.everywhere && !(a.held && everywhereOnTop)
}

// applyEverywhere has w be on every workspace or not, on the main thread.
func (a *wailsArtifactWindow) applyEverywhere(w *application.WebviewWindow) {
	on := a.isEverywhere()
	setArtifactWindowAllWorkspaces(w.NativeWindow(), on)
	if on || !everywhereOnTop {
		return
	}
	// what its page keeps on top by itself stays there
	a.mu.Lock()
	top, _ := a.options["alwaysOnTop"].(bool)
	top = top && !a.held
	a.mu.Unlock()
	if top {
		w.SetAlwaysOnTop(true)
	}
}

func (a *wailsArtifactWindow) SetDraggableRegions(regs []map[string]any) {
	cp := make([]map[string]any, len(regs))
	for i, r := range regs {
		cp[i] = maps.Clone(r)
	}
	a.mu.Lock()
	a.regions = cp
	w := a.w
	a.mu.Unlock()
	if w != nil {
		application.InvokeAsync(func() {
			if !a.isHeld() {
				setArtifactWindowDragRegions(w.NativeWindow(), cp)
			}
		})
	}
}

func buildWailsMenu(handleID string, items []map[string]any, emit gateway.DesktopEventSink) *application.Menu {
	m := application.NewMenu()
	var addItems func(target *application.Menu, list []map[string]any)
	addItems = func(target *application.Menu, list []map[string]any) {
		for _, it := range list {
			typ, _ := it["type"].(string)
			if typ == "separator" {
				target.AddSeparator()
				continue
			}
			label, _ := it["label"].(string)
			if rawSub, ok := it["submenu"].([]any); ok && len(rawSub) > 0 {
				sub := target.AddSubmenu(label)
				var subMaps []map[string]any
				for _, s := range rawSub {
					if sm, ok := s.(map[string]any); ok {
						subMaps = append(subMaps, sm)
					}
				}
				addItems(sub, subMaps)
				continue
			}
			var mi *application.MenuItem
			switch typ {
			case "checkbox":
				checked, _ := it["checked"].(bool)
				mi = target.AddCheckbox(label, checked)
			case "radio":
				checked, _ := it["checked"].(bool)
				mi = target.AddRadio(label, checked)
			default:
				mi = target.Add(label)
			}
			if en, ok := it["enabled"].(bool); ok {
				mi.SetEnabled(en)
			}
			if acc, _ := it["accelerator"].(string); acc != "" {
				mi.SetAccelerator(acc)
			}
			if tip, _ := it["tooltip"].(string); tip != "" {
				mi.SetTooltip(tip)
			}
			if cid, _ := it["click"].(string); cid != "" && emit != nil {
				clickID := cid
				mi.OnClick(func(*application.Context) {
					emit(handleID, "click", map[string]any{"item": clickID, "checked": mi.Checked()})
				})
			}
		}
	}
	addItems(m, items)
	return m
}

func (a *wailsArtifactWindow) SetApplicationMenu(items []map[string]any) {
	_ = a.SetApplicationMenuWithSink("", items, nil)
}

func (a *wailsArtifactWindow) SetApplicationMenuWithSink(handleID string, items []map[string]any, emit gateway.DesktopEventSink) error {
	w := a.win()
	if w == nil {
		return nil
	}
	application.InvokeAsync(func() {
		if len(items) == 0 {
			w.SetMenu(nil)
			return
		}
		w.SetMenu(buildWailsMenu(handleID, items, emit))
	})
	return nil
}

func (a *wailsArtifactWindow) PopupMenu(items []map[string]any) {
	_ = nativePopupMenu(context.Background(), "", items, nil)
}

func (a *wailsArtifactWindow) SetDockBadge(badge string) {
	_ = nativeSetDockBadge(badge)
}

func (a *wailsArtifactWindow) SetTray(opts map[string]any) {
	if a.app == nil {
		return
	}
	application.InvokeAsync(func() {
		// taken here: of two calls at once, the second must find the first's
		a.mu.Lock()
		old := a.tray
		a.tray = nil
		a.mu.Unlock()
		if old != nil {
			old.Destroy()
		}
		if len(opts) == 0 {
			return
		}
		tr := newTray(a.app)
		applyTrayOpts(tr, "", opts, nil)
		a.mu.Lock()
		if a.w != nil {
			a.tray = tr
		} else {
			tr.Destroy()
		}
		a.mu.Unlock()
	})
}

func (a *wailsArtifactWindow) RemoveTray() {
	a.mu.Lock()
	old := a.tray
	a.tray = nil
	a.mu.Unlock()
	if old != nil {
		application.InvokeAsync(func() { old.Destroy() })
	}
}

func (a *wailsArtifactWindow) ShowNotification(title, body string) {
	_ = gateway.ShowDesktopOSNotification(title, body)
}

// newTray is an icon of a page's in the menu bar or tray, up already: Wails
// runs one made while the app runs. A second Run would put up another, and
// the first, which has the title and the menu, could never be taken away.
func newTray(app *application.App) *application.SystemTray {
	return app.SystemTray.New()
}

func applyTrayOpts(tr *application.SystemTray, handleID string, opts map[string]any, emit gateway.DesktopEventSink) {
	if title, _ := opts["title"].(string); title != "" {
		tr.SetLabel(title)
	}
	if tip, _ := opts["tooltip"].(string); tip != "" {
		tr.SetTooltip(tip)
	}
	if iconStr, _ := opts["icon"].(string); iconStr != "" {
		if b, ok := decodeDesktopIcon(iconStr); ok {
			tr.SetIcon(b)
		}
	}
	if rawMenu, ok := opts["menu"].([]any); ok && len(rawMenu) > 0 {
		var items []map[string]any
		for _, it := range rawMenu {
			if m, ok := it.(map[string]any); ok {
				items = append(items, m)
			}
		}
		if len(items) > 0 {
			tr.SetMenu(buildWailsMenu(handleID, items, emit))
		}
	}
	if emit != nil && handleID != "" {
		tr.OnClick(func() {
			emit(handleID, "pressed", map[string]any{})
		})
	}
}

// wailsDesktopHost implements gateway.DesktopHostBridge for app-wide OS APIs
// (displays, cursor point, notifications, global shortcuts, dock, tray, menus).
type wailsDesktopHost struct {
	app   *application.App
	mu    sync.Mutex
	trays map[string]*application.SystemTray
}

func (d *wailsDesktopHost) AllDisplays() []map[string]any {
	if d.app == nil {
		return nil
	}
	var screens []*application.Screen
	application.InvokeSync(func() {
		screens = d.app.Screen.GetAll()
	})
	if len(screens) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(screens))
	for i, s := range screens {
		if s == nil {
			continue
		}
		scale := float64(s.ScaleFactor)
		if scale <= 0 {
			scale = 1
		}
		out = append(out, map[string]any{
			"id":          s.ID,
			"index":       i,
			"name":        s.Name,
			"bounds":      map[string]any{"x": s.Bounds.X, "y": s.Bounds.Y, "width": s.Bounds.Width, "height": s.Bounds.Height},
			"workArea":    map[string]any{"x": s.WorkArea.X, "y": s.WorkArea.Y, "width": s.WorkArea.Width, "height": s.WorkArea.Height},
			"scaleFactor": scale,
			"rotation":    float64(s.Rotation),
			"primary":     s.IsPrimary,
		})
	}
	return out
}

func (d *wailsDesktopHost) CursorScreenPoint() (int, int, bool) {
	return nativeCursorScreenPoint()
}

func (d *wailsDesktopHost) ShowNotification(title, body string) error {
	return gateway.ShowDesktopOSNotification(title, body)
}

func (d *wailsDesktopHost) RegisterShortcut(artID, handleID, accelerator string, emit gateway.DesktopEventSink) bool {
	return nativeRegisterShortcut(artID, handleID, accelerator, emit)
}

func (d *wailsDesktopHost) UnregisterShortcut(artID, accelerator string) {
	nativeUnregisterShortcut(artID, accelerator)
}

func (d *wailsDesktopHost) UnregisterAllShortcuts(artID string) {
	nativeUnregisterAllShortcuts(artID)
}

func (d *wailsDesktopHost) SetDockBadge(badge string) error {
	return nativeSetDockBadge(badge)
}

func (d *wailsDesktopHost) SetDockIcon(icon string) error {
	if strings.TrimSpace(icon) == "" {
		return nativeSetDockIcon(nil)
	}
	b, ok := decodeDesktopIcon(icon)
	if !ok {
		return nil
	}
	return nativeSetDockIcon(b)
}

func (d *wailsDesktopHost) SetTray(artID, handleID string, opts map[string]any, emit gateway.DesktopEventSink) error {
	if d.app == nil {
		return nil
	}
	application.InvokeSync(func() {
		// taken here: of two calls at once, the second must find the first's,
		// or its icon stays with nothing left to remove it
		d.mu.Lock()
		old := d.trays[artID]
		delete(d.trays, artID)
		d.mu.Unlock()
		if old != nil {
			old.Destroy()
		}
		tr := newTray(d.app)
		applyTrayOpts(tr, handleID, opts, emit)
		d.mu.Lock()
		d.trays[artID] = tr
		d.mu.Unlock()
	})
	return nil
}

func (d *wailsDesktopHost) RemoveTray(artID string) {
	d.mu.Lock()
	old := d.trays[artID]
	delete(d.trays, artID)
	d.mu.Unlock()
	if old != nil {
		application.InvokeAsync(func() { old.Destroy() })
	}
}

func (d *wailsDesktopHost) PopupMenu(ctx context.Context, _, handleID string, items []map[string]any, emit gateway.DesktopEventSink) error {
	return nativePopupMenu(ctx, handleID, items, emit)
}

func (h *host) installArtifactDesktopHost() {
	bridge := &wailsDesktopHost{
		app:   h.app,
		trays: map[string]*application.SystemTray{},
	}
	gateway.SetDesktopHostBridge(bridge)

	wins := &artifactWindows{h: h, bridge: bridge, by: map[string]*wailsArtifactWindow{}}
	h.artifactWins = wins
	// a page open in its own window gets another address once that is closed
	artifact.OnMovePage(func(id string) bool { return wins.get(id) != nil }, func(string, string) {})
	gateway.SetDesktopWindowOpener(func(id, title, url string, width, height int) (gateway.DesktopWindowController, error) {
		return wins.open(id, title, url, width, height), nil
	})
}

// artifactWindows are the pages open in windows of their own, by page.
type artifactWindows struct {
	h      *host
	bridge *wailsDesktopHost
	mu     sync.Mutex
	by     map[string]*wailsArtifactWindow
}

func (a *artifactWindows) get(id string) *wailsArtifactWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.by[id]
}

// has says whether w is the window of one of them.
func (a *artifactWindows) has(w *application.WebviewWindow) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, aw := range a.by {
		if aw.win() == w {
			return true
		}
	}
	return false
}

// open brings up id's window, made if there is none; not on the main
// thread: while WebView2's browser process is down it waits until windows
// can be made again (browserEnded).
func (a *artifactWindows) open(id, title, url string, width, height int) *wailsArtifactWindow {
	if width <= 0 {
		width = 1024
	}
	if height <= 0 {
		height = 720
	}
	width, height = max(width, artifactWindowMinWidth), max(height, artifactWindowMinHeight)
	for {
		var aw *wailsArtifactWindow
		var wait chan struct{}
		application.InvokeSync(func() {
			if a.h.browserDown != nil {
				a.h.askWindow()
				wait = a.h.browserDown.over
				return
			}
			if aw = a.get(id); aw != nil && aw.win() != nil {
				return
			}
			aw = &wailsArtifactWindow{
				app:     a.h.app,
				artID:   id,
				title:   title,
				url:     url,
				options: map[string]any{"title": title, "width": width, "height": height, "resizable": true},
				bounds:  map[string]any{"x": 120, "y": 90, "width": width, "height": height},
			}
			w := a.make(aw, width, height, false)
			w.Center()
			showHere(w, true)
			wait = nil
		})
		if wait == nil {
			aw.Show()
			return aw
		}
		<-wait
	}
}

// make makes aw's window, in the middle of the screen until it is placed;
// on the main thread.
func (a *artifactWindows) make(aw *wailsArtifactWindow, width, height int, hidden bool) *application.WebviewWindow {
	h, id := a.h, aw.artID
	h.dockFront(settings.Load(), true, !hidden)
	w := h.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "artifact-" + id,
		Title:     aw.title,
		URL:       aw.url,
		Width:     width,
		Height:    height,
		MinWidth:  artifactWindowMinWidth,
		MinHeight: artifactWindowMinHeight,
		Hidden:    hidden,
		Zoom:      h.zoom(),
	})
	aw.mu.Lock()
	aw.w = w
	aw.mu.Unlock()
	a.mu.Lock()
	a.by[id] = aw
	a.mu.Unlock()
	h.mendWebView(w)
	solidFrame(w)
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		clearArtifactWindowDragRegions(w.NativeWindow())
		if aw.win() != w {
			return // let go, to be made again (letGo)
		}
		a.mu.Lock()
		if a.by[id] == aw {
			delete(a.by, id)
		}
		a.mu.Unlock()
		aw.mu.Lock()
		aw.w = nil
		aw.mu.Unlock()
		a.clear(aw)
	})
	return w
}

// clear takes away what aw's page put outside its window.
func (a *artifactWindows) clear(aw *wailsArtifactWindow) {
	aw.RemoveTray()
	a.bridge.RemoveTray(aw.artID)
	a.bridge.UnregisterAllShortcuts(aw.artID)
}

// letGo lets go of every window and says how each is made again: where it
// was, at the size it had, behind the app in front, and hidden if it was.
// The page holds on to its aw, and sets its tray icon and shortcuts again
// as it loads. On the main thread; the caller closes the windows off it.
func (a *artifactWindows) letGo() (closed []*application.WebviewWindow, again []func()) {
	if a == nil {
		return nil, nil
	}
	a.mu.Lock()
	open := slices.Collect(maps.Values(a.by))
	a.mu.Unlock()
	for _, aw := range open {
		w := aw.win()
		if w == nil {
			continue
		}
		up, minimised := windowUp(w), w.IsMinimised()
		width, height := w.Size()
		x, y := w.Position()
		aw.mu.Lock()
		aw.w = nil
		aw.mu.Unlock()
		a.clear(aw)
		closed = append(closed, w)
		again = append(again, func() {
			w := a.make(aw, max(width, artifactWindowMinWidth), max(height, artifactWindowMinHeight), true)
			switch {
			case minimised: // its place then is off the screen
				w.Center()
			default:
				w.SetPosition(x, y)
			}
			if up {
				showHere(w, false)
			}
			if minimised {
				w.Minimise()
			}
		})
	}
	return closed, again
}
