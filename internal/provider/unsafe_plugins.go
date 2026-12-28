package provider

import (
	"context"
	"log"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// RaiseUnsafe updates each plugin whose installed version has a hole
// (plugin.Unsafe), run by the magpie serving the gateway as it starts. The
// hourly look would bring the same version, but up to 12 hours later while
// the plugins are in use, and never where automatic updates are off;
// until it is in, the plugin is sent nothing. One that fails, npm out of
// reach, is tried again, less and less often, until none is left.
func RaiseUnsafe(ctx context.Context) {
	for wait := time.Second; ; wait = min(max(2*wait, time.Minute), time.Hour) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if !raiseUnsafe(ctx) {
			return
		}
	}
}

// raiseUnsafe updates them once, and reports whether to try again. One
// turned off runs nothing, and one pinned to its version stays there, as
// the user chose: sent nothing, and its row says why.
func raiseUnsafe(ctx context.Context) (again bool) {
	l, err := plugin.LoadNow()
	if err != nil {
		log.Printf("updating the plugins with a hole: %s", err)
		return true
	}
	for _, e := range l.Plugins {
		why := plugin.Unsafe(e)
		if e.Off || why == nil {
			continue
		}
		if plugin.Pinned(e.Spec) {
			log.Printf("%s; it is pinned as %s", why, e.Spec)
			continue
		}
		if err := installPlugin(ctx, why.Package, why.From); err != nil {
			log.Printf("%s; updating it failed: %s", why, err)
			again = true
			continue
		}
		log.Printf("updated %s from %s, which had a hole, to %s", why.Package, why.Version, plugin.Installed(e.Spec))
	}
	return again
}
