// Package skydive is the Skydive page: ChatGPT's real-time desktop use, by
// the user's own ChatGPT account through magpie's gateway. The page is where
// it is switched on and set; the work is internal/skydive's engine and the
// floating window internal/gui/skydive.go opens.
//
// It is Optional: nobody has it until they install it on the Plugins page,
// and removing it there switches Skydive off, its choices kept.
//
// A build that carries no engine (the CLI, Windows, Linux) doesn't list the
// plugin, as nothing there could run it. In a build that does, the page is
// in magpie's own window only: a browser tab may be on another machine, and
// what it would switch on is the use of this one. boot.js says which window
// asked, and client.js adds the page or leaves it out.
package skydive

import (
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive"
)

func init() {
	if !skydive.Available {
		return
	}
	pluginrt.Register(pluginrt.Manifest{
		ID: "skydive", API: "^1", Optional: true, Requires: []string{"window", "settings", "gateway"},
		Name: "Skydive", Sub: "ChatGPT sees this Mac's screen, moves the mouse and types, as you ask it to",
		About: "Installing it adds its page to the sidebar. Nothing sees your screen until you switch Skydive on there.",
		One:   "Skydive is on", Many: "Skydive is on",
		// switched on, its page is there: with it gone, nothing would say
		// that the shortcut still opens it
		InUse: func() (int, error) {
			s, err := settings.LoadChecked()
			if err != nil {
				return 0, err
			}
			if s.Skydive {
				return 1, nil
			}
			return 0, nil
		},
		Leave:  func() error { return settings.SetSkydive(false) },
		Parts:  []pluginrt.Part{{Slot: "nav.page", Key: "skydive"}},
		Client: []string{"i18n.js", "page.css", "client.js", "page.js"},
	})
}
