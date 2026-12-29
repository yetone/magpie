//go:build !nogui

package gui

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Quit is a group of its own in the tray menu: right under "Restart to
// Update" with no line between, a click meant for the update quit magpie
// instead (258a14 on X, Windows).
func TestTrayMenuQuitStandsApart(t *testing.T) {
	menu := application.NewMenu()
	l := trayMenuLabels("zh", "0.1.500", "0.1.501", false)
	it := layTrayMenu(menu, l, true)
	var lines []string
	for i := 0; menu.ItemAt(i) != nil; i++ {
		if m := menu.ItemAt(i); m.IsSeparator() {
			lines = append(lines, "---")
		} else {
			lines = append(lines, m.Label())
		}
	}
	want := []string{l.open, l.light, "---", l.pause, "---", l.version, l.restart, "---", l.quit}
	if len(lines) != len(want) {
		t.Fatalf("tray menu = %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("tray menu = %q, want %q", lines, want)
		}
	}
	if it.quit != menu.ItemAt(len(want)-1) || it.restart != menu.ItemAt(len(want)-3) {
		t.Error("layTrayMenu's items aren't the lines it laid out")
	}
	if it.light != menu.ItemAt(1) || !it.light.IsCheckbox() || !it.light.Checked() {
		t.Error("lightweight mode isn't a ticked line under open")
	}
	if layTrayMenu(application.NewMenu(), l, false).light.Checked() {
		t.Error("lightweight mode is ticked while it is off")
	}
	if it.version.Enabled() {
		t.Error("the version line can be clicked")
	}
}
