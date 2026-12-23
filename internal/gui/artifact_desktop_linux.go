//go:build linux && !nogui

package gui

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
)

func setArtifactWindowAllWorkspaces(unsafe.Pointer, bool)                          {}
func setArtifactWindowTransparent(unsafe.Pointer, bool)                            {}
func setArtifactWindowOpacity(unsafe.Pointer, float64)                             {}
func setArtifactWindowDragRegions(unsafe.Pointer, []map[string]any)                {}
func clearArtifactWindowDragRegions(unsafe.Pointer)                                {}
func artifactWindowToBack(unsafe.Pointer)                                          {}
func nativeSetDockIcon([]byte) error                                               { return nil }
func nativeRegisterShortcut(string, string, string, gateway.DesktopEventSink) bool { return false }
func nativeUnregisterShortcut(string, string)                                      {}
func nativeUnregisterAllShortcuts(string)                                          {}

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
func nativePopupMenu(handleID string, items []map[string]any, sink gateway.DesktopEventSink) error {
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
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		args := []string{"--list", "--hide-header", "--column=Action"}
		for _, c := range choices {
			args = append(args, c.label)
		}
		out, err := proc.CommandContext(ctx, bin, args...).Output()
		if err != nil || sink == nil {
			return
		}
		picked := strings.TrimSpace(string(out))
		for _, c := range choices {
			if c.label == picked && c.clickID != "" {
				sink(handleID, "click", c.clickID)
				return
			}
		}
	}()
	return nil
}
