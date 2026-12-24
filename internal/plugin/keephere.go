package plugin

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

type keepHereKey struct{}

// KeepHere has an add put in only a plugin whose package no plugin here
// has: any other is refused with a *HereError, and the one here stays as it
// is. An npm plugin's package is in its spec; a repository's is known once
// it is fetched, before anything of plugins/ is touched (fetchFirst).
func KeepHere(ctx context.Context) context.Context {
	return context.WithValue(ctx, keepHereKey{}, true)
}

// KeepsHere is whether ctx is KeepHere's.
func KeepsHere(ctx context.Context) bool {
	on, _ := ctx.Value(keepHereKey{}).(bool)
	return on
}

// HereError is an add KeepHere refused: Name is the package, Spec the
// plugin here that is it.
type HereError struct{ Name, Spec string }

func (e *HereError) Error() string {
	return fmt.Sprintf("its package is %s, which is here already (%s) and stays as it is", e.Name, e.Spec)
}

// notHere is an error when ctx keeps the plugins here (KeepHere) and one of
// them is the package name, or its name isn't known.
func notHere(ctx context.Context, name string) error {
	if !KeepsHere(ctx) {
		return nil
	}
	if name == "" {
		return errors.New("the name of its package couldn't be read")
	}
	l, err := LoadNow()
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(l.Plugins, func(e Entry) bool { return Name(e.Spec) == name }); i >= 0 {
		return &HereError{Name: name, Spec: l.Plugins[i].Spec}
	}
	return nil
}
