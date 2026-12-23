package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	osuser "os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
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
}

// DesktopWindowOpener opens a native standalone desktop window for artifact id
// at url with title and initial dimensions, returning a controller.
type DesktopWindowOpener func(id, title, url string, width, height int) (DesktopWindowController, error)

var desktopWindowOpener atomic.Pointer[DesktopWindowOpener]

// SetDesktopWindowOpener registers Magpie GUI's native Wails window opener.
func SetDesktopWindowOpener(fn DesktopWindowOpener) {
	if fn == nil {
		desktopWindowOpener.Store(nil)
		return
	}
	desktopWindowOpener.Store(&fn)
}

type desktopEvent struct {
	ID      string `json:"id"`
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type desktopProc struct {
	id     string
	stdin  io.WriteCloser
	cancel context.CancelFunc
	pid    int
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
	trayID    string
	dockBadge string
	shortcuts map[string]string // accelerator -> callback id
	procs     map[string]*desktopProc
	subs      map[chan desktopEvent]struct{}
	installed bool
}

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
	}
	if err := json.Unmarshal(body, &c); err != nil {
		writeJSON(w, http.StatusBadRequest, desktopErr("EINVAL", "invalid JSON: "+err.Error()))
		return
	}
	if !artifactViewerOK(r) {
		writeJSON(w, http.StatusForbidden, desktopErr("EPERM", "desktop capability runs on "+artifactViewerWhere()))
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
		if err := artifact.SetDesktopTier(id, next); err != nil {
			writeJSON(w, http.StatusInternalServerError, desktopErr("EIO", err.Error()))
			return
		}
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
		writeJSON(w, http.StatusOK, handleDesktopOS(c.Method))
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
		st.mu.Lock()
		ctrl := st.ctrl
		st.mu.Unlock()
		if ctrl != nil {
			ctrl.ShowNotification(title, msg)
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
		writeJSON(w, http.StatusOK, handleDesktopMenu(st, c.Method, c.Args))
	case "app":
		writeJSON(w, http.StatusOK, handleDesktopApp(st, c.Method, c.Args))
	case "tray":
		writeJSON(w, http.StatusOK, handleDesktopTray(st, c.Method, c.Args))
	case "install":
		writeJSON(w, http.StatusOK, handleDesktopInstall(st, a, cfg, c.Method))
	default:
		writeJSON(w, http.StatusBadRequest, desktopErr("EINVAL", fmt.Sprintf("unknown desktop module %q", c.Module)))
	}
}

func (s *Server) artifactDesktopEvents(w http.ResponseWriter, r *http.Request) {
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "desktop events run on "+artifactViewerWhere())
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

