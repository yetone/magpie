package plugin

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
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
// a moved built-in's package), with when each was first held. When is kept
// on file (plugin-holds.json), not only in memory: a magpie that starts
// again, as it does for each of its own updates, held every update from
// scratch, and someone whose agents never stopped for an hour and who
// updated magpie more often than every holdAtMost never had a plugin
// updated at all (Norethcy on X: Antigravity, Kiro and WorkBuddy stayed
// at the versions from before the hold, for a day and counting).
var heldUpdates struct {
	sync.Mutex
	// since is the last good read of the file at path, for when it
	// can't be read: a failed read is not "held from now on"
	path  string
	since map[string]time.Time
	said  map[string]string // the version last logged as waiting
}

func holdsPath() string { return filepath.Join(settings.Dir(), "plugin-holds.json") }

// heldSince reads when each update was first held; heldUpdates is locked.
func heldSince() map[string]time.Time {
	p := holdsPath()
	if heldUpdates.path != p {
		heldUpdates.path, heldUpdates.since, heldUpdates.said = p, nil, map[string]string{}
	}
	if heldUpdates.said == nil {
		heldUpdates.said = map[string]string{}
	}
	b, err := steady.ReadFile(p)
	var since map[string]time.Time
	if err == nil {
		err = json.Unmarshal(b, &since)
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		// unread: what was read last, or nothing held yet
		if heldUpdates.since == nil {
			heldUpdates.since = map[string]time.Time{}
		}
		return heldUpdates.since
	}
	if since == nil {
		since = map[string]time.Time{}
	}
	heldUpdates.since = since
	return since
}

// writeHeld writes since as plugin-holds.json, or removes it when nothing
// is held; heldUpdates is locked.
func writeHeld(since map[string]time.Time) {
	heldUpdates.since = since
	if len(since) == 0 {
		if err := os.Remove(heldUpdates.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("plugin holds: %v", err)
		}
		return
	}
	b, _ := json.Marshal(since)
	err := os.MkdirAll(filepath.Dir(heldUpdates.path), 0o700)
	if err == nil {
		err = steady.WriteFile(heldUpdates.path, b, 0o600)
	}
	if err != nil {
		log.Printf("plugin holds: %v", err)
	}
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
// quiet, logging it once for each version. One that doesn't wait keeps
// when it was first held until it is installed (updateGoes): an install
// that failed, npm out of reach, is tried again at the next look, where
// forgotten here it was held from scratch, another holdAtMost
// (yemu2407099285-bit, plugins#2836: Trae's fix, held its 12 hours, met an
// ECONNRESET and waited them again).
func UpdateWaits(key, version string) bool {
	busy := pluginsInUse()
	heldUpdates.Lock()
	defer heldUpdates.Unlock()
	since := heldSince()
	first, ok := since[key]
	if !busy || (ok && time.Since(first) >= holdAtMost) {
		delete(heldUpdates.said, key)
		return false
	}
	if !ok {
		since[key] = time.Now().UTC()
		writeHeld(since)
	}
	if heldUpdates.said[key] != version {
		heldUpdates.said[key] = version
		log.Printf("the plugin %s's update to %s waits until no request has gone through the plugins for %s (%s at most): it would restart the plugin host, and every plugin's sessions with it", key, version, quietFor, holdAtMost)
	}
	return true
}

// updateGoes forgets what was held for the key: it is up to date, just
// installed, or no longer updated by itself. Its next update is held from
// scratch.
func updateGoes(key string) {
	heldUpdates.Lock()
	defer heldUpdates.Unlock()
	since := heldSince()
	delete(heldUpdates.said, key)
	if _, ok := since[key]; ok {
		delete(since, key)
		writeHeld(since)
	}
}

// forgetHoldsBut forgets every held update whose key is not in listed:
// a plugin's spec or package on the list.
func forgetHoldsBut(listed map[string]bool) {
	heldUpdates.Lock()
	defer heldUpdates.Unlock()
	since, gone := heldSince(), false
	for k := range since {
		if !listed[k] {
			delete(since, k)
			delete(heldUpdates.said, k)
			gone = true
		}
	}
	if gone {
		writeHeld(since)
	}
}

// UpdateGoes is updateGoes for another package's caller (keepMovedCurrent).
func UpdateGoes(key string) { updateGoes(key) }

// nextLook is how long KeepUpdated waits before it looks again: when an
// update is held, until the plugins have been quiet quietFor, or the
// first held update's holdAtMost is up, whichever is sooner; never sooner
// than lookAgainAtLeast nor later than every. One whose holdAtMost is up
// already went in at the look just made, or its install failed: that one
// is tried again every, not every lookAgainAtLeast.
func nextLook(every time.Duration) time.Duration {
	heldUpdates.Lock()
	var first time.Time
	for _, at := range heldSince() {
		if time.Since(at) >= holdAtMost {
			continue
		}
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
