//go:build !nogui

package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/applog"
	"github.com/yetone/magpie/internal/gui"
)

// magpie opened with no arguments (the Finder, the Dock, the Start menu,
// another app's updater; Alex on Discord) is a plain open, which Show
// window when magpie opens Off answers with the tray icon alone. `magpie
// gui`, which magpie's own restart with its window up runs, and `magpie
// tray`, which a start at login runs, are not.
func TestPlainOpenIsNoArguments(t *testing.T) {
	was := openApp
	t.Cleanup(func() { openApp = was; gui.PlainOpen = false; applog.Stop() })
	for _, c := range []struct {
		args        []string
		show, plain bool
	}{
		{nil, true, true},
		{[]string{"gui"}, true, false},
		{[]string{"tray"}, false, false},
	} {
		gui.PlainOpen = false
		var got []bool
		openApp = func(show bool, link string) error {
			got = append(got, show, gui.PlainOpen)
			return nil
		}
		if err := run(c.args); err != nil {
			t.Fatalf("%q: %v", c.args, err)
		}
		if len(got) != 2 || got[0] != c.show || got[1] != c.plain {
			t.Fatalf("%q: opened (window, plain) %v, want [%v %v]", c.args, got, c.show, c.plain)
		}
	}
}
