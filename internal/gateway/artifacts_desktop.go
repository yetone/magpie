package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	osuser "os/user"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// Desktop capability RPC & event stream (POST /a/{ref}/_api/desktop and
// GET /a/{ref}/_api/desktop/events), authenticated solely by ShellToken.
// Implements the full claude.use("desktop") API (fs, os, shell, window,
// notification, screen, childProcess, pty, globalShortcut, Menu, app.dock,
// tray, permissions, install) with 3-tier permissions (Default / App / Full)
// and optional native Wails standalone desktop app window hosting.

// DesktopWindowController is implemented by Magpie's GUI (Wails v3) to control
// a real native standalone artifact window; when Magpie runs headless/nogui,
// the gateway uses its built-in state-backed window controller.
type DesktopWindowController interface {
	SetOptions(opts map[string]any) map[string]any
	GetOptions() map[string]any
	SetBounds(bounds map[string]any) map[string]any
	GetBounds() map[string]any
	Place(pos string)
	Show()
	Hide()
	SetIgnoreMouseEvents(ignore bool)
	SetVisibleOnAllWorkspaces(visible bool)
	SetDraggableRegions(regions []map[string]any)
	SetApplicationMenu(items []map[string]any)
	PopupMenu(items []map[string]any)
	SetDockBadge(badge string)
	SetTray(opts map[string]any)
	RemoveTray()
	ShowNotification(title, body string)
	// Hold has the window be plain, whatever the page set: opaque, whole on
	// the screen, never kept over others, every click its shell's. It is so
	// once Hold returns, and what the page set comes back with Hold(false).
	Hold(on bool)
}

// DesktopEventSink delivers native OS events (menu clicks, tray presses,
// global shortcut triggers) back to a desktop artifact's SSE stream.
type DesktopEventSink func(handleID, event string, payload any)

// DesktopWindowExtras is optionally implemented by DesktopWindowController
// hosts that support printing and menu click event sinks.
type DesktopWindowExtras interface {
	Print() error
	SetApplicationMenuWithSink(handleID string, items []map[string]any, emit DesktopEventSink) error
}

// DesktopHostBridge provides OS-level desktop capabilities registered by
// Magpie's GUI host (displays, cursor position, notifications, global
// shortcuts, dock, tray, and popup menus). RegisterShortcut refuses a key that
// types something with no Command, Control or Alt: a page would have every
// key pressed in every app.
type DesktopHostBridge interface {
	AllDisplays() []map[string]any
	CursorScreenPoint() (x, y int, ok bool)
	ShowNotification(title, body string) error
	RegisterShortcut(artID, handleID, accelerator string, emit DesktopEventSink) bool
	UnregisterShortcut(artID, accelerator string)
	UnregisterAllShortcuts(artID string)
	SetDockBadge(badge string) error
	SetDockIcon(icon string) error
	SetTray(artID, handleID string, opts map[string]any, emit DesktopEventSink) error
	RemoveTray(artID string)
	// PopupMenu returns once the menu is closed, which ctx's end does.
	PopupMenu(ctx context.Context, artID, handleID string, items []map[string]any, emit DesktopEventSink) error
}

// DesktopWindowOpener opens a native standalone desktop window for artifact id
// at url with title and initial dimensions, returning a controller.
type DesktopWindowOpener func(id, title, url string, width, height int) (DesktopWindowController, error)

var (
	desktopWindowOpener atomic.Pointer[DesktopWindowOpener]
	desktopHostBridge   atomic.Pointer[DesktopHostBridge]
)

// SetDesktopWindowOpener registers Magpie GUI's native Wails window opener.
func SetDesktopWindowOpener(fn DesktopWindowOpener) {
	if fn == nil {
		desktopWindowOpener.Store(nil)
		return
	}
	desktopWindowOpener.Store(&fn)
}

// SetDesktopHostBridge registers Magpie GUI's native OS desktop host bridge.
func SetDesktopHostBridge(b DesktopHostBridge) {
	if b == nil {
		desktopHostBridge.Store(nil)
		return
	}
	desktopHostBridge.Store(&b)
}

func currentDesktopBridge() DesktopHostBridge {
	if p := desktopHostBridge.Load(); p != nil {
		return *p
	}
	return nil
}

