//go:build !nogui

package gui

import (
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

func (a *wailsArtifactWindow) SetOptions(opts map[string]any) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range opts {
		a.options[k] = v
	}
	w := a.w
	if w != nil {
		application.InvokeAsync(func() {
			if t, ok := opts["title"].(string); ok && t != "" {
				w.SetTitle(t)
			}
			if aot, ok := opts["alwaysOnTop"].(bool); ok {
				w.SetAlwaysOnTop(aot)
			}
		})
	}
	return a.options
}

func (a *wailsArtifactWindow) GetOptions() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]any, len(a.options))
	for k, v := range a.options {
		out[k] = v
	}
	return out
}

func (a *wailsArtifactWindow) SetBounds(b map[string]any) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range b {
		a.bounds[k] = v
	}
	w := a.w
	if w != nil {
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
	return a.bounds
}

func (a *wailsArtifactWindow) GetBounds() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.w; w != nil {
		application.InvokeSync(func() {
			ww, hh := w.Size()
			xx, yy := w.Position()
			a.bounds["x"] = xx
			a.bounds["y"] = yy
			a.bounds["width"] = ww
			a.bounds["height"] = hh
		})
	}
	out := make(map[string]any, len(a.bounds))
	for k, v := range a.bounds {
		out[k] = v
	}
	return out
}

func (a *wailsArtifactWindow) Place(pos string) {
	if w := a.w; w != nil {
		application.InvokeAsync(func() {
			if pos == "center" || pos == "" {
				w.Center()
			}
		})
	}
}

func (a *wailsArtifactWindow) Show() {
	if w := a.w; w != nil {
		application.InvokeAsync(func() { showHere(w, true) })
	}
}

func (a *wailsArtifactWindow) Hide() {
	if w := a.w; w != nil {
		application.InvokeAsync(func() { w.Hide() })
	}
}

func (a *wailsArtifactWindow) SetIgnoreMouseEvents(ignore bool) {
	if w := a.w; w != nil {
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
		if existing != nil && existing.w != nil {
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
			aw.w = w
			solidFrame(w)
			w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
				mu.Lock()
				delete(wins, id)
				mu.Unlock()
				aw.mu.Lock()
				aw.w = nil
				aw.mu.Unlock()
			})
			w.Center()
			showHere(w, true)
		})
		mu.Lock()
		wins[id] = aw
		mu.Unlock()
		return aw, nil
	})
}
