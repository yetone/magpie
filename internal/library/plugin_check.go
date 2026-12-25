package library

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/skillscan"
)

// A check for updates of the Claude plugins, as the skills have one
// (skillcheck.go): each plugin with a source is fetched from it again and
// its files compared with the ones it was installed from (Plugin.Hash).
// The Library's Claude plugins tab tags a changed one Update available and
// offers to update just those (jxqdeyouxiang on X: updating a plugin was
// only found in its sheet, and said nothing of whether anything changed).

// PluginCheck is what a check found of one plugin: current when its source
// has the files it was installed from, update when they changed there,
// unknown when it couldn't be told (Error says why).
type PluginCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Held is the update's new warnings, which it waits for the user to
	// see (plugin_update_check.go)
	Held *HeldUpdate `json:"held,omitempty"`
}

// The last check's findings stay for the page until the plugin is
// installed again, updated or removed.
var pluginChecks = struct {
	sync.Mutex
	m map[string]PluginCheck
}{m: map[string]PluginCheck{}}

func lastPluginCheck(name string) *PluginCheck {
	pluginChecks.Lock()
	defer pluginChecks.Unlock()
	c, ok := pluginChecks.m[name]
	if !ok {
		return nil
	}
	if !skillscan.On() {
		// the check was turned off since: nothing waits for it
		c.Held = nil
	}
	return &c
}

func forgetPluginCheck(name string) {
	pluginChecks.Lock()
	delete(pluginChecks.m, name)
	pluginChecks.Unlock()
}

// pluginsCheckedAt is when the plugins were last checked (unix
// nanoseconds), 0 before the first check since magpie started.
var pluginsCheckedAt atomic.Int64

// pluginCheckDue is whether the page should check the plugins as it shows
// them: one has a source, and none was checked since magpie started or
// not for checkEvery, as for the skills.
func pluginCheckDue(l *Library) bool {
	if !slices.ContainsFunc(l.Plugins, checkable) {
		return false
	}
	at := pluginsCheckedAt.Load()
	return at == 0 || time.Since(time.Unix(0, at)) >= checkEvery
}

// checkable is a plugin a check looks at: one with a source to fetch, and
// fetched here (one synced in and not fetched yet already says so, and
// Update fetches it).
func checkable(b *Plugin) bool { return b.Source != "" && !b.Pending }

// pluginHash is the hash of a plugin's own files at dir, as installPlugin
// copies them: what installing its dependencies or running it writes
// there is left aside (ownHash), so a hook's node_modules is no change.
func pluginHash(dir string) string { return ownHash(dir) }

// CheckPlugins fetches each plugin's source again, once for plugins that
// share one, and tells whether its files are still the ones it was
// installed from. A plugin installed before the hash was kept is compared
// with its folder in the library. One that couldn't be fetched or read is
// unknown, and the others are checked all the same.
func CheckPlugins() ([]PluginCheck, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	bySource := map[string][]*Plugin{}
	for _, b := range l.Plugins {
		if checkable(b) {
			bySource[b.Source] = append(bySource[b.Source], b)
		}
	}
	f := &fetcher{}
	defer f.clean()
	var (
		out []PluginCheck
		omu sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, 4)
	)
	for source, plugins := range bySource {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			found := checkPluginSource(source, plugins, f)
			omu.Lock()
			out = append(out, found...)
			omu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	pluginChecks.Lock()
	for _, c := range out {
		pluginChecks.m[c.Name] = c
	}
	pluginChecks.Unlock()
	pluginsCheckedAt.Store(time.Now().UnixNano())
	return out, nil
}

