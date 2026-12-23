package gateway

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

func TestDesktopPTYIsRealTerminalAndResizes(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("real Unix PTY test runs on darwin and linux")
	}
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierFull)

	st := desktopStateOf(id, nil)
	ch, stop := st.subscribe()
	defer stop()

	code, val := call("pty", "spawn", "pty1", "/bin/sh", []any{}, map[string]any{"cols": 100, "rows": 33})
	if code != "" {
		t.Fatalf("pty.spawn failed: %s", code)
	}
	m, _ := val.(map[string]any)
	if native, _ := m["nativePty"].(bool); !native {
		t.Fatalf("expected nativePty=true on %s, got %#v", runtime.GOOS, val)
	}

	var bufMu sync.Mutex
	var outBuf strings.Builder
	exitCh := make(chan int, 1)
	doneRead := make(chan struct{})
	go func() {
		defer close(doneRead)
		for ev := range ch {
			if ev.ID != "pty1" {
				continue
			}
			switch ev.Event {
			case "data":
				if s, ok := ev.Payload.(string); ok {
					bufMu.Lock()
					outBuf.WriteString(s)
					bufMu.Unlock()
				}
			case "exit":
				if em, ok := ev.Payload.(map[string]any); ok {
					if ec, ok := em["exitCode"].(int); ok {
						select {
						case exitCh <- ec:
						default:
						}
					}
				}
				return
			}
		}
	}()

	waitFor := func(substr string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			bufMu.Lock()
			cur := outBuf.String()
			bufMu.Unlock()
			if strings.Contains(cur, substr) {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		bufMu.Lock()
		cur := outBuf.String()
		bufMu.Unlock()
		t.Fatalf("timed out waiting for %q in PTY output:\n%s", substr, cur)
	}

	if code, _ := call("pty", "write", "pty1", "if [ -t 0 ]; then echo REAL_TTY_YES; fi; stty size\n"); code != "" {
		t.Fatalf("pty.write 1 failed: %s", code)
	}
	waitFor("REAL_TTY_YES")
	waitFor("33 100")

	if code, _ := call("pty", "resize", "pty1", 132, 42); code != "" {
		t.Fatalf("pty.resize failed: %s", code)
	}
	if code, _ := call("pty", "write", "pty1", "stty size; exit 0\n"); code != "" {
		t.Fatalf("pty.write 2 failed: %s", code)
	}
	waitFor("42 132")

	select {
	case ec := <-exitCh:
		if ec != 0 {
			t.Fatalf("expected exitCode 0, got %d", ec)
		}
	case <-time.After(5 * time.Second):
		_, _ = call("pty", "kill", "pty1")
		t.Fatal("timed out waiting for PTY exit event")
	}
	stop()
	select {
	case <-doneRead:
	case <-time.After(2 * time.Second):
	}
}

type fakeDesktopBridge struct {
	mu         sync.Mutex
	displays   []map[string]any
	cursorX    int
	cursorY    int
	notifTitle string
	notifBody  string
	shortcuts  map[string]struct {
		handleID string
		emit     DesktopEventSink
	}
	dockBadge   string
	dockIcon    string
	trayHandle  string
	trayOpts    map[string]any
	trayEmit    DesktopEventSink
	trayRemoved bool
	popupHandle string
	popupItems  []map[string]any
	popping     func(ctx context.Context) // while a popup menu is open
	registering func()                    // as a shortcut is being registered
	showing     func()                    // as a tray icon is being shown
}