type desktopEvent struct {
	ID      string `json:"id"`
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type desktopState struct {
	mu        sync.Mutex
	artID     string
	ctrl      DesktopWindowController
	options   map[string]any
	bounds    map[string]any
	visible   bool
	regions   []map[string]any
	menuID    string
	tray      bool              // it has a tray icon
	shortcuts map[string]string // accelerator -> callback id
	procs     map[string]*desktopProc
	subs      map[chan desktopEvent]struct{}
	installed bool
	plain     bool       // the window is held, for a question of a shell's
	watched   bool       // what it has going is being looked at
	opening   sync.Mutex // held while the native window opens
}

// desktopViewerOK is whether r may use the desktop: a browser on this
// computer. One signed in to magpie web is somewhere else, and its page's
// files, commands and windows would be this computer's, not its own.
func desktopViewerOK(r *http.Request) bool {
	return signedInViewer(r) == nil && local(r) && loopbackHost(r.Host)
}

const desktopWhere = "the desktop is the computer's magpie runs on: only a browser on it, at its own address, can use it"

var (
	desktopStatesMu sync.Mutex
	desktopStates   = map[string]*desktopState{}
)

func desktopStateOf(id string, cfg *artifact.DesktopConfig) *desktopState {
	desktopStatesMu.Lock()
	defer desktopStatesMu.Unlock()
	st := desktopStates[id]
	if st == nil {
		w, h := 1024, 720
		title := "Artifact"
		if cfg != nil {
			if cfg.Width > 0 {
				w = cfg.Width
			}
			if cfg.Height > 0 {
				h = cfg.Height
			}
			if cfg.Title != "" {
				title = cfg.Title
			}
		}
		st = &desktopState{
			artID:     id,
			options:   map[string]any{"title": title, "width": w, "height": h, "alwaysOnTop": false, "resizable": true},
			bounds:    map[string]any{"x": 120, "y": 90, "width": w, "height": h},
			visible:   true,
			shortcuts: map[string]string{},
			procs:     map[string]*desktopProc{},
			subs:      map[chan desktopEvent]struct{}{},
		}
		desktopStates[id] = st
	}
	return st
}

func (st *desktopState) emit(ev desktopEvent) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for ch := range st.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (st *desktopState) subscribe() (<-chan desktopEvent, func()) {
	ch := make(chan desktopEvent, 32)
	st.mu.Lock()
	st.subs[ch] = struct{}{}
	st.mu.Unlock()
	return ch, func() {
		st.mu.Lock()
		delete(st.subs, ch)
		st.mu.Unlock()
	}
}

func desktopErr(code, msg string) map[string]any {
	return map[string]any{"ok": false, "error": map[string]any{"code": code, "message": msg}}
}

func desktopOK(val any) map[string]any {
	return map[string]any{"ok": true, "value": val}
}

func argStr(args []any, i int) string {
	if i >= len(args) || args[i] == nil {
		return ""
	}
	s, _ := args[i].(string)
	return s
}

func argMap(args []any, i int) map[string]any {
	if i >= len(args) || args[i] == nil {
		return nil
	}
	m, _ := args[i].(map[string]any)
	return m
}

func argBool(args []any, i int) bool {
	if i >= len(args) || args[i] == nil {
		return false
	}
	b, _ := args[i].(bool)
	return b
}

func (s *Server) artifactDesktop(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20+1))
	if err != nil || len(body) > 4<<20 {
		writeJSON(w, http.StatusRequestEntityTooLarge, desktopErr("EINVAL", "desktop RPC body exceeds 4 MiB"))
		return
	}
	var c struct {
		Token   string `json:"t"`
		Version int    `json:"version,omitempty"`
		Module  string `json:"module"`
		Method  string `json:"method"`
		Args    []any  `json:"args"`
		// Tier is the viewer's own choice, from the shell's question or its
		// Permissions. It is not a module's method: those carry whatever the
		// page asked for, and the page must never set its own tier.
		Tier string `json:"tier"`
		// Ask starts ("on"), keeps ("keep") and ends ("off") a question of
		// the shell's own, AskID; a tier that gives more names its question.
		Ask   string `json:"ask"`
		AskID string `json:"id"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		writeJSON(w, http.StatusBadRequest, desktopErr("EINVAL", "invalid JSON: "+err.Error()))
		return
	}
	if !desktopViewerOK(r) {
		writeJSON(w, http.StatusForbidden, desktopErr("EPERM", desktopWhere))
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		writeJSON(w, http.StatusNotFound, desktopErr("ENOENT", "no such artifact"))
		return
	}
	if !artifact.ShellTokenOK(id, c.Token) {
		writeJSON(w, http.StatusForbidden, desktopErr("EPERM", "only the viewer shell may call desktop RPCs"))
		return
	}
	if c.Ask != "" {
		if c.Tier != "" || c.Module != "" || c.Method != "" {
			writeJSON(w, http.StatusBadRequest, desktopErr("EINVAL", "ask is sent alone"))
			return
		}
		writeJSON(w, http.StatusOK, desktopAskOp(c.Ask, id, c.AskID))
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, desktopErr("ENOENT", "artifact not found"))
		return
	}
	ver := c.Version
	if ver <= 0 {
		ver = n
	}
	v := a.Version(ver)
	if v == nil || !v.Capabilities.Has("desktop") {
		writeJSON(w, http.StatusForbidden, desktopErr("EPERM", "this version does not declare desktop"))
		return
	}
	cfg, _ := artifact.ParseDesktopConfig(v.Capabilities["desktop"])
	tier, _ := artifact.GetDesktopTier(id)
	st := desktopStateOf(id, cfg)

	if c.Tier != "" {
		next, ok := artifact.ParseDesktopTier(c.Tier)
		if !ok || c.Module != "" || c.Method != "" {
			writeJSON(w, http.StatusBadRequest, desktopErr("EINVAL", "tier must be default, app, or full, and sent alone"))
			return
		}
		if !artifact.DesktopTierAllows(tier, next) && !desktopAnswered(id, c.AskID) {
			writeJSON(w, http.StatusForbidden, desktopErr("EPERM", "more access is given in answer to a question that is up"))
			return
		}
		if err := artifact.SetDesktopTier(id, next); err != nil {
			writeJSON(w, http.StatusInternalServerError, desktopErr("EIO", err.Error()))
			return
		}
		st.held(next)
		writeJSON(w, http.StatusOK, desktopOK(map[string]any{"tier": string(next)}))
		return
	}
	if c.Module == "permissions" {
		switch c.Method {
		case "state":
			need := argStr(c.Args, 0)
			if need != "" {
				if nt, ok := artifact.ParseDesktopTier(need); ok {
					writeJSON(w, http.StatusOK, desktopOK(map[string]any{"tier": string(tier), "granted": artifact.DesktopTierAllows(tier, nt)}))
					return
				}
			}
			writeJSON(w, http.StatusOK, desktopOK(map[string]any{"tier": string(tier)}))
			return
		default:
			writeJSON(w, http.StatusForbidden, desktopErr("EPERM", "only the viewer sets the desktop tier"))
			return
		}
	}

	// Enforce 3-tier minimum gate per module.
	reqTier := artifact.RequiredDesktopTier(c.Module, c.Method)
	if !artifact.DesktopTierAllows(tier, reqTier) {
		writeJSON(w, http.StatusForbidden, desktopErr("EPERM", fmt.Sprintf("%s.%s requires %q desktop permission tier (current: %q)", c.Module, c.Method, reqTier, tier)))
		return
	}

	switch c.Module {
	case "os":
		writeJSON(w, http.StatusOK, handleDesktopOS(tier, c.Method))
	case "fs":
		writeJSON(w, http.StatusOK, handleDesktopFS(id, v.FilesDir, tier, c.Method, c.Args))
	case "shell":
		writeJSON(w, http.StatusOK, handleDesktopShell(id, v.FilesDir, tier, c.Method, c.Args))
	case "window":
		writeJSON(w, http.StatusOK, handleDesktopWindow(st, c.Method, c.Args))
	case "notification":
		opts := argMap(c.Args, 0)
		title, _ := opts["title"].(string)
		msg, _ := opts["body"].(string)
		if !desktopNotifyPace.take(time.Now()) {
			writeJSON(w, http.StatusOK, desktopErr("EBUSY", "too many notifications: show the next one later"))
			return
		}
		st.mu.Lock()
		ctrl := st.ctrl
		st.mu.Unlock()
		if bridge := currentDesktopBridge(); bridge != nil {
			_ = bridge.ShowNotification(title, msg)
		} else if ctrl != nil {
			ctrl.ShowNotification(title, msg)
		} else {
			_ = showOSNotification(title, msg)
		}
		writeJSON(w, http.StatusOK, desktopOK(map[string]any{"shown": true, "title": title, "body": msg}))
	case "screen":
		writeJSON(w, http.StatusOK, handleDesktopScreen(c.Method))
	case "childProcess":
		writeJSON(w, http.StatusOK, handleDesktopChildProcess(r.Context(), st, c.Method, c.Args))
	case "pty":
		writeJSON(w, http.StatusOK, handleDesktopPTY(st, c.Method, c.Args))
	case "globalShortcut":
		writeJSON(w, http.StatusOK, handleDesktopShortcuts(st, c.Method, c.Args))
	case "Menu":
		writeJSON(w, http.StatusOK, handleDesktopMenu(r.Context(), st, c.Method, c.Args))
	case "app":
		writeJSON(w, http.StatusOK, handleDesktopApp(st, c.Method, c.Args))
	case "tray":
		writeJSON(w, http.StatusOK, handleDesktopTray(st, c.Method, c.Args))
	case "dialog":
		writeJSON(w, http.StatusOK, handleDesktopDialog(r.Context(), c.Method, c.Args))
	case "clipboard":
		writeJSON(w, http.StatusOK, handleDesktopClipboard(r.Context(), c.Method, c.Args))
	case "install":
		writeJSON(w, http.StatusOK, handleDesktopInstall(st, a, cfg, c.Method))
	default:
		writeJSON(w, http.StatusBadRequest, desktopErr("EINVAL", fmt.Sprintf("unknown desktop module %q", c.Module)))
	}
}

func (s *Server) artifactDesktopEvents(w http.ResponseWriter, r *http.Request) {
	if !desktopViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", desktopWhere)
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact")
		return
	}
	if !artifact.ShellTokenOK(id, r.URL.Query().Get("t")) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "shell token required")
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "not_found", "artifact gone")
		return
	}
	v := a.Version(n)
	if v == nil || !v.Capabilities.Has("desktop") {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "desktop not declared")
		return
	}
	cfg, _ := artifact.ParseDesktopConfig(v.Capabilities["desktop"])
	flusher, ok := w.(http.Flusher)
	if !ok {
		artifactAPIError(w, http.StatusInternalServerError, "unavailable", "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(": ok\n\n"))
	flusher.Flush()

	st := desktopStateOf(id, cfg)
	ch, stop := st.subscribe()
	defer stop()
	beat := time.NewTicker(artifactBeat)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-beat.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			flusher.Flush()
		}
	}
}

func handleDesktopOS(tier artifact.DesktopTier, method string) map[string]any {
	plat := runtime.GOOS
	if plat == "windows" {
		plat = "win32"
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	switch method {
	case "platform":
		return desktopOK(plat)
	case "arch":
		return desktopOK(arch)
	case "info":
		// who the viewer is, by their account's and computer's names, is
		// told once they let the page past its own folder
		var host, home, tmp, uname string
		if artifact.DesktopTierAllows(tier, artifact.DesktopTierApp) {
			host, _ = os.Hostname()
			home, _ = os.UserHomeDir()
			tmp = os.TempDir()
			if u, err := osuser.Current(); err == nil {
				uname = u.Username
			}
		}
		return desktopOK(map[string]any{
			"platform": plat,
			"arch":     arch,
			"release":  runtime.Version(),
			"hostname": host,
			"homedir":  home,
			"tmpdir":   tmp,
			"username": uname,
			"cpus":     runtime.NumCPU(),
			"totalmem": int64(0),
			"uptime":   int64(time.Since(desktopBootAt).Seconds()),
		})
	default:
		return desktopErr("EINVAL", "unknown os method "+method)
	}
}

var desktopBootAt = time.Now()

// What a page keeps of its window: a few plain options, and bounds a
// screen can have.
const (
	desktopOptionsMost = 64
	desktopOptionText  = 512
)

// the least a window is, whatever the page asks: its shell's bar and a whole
// question fit in it
const (
	desktopWidthLeast  = 360
	desktopHeightLeast = 280
)

// desktopOptions is the options of opts a window takes.
func desktopOptions(opts map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range opts {
		if len(k) > 64 || len(out) >= desktopOptionsMost {
			continue
		}
		switch t := v.(type) {
		case bool:
			out[k] = v
		case float64:
			switch k {
			case "width", "minWidth":
				t = max(t, desktopWidthLeast)
			case "height", "minHeight":
				t = max(t, desktopHeightLeast)
			case "maxWidth", "maxHeight": // 0 or less is no most at all
				if t > 0 && k == "maxWidth" {
					t = max(t, desktopWidthLeast)
				} else if t > 0 {
					t = max(t, desktopHeightLeast)
				}
			}
			out[k] = t
		case string:
			if len(t) <= desktopOptionText {
				out[k] = v
			}
		}
	}
	return out
}

// desktopBounds is b's x, y, width and height, held to what a window can
// have.
func desktopBounds(b map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"x", "y", "width", "height"} {
		v, ok := b[k].(float64)
		if !ok {
			continue
		}
		lo, hi := -32768.0, 32768.0
		if k == "width" || k == "height" {
			lo, hi = desktopWidthLeast, 10000
			if k == "height" {
				lo = desktopHeightLeast
			}
		}
		out[k] = min(max(v, lo), hi)
	}
	return out
}

// held has the page's window and commands be what tier allows, once the
// viewer has set it.
func (st *desktopState) held(tier artifact.DesktopTier) {
	if !artifact.DesktopTierAllows(tier, artifact.DesktopTierFull) {
		st.kill("")
	}
	if artifact.DesktopTierAllows(tier, artifact.DesktopTierApp) {
		return
	}
	st.dropShortcuts()
	st.dropTray()
	st.mu.Lock()
	ctrl := st.ctrl
	st.mu.Unlock()
	if ctrl != nil {
		ctrl.SetIgnoreMouseEvents(false)
		ctrl.SetVisibleOnAllWorkspaces(false)
	}
}

// handleDesktopWindow answers with copies: the state's own maps are written
// by the next call while an answer is still being sent. The native window is
// asked outside the lock, since it waits for the app's main thread.
func handleDesktopWindow(st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	ctrl := st.ctrl
	st.mu.Unlock()
	switch method {
	case "setBounds", "place", "show", "hide", "print":
		if desktopAsked() {
			return desktopErr("EBUSY", desktopAsking)
		}
	}
	switch method {
	case "setOptions", "getOptions":
		var opts map[string]any
		if method == "setOptions" {
			opts = desktopOptions(argMap(args, 0))
		}
		if ctrl != nil {
			if len(opts) > 0 {
				return desktopOK(maps.Clone(ctrl.SetOptions(opts)))
			}
			return desktopOK(maps.Clone(ctrl.GetOptions()))
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		for k, v := range opts {
			if _, had := st.options[k]; had || len(st.options) < desktopOptionsMost {
				st.options[k] = v
			}
		}
		return desktopOK(maps.Clone(st.options))
	case "setBounds", "getBounds":
		var b map[string]any
		if method == "setBounds" {
			b = desktopBounds(argMap(args, 0))
		}
		if ctrl != nil {
			if len(b) > 0 {
				return desktopOK(maps.Clone(ctrl.SetBounds(b)))
			}
			return desktopOK(maps.Clone(ctrl.GetBounds()))
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		maps.Copy(st.bounds, b)
		return desktopOK(maps.Clone(st.bounds))
	case "place":
		if ctrl != nil {
			ctrl.Place(argStr(args, 0))
		}
		return desktopOK(true)
	case "show", "hide":
		st.mu.Lock()
		st.visible = method == "show"
		st.mu.Unlock()
		if ctrl != nil && method == "show" {
			ctrl.Show()
		} else if ctrl != nil {
			ctrl.Hide()
		}
		return desktopOK(true)
	case "print":
		if ext, ok := ctrl.(DesktopWindowExtras); ok {
			if err := ext.Print(); err != nil {
				return desktopErr("EIO", err.Error())
			}
		}
		return desktopOK(true)
	case "setIgnoreMouseEvents":
		if ctrl != nil {
			ctrl.SetIgnoreMouseEvents(argBool(args, 0))
		}
		return desktopOK(true)
	case "setVisibleOnAllWorkspaces":
		if ctrl != nil {
			ctrl.SetVisibleOnAllWorkspaces(argBool(args, 0))
		}
		return desktopOK(true)
	case "setDraggableRegions":
		regs := argItems(args, 0)
		st.mu.Lock()
		st.regions = regs
		st.mu.Unlock()
		if ctrl != nil {
			ctrl.SetDraggableRegions(regs)
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown window method "+method)
	}
}

// argItems is the objects of the list at i, the first 256.
func argItems(args []any, i int) []map[string]any {
	arr, _ := argAny(args, i).([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && len(out) < 256 {
			out = append(out, m)
		}
	}
	return out
}

func handleDesktopScreen(method string) map[string]any {
	bridge := currentDesktopBridge()
	switch method {
	case "getCursorScreenPoint":
		if bridge != nil {
			if x, y, ok := bridge.CursorScreenPoint(); ok {
				return desktopOK(map[string]any{"x": x, "y": y})
			}
		}
		return desktopOK(map[string]any{"x": 0, "y": 0})
	case "getAllDisplays":
		if bridge != nil {
			if list := bridge.AllDisplays(); len(list) > 0 {
				return desktopOK(list)
			}
		}
		return desktopOK([]map[string]any{{
			"id":          1,
			"bounds":      map[string]any{"x": 0, "y": 0, "width": 1440, "height": 900},
			"workArea":    map[string]any{"x": 0, "y": 25, "width": 1440, "height": 875},
			"scaleFactor": 2,
			"primary":     true,
		}})
	default:
		return desktopErr("EINVAL", "unknown screen method "+method)
	}
}

func (st *desktopState) sink() DesktopEventSink {
	return func(handleID, event string, payload any) {
		st.emit(desktopEvent{ID: handleID, Event: event, Payload: payload})
	}
}

func handleDesktopShortcuts(st *desktopState, method string, args []any) map[string]any {
	bridge := currentDesktopBridge()
	switch method {
	case "register":
		cbID := argStr(args, 0)
		accel := strings.TrimSpace(argStr(args, 1))
		if cbID == "" || accel == "" {
			return desktopErr("EINVAL", "shortcut accelerator is required")
		}
		st.mu.Lock()
		if st.shortcuts[accel] == "" && len(st.shortcuts) >= 128 {
			st.mu.Unlock()
			return desktopErr("EAGAIN", "this page has too many shortcuts")
		}
		st.shortcuts[accel] = cbID
		st.look()
		st.mu.Unlock()
		if bridge != nil {
			if ok := bridge.RegisterShortcut(st.artID, cbID, accel, st.sink()); !ok {
				st.mu.Lock()
				if st.shortcuts[accel] == cbID {
					delete(st.shortcuts, accel)
				}
				st.mu.Unlock()
				return desktopOK(false)
			}
		}
		// the viewer may have taken the access back while the key was being
		// registered, after its shortcuts were
		if tier, err := artifact.GetDesktopTier(st.artID); err == nil && !artifact.DesktopTierAllows(tier, artifact.DesktopTierApp) {
			st.held(tier)
			return desktopErr("EPERM", "the viewer took the access back")
		}
		st.mu.Lock()
		kept := st.shortcuts[accel] != ""
		st.mu.Unlock()
		if !kept { // taken back, or the page is gone, before the key was registered
			if bridge != nil {
				bridge.UnregisterShortcut(st.artID, accel)
			}
			return desktopOK(false)
		}
		return desktopOK(true)
	case "unregister":
		accel := strings.TrimSpace(argStr(args, 0))
		st.mu.Lock()
		delete(st.shortcuts, accel)
		st.mu.Unlock()
		if bridge != nil {
			bridge.UnregisterShortcut(st.artID, accel)
		}
		return desktopOK(true)
	case "unregisterAll":
		st.dropShortcuts()
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown globalShortcut method "+method)
	}
}

func handleDesktopMenu(ctx context.Context, st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	ctrl := st.ctrl
	if method == "setApplicationMenu" {
		st.menuID = argStr(args, 0)
	}
	st.mu.Unlock()
	bridge := currentDesktopBridge()
	switch method {
	case "setApplicationMenu":
		handleID := argStr(args, 0)
		var items []map[string]any
		if argAny(args, 0) != nil {
			items = desktopMenu(argAny(args, 1))
		}
		if ext, ok := ctrl.(DesktopWindowExtras); ok {
			_ = ext.SetApplicationMenuWithSink(handleID, items, st.sink())
		} else if ctrl != nil {
			ctrl.SetApplicationMenu(items)
		}
		return desktopOK(true)
	case "popup":
		items := desktopMenu(argAny(args, 1))
		// a dialog's place: a question of the shell's closes it, for it
		// holds the app's main thread
		mctx, done, busy := openDesktopDialog(ctx)
		if busy != "" {
			return desktopErr("EBUSY", busy)
		}
		if len(items) == 0 {
			done()
			return desktopOK(true)
		}
		if !desktopMenuPace.take(time.Now()) {
			done()
			return desktopErr("EBUSY", "too many menus: open the next one later")
		}
		// said once the menu's place is free: the page may open a dialog then
		var said []func()
		say := func(id, event string, payload any) {
			said = append(said, func() { st.sink()(id, event, payload) })
		}
		if bridge != nil {
			_ = bridge.PopupMenu(mctx, st.artID, argStr(args, 0), items, say)
		} else if ctrl != nil {
			ctrl.PopupMenu(items)
		}
		done()
		for _, f := range said {
			f()
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown Menu method "+method)
	}
}

func handleDesktopApp(st *desktopState, method string, args []any) map[string]any {
	switch method {
	case "setDockBadge":
		st.setDock(&desktopDock.badge, desktopText(argStr(args, 0), desktopBadgeMax))
		return desktopOK(true)
	case "setDockIcon":
		st.setDock(&desktopDock.icon, argStr(args, 0))
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown app method "+method)
	}
}

func handleDesktopTray(st *desktopState, method string, args []any) map[string]any {
	switch method {
	case "set":
		handleID, opts := argStr(args, 0), desktopTray(argMap(args, 1))
		st.mu.Lock()
		st.tray = true
		st.look()
		ctrl := st.ctrl
		st.mu.Unlock()
		if bridge := currentDesktopBridge(); bridge != nil {
			if err := bridge.SetTray(st.artID, handleID, opts, st.sink()); err != nil {
				return desktopErr("EIO", err.Error())
			}
		} else if ctrl != nil {
			ctrl.SetTray(opts)
		}
		st.mu.Lock()
		kept := st.tray
		st.mu.Unlock()
		if !kept { // taken back while it was being shown
			st.dropTray()
		}
		return desktopOK(true)
	case "remove":
		st.dropTray()
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown tray method "+method)
	}
}

func handleDesktopInstall(st *desktopState, a *artifact.Artifact, cfg *artifact.DesktopConfig, method string) map[string]any {
	switch method {
	case "state":
		st.mu.Lock()
		installed := st.installed
		st.mu.Unlock()
		if !installed {
			if _, ok := readDesktopInstallRecord(a.ID); ok {
				st.mu.Lock()
				st.installed = true
				st.mu.Unlock()
				installed = true
			}
		}
		if installed {
			return desktopOK("installed")
		}
		return desktopOK("available")
	case "request":
		w, h := 1024, 720
		title := a.Title
		if cfg != nil {
			if cfg.Width > 0 {
				w = cfg.Width
			}
			if cfg.Height > 0 {
				h = cfg.Height
			}
			if cfg.Title != "" {
				title = cfg.Title
			}
		}
		// one window opens at a time, and nothing else waits for it: the
		// opener waits for the app's main thread
		st.opening.Lock()
		defer st.opening.Unlock()
		launchURL := ArtifactLocalURL(a.ID, 0)
		var ctrl DesktopWindowController
		if opener := desktopWindowOpener.Load(); opener != nil && *opener != nil {
			var err error
			if ctrl, err = (*opener)(a.ID, title, launchURL, w, h); err != nil {
				return desktopErr("EIO", err.Error())
			}
		}
		// Persist installation state and create user-space OS app launcher entry.
		_, _ = installDesktopOSShortcut(currentDesktopInstallOS(), a.ID, title, launchURL)
		st.mu.Lock()
		if ctrl != nil {
			st.ctrl, st.plain = ctrl, false
		}
		st.installed = true
		st.mu.Unlock()
		holdDesktopWindows() // opened under a question
		return desktopOK("installed")
	case "uninstall":
		_ = uninstallDesktopOSShortcut(a.ID)
		st.mu.Lock()
		st.installed = false
		st.mu.Unlock()
		return desktopOK("available")
	default:
		return desktopErr("EINVAL", "unknown install method "+method)
	}
}
