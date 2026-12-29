package sessions

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gitrepo"
)

// repositoriesFor is how long Repositories' answer is kept: Codex writes
// its database on every turn.
const repositoriesFor = time.Minute

// repositories is what the agents' files last said. It is held while they
// are read, so by nobody a page waits on for long: a database that is
// locked is given up on after a second.
var repositories struct {
	sync.Mutex
	at    time.Time
	of    map[string]string
	codex map[string]codexRepositories // by database
}

// codexRepositories is what one of Codex's state databases says of its
// threads' folders, as it was at stamp.
type codexRepositories struct {
	stamp string
	of    map[string]string
}

// grokRepositories keeps the folder and the remotes of each Grok session.
var grokRepositories listMemo[grokRemotes]

type grokRemotes struct {
	Info struct {
		Cwd string `json:"cwd"`
	} `json:"info"`
	Remotes []string `json:"git_remotes"`
}

// Repositories are the repositories the agents wrote down beside their
// sessions, by the folder a session ran in, each a gitrepo.Key: Codex keeps
// a thread's remote in its state database and Grok a session's in its
// summary. That tells of a folder gone since, or one that isn't to be
// opened. An address Key doesn't take says nothing. The map isn't written.
func Repositories() map[string]string {
	r := &repositories
	r.Lock()
	defer r.Unlock()
	if r.of != nil && time.Since(r.at) < repositoriesFor {
		return r.of
	}
	of := map[string]string{}
	if Reads("grok") {
		sums := grokRepositories.round()
		paths, _ := filepath.Glob(filepath.Join(GrokDir(), "sessions", "*", "*", "summary.json"))
		for _, p := range paths {
			fi, err := os.Stat(p)
			if err != nil {
				continue
			}
			s, _ := sums.get(p, fi.Size(), fi.ModTime(), func() (s grokRemotes, ok bool) {
				b, err := os.ReadFile(p)
				return s, err == nil && json.Unmarshal(b, &s) == nil
			})
			if k := onlyKey(s.Remotes); k != "" {
				of[s.Info.Cwd] = k
			}
		}
		sums.done()
	}
	codex := map[string]codexRepositories{}
	if Reads("codex") {
		for _, home := range CodexDirs() {
			for _, p := range codexStateDBs(home) {
				stamp := ""
				for _, f := range []string{p, p + "-wal"} {
					if fi, err := os.Stat(f); err == nil {
						stamp += fmt.Sprintf("%d.%d;", fi.ModTime().UnixNano(), fi.Size())
					}
				}
				c, had := r.codex[p]
				if !had || c.stamp != stamp {
					// one that can't be read now says what it said before
					if said, err := codexThreadRepositories(p); err == nil {
						c = codexRepositories{stamp, said}
					}
				}
				codex[p] = c
				maps.Copy(of, c.of)
			}
		}
	}
	delete(of, "")
	r.at, r.of, r.codex = time.Now(), of, codex
	return of
}

// onlyKey is the repository the remotes are all of, "" when they are of
// several: which is origin isn't said.
func onlyKey(remotes []string) string {
	key := ""
	for _, u := range remotes {
		k := gitrepo.Key(u)
		if k == "" {
			continue
		}
		if key != "" && k != key {
			return ""
		}
		key = k
	}
	return key
}

// codexThreadRepositories are the repositories a state database gives its
// threads' folders, a folder's latest thread's. A database of a Codex that
// didn't write them says none.
func codexThreadRepositories(path string) (map[string]string, error) {
	db, err := sql.Open("sqlite", sqliteURL(path, "mode=ro&_pragma=busy_timeout(1000)"))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	of := map[string]string{}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('threads') WHERE name IN ('cwd', 'git_origin_url')`).Scan(&n); err != nil {
		return nil, err
	}
	if n < 2 {
		return of, nil
	}
	rs, err := db.Query(`SELECT cwd, git_origin_url FROM threads WHERE git_origin_url <> '' ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	keys := map[string]string{} // by address
	for rs.Next() {
		var cwd, u string
		if err := rs.Scan(&cwd, &u); err != nil {
			return nil, err
		}
		k, had := keys[u]
		if !had {
			k = gitrepo.Key(u)
			keys[u] = k
		}
		if k != "" {
			of[cwd] = k
		}
	}
	return of, rs.Err()
}

// EachFolder tells each the folder every session of the agents ran in, by
// every id a request can name the session by (EachGatewayKey). Of the files
// not read yet only those changed since since are, so that a computer whose
// Sessions tab nobody opens doesn't read its whole history.
func EachFolder(since time.Time, agents map[string]bool, each func(agent, id, folder string)) {
	// whose files hold an agent's sessions, where they aren't its own
	as := map[string][]string{}
	for a := range agents {
		as[a] = append(as[a], a)
		switch a {
		case "pi":
			as["raft"] = append(as["raft"], a)
		case "claude-desktop":
			as["claude"] = append(as["claude"], a)
		case "cindy":
			as["codex"], as["agy"] = append(as["codex"], a), append(as["agy"], a)
		}
	}
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	all := allFiles()
	_, done := readFor(all, func(f *file) bool { return as[f.agent] != nil && !f.changedTime().Before(since) }, false)
	defer done()
	for _, fs := range groupFiles(all).lists {
		names := as[fs[0].agent]
		if names == nil {
			continue
		}
		folder := ""
		for _, f := range fs {
			if st := cache[f.path]; f.main && st != nil && st.Cwd != "" {
				folder = st.Cwd
				break
			}
		}
		if folder == "" {
			continue
		}
		id := sessionID(fs)
		s := Session{Agent: fs[0].agent, ID: id, Subs: subIDs(fs, id)}
		EachGatewayKey(&s, func(_, id string) bool {
			for _, a := range names {
				each(a, id, folder)
			}
			return true
		})
	}
}