func (f *fakeDesktopBridge) AllDisplays() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.displays
}
func (f *fakeDesktopBridge) CursorScreenPoint() (int, int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cursorX, f.cursorY, true
}
func (f *fakeDesktopBridge) ShowNotification(title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifTitle, f.notifBody = title, body
	return nil
}
func (f *fakeDesktopBridge) RegisterShortcut(artID, handleID, accelerator string, emit DesktopEventSink) bool {
	if f.registering != nil {
		f.registering()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shortcuts == nil {
		f.shortcuts = map[string]struct {
			handleID string
			emit     DesktopEventSink
		}{}
	}
	f.shortcuts[artID+":"+accelerator] = struct {
		handleID string
		emit     DesktopEventSink
	}{handleID, emit}
	return true
}
func (f *fakeDesktopBridge) UnregisterShortcut(artID, accelerator string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.shortcuts, artID+":"+accelerator)
}
func (f *fakeDesktopBridge) UnregisterAllShortcuts(artID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.shortcuts {
		if strings.HasPrefix(k, artID+":") {
			delete(f.shortcuts, k)
		}
	}
}
func (f *fakeDesktopBridge) SetDockBadge(badge string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dockBadge = badge
	return nil
}
func (f *fakeDesktopBridge) SetDockIcon(icon string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dockIcon = icon
	return nil
}
func (f *fakeDesktopBridge) SetTray(_ string, handleID string, opts map[string]any, emit DesktopEventSink) error {
	if f.showing != nil {
		f.showing()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trayHandle, f.trayOpts, f.trayEmit, f.trayRemoved = handleID, opts, emit, false
	return nil
}
func (f *fakeDesktopBridge) RemoveTray(_ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trayRemoved = true
}
func (f *fakeDesktopBridge) PopupMenu(ctx context.Context, _, handleID string, items []map[string]any, emit DesktopEventSink) error {
	f.mu.Lock()
	f.popupHandle, f.popupItems = handleID, items
	open := f.popping
	f.mu.Unlock()
	if open != nil {
		open(ctx)
	}
	emit(handleID, "click", map[string]any{"item": "c2"})
	return nil
}

type fakeExtrasWindow struct {
	stubDesktopWindow
	printed    bool
	menuHandle string
	menuItems  []map[string]any
	menuEmit   DesktopEventSink
}

func (w *fakeExtrasWindow) Print() error {
	w.printed = true
	return nil
}
func (w *fakeExtrasWindow) SetApplicationMenuWithSink(handleID string, items []map[string]any, emit DesktopEventSink) error {
	w.menuHandle, w.menuItems, w.menuEmit = handleID, items, emit
	return nil
}

func TestDesktopHostBridgeDelegationAndCallbacks(t *testing.T) {
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierApp)

	bridge := &fakeDesktopBridge{
		displays: []map[string]any{
			{"id": "disp-1", "bounds": map[string]any{"x": 0, "y": 0, "width": 2560, "height": 1440}, "primary": true},
			{"id": "disp-2", "bounds": map[string]any{"x": 2560, "y": 0, "width": 1920, "height": 1080}, "primary": false},
		},
		cursorX: 640,
		cursorY: 420,
	}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })

	win := &fakeExtrasWindow{}
	SetDesktopWindowOpener(func(artID, title, url string, w, h int) (DesktopWindowController, error) {
		return win, nil
	})
	t.Cleanup(func() { SetDesktopWindowOpener(nil) })

	// Open standalone window
	if code, _ := call("install", "request"); code != "" {
		t.Fatalf("install.request failed: %s", code)
	}

	// Screen displays + cursor
	code, dispVal := call("screen", "getAllDisplays")
	if code != "" {
		t.Fatalf("getAllDisplays failed: %s", code)
	}
	dispList, _ := dispVal.([]any)
	if len(dispList) != 2 {
		t.Fatalf("expected 2 real displays from bridge, got %#v", dispVal)
	}
	code, ptVal := call("screen", "getCursorScreenPoint")
	if code != "" {
		t.Fatalf("getCursorScreenPoint failed: %s", code)
	}
	ptMap, _ := ptVal.(map[string]any)
	if ptMap["x"] != float64(640) || ptMap["y"] != float64(420) {
		t.Fatalf("expected cursor (640,420), got %#v", ptVal)
	}

	// Window print
	if code, _ := call("window", "print"); code != "" || !win.printed {
		t.Fatalf("window.print failed: code=%s printed=%v", code, win.printed)
	}

	// Notification via bridge
	if code, _ := call("notification", "show", map[string]any{"title": "Build", "body": "Ready"}); code != "" {
		t.Fatalf("notification.show failed: %s", code)
	}
	if bridge.notifTitle != "Build" || bridge.notifBody != "Ready" {
		t.Fatalf("unexpected notif: %q / %q", bridge.notifTitle, bridge.notifBody)
	}

	// Dock badge & icon
	if code, _ := call("app", "setDockBadge", "3"); code != "" || bridge.dockBadge != "3" {
		t.Fatalf("setDockBadge failed: code=%s badge=%q", code, bridge.dockBadge)
	}
	if code, _ := call("app", "setDockIcon", "data:image/png;base64,iVBORw0KGgo="); code != "" || bridge.dockIcon == "" {
		t.Fatalf("setDockIcon failed: code=%s", code)
	}

	// Subscribe to SSE desktop events and verify shortcut, tray, and menu callbacks fire!
	st := desktopStateOf(id, nil)
	evCh, stop := st.subscribe()
	defer stop()

	if code, _ := call("globalShortcut", "register", "gs-1", "CommandOrControl+Shift+K"); code != "" {
		t.Fatalf("shortcut register failed: %s", code)
	}
	bridge.mu.Lock()
	hk := bridge.shortcuts[id+":CommandOrControl+Shift+K"]
	bridge.mu.Unlock()
	if hk.emit == nil {
		t.Fatal("expected bridge to receive shortcut emitter")
	}
	hk.emit(hk.handleID, "pressed", map[string]any{})
	select {
	case ev := <-evCh:
		if ev.ID != "gs-1" || ev.Event != "pressed" {
			t.Fatalf("unexpected shortcut event: %#v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for shortcut SSE event")
	}

	// Menu.setApplicationMenu + Menu.popup callbacks
	if code, _ := call("Menu", "setApplicationMenu", "menu-1", []any{map[string]any{"label": "Save", "click": "c1"}}); code != "" {
		t.Fatalf("setApplicationMenu failed: %s", code)
	}
	if win.menuEmit == nil || len(win.menuItems) != 1 {
		t.Fatalf("expected window menu sink, got items=%d", len(win.menuItems))
	}
	win.menuEmit(win.menuHandle, "click", map[string]any{"item": "c1"})
	select {
	case ev := <-evCh:
		if ev.ID != "menu-1" || ev.Event != "click" {
			t.Fatalf("unexpected app menu event: %#v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for menu SSE event")
	}

	if code, _ := call("Menu", "popup", "pop-1", []any{map[string]any{"label": "Copy", "click": "c2"}}); code != "" {
		t.Fatalf("Menu.popup failed: %s", code)
	}
	if bridge.popupHandle != "pop-1" {
		t.Fatal("expected bridge popup menu call")
	}
	select {
	case ev := <-evCh:
		if ev.ID != "pop-1" || ev.Event != "click" {
			t.Fatalf("unexpected popup menu event: %#v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for popup menu SSE event")
	}

	// Tray set & click
	if code, _ := call("tray", "set", "tray-1", map[string]any{"title": "M", "tooltip": "Magpie"}); code != "" {
		t.Fatalf("tray.set failed: %s", code)
	}
	if bridge.trayEmit == nil || bridge.trayHandle != "tray-1" {
		t.Fatal("expected bridge tray emitter")
	}
	bridge.trayEmit("tray-1", "pressed", map[string]any{})
	select {
	case ev := <-evCh:
		if ev.ID != "tray-1" || ev.Event != "pressed" {
			t.Fatalf("unexpected tray event: %#v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tray SSE event")
	}

	// Tier downgrade back to default must unregister all shortcuts and remove tray!
	tok, _ := artifact.ShellToken(id)
	rrDown := postLocalJSON(t, New().Handler(), "/a/"+id+"/_api/desktop", map[string]any{"t": tok, "tier": "default"})
	if rrDown.Code != http.StatusOK {
		t.Fatalf("tier downgrade failed: %d %s", rrDown.Code, rrDown.Body)
	}
	bridge.mu.Lock()
	remShortcuts := len(bridge.shortcuts)
	trayRemoved := bridge.trayRemoved
	bridge.mu.Unlock()
	if remShortcuts != 0 || !trayRemoved {
		t.Fatalf("expected tier downgrade to clear shortcuts (%d) and remove tray (%v)", remShortcuts, trayRemoved)
	}
}

// The viewer takes the access back while the system is being given the key:
// their click has nothing to unregister yet, and the key stays taken.
func TestDesktopShortcutEndsWithTheAccess(t *testing.T) {
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierApp)
	bridge := &fakeDesktopBridge{registering: func() {
		setTier(t, id, artifact.DesktopTierDefault)
		desktopStateOf(id, nil).held(artifact.DesktopTierDefault)
	}}
	SetDesktopHostBridge(bridge)
	t.Cleanup(func() { SetDesktopHostBridge(nil) })

	if code, _ := call("globalShortcut", "register", "gs", "Cmd+V"); code != "EPERM" {
		t.Errorf("a shortcut registered past the access: %q", code)
	}
	if n := len(bridge.shortcuts); n != 0 {
		t.Errorf("%d shortcuts are still the page's", n)
	}
}

func TestDesktopOSNotificationCommandFallback(t *testing.T) {
	orig := runDesktopNotifyCommand
	var got *exec.Cmd
	runDesktopNotifyCommand = func(cmd *exec.Cmd) error {
		got = cmd
		return nil
	}
	t.Cleanup(func() { runDesktopNotifyCommand = orig })

	if err := ShowDesktopOSNotification("Alert; rm -rf /", "Body $(whoami)"); err != nil {
		if runtime.GOOS == "linux" {
			t.Skipf("notify-send not installed on linux: %v", err)
		}
		t.Fatalf("ShowDesktopOSNotification failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected OS notification command to run")
	}
}

// A page needs no permission to show a notification, so what it writes is
// never code. PowerShell joins every argument after -Command into the script
// it runs: a title given as one was run (`; calc`).
func TestDesktopNotificationIsNeverCode(t *testing.T) {
	const title, body = "x; Start-Process calc", `"; Start-Process notepad; <a href="file:///etc">`
	cmd, err := desktopNotifyCommand(t.Context(), "windows", title, body)
	if err != nil {
		t.Fatal(err)
	}
	if n := slices.Index(cmd.Args, "-Command"); n < 0 || n != len(cmd.Args)-2 {
		t.Errorf("the script isn't the last argument: %q", cmd.Args)
	}
	if all := strings.Join(cmd.Args, " "); strings.Contains(all, "calc") || strings.Contains(all, "notepad") {
		t.Errorf("the page's words are in PowerShell's script: %q", cmd.Args)
	}
	for _, want := range []string{notifyTitleEnv + "=" + title, notifyBodyEnv + "=" + body} {
		if !slices.Contains(cmd.Env, want) {
			t.Errorf("no %q in the command's environment", want)
		}
	}

	cmd, err = desktopNotifyCommand(t.Context(), "darwin", title, body)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"--", title, body}; !slices.Equal(cmd.Args[3:], want) || strings.Contains(cmd.Args[2], "calc") {
		t.Errorf("osascript is given %q", cmd.Args)
	}

	if got := notifyText("  a\x00b\u4f60 ", 4); got != "ab" {
		t.Errorf("a cut notification says %q", got)
	}
}

// The real PowerShell shows a balloon whose words would have run as code.
func TestDesktopNotificationRunsNothingOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell's own reading of its arguments")
	}
	dir := t.TempDir()
	made := filepath.Join(dir, "made")
	cmd, err := desktopNotifyCommand(t.Context(), "windows", "x; New-Item -ItemType File -Path '"+made+"'", "$(New-Item -ItemType File -Path '"+made+"')")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	t.Logf("powershell: %v %s", err, out)
	if _, err := os.Stat(made); err == nil {
		t.Fatal("PowerShell ran the notification's words")
	}
}
