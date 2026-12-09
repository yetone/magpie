//go:build !nogui

package gui

import (
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Alex on Discord: an updater of another app's opens magpie again after
// each update, and the window came up every time. With Settings › General
// › Advanced › Show window when magpie opens Off, a plain open shows the
// tray icon alone; every other start that asks for the window still gets
// it, and nothing changes while the setting is On, its default.
func TestPlainOpenInTray(t *testing.T) {
	off := settings.Settings{OpenInTray: true}
	for _, c := range []struct {
		name                     string
		showMain, plain, quiet   bool
		s                        settings.Settings
		view                     string
		uninstall, wantTrayAlone bool
	}{
		{name: "plain open, Off", showMain: true, plain: true, s: off, wantTrayAlone: true},
		{name: "plain open, On (default)", showMain: true, plain: true},
		{name: "magpie gui (a restart with the window up)", showMain: true, s: off},
		{name: "a restart by itself", showMain: true, plain: true, quiet: true, s: off},
		{name: "a view asked for", showMain: true, plain: true, s: off, view: "settings"},
		{name: "Uninstall from Installed apps", showMain: true, plain: true, s: off, uninstall: true},
		{name: "at login (tray)", plain: true, s: off},
	} {
		t.Run(c.name, func(t *testing.T) {
			OpenView, OpenUninstall = c.view, c.uninstall
			t.Cleanup(func() { OpenView, OpenUninstall = "", false })
			if got := plainOpenInTray(c.showMain, c.plain, c.quiet, c.s); got != c.wantTrayAlone {
				t.Fatalf("tray alone %v, want %v", got, c.wantTrayAlone)
			}
		})
	}
}