func handleDesktopOS(method string) map[string]any {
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
		host, _ := os.Hostname()
		home, _ := os.UserHomeDir()
		uname := ""
		if u, err := osuser.Current(); err == nil {
			uname = u.Username
		}
		return desktopOK(map[string]any{
			"platform": plat,
			"arch":     arch,
			"release":  runtime.Version(),
			"hostname": host,
			"homedir":  home,
			"tmpdir":   os.TempDir(),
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

func handleDesktopFS(id, filesDir string, tier artifact.DesktopTier, method string, args []any) map[string]any {
	resolve := func(raw string) (string, map[string]any) {
		p, _, err := artifact.ResolveDesktopPath(id, filesDir, tier, raw)
		if err != nil {
			code := "EPERM"
			if strings.HasPrefix(err.Error(), "EINVAL") {
				code = "EINVAL"
			}
			return "", desktopErr(code, err.Error())
		}
		return p, nil
	}
	switch method {
	case "readFile":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		enc := ""
		if len(args) > 1 {
			if s, ok := args[1].(string); ok {
				enc = s
			} else if m, ok := args[1].(map[string]any); ok {
				enc, _ = m["encoding"].(string)
			}
		}
		if strings.EqualFold(enc, "base64") {
			return desktopOK(base64.StdEncoding.EncodeToString(b))
		}
		return desktopOK(string(b))

	case "writeFile", "appendFile":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		data := argStr(args, 1)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return desktopErr("EIO", err.Error())
		}
		flags := os.O_CREATE | os.O_WRONLY
		if method == "appendFile" {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		f, err := os.OpenFile(p, flags, 0o600)
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		_, werr := f.WriteString(data)
		cerr := f.Close()
		if werr != nil {
			return desktopErr("EIO", werr.Error())
		}
		if cerr != nil {
			return desktopErr("EIO", cerr.Error())
		}
		return desktopOK(true)

	case "readdir":
		raw := argStr(args, 0)
		if raw == "" {
			raw = "."
		}
		p, errResp := resolve(raw)
		if errResp != nil {
			return errResp
		}
		ents, err := os.ReadDir(p)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		out := make([]string, 0, len(ents))
		for _, e := range ents {
			out = append(out, e.Name())
		}
		return desktopOK(out)

	case "stat", "lstat":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		var fi os.FileInfo
		var err error
		if method == "lstat" {
			fi, err = os.Lstat(p)
		} else {
			fi, err = os.Stat(p)
		}
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		return desktopOK(map[string]any{
			"size":        fi.Size(),
			"isFile":      fi.Mode().IsRegular(),
			"isDirectory": fi.IsDir(),
			"mtimeMs":     fi.ModTime().UnixMilli(),
		})

	case "exists":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		_, err := os.Stat(p)
		return desktopOK(err == nil)

	case "mkdir":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		opts := argMap(args, 1)
		var err error
		if opts != nil && opts["recursive"] == true {
			err = os.MkdirAll(p, 0o700)
		} else {
			err = os.Mkdir(p, 0o700)
		}
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	case "rm", "rmdir":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		opts := argMap(args, 1)
		var err error
		if method == "rm" && opts != nil && opts["recursive"] == true {
			err = os.RemoveAll(p)
		} else {
			err = os.Remove(p)
		}
		if err != nil && !(opts != nil && opts["force"] == true && errors.Is(err, os.ErrNotExist)) {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	case "rename", "copyFile":
		src, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		dst, errResp := resolve(argStr(args, 1))
		if errResp != nil {
			return errResp
		}
		if method == "rename" {
			if err := os.Rename(src, dst); err != nil {
				return desktopErr("EIO", err.Error())
			}
			return desktopOK(true)
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	case "realpath":
		p, errResp := resolve(argStr(args, 0))
		if errResp != nil {
			return errResp
		}
		res, err := filepath.EvalSymlinks(p)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		return desktopOK(res)

	default:
		return desktopErr("EINVAL", "unknown fs method "+method)
	}
}

func handleDesktopShell(id, filesDir string, tier artifact.DesktopTier, method string, args []any) map[string]any {
	raw := argStr(args, 0)
	p, _, err := artifact.ResolveDesktopPath(id, filesDir, tier, raw)
	if err != nil {
		return desktopErr("EPERM", err.Error())
	}
	switch method {
	case "openPath":
		if err := proc.OpenBrowser(p); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK("")
	case "showItemInFolder":
		dir := p
		if fi, serr := os.Stat(p); serr == nil && !fi.IsDir() {
			dir = filepath.Dir(p)
		}
		_ = proc.OpenBrowser(dir)
		return desktopOK(true)
	case "trashItem":
		if err := os.RemoveAll(p); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown shell method "+method)
	}
}

func handleDesktopWindow(st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch method {
	case "setOptions":
		if opts := argMap(args, 0); opts != nil {
			for k, v := range opts {
				st.options[k] = v
			}
			if st.ctrl != nil {
				st.options = st.ctrl.SetOptions(opts)
			}
		}
		return desktopOK(st.options)
	case "getOptions":
		if st.ctrl != nil {
			return desktopOK(st.ctrl.GetOptions())
		}
		return desktopOK(st.options)
	case "getBounds":
		if st.ctrl != nil {
			return desktopOK(st.ctrl.GetBounds())
		}
		return desktopOK(st.bounds)
	case "setBounds":
		if b := argMap(args, 0); b != nil {
			for k, v := range b {
				st.bounds[k] = v
			}
			if st.ctrl != nil {
				st.bounds = st.ctrl.SetBounds(b)
			}
		}
		return desktopOK(st.bounds)
	case "place":
		pos := argStr(args, 0)
		if st.ctrl != nil {
			st.ctrl.Place(pos)
		}
		return desktopOK(true)
	case "show":
		st.visible = true
		if st.ctrl != nil {
			st.ctrl.Show()
		}
		return desktopOK(true)
	case "hide":
		st.visible = false
		if st.ctrl != nil {
			st.ctrl.Hide()
		}
		return desktopOK(true)
	case "print":
		return desktopOK(true)
	case "setIgnoreMouseEvents":
		ig := argBool(args, 0)
		if st.ctrl != nil {
			st.ctrl.SetIgnoreMouseEvents(ig)
		}
		return desktopOK(true)
	case "setVisibleOnAllWorkspaces":
		vis := argBool(args, 0)
		if st.ctrl != nil {
			st.ctrl.SetVisibleOnAllWorkspaces(vis)
		}
		return desktopOK(true)
	case "setDraggableRegions":
		var regs []map[string]any
		if len(args) > 0 {
			if arr, ok := args[0].([]any); ok {
				for _, item := range arr {
					if m, ok := item.(map[string]any); ok {
						regs = append(regs, m)
					}
				}
			}
		}
		st.regions = regs
		if st.ctrl != nil {
			st.ctrl.SetDraggableRegions(regs)
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown window method "+method)
	}
}

func handleDesktopScreen(method string) map[string]any {
	switch method {
	case "getCursorScreenPoint":
		return desktopOK(map[string]any{"x": 0, "y": 0})
	case "getAllDisplays":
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

func handleDesktopChildProcess(ctx context.Context, st *desktopState, method string, args []any) map[string]any {
	switch method {
	case "exec":
		cmdStr := strings.TrimSpace(argStr(args, 0))
		if cmdStr == "" {
			return desktopErr("EINVAL", "command is required")
		}
		opts := argMap(args, 1)
		timeout := 30 * time.Second
		if opts != nil {
			if ms, ok := opts["timeout"].(float64); ok && ms > 0 && ms <= 120000 {
				timeout = time.Duration(ms) * time.Millisecond
			}
		}
		cctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmdBin, cmdArg1 := "/bin/sh", "-c"
		if runtime.GOOS == "windows" {
			cmdBin, cmdArg1 = "cmd.exe", "/C"
		}
		cmd := proc.CommandContext(cctx, cmdBin, cmdArg1, cmdStr)
		if opts != nil {
			if cwd, _ := opts["cwd"].(string); cwd != "" {
				cmd.Dir = cwd
			}
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			code = 1
			if cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			}
		}
		return desktopOK(map[string]any{"stdout": stdout.String(), "stderr": stderr.String(), "code": code})

	case "spawn":
		cbID := argStr(args, 0)
		bin := argStr(args, 1)
		if cbID == "" || bin == "" {
			return desktopErr("EINVAL", "spawn requires id and command")
		}
		var cmdArgs []string
		if len(args) > 2 {
			if arr, ok := args[2].([]any); ok {
				for _, a := range arr {
					if s, ok := a.(string); ok {
						cmdArgs = append(cmdArgs, s)
					}
				}
			}
		}
		opts := argMap(args, 3)
		pctx, cancel := context.WithCancel(context.Background())
		cmd := proc.CommandContext(pctx, bin, cmdArgs...)
		if opts != nil {
			if cwd, _ := opts["cwd"].(string); cwd != "" {
				cmd.Dir = cwd
			}
		}
		stdin, err := cmd.StdinPipe()
		if err != nil {
			cancel()
			return desktopErr("EIO", err.Error())
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			cancel()
			return desktopErr("EIO", err.Error())
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			cancel()
			return desktopErr("EIO", err.Error())
		}
		if err := cmd.Start(); err != nil {
			cancel()
			return desktopErr("ENOENT", err.Error())
		}
		dp := &desktopProc{id: cbID, stdin: stdin, cancel: cancel, pid: cmd.Process.Pid}
		st.mu.Lock()
		st.procs[cbID] = dp
		st.mu.Unlock()
		go streamDesktopPipe(st, cbID, "stdout", stdout)
		go streamDesktopPipe(st, cbID, "stderr", stderr)
		go func() {
			werr := cmd.Wait()
			code := 0
			if werr != nil {
				code = 1
				if cmd.ProcessState != nil {
					code = cmd.ProcessState.ExitCode()
				}
			}
			st.mu.Lock()
			delete(st.procs, cbID)
			st.mu.Unlock()
			st.emit(desktopEvent{ID: cbID, Event: "exit", Payload: map[string]any{"code": code, "signal": nil}})
		}()
		return desktopOK(map[string]any{"pid": dp.pid})

	case "write":
		cbID := argStr(args, 0)
		data := argStr(args, 1)
		st.mu.Lock()
		dp := st.procs[cbID]
		st.mu.Unlock()
		if dp == nil || dp.stdin == nil {
			return desktopErr("ESRCH", "process not running")
		}
		_, err := io.WriteString(dp.stdin, data)
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	case "end":
		cbID := argStr(args, 0)
		st.mu.Lock()
		dp := st.procs[cbID]
		st.mu.Unlock()
		if dp != nil && dp.stdin != nil {
			_ = dp.stdin.Close()
		}
		return desktopOK(true)

	case "kill":
		cbID := argStr(args, 0)
		st.mu.Lock()
		dp := st.procs[cbID]
		delete(st.procs, cbID)
		st.mu.Unlock()
		if dp != nil {
			dp.cancel()
		}
		return desktopOK(true)

	default:
		return desktopErr("EINVAL", "unknown childProcess method "+method)
	}
}

func handleDesktopPTY(st *desktopState, method string, args []any) map[string]any {
	switch method {
	case "spawn":
		cbID := argStr(args, 0)
		bin := argStr(args, 1)
		if bin == "" {
			if runtime.GOOS == "windows" {
				bin = "cmd.exe"
			} else {
				bin = "/bin/sh"
			}
		}
		var cmdArgs []string
		if len(args) > 2 {
			if arr, ok := args[2].([]any); ok {
				for _, a := range arr {
					if s, ok := a.(string); ok {
						cmdArgs = append(cmdArgs, s)
					}
				}
			}
		}
		opts := argMap(args, 3)
		pctx, cancel := context.WithCancel(context.Background())
		cmd := proc.CommandContext(pctx, bin, cmdArgs...)
		if opts != nil {
			if cwd, _ := opts["cwd"].(string); cwd != "" {
				cmd.Dir = cwd
			}
		}
		stdin, err := cmd.StdinPipe()
		if err != nil {
			cancel()
			return desktopErr("EIO", err.Error())
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			cancel()
			return desktopErr("EIO", err.Error())
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			cancel()
			return desktopErr("EIO", err.Error())
		}
		if err := cmd.Start(); err != nil {
			cancel()
			return desktopErr("ENOENT", err.Error())
		}
		dp := &desktopProc{id: cbID, stdin: stdin, cancel: cancel, pid: cmd.Process.Pid}
		st.mu.Lock()
		st.procs[cbID] = dp
		st.mu.Unlock()
		go streamDesktopPipe(st, cbID, "data", stdout)
		go streamDesktopPipe(st, cbID, "data", stderr)
		go func() {
			werr := cmd.Wait()
			code := 0
			if werr != nil {
				code = 1
				if cmd.ProcessState != nil {
					code = cmd.ProcessState.ExitCode()
				}
			}
			st.mu.Lock()
			delete(st.procs, cbID)
			st.mu.Unlock()
			st.emit(desktopEvent{ID: cbID, Event: "exit", Payload: map[string]any{"exitCode": code}})
		}()
		return desktopOK(map[string]any{"pid": dp.pid})
	case "write":
		return handleDesktopChildProcess(context.Background(), st, "write", args)
	case "resize":
		return desktopOK(true)
	case "kill":
		return handleDesktopChildProcess(context.Background(), st, "kill", args)
	default:
		return desktopErr("EINVAL", "unknown pty method "+method)
	}
}

func streamDesktopPipe(st *desktopState, cbID, evName string, r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			st.emit(desktopEvent{ID: cbID, Event: evName, Payload: string(buf[:n])})
		}
		if err != nil {
			return
		}
	}
}

func handleDesktopShortcuts(st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch method {
	case "register":
		cbID := argStr(args, 0)
		accel := strings.TrimSpace(argStr(args, 1))
		if cbID == "" || accel == "" {
			return desktopErr("EINVAL", "shortcut accelerator is required")
		}
		st.shortcuts[accel] = cbID
		return desktopOK(true)
	case "unregister":
		delete(st.shortcuts, strings.TrimSpace(argStr(args, 0)))
		return desktopOK(true)
	case "unregisterAll":
		clear(st.shortcuts)
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown globalShortcut method "+method)
	}
}

func handleDesktopMenu(st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch method {
	case "setApplicationMenu":
		if len(args) == 0 || args[0] == nil {
			st.menuID = ""
			if st.ctrl != nil {
				st.ctrl.SetApplicationMenu(nil)
			}
			return desktopOK(true)
		}
		st.menuID = argStr(args, 0)
		var items []map[string]any
		if len(args) > 1 {
			if arr, ok := args[1].([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						items = append(items, m)
					}
				}
			}
		}
		if st.ctrl != nil {
			st.ctrl.SetApplicationMenu(items)
		}
		return desktopOK(true)
	case "popup":
		var items []map[string]any
		if len(args) > 1 {
			if arr, ok := args[1].([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						items = append(items, m)
					}
				}
			}
		}
		if st.ctrl != nil {
			st.ctrl.PopupMenu(items)
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown Menu method "+method)
	}
}

func handleDesktopApp(st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch method {
	case "setDockBadge":
		badge := argStr(args, 0)
		st.dockBadge = badge
		if st.ctrl != nil {
			st.ctrl.SetDockBadge(badge)
		}
		return desktopOK(true)
	case "setDockIcon":
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown app method "+method)
	}
}

func handleDesktopTray(st *desktopState, method string, args []any) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch method {
	case "set":
		st.trayID = argStr(args, 0)
		opts := argMap(args, 1)
		if st.ctrl != nil {
			st.ctrl.SetTray(opts)
		}
		return desktopOK(true)
	case "remove":
		st.trayID = ""
		if st.ctrl != nil {
			st.ctrl.RemoveTray()
		}
		return desktopOK(true)
	default:
		return desktopErr("EINVAL", "unknown tray method "+method)
	}
}

func handleDesktopInstall(st *desktopState, a *artifact.Artifact, cfg *artifact.DesktopConfig, method string) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	opener := desktopWindowOpener.Load()
	switch method {
	case "state":
		if st.installed {
			return desktopOK("installed")
		}
		if opener != nil {
			return desktopOK("available")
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
		if opener != nil && *opener != nil {
			ctrl, err := (*opener)(a.ID, title, ArtifactLocalURL(a.ID, 0), w, h)
			if err != nil {
				return desktopErr("EIO", err.Error())
			}
			st.ctrl = ctrl
		}
		st.installed = true
		return desktopOK("installed")
	default:
		return desktopErr("EINVAL", "unknown install method "+method)
	}
}
