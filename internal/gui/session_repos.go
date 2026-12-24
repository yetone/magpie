package gui

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gitrepo"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// The Sessions tab counts a repository once, whichever clone or worktree of
// it a session ran in, and its Projects chart the other computers' use of
// it too (cheez_ai on X).

// reposWait is how long a read of the page waits for folders not looked at
// before, and for the other computers' days not summed up yet. What isn't
// in by then is there at a later poll.
var reposWait = time.Second

// statsFolders are the folders of a range's sessions, kept while its Stats
// are the same (statsForGen's gen): every poll asks for them.
var statsFolders struct {
	sync.Mutex
	of map[uint64][]string
}

func foldersOf(st sessions.Stats, gen uint64) []string {
	statsFolders.Lock()
	dirs, ok := statsFolders.of[gen]
	statsFolders.Unlock()
	if ok {
		return dirs
	}
	in := map[string]bool{}
	for _, d := range st.Days {
		for i := range d.Usage {
			in[d.Usage[i].Cwd] = true
		}
		for i := range d.Active {
			in[d.Active[i].Cwd] = true
		}
	}
	for i := range st.Sessions {
		in[st.Sessions[i].Cwd] = true
	}
	delete(in, "")
	dirs = slices.Sorted(maps.Keys(in))
	statsFolders.Lock()
	defer statsFolders.Unlock()
	if statsFolders.of == nil || len(statsFolders.of) >= statsMemoMost {
		statsFolders.of = map[uint64][]string{}
	}
	statsFolders.of[gen] = dirs
	return dirs
}

// sessionRepos are the repositories (gitrepo.Key) the folders of st's
// sessions are in, by folder. One repository has one spelling: a host takes
// GitHub.com/O/R and github.com/o/r for the same.
func sessionRepos(st sessions.Stats, gen uint64) map[string]string {
	repos, _ := gitrepo.Keys(gitrepo.Ask{Dirs: foldersOf(st, gen), Said: sessions.Repositories(), Wait: reposWait, Open: true})
	one := map[string]string{}
	for _, k := range repos {
		l := strings.ToLower(k)
		if was, had := one[l]; !had || k < was {
			one[l] = k
		}
	}
	for d, k := range repos {
		repos[d] = one[strings.ToLower(k)]
	}
	return repos
}

// foldersIn are the folders of st's sessions in repo.
func foldersIn(st sessions.Stats, gen uint64, repo string) []string {
	var in []string
	for d, k := range sessionRepos(st, gen) {
		if strings.EqualFold(k, repo) {
			in = append(in, d)
		}
	}
	slices.Sort(in)
	return in
}

// othersUse is what the other computers spent in repositories over a
// range, each computer by its name; stamp changes when it may have.
type othersUse struct {
	use   []usage.RepoUse
	stamp string
}

func otherSessions(st sessions.Stats, days int, repos map[string]string) othersUse {
	from := st.From
	if days <= 0 { // every day, not those since this computer's first
		from = ""
	}
	use, stamp, ok := usage.OthersRepoUse(from, st.To, reposWait)
	if !ok || len(use) == 0 {
		return othersUse{stamp: stamp}
	}
	one := map[string]string{}
	for _, k := range repos {
		one[strings.ToLower(k)] = k
	}
	names := usage.ComputerNames()
	h := sha256.New()
	fmt.Fprintln(h, stamp)
	for i := range use {
		u := &use[i]
		if n := names[u.Computer]; n != "" {
			u.Computer = n
		}
		l := strings.ToLower(u.Repo)
		if one[l] == "" {
			one[l] = u.Repo
		}
		u.Repo = one[l]
		fmt.Fprintln(h, u.Computer, u.Repo)
	}
	return othersUse{use, fmt.Sprintf("%x", h.Sum(nil))}
}

// letGoRepos lets go of what the page's reads kept of them.
func letGoRepos() {
	statsFolders.Lock()
	statsFolders.of = nil
	statsFolders.Unlock()
	gitrepo.Rest()
	usage.ForgetOthersRepoUse()
}
