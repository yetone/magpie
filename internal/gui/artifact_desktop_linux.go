//go:build linux && !nogui

package gui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
)

func linuxActiveWindowID(ctx context.Context) string {
	if bin, err := proc.LookPath("xdotool"); err == nil {
		if out, err := proc.CommandContext(ctx, bin, "getactivewindow").Output(); err == nil {
			if id := strings.TrimSpace(string(out)); id != "" {
				return id
			}
		}
	}
	return ""
}

func setArtifactWindowAllWorkspaces(_ unsafe.Pointer, on bool) {
	bin, err := proc.LookPath("wmctrl")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	act := "remove,sticky"
	if on {
		act = "add,sticky"
	}
	_ = proc.CommandContext(ctx, bin, "-r", ":ACTIVE:", "-b", act).Run()
}

func setArtifactWindowTransparent(win unsafe.Pointer, on bool) {
	if on {
		setArtifactWindowOpacity(win, 0.96)
	} else {
		setArtifactWindowOpacity(win, 1.0)
	}
}

func setArtifactWindowOpacity(_ unsafe.Pointer, opacity float64) {
	bin, err := proc.LookPath("xprop")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	wid := linuxActiveWindowID(ctx)
	if wid == "" {
		return
	}
	card := x11OpacityCardinal(opacity)
	_ = proc.CommandContext(ctx, bin, "-id", wid, "-f", "_NET_WM_WINDOW_OPACITY", "32c", "-set", "_NET_WM_WINDOW_OPACITY", strconv.FormatUint(uint64(card), 10)).Run()
}

func setArtifactWindowDragRegions(unsafe.Pointer, []map[string]any) {}
func clearArtifactWindowDragRegions(unsafe.Pointer)                 {}

func artifactWindowToBack(_ unsafe.Pointer) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if bin, err := proc.LookPath("wmctrl"); err == nil {
		_ = proc.CommandContext(ctx, bin, "-r", ":ACTIVE:", "-b", "add,below").Run()
		return
	}
	if bin, err := proc.LookPath("xdotool"); err == nil {
		if wid := linuxActiveWindowID(ctx); wid != "" {
			_ = proc.CommandContext(ctx, bin, "windowlower", wid).Run()
		}
	}
}

func nativeSetDockIcon([]byte) error { return nil }

// XDG Desktop Portal GlobalShortcuts bridge over Session D-Bus.
var (
	linuxShortcutMu    sync.Mutex
	linuxShortcuts     = map[string]map[string]linuxShortcutEntry{} // artID -> accel -> entry
	linuxShortcutByID  = map[string]linuxShortcutEntry{}            // shortcutID -> entry
	linuxPortalOnce    sync.Once
	linuxPortalConn    *dbus.Conn
	linuxPortalSession dbus.ObjectPath
	linuxPortalReady   bool
	linuxShortcutSeq   int
)

type linuxShortcutEntry struct {
	artID      string
	accel      string
	shortcutID string
	handleID   string
	trigger    string
	sink       gateway.DesktopEventSink
}

func ensureLinuxShortcutPortal() bool {
	linuxPortalOnce.Do(func() {
		conn, err := dbus.SessionBus()
		if err != nil {
			return
		}
		obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
		// Check whether GlobalShortcuts interface exists before creating a session.
		var ver uint32
		if err := obj.Call("org.freedesktop.DBus.Properties.Get", 0, "org.freedesktop.portal.GlobalShortcuts", "version").Store(&ver); err != nil || ver == 0 {
			return
		}
		tok := fmt.Sprintf("magpie_gs_%d", time.Now().UnixNano())
		var reqPath dbus.ObjectPath
		opts := map[string]dbus.Variant{
			"handle_token":         dbus.MakeVariant(tok),
			"session_handle_token": dbus.MakeVariant(tok + "_sess"),
		}
		if err := obj.Call("org.freedesktop.portal.GlobalShortcuts.CreateSession", 0, opts).Store(&reqPath); err != nil {
			return
		}
		_ = conn.AddMatchSignal(
			dbus.WithMatchInterface("org.freedesktop.portal.GlobalShortcuts"),
			dbus.WithMatchMember("Activated"),
		)
		sigCh := make(chan *dbus.Signal, 32)
		conn.Signal(sigCh)
		go func() {
			for sig := range sigCh {
				if sig == nil || sig.Name != "org.freedesktop.portal.GlobalShortcuts.Activated" || len(sig.Body) < 2 {
					continue
				}
				sid, _ := sig.Body[1].(string)
				linuxShortcutMu.Lock()
				ent, ok := linuxShortcutByID[sid]
				linuxShortcutMu.Unlock()
				if ok && ent.sink != nil {
					ent.sink(ent.handleID, "trigger", map[string]any{"accelerator": ent.accel})
				}
			}
		}()
		linuxPortalConn = conn
		linuxPortalSession = dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/session/%s/%s_sess", strings.TrimPrefix(strings.ReplaceAll(conn.Names()[0], ".", "_"), ":"), tok))
		linuxPortalReady = true
	})
	return linuxPortalReady
}

