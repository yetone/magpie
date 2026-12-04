package plugin

import (
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// An update magpie makes by itself (the hourly look, CheckUpdates, and a
// moved built-in's min, keepMovedCurrent) waits while the plugins are
// answering requests. Every plugin runs in one host, and loading one
// plugin's new version replaces the host: every other plugin's state and
// the processes it started go with it. A plugin that keeps a session
// going for a conversation (Mistral Vibe's vibe-acp, whose prompt cache is
// keyed to it) lost it each time any other plugin updated, about every
// two hours with the community's plugins (a Discord user's low cache hit
// rate). The host can't load one plugin again alone: Bun keeps an ES
// module and every file it imports for the life of the process, and a
// plugin has no way to be told to end what it started.
//
// So the update isn't installed until no request has gone through the
// plugins for quietFor (a plugin's own idle bound: Mistral Vibe keeps a
// conversation that goes on for an hour), and the look comes again then.
// One held holdAtMost goes in anyway, so agents that never stop still get
// a fix within the day. What the user asks for (Update, Update all, a
// switch, options, an install) is never held, and neither is a plugin
// installed again because it was missing: until it is, nothing serves it.
var (
	quietFor   = time.Hour
	holdAtMost = 12 * time.Hour
	// lookAgainAtLeast bounds how soon a held update is looked at again
	lookAgainAtLeast = 5 * time.Minute
)

// fetchedAt is when a request last began or ended going through a
// plugin (Fetch), in Unix nanoseconds.
var fetchedAt atomic.Int64

func noteFetch() { fetchedAt.Store(time.Now().UnixNano()) }

// heldUpdates is the updates magpie found and holds, by the plugin's spec (or
// a moved built-in's package), with when each was first held.
var heldUpdates struct {
	sync.Mutex
	since map[string]time.Time
	said  map[string]string // the version last logged as waiting
}

// pluginsInUse is whether the running host is answering a request, or
// answered one within quietFor (a var for another package's tests,
// InUseForTest).
var pluginsInUse = hostInUse

// InUseForTest has the plugins count as in use, or not, until restore.
func InUseForTest(in bool) (restore func()) {
	was := pluginsInUse
	pluginsInUse = func() bool { return in }
	return func() { pluginsInUse = was }
}

func hostInUse() bool {
	hostMu.Lock()
	h := current
	hostMu.Unlock()
	if h == nil || !h.alive() {
		return false
	}
	if len(h.streams) > 0 {
		return true
	}
	return time.Since(time.Unix(0, fetchedAt.Load())) < quietFor
}

// UpdateWaits says whether an update magpie would make by itself to the
// plugin key (its spec, or a package name) waits for the plugins to be
// quiet, logging it once for each version. One that doesn't wait is
// forgotten, so its next update is held from scratch.
func UpdateWaits(key, version string) bool {
	busy := pluginsInUse()
	heldUpdates.Lock()
	defer heldUpdates.Unlock()
	if heldUpdates.since == nil {
		heldUpdates.since, heldUpdates.said = map[string]time.Time{}, map[string]string{}
	}
	first, ok := heldUpdates.since[key]
	if !busy || (ok && time.Since(first) >= holdAtMost) {
		delete(heldUpdates.since, key)
		delete(heldUpdates.said, key)
		return false
	}
	if !ok {
		heldUpdates.since[key] = time.Now()
	}
	if heldUpdates.said[key] != version {
		heldUpdates.said[key] = version
		log.Printf("the plugin %s's update to %s waits until no request has gone through the plugins for %s (%s at most): it would restart the plugin host, and every plugin's sessions with it", key, version, quietFor, holdAtMost)
	}
	return true
}

// updateGoes forgets what was held for the key: it is up to date, or no
// longer updated by itself.
func updateGoes(key string) {
	heldUpdates.Lock()
	delete(heldUpdates.since, key)
	delete(heldUpdates.said, key)
	heldUpdates.Unlock()
}

// UpdateGoes is updateGoes for another package's caller (keepMovedCurrent).
func UpdateGoes(key string) { updateGoes(key) }

// nextLook is how long KeepUpdated waits before it looks again: when an
// update is held, until the plugins have been quiet quietFor, or the
// first held update's holdAtMost is up, whichever is sooner; never sooner
// than lookAgainAtLeast nor later than every.
func nextLook(every time.Duration) time.Duration {
	heldUpdates.Lock()
	var first time.Time
	for _, at := range heldUpdates.since {
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}
	heldUpdates.Unlock()
	if first.IsZero() {
		return every
	}
	next := min(every, time.Until(first.Add(holdAtMost)))
	if quiet := time.Until(time.Unix(0, fetchedAt.Load()).Add(quietFor)); quiet > 0 {
		next = min(next, quiet)
	}
	return max(next, lookAgainAtLeast)
}
