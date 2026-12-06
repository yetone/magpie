package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/source"
	"github.com/yetone/magpie/internal/update"
)

// What changed in each version of the community repo's packages, for the
// Plugins page's "What's new" under an update and a plugin's Changelog
// (plugins#1736): changes.json on the dist branch, which the repo's
// publish workflow builds (scripts/changes.mjs there) from each package's
// CHANGELOG.md or the commits that bumped it. It is read from where the
// branch's index is, GitHub's own copy first and the 「国内镜像」 switch's
// jsDelivr one when GitHub doesn't answer, kept for distKeep and asked
// again distWait after a failed read. A read that fails, or a file that
// doesn't parse, shows no notes; it is never an error, and what was read
// before stays.

// Change is one version's entry: the version, the day it landed
// (YYYY-MM-DD, "" when unknown) and what it changed, as its author wrote it.
type Change struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Text    string `json:"text"`
}

const (
	// changesMost is how big a file is read: ~250KB when it was made
	changesMost = 16 << 20
	// changesEach is how many versions of a package are kept, and
	// changeTextMost how long an entry's text, as scripts/changes.mjs cuts
	changesEach    = 50
	changeTextMost = 4000
)

var changeDay = lazyre.New(`^\d{4}-\d{2}-\d{2}$`)

var (
	changesMu  sync.Mutex
	changesAll map[string][]Change // the last read that worked
	changesAt  time.Time           // when the last read ended, worked or not
	changesOK  bool                // whether the last read worked
	// changesReading is closed when the read under way ends, nil when none is
	changesReading chan struct{}
	// changesReadFor is a read's own time, apart from its asker's; and
	// changesOfficialFor how long GitHub's copy is waited for before the
	// mirror's is asked, where there is one
	changesReadFor     = 30 * time.Second
	changesOfficialFor = 10 * time.Second
)

// Changes is what changes.json says of each named package, newest version
// first; a package it doesn't name is left out, and so is every one when
// it can't be read and never was. It waits for a read under way as long as
// ctx lets it, which goes on apart from ctx and is kept for the next ask.
func Changes(ctx context.Context, names []string) map[string][]Change {
	out := map[string][]Change{}
	if distBase == "" {
		return out
	}
	changesMu.Lock()
	stale := changesAll == nil || time.Since(changesAt) > distKeep
	if stale && changesReading == nil && (changesOK || changesAt.IsZero() || time.Since(changesAt) > distWait) {
		changesReading = make(chan struct{})
		go readChangesInto(context.WithoutCancel(ctx), changesReading)
	}
	reading := changesReading
	changesMu.Unlock()
	if reading != nil {
		select {
		case <-reading:
		case <-ctx.Done():
		}
	}
	changesMu.Lock()
	defer changesMu.Unlock()
	for _, n := range names {
		if l, ok := changesAll[n]; ok {
			out[n] = slices.Clone(l)
		}
	}
	return out
}

// readChangesInto reads the file into changesAll, closing done when it
// has; a read that fails leaves the last one there.
func readChangesInto(ctx context.Context, done chan struct{}) {
	c, cancel := context.WithTimeout(ctx, changesReadFor)
	all, err := readChanges(c)
	cancel()
	changesMu.Lock()
	if err == nil {
		changesAll = all
	}
	changesOK = err == nil
	changesAt = time.Now()
	changesReading = nil
	changesMu.Unlock()
	close(done)
}

// readChanges reads the branch's changes.json: GitHub's copy, the newest,
// and the mirror's (up to 12 hours behind) when GitHub doesn't answer.
func readChanges(ctx context.Context) (map[string][]Change, error) {
	u := distBase + "/changes.json"
	get := func(ctx context.Context, u string) (map[string][]Change, error) {
		b, err := fetchJSONFrom(ctx, u, changesMost, source.DoOfficial)
		if err != nil {
			return nil, err
		}
		return parseChanges(b)
	}
	m := distMirror(u)
	if m == "" {
		return get(ctx, u)
	}
	c, cancel := context.WithTimeout(ctx, changesOfficialFor)
	all, err := get(c, u)
	cancel()
	if err == nil || ctx.Err() != nil {
		return all, err
	}
	all, merr := get(ctx, m)
	if merr != nil {
		return nil, errors.Join(err, merr)
	}
	return all, nil
}

// parseChanges reads the file: {<package>: [{version, date, text}, …]}. A
// package whose list doesn't parse, an entry with no version or no text,
// and a name that isn't a package's are left out, the rest kept; a file
// that isn't such an object, or names no package at all, is an error.
func parseChanges(b []byte) (map[string][]Change, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	out := map[string][]Change{}
	for name, r := range raw {
		var l []Change
		if !pkgName.MatchString(name) || json.Unmarshal(r, &l) != nil {
			continue
		}
		keep := make([]Change, 0, min(len(l), changesEach))
		seen := map[string]bool{}
		for _, c := range l {
			c.Version = strings.TrimPrefix(strings.TrimSpace(c.Version), "v")
			c.Text = strings.TrimSpace(c.Text)
			if !exactVersion.MatchString(c.Version) || c.Text == "" || seen[c.Version] {
				continue
			}
			seen[c.Version] = true
			if !changeDay.MatchString(c.Date) {
				c.Date = ""
			}
			if r := []rune(c.Text); len(r) > changeTextMost {
				c.Text = strings.TrimSpace(string(r[:changeTextMost-1])) + "…"
			}
			keep = append(keep, c)
		}
		// newest first, whatever order the file has them in
		slices.SortStableFunc(keep, func(a, b Change) int {
			switch {
			case update.Newer(a.Version, b.Version):
				return -1
			case update.Newer(b.Version, a.Version):
				return 1
			}
			return 0
		})
		if len(keep) > changesEach {
			keep = keep[:changesEach]
		}
		if len(keep) > 0 {
			out[name] = keep
		}
	}
	if len(out) == 0 {
		return nil, errors.New("changes.json names no package")
	}
	return out, nil
}

// ChangesAtForTest reads changes.json from base (base + "/changes.json"),
// with no mirror and nothing read before; restore puts both back.
func ChangesAtForTest(base string) (restore func()) {
	forget := func() {
		changesMu.Lock()
		reading := changesReading
		changesMu.Unlock()
		if reading != nil {
			<-reading
		}
		changesMu.Lock()
		changesAll, changesAt, changesOK = nil, time.Time{}, false
		changesMu.Unlock()
	}
	was, mirror := distBase, distMirror
	distBase, distMirror = base, func(string) string { return "" }
	forget()
	return func() { forget(); distBase, distMirror = was, mirror }
}