// checkPluginSource checks the plugins installed from one source, fetched
// once, the way an update reads it (updatePluginFrom): the one plugin
// there, or each by its pick in a marketplace, one in another repository
// fetched from there.
func checkPluginSource(source string, plugins []*Plugin, f *fetcher) []PluginCheck {
	var out []PluginCheck
	p, cleanup, err := fetchPluginProbe(source)
	if err != nil {
		for _, b := range plugins {
			out = append(out, PluginCheck{Name: b.Name, Status: "unknown", Error: err.Error()})
		}
		return out
	}
	defer cleanup()
	for _, b := range plugins {
		c := PluginCheck{Name: b.Name, Status: "unknown"}
		dir, entry, err := pluginCandidateDir(p, b, f)
		if err != nil {
			c.Error = err.Error()
			out = append(out, c)
			continue
		}
		have := b.Hash
		if have == "" {
			have = pluginHash(pluginDir(b.Name))
		}
		theirs := pluginHash(dir)
		switch {
		case have == "" || theirs == "":
			// a hash that couldn't be made tells nothing
			c.Error = "its files couldn't be read"
		case have == theirs && entry == b.Entry:
			c.Status = "current"
		default:
			c.Status = "update"
			c.Held = heldPlugin(b, dir, entry)
		}
		out = append(out, c)
	}
	return out
}

// pluginCandidateDir is the folder b's files are in, in the probe of its
// source, and what its marketplace says of it (pluginEntry): the candidate
// an update would install.
func pluginCandidateDir(p *PluginProbe, b *Plugin, f *fetcher) (string, string, error) {
	var c *PluginCandidate
	switch {
	case b.Pick != "":
		if i := slices.IndexFunc(p.Candidates, func(c PluginCandidate) bool { return c.Name == b.Pick }); i >= 0 {
			c = &p.Candidates[i]
		} else {
			return "", "", fmt.Errorf("%s no longer lists %s", b.Source, b.Pick)
		}
	case len(p.Candidates) == 1:
		c = &p.Candidates[0]
	default:
		return "", "", fmt.Errorf("%s lists %d plugins now", b.Source, len(p.Candidates))
	}
	if !c.Remote {
		if c.dir == "" {
			return "", "", fmt.Errorf("%s can't be read there", c.Name)
		}
		return c.dir, pluginEntry(c.over), nil
	}
	tmp, err := f.folder(*c.src, c.path)
	if err != nil {
		return "", "", err
	}
	d, ok := inside(tmp, c.path)
	if !ok {
		return "", "", fmt.Errorf("%s: its folder %s leaves its repository", c.Name, c.path)
	}
	if _, err := os.Stat(d); err != nil {
		return "", "", fmt.Errorf("%s has no folder %s", c.src.Repo, c.path)
	}
	return d, pluginEntry(c.over), nil
}

// UpdatePlugins updates the plugins named, or every one with a source when
// none is: Updated are the ones fetched again, Current those of them whose
// files were what they had, Warned the ones whose update has new warnings,
// and Unupdated the ones that couldn't be, the others updated all the
// same.
func UpdatePlugins(names []string) (*Result, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	var todo []string
	for _, b := range l.Plugins {
		if b.Source != "" && (names == nil || slices.Contains(names, b.Name)) {
			todo = append(todo, b.Name)
		}
	}
	if len(todo) == 0 {
		return nil, fmt.Errorf("no plugins to update")
	}
	all := &Result{Changed: []string{}, Problems: []Problem{}, Updated: []string{}}
	for _, n := range todo {
		res, err := UpdatePlugin(n)
		if warned := (*WarnedError)(nil); errors.As(err, &warned) {
			all.Warned = append(all.Warned, warned.HeldUpdate)
			continue
		}
		if err != nil {
			all.Unupdated = append(all.Unupdated, Problem{What: "plugin:" + n, Error: err.Error()})
			continue
		}
		all.Updated = append(all.Updated, n)
		all.Current = append(all.Current, res.Current...)
		for _, a := range res.Changed {
			if !slices.Contains(all.Changed, a) {
				all.Changed = append(all.Changed, a)
			}
		}
		all.Problems = append(all.Problems, res.Problems...)
		all.Skipped = append(all.Skipped, res.Skipped...)
		if res.Backup != "" {
			all.Backup = res.Backup
		}
	}
	return all, nil
}