func bindLinuxPortalShortcutsLocked() {
	if !linuxPortalReady || linuxPortalConn == nil {
		return
	}
	type portalShortcut struct {
		ID   string
		Opts map[string]dbus.Variant
	}
	list := make([]portalShortcut, 0, len(linuxShortcutByID))
	for _, ent := range linuxShortcutByID {
		list = append(list, portalShortcut{
			ID: ent.shortcutID,
			Opts: map[string]dbus.Variant{
				"description":       dbus.MakeVariant("Magpie artifact shortcut " + ent.accel),
				"preferred_trigger": dbus.MakeVariant(ent.trigger),
			},
		})
	}
	obj := linuxPortalConn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	_ = obj.Call("org.freedesktop.portal.GlobalShortcuts.BindShortcuts", 0, linuxPortalSession, list, "", map[string]dbus.Variant{}).Err
}

func nativeRegisterShortcut(artID, handleID, accelerator string, emit gateway.DesktopEventSink) bool {
	trigger, ok := formatPortalAccelerator(accelerator)
	if !ok || !ensureLinuxShortcutPortal() {
		return false
	}
	linuxShortcutMu.Lock()
	defer linuxShortcutMu.Unlock()
	if linuxShortcuts[artID] == nil {
		linuxShortcuts[artID] = map[string]linuxShortcutEntry{}
	}
	if old, exists := linuxShortcuts[artID][accelerator]; exists {
		delete(linuxShortcutByID, old.shortcutID)
	}
	linuxShortcutSeq++
	sid := fmt.Sprintf("magpie_%s_%d", artID, linuxShortcutSeq)
	ent := linuxShortcutEntry{artID: artID, accel: accelerator, shortcutID: sid, handleID: handleID, trigger: trigger, sink: emit}
	linuxShortcuts[artID][accelerator] = ent
	linuxShortcutByID[sid] = ent
	bindLinuxPortalShortcutsLocked()
	return true
}

func nativeUnregisterShortcut(artID, accelerator string) {
	linuxShortcutMu.Lock()
	defer linuxShortcutMu.Unlock()
	m := linuxShortcuts[artID]
	if ent, ok := m[accelerator]; ok {
		delete(m, accelerator)
		delete(linuxShortcutByID, ent.shortcutID)
		bindLinuxPortalShortcutsLocked()
	}
}

func nativeUnregisterAllShortcuts(artID string) {
	linuxShortcutMu.Lock()
	defer linuxShortcutMu.Unlock()
	m := linuxShortcuts[artID]
	if len(m) == 0 {
		return
	}
	for _, ent := range m {
		delete(linuxShortcutByID, ent.shortcutID)
	}
	delete(linuxShortcuts, artID)
	bindLinuxPortalShortcutsLocked()
}

// nativeCursorScreenPoint queries the pointer location on X11 via xdotool when installed.
func nativeCursorScreenPoint() (int, int, bool) {
	bin, err := proc.LookPath("xdotool")
	if err != nil {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := proc.CommandContext(ctx, bin, "getmouselocation", "--shell").Output()
	if err != nil {
		return 0, 0, false
	}
	var x, y int
	var hasX, hasY bool
	for _, ln := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(ln), "=")
		if !ok {
			continue
		}
		if k == "X" {
			if n, err := strconv.Atoi(v); err == nil {
				x, hasX = n, true
			}
		} else if k == "Y" {
			if n, err := strconv.Atoi(v); err == nil {
				y, hasY = n, true
			}
		}
	}
	return x, y, hasX && hasY
}

// nativeSetDockBadge publishes a Unity LauncherEntry badge update over D-Bus
// (supported by GNOME Dash-to-Dock, KDE Plasma, Unity, and XFCE docks).
func nativeSetDockBadge(badge string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	props := map[string]dbus.Variant{
		"count-visible": dbus.MakeVariant(false),
		"urgent":        dbus.MakeVariant(false),
	}
	badge = strings.TrimSpace(badge)
	if badge != "" {
		if n, err := strconv.ParseInt(badge, 10, 64); err == nil && n > 0 {
			props["count"] = dbus.MakeVariant(n)
			props["count-visible"] = dbus.MakeVariant(true)
		} else {
			props["urgent"] = dbus.MakeVariant(true)
		}
	}
	return conn.Emit("/com/canonical/Unity/LauncherEntry/magpie", "com.canonical.Unity.LauncherEntry.Update", "application://magpie.desktop", props)
}

// nativePopupMenu displays a desktop menu using zenity --list when available.
func nativePopupMenu(ctx context.Context, handleID string, items []map[string]any, sink gateway.DesktopEventSink) error {
	bin, err := proc.LookPath("zenity")
	if err != nil || len(items) == 0 {
		return nil
	}
	type choice struct {
		label   string
		clickID string
	}
	var choices []choice
	for _, it := range items {
		if typ, _ := it["type"].(string); typ == "separator" {
			continue
		}
		lbl, _ := it["label"].(string)
		cid, _ := it["click"].(string)
		if lbl != "" {
			choices = append(choices, choice{label: lbl, clickID: cid})
		}
	}
	if len(choices) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	labels := make([]string, len(choices))
	for i, c := range choices {
		labels[i] = c.label
	}
	out, err := proc.CommandContext(ctx, bin, zenityMenuArgs(labels)...).Output()
	if err != nil || sink == nil {
		return nil
	}
	picked := strings.TrimSpace(string(out))
	for _, c := range choices {
		if c.label == picked && c.clickID != "" {
			sink(handleID, "click", map[string]any{"item": c.clickID})
			break
		}
	}
	return nil
}
