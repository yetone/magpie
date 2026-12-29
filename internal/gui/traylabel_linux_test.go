//go:build linux && !nogui

package gui

import (
	"fmt"
	"os"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The tray's menu is a dbusmenu on the session bus, and the app needs a
// display for GTK: dbus-run-session gives a bus where there is none.
func trayLinesSkip() string {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return "no session bus: run it under dbus-run-session"
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return "no display for GTK"
	}
	return ""
}

// trayLines are the lines of the tray's dbusmenu as a panel reads them
// (GetLayout on Wails' StatusNotifierItem name), separators left out; nil
// until the tray is on the bus.
func trayLines(*application.SystemTray) ([]string, error) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return nil, err
	}
	var rev uint32
	var layout struct {
		ID       int32
		Props    map[string]dbus.Variant
		Children []dbus.Variant
	}
	name := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	call := conn.Object(name, "/StatusNotifierMenu").Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{})
	if call.Err != nil || call.Store(&rev, &layout) != nil {
		return nil, nil // not on the bus yet
	}
	lines := []string{}
	for _, c := range layout.Children {
		item, ok := c.Value().([]any)
		if !ok || len(item) < 2 {
			return nil, fmt.Errorf("a dbusmenu item reads %#v", c.Value())
		}
		props, _ := item[1].(map[string]dbus.Variant)
		if t, ok := props["type"]; ok && t.Value() == "separator" {
			continue
		}
		label, _ := props["label"].Value().(string)
		if on, _ := props["toggle-state"].Value().(int32); on == 1 {
			label = trayTicked + label
		}
		lines = append(lines, label)
	}
	return lines, nil
}
