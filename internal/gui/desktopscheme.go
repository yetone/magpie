//go:build !nogui

package gui

import "github.com/godbus/dbus/v5"

// desktopScheme is the colour scheme a Linux desktop prefers, as
// xdg-desktop-portal's org.freedesktop.appearance color-scheme has it.
type desktopScheme uint32

const (
	schemeNone  desktopScheme = 0 // no preference: GTK's own theme decides
	schemeDark  desktopScheme = 1
	schemeLight desktopScheme = 2
)

// portalScheme reads a color-scheme value from the portal: the number
// org.freedesktop.appearance has, or the word GNOME's
// org.gnome.desktop.interface has (prefer-dark, prefer-light, default),
// which a portal too old for the first still hands out. Settings.Read
// wraps the value in a second variant and ReadOne and SettingChanged
// don't, so either is unwrapped. ok is false for a value it doesn't know.
func portalScheme(v dbus.Variant) (s desktopScheme, ok bool) {
	for range 2 {
		if in, ok := v.Value().(dbus.Variant); ok {
			v = in
		}
	}
	switch x := v.Value().(type) {
	case uint32:
		if x <= uint32(schemeLight) {
			return desktopScheme(x), true
		}
	case string:
		switch x {
		case "prefer-dark":
			return schemeDark, true
		case "prefer-light":
			return schemeLight, true
		case "default":
			return schemeNone, true
		}
	}
	return schemeNone, false
}
