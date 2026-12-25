package davsync

import (
	"slices"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// What goes with a provider kept on this computer (Only on this device,
// provider.KeptHere). Its record stays out of the sync by itself
// (backup.Bundle, keepTheirsOfHere); its sign-in and the plugin that serves
// it travel apart from it, and would still go when another computer signed
// out or removed the plugin (#7229).

// signInsOut are the subscriptions whose sign-ins this computer leaves out
// of the sync: the ones the user unticked (SignInsExcept) and the providers
// kept here. The server's of them go on as they were, for the others.
func (c Config) signInsOut() ([]string, error) {
	kept, err := provider.KeptHere()
	if err != nil {
		return nil, err
	}
	return slices.Concat(c.SignInsExcept, kept), nil
}

// pluginsStaying parts gone, the plugins the other computers removed, into
// the ones that go here too and the ones that stay, as they serve a provider
// kept here. was are the ones that stayed at the last sync: each stays still
// while it is here, serves one kept here and isn't on the server again. One
// that stays isn't sent back up, and once its provider syncs again it goes
// up with it, as a plugin added here does.
func pluginsStaying(was, gone []string, local, remote *[]plugin.Entry) (stay, goes []string, err error) {
	if len(was)+len(gone) == 0 {
		return nil, nil, nil
	}
	kept, err := provider.PluginsKeptHere()
	if err != nil {
		return nil, nil, err
	}
	for _, n := range gone {
		if slices.Contains(kept, n) {
			stay = append(stay, n)
		} else {
			goes = append(goes, n)
		}
	}
	here, there := pluginNames(local), pluginNames(remote)
	for _, n := range was {
		if slices.Contains(kept, n) && slices.Contains(here, n) && !slices.Contains(there, n) && !slices.Contains(stay, n) {
			stay = append(stay, n)
		}
	}
	return stay, goes, nil
}
