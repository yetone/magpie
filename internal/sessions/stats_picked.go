package sessions

import (
	"cmp"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// StatsPicked is StatsFor over the sessions has is true of alone (the ones
// with a label picked on the Usage page), and the agent|id of every session
// as StatsAndNative gives them. A session is asked for by its key's id, the
// id its file says, and for a Codex thread its conversation's; what a copy
// or a branch counts is told over every file, as in the whole. The ranges
// kept (keptStats) are read, never written: with no label picked nothing of
// this runs.
func StatsPicked(days int, has func(agent, id string) bool) (Stats, map[string]bool) {
	// read before the locks: it reads settings.json
	alias, names := provider.UsageAliasKeyed()
	now := time.Now()
	_, native := statsKept([]int{days}, now, true, alias, names)
	return statsPicked(days, now, has, alias), native
}

func statsPicked(days int, now time.Time, has func(agent, id string) bool, alias func(string) string) Stats {
	now = now.In(Local())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, Local())

	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	files := allFiles()
	refresh(files, files)
	price, titles, orca := pricer(), codexTitleOf(), orcaTitleOf()

	all := keptStats.from
	if all == nil { // let go of between the two
		all = statsFromOf(files)
	}
	from := &statsFrom{statsView: all.statsView, identities: all.identities, taskTitles: all.taskTitles}
	files = antigravityUsage(files)
	counts := func(f *file) string {
		key, st := from.counted(f.key, f.path, cmp.Or(f.usage(), cache[f.path]))
		if st == nil {
			return ""
		}
		return key
	}
	picked := map[string]bool{} // by the key a file counts in
	for i := range files {
		f := &files[i]
		key := counts(f)
		if key == "" || picked[key] {
			continue
		}
		id := strings.TrimPrefix(f.key, f.agent+":")
		said := ""
		if st := cache[f.path]; st != nil {
			said = st.ID
		}
		yes := has(f.agent, id) || said != "" && said != id && has(f.agent, said)
		if !yes && f.agent == "codex" {
			root := from.identities[cmp.Or(said, id)].RootSession
			yes = root != "" && root != id && has(f.agent, root)
		}
		if yes {
			picked[key] = true
		}
	}
	for i := range files {
		if key := counts(&files[i]); picked[key] {
			from.files, from.kept = append(from.files, files[i]), append(from.kept, keptFileOf(files[i]))
		}
	}
	from.folder, from.apps = foldersOf(from.kept), appsOf(from.kept)
	st := statsOfRange(days, today, from, nil, nil, price, titles, orca)
	if alias != nil {
		aliasOwned(&st, alias)
	}
	return st
}
