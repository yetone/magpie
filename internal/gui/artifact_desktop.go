//go:build !nogui

package gui

import (
	"maps"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// Native Wails v3 standalone window host for `claude.use("desktop")`.
// Each installed/launched desktop artifact opens in its own WebviewWindow
// and exposes a gateway.DesktopWindowController for window bounds, visibility,
// always-on-top, draggable regions, and options.

type wailsArtifactWindow struct {
	mu      sync.Mutex
	w       *application.WebviewWindow
	options map[string]any
	bounds  map[string]any
}

// win is the window, nil once it is closed.
func (a *wailsArtifactWindow) win() *application.WebviewWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.w
}

func (a *wailsArtifactWindow) SetOptions(opts map[string]any) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range opts {
		if _, had := a.options[k]; had || len(a.options) < 64 {
			a.options[k] = v
		}
	}
	if w := a.w; w != nil {
		title, _ := opts["title"].(string)
		top, setTop := opts["alwaysOnTop"].(bool)
		application.InvokeAsync(func() {
			if title != "" {
				w.SetTitle(title)
			}
			if setTop {
				w.SetAlwaysOnTop(top)
			}
		})
	}
	return maps.Clone(a.options)
}

func (a *wailsArtifactWindow) GetOptions() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.options)
}

func (a *wailsArtifactWindow) SetBounds(b map[string]any) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	maps.Copy(a.bounds, b)
	if w := a.w; w != nil {
		ww, _ := a.bounds["width"].(float64)
		hh, _ := a.bounds["height"].(float64)
		xx, hasX := a.bounds["x"].(float64)
		yy, hasY := a.bounds["y"].(float64)
		application.InvokeAsync(func() {
			if ww > 0 && hh > 0 {
				w.SetSize(int(ww), int(hh))
			}
			if hasX && hasY {
				w.SetPosition(int(xx), int(yy))
			}
		})
	}
	return maps.Clone(a.bounds)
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
	if w := a.win(); w != nil && (pos == "center" || pos == "") {
		application.InvokeAsync(func() { w.Center() })
	}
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

func (a *wailsArtifactWindow) SetIgnoreMouseEvents(ignore bool) {
	if w := a.win(); w != nil {
		application.InvokeAsync(func() { w.SetIgnoreMouseEvents(ignore) })
	}
}

func (a *wailsArtifactWindow) SetVisibleOnAllWorkspaces(bool)       {}
func (a *wailsArtifactWindow) SetDraggableRegions([]map[string]any) {}
func (a *wailsArtifactWindow) SetApplicationMenu([]map[string]any)  {}
func (a *wailsArtifactWindow) PopupMenu([]map[string]any)           {}
func (a *wailsArtifactWindow) SetDockBadge(string)                  {}
func (a *wailsArtifactWindow) SetTray(map[string]any)               {}
func (a *wailsArtifactWindow) RemoveTray()                          {}
func (a *wailsArtifactWindow) ShowNotification(string, string)      {}

func (h *host) installArtifactDesktopHost() {
	var mu sync.Mutex
	wins := map[string]*wailsArtifactWindow{}
	gateway.SetDesktopWindowOpener(func(id, title, url string, width, height int) (gateway.DesktopWindowController, error) {
		mu.Lock()
		existing := wins[id]
		mu.Unlock()
		if existing != nil && existing.win() != nil {
			existing.Show()
			return existing, nil
		}
		if width <= 0 {
			width = 1024
		}
		if height <= 0 {
			height = 720
		}
		aw := &wailsArtifactWindow{
			options: map[string]any{"title": title, "width": width, "height": height, "resizable": true},
			bounds:  map[string]any{"x": 120, "y": 90, "width": width, "height": height},
		}
		application.InvokeSync(func() {
			h.dockFront(settings.Load(), true, true)
			w := h.app.Window.NewWithOptions(application.WebviewWindowOptions{
				Name:      "artifact-" + id,
				Title:     title,
				URL:       url,
				Width:     width,
				Height:    height,
				MinWidth:  360,
				MinHeight: 280,
				Zoom:      h.zoom(),
			})
			aw.mu.Lock()
			aw.w = w
			aw.mu.Unlock()
			mu.Lock()
			wins[id] = aw
			mu.Unlock()
			solidFrame(w)
			w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
				mu.Lock()
				if wins[id] == aw {
					delete(wins, id)
				}
				mu.Unlock()
				aw.mu.Lock()
				aw.w = nil
				aw.mu.Unlock()
			})
			w.Center()
			showHere(w, true)
		})
		return aw, nil
	})
}
