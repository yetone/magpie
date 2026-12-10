package provider

import (
	"errors"
	"fmt"
	"slices"

	"github.com/yetone/magpie/internal/plugin"
)

// SignInsMove is an export moving the sign-ins a copy can't carry into
// its file (MoveSignIns), until Done.
type SignInsMove struct {
	m *plugin.Move
}

// MoveSignIns moves the sign-ins s leaves on this computer (a plugin whose
// refresh token rotates, Stay) into s.Moved, all but those taken from the
// vendor's app here (Local), which renew only from it: each read under its renewal
// lock, which is held until Done, so nothing here renews one between the
// file taking it and this computer letting it go. Called after
// CollectSignIns, before the file is written.
func MoveSignIns(s *SignIns) (*SignInsMove, error) {
	if s == nil {
		return nil, errors.New("no sign-ins to move")
	}
	all, err := plugin.AuthEntries()
	if err != nil {
		return nil, fmt.Errorf("the plugins' sign-ins can't be read: %w", err)
	}
	rotating := rotatingPlugins()
	var keys []string
	for k, raw := range all {
		// one taken from the vendor's app here renews only from it: it
		// stays (CollectSignIns named it in Local)
		if rotating[plugin.ProviderOf(k)] && !appBound(raw) {
			keys = append(keys, k)
		}
	}
	m, err := plugin.StartMove(keys)
	if err != nil {
		return nil, fmt.Errorf("the sign-ins can't be moved: %w", err)
	}
	if got := m.Entries(); len(got) > 0 {
		s.Moved = got
		for k := range got {
			delete(s.Stay, plugin.ProviderOf(k))
		}
		if len(s.Stay) == 0 {
			s.Stay = nil
		}
	}
	return &SignInsMove{m: m}, nil
}

// Done ends the move. written: the file holding the sign-ins is written,
// so they are let go here, and it gives the names of the subscriptions
// whose sign-ins moved (one signed in to again meanwhile stays, and isn't
// named). Not written: nothing here changes.
func (mv *SignInsMove) Done(written bool) ([]string, error) {
	if mv == nil {
		return nil, nil
	}
	keys, err := mv.m.Finish(written)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	names := pluginSubNames()
	var out []string
	for _, k := range keys {
		if n := subName(names, plugin.ProviderOf(k)); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}
