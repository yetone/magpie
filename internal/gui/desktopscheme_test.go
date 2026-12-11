//go:build !nogui

package gui

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

// The portal's color-scheme, as Read (wrapped twice), ReadOne and
// SettingChanged hand it, and GNOME's own key as an older portal does.
func TestPortalScheme(t *testing.T) {
	for _, c := range []struct {
		v    dbus.Variant
		want desktopScheme
		ok   bool
	}{
		{dbus.MakeVariant(uint32(1)), schemeDark, true},
		{dbus.MakeVariant(dbus.MakeVariant(uint32(2))), schemeLight, true},
		{dbus.MakeVariant(dbus.MakeVariant(uint32(0))), schemeNone, true},
		{dbus.MakeVariant(uint32(3)), schemeNone, false},
		{dbus.MakeVariant(dbus.MakeVariant("prefer-dark")), schemeDark, true},
		{dbus.MakeVariant("prefer-light"), schemeLight, true},
		{dbus.MakeVariant("default"), schemeNone, true},
		{dbus.MakeVariant("Adwaita-dark"), schemeNone, false},
		{dbus.MakeVariant(int32(1)), schemeNone, false},
	} {
		if got, ok := portalScheme(c.v); got != c.want || ok != c.ok {
			t.Errorf("portalScheme(%v) = %v, %v; want %v, %v", c.v, got, ok, c.want, c.ok)
		}
	}
}
