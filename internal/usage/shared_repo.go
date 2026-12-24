package usage

import (
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gitrepo"
	"github.com/yetone/magpie/internal/sessions"
)

// The repository a shared call was made in (SharedCall.Repo; cheez_ai on
// X): its session's folder is looked up here, and what goes to the other
// computers is the repository's gitrepo.Key alone, never the folder.

// repoWait is how long a sync waits for folders not looked at before. One
// not answered by then is unsure, and its day put again once it is known.
var repoWait = 20 * time.Second

// inSession is a session as a call names it.
type inSession struct{ agent, id string }

// ran are the folders of the sessions in the days made last, for a sync
// every few minutes not to read the agents' sessions over; one whose folder
// no agent's files said has the time that was asked, and is asked again in
// an hour, or once the agents magpie may not read (unread) are others.
var ran struct {
	sync.Mutex
	in     map[inSession]string
	asked  map[inSession]time.Time
	unread []string
}

const askAgain = time.Hour

// folders are the folders the sessions of calls ran in: as the calls read
// from the agents' files (logs) say, else as the sessions themselves do
// (sessions.EachFolder).
func folders(days map[string][]SharedCall, since time.Time, logs []sessions.Call) map[inSession]string {
	ran.Lock()
	defer ran.Unlock()
	said, byID := map[inSession]string{}, map[string]string{}
	first := map[inSession]time.Time{}
	names := map[string]string{} // each agent as a call says it is
	for i := range logs {
		c := &logs[i]
		if c.Session == "" || c.Cwd == "" {
			continue
		}
		name, had := names[c.Agent]
		if !had {
			name = ReportedAs(c.Agent)
			names[c.Agent] = name
		}
		s := inSession{name, c.Session}
		if at, had := first[s]; !had || c.Time.Before(at) {
			first[s], said[s] = c.Time, c.Cwd
		}
	}
	for s, d := range said {
		// a call through magpie can have the session under another name
		// than its file's: Claude Desktop's Claude Code as claude
		if was, had := byID[s.id]; had && was != d {
			d = ""
		}
		byID[s.id] = d
	}
	if off := sessions.Unread(); !slices.Equal(off, ran.unread) {
		ran.asked, ran.unread = nil, off
	}
	now := time.Now()
	in, asked := map[inSession]string{}, map[inSession]time.Time{}
	agents := map[string]bool{}
	for _, calls := range days {
		for i := range calls {
			s := inSession{calls[i].Agent, calls[i].Session}
			if s.id == "" || in[s] != "" || !asked[s].IsZero() {
				continue
			}
			if d := ran.in[s]; d != "" {
				in[s] = d
			} else if d := said[s]; d != "" {
				in[s] = d
			} else if d := byID[s.id]; d != "" {
				in[s] = d
			} else if at := ran.asked[s]; !at.IsZero() && now.Sub(at) < askAgain {
				asked[s] = at
			} else {
				asked[s] = now
				agents[s.agent] = true
			}
		}
	}
	if len(agents) > 0 {
		sessions.EachFolder(since, agents, func(agent, id, folder string) {
			if s := (inSession{agent, id}); asked[s].Equal(now) {
				in[s] = folder
				delete(asked, s)
			}
		})
	}
	ran.in, ran.asked = in, asked
	return in
}

// FillRepos gives the calls of days, all since since, the repositories
// their sessions ran in, those having one already left as they are, and
// says which of the days have calls in a folder that may turn out to be in
// one (gitrepo.Keys' unsure), with those folders.
func FillRepos(days map[string][]SharedCall, since time.Time) (unsure map[string][]string) {
	bare := map[string][]SharedCall{}
	agents := map[string]bool{}
	for day, calls := range days {
		for i := range calls {
			if c := &calls[i]; c.Repo == "" && c.Session != "" {
				agents[c.Agent] = true
				bare[day] = calls
			}
		}
	}
	if len(agents) == 0 {
		return nil
	}
	in := map[inSession]string{}
	sessions.EachFolder(since, agents, func(agent, id, folder string) { in[inSession{agent, id}] = folder })
	return nameRepos(bare, in)
}

// nameRepos sets the repository of the calls of days by the folder each
// session ran in.
func nameRepos(days map[string][]SharedCall, in map[inSession]string) (unsure map[string][]string) {
	of := map[string]map[string]bool{} // each day's folders
	all := map[string]bool{}
	for day, calls := range days {
		for i := range calls {
			c := &calls[i]
			if d := in[inSession{c.Agent, c.Session}]; d != "" && c.Repo == "" {
				if of[day] == nil {
					of[day] = map[string]bool{}
				}
				of[day][d], all[d] = true, true
			}
		}
	}
	keys, no := repoKeys(all)
	unsure = map[string][]string{}
	for day, calls := range days {
		for i := range calls {
			if c := &calls[i]; c.Repo == "" {
				c.Repo = keys[in[inSession{c.Agent, c.Session}]]
			}
		}
		for d := range of[day] {
			if no[d] {
				unsure[day] = append(unsure[day], d)
			}
		}
		slices.Sort(unsure[day])
	}
	return unsure
}

// repoKeys are the repositories of folders, and which are unsure. Nobody
// has the page open, so a folder macOS would ask about is left unread.
func repoKeys(folders map[string]bool) (keys map[string]string, unsure map[string]bool) {
	if len(folders) == 0 {
		return nil, nil
	}
	dirs := make([]string, 0, len(folders))
	for d := range folders {
		dirs = append(dirs, d)
	}
	keys, no := gitrepo.Keys(gitrepo.Ask{Dirs: dirs, Said: sessions.Repositories(), Wait: repoWait})
	unsure = make(map[string]bool, len(no))
	for _, d := range no {
		unsure[d] = true
	}
	return keys, unsure
}

// ReposKnown are the days of unsure (FillRepos' answer) with a folder whose
// repository is known now.
func ReposKnown(unsure map[string][]string) (days []string) {
	all := map[string]bool{}
	for _, ds := range unsure {
		for _, d := range ds {
			all[d] = true
		}
	}
	keys, _ := repoKeys(all)
	for day, ds := range unsure {
		if slices.ContainsFunc(ds, func(d string) bool { return keys[d] != "" }) {
			days = append(days, day)
		}
	}
	slices.Sort(days)
	return days
}
