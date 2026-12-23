package provider

import (
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// PricesUnread reports whether something a call's price is read from can't
// be read now, the catalog's own files aside (catalog.Unread): the user's
// settings, providers.json, plugins.json, a list the plugins haven't given
// yet and none is kept of, or a provider's kept model list. A price asked
// then isn't the price: what kept another answer waits (usage's
// prices_aside.go). A plugin host that isn't up, or another computer's
// magpie that is away, is no such thing while its last list is kept.
func PricesUnread() bool {
	if _, err := settings.LoadChecked(); err != nil {
		return true
	}
	if FileError() != nil {
		return true
	}
	l, err := plugin.LoadChecked()
	if err != nil {
		return true
	}
	on := false
	for _, e := range l.Plugins {
		on = on || !e.Off
	}
	if on {
		if _, ok := plugin.Listed(); !ok && !plugin.Answered() {
			return true
		}
	}
	for _, p := range All() {
		if _, ok := catalog.LiveKey(p.ID); !ok {
			return true
		}
	}
	return false
}
