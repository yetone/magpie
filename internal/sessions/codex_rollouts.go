package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// rolloutDir is one folder's rollouts by thread id, made of a listing
// readDirectory keeps and made again only when it gives another.
type rolloutDir struct {
	dir    string
	listed []os.DirEntry
	ids    []rolloutID // by id, one id's in name order
}

type rolloutID struct{ id, name string }

// rolloutDirs are the folders' last, by path.
var rolloutDirs sync.Map // dir → *rolloutDir

func rolloutsOf(dir string) *rolloutDir {
	listed := readDirectory(dir)
	if len(listed) == 0 {
		rolloutDirs.Delete(dir)
		return &rolloutDir{dir: dir}
	}
	if v, ok := rolloutDirs.Load(dir); ok {
		if r := v.(*rolloutDir); len(r.listed) == len(listed) && &r.listed[0] == &listed[0] {
			return r
		}
	}
	r := &rolloutDir{dir: dir, listed: listed}
	for _, e := range listed {
		if m := rolloutName.FindStringSubmatch(e.Name()); m != nil {
			r.ids = append(r.ids, rolloutID{m[1], e.Name()})
		}
	}
	slices.SortStableFunc(r.ids, func(a, b rolloutID) int { return strings.Compare(a.id, b.id) })
	rolloutDirs.Store(dir, r)
	return r
}

// find is the folder's first rollout of thread id that isn't the one at
// not, "" when it has none.
func (r *rolloutDir) find(id, not string) string {
	i, _ := slices.BinarySearchFunc(r.ids, id, func(a rolloutID, id string) int { return strings.Compare(a.id, id) })
	for ; i < len(r.ids) && r.ids[i].id == id; i++ {
		if p := filepath.Join(r.dir, r.ids[i].name); p != not {
			return p
		}
	}
	return ""
}

// codexDays are a Codex folder's day folders as last looked through.
type codexDays struct {
	at   time.Time
	days []*rolloutDir
}

var codexDaysSeen sync.Map // sessions folder → *codexDays

// codexDaysFresh is how long the day folders aren't looked through again
// for: there is one for each day Codex was used, and a history's forks ask
// for their parents one after another. Only a rollout filed under another
// day than its thread's own can be missed so long; codexRolloutOf looks at
// the thread's own days, and at archived_sessions, every time.
var codexDaysFresh = 10 * time.Second

func codexDaysOf(sessions string) []*rolloutDir {
	if v, ok := codexDaysSeen.Load(sessions); ok {
		if c := v.(*codexDays); time.Since(c.at) < codexDaysFresh {
			return c.days
		}
	}
	c := &codexDays{at: time.Now()}
	dirs, _ := SessionGlob(filepath.Join(sessions, "*", "*", "*"))
	for _, d := range dirs {
		if r := rolloutsOf(d); len(r.ids) > 0 {
			c.days = append(c.days, r)
		}
	}
	codexDaysSeen.Store(sessions, c)
	return c.days
}

// codexRolloutOf is the rollout of thread id in the Codex folder that
// holds the rollout at path, "" when there is none. Codex files a rollout
// under sessions/YYYY/MM/DD, the local day it began, and a thread id is a
// UUIDv7, which carries that time: the days around it are looked in
// first, then every day, then archived_sessions.
//
// The folders' names are kept by thread id (rolloutsOf). Listed for every
// fork, a history of ~5k rollouts and ~5k archived ones held 4 cores for
// 30 s at a time, most of all for forks whose parent is gone, which look
// in every folder (huipeng on Discord).
func codexRolloutOf(path, id string) string {
	home := codexHomeOf(path)
	if home == "" || id == "" {
		return ""
	}
	sessions := filepath.Join(home, "sessions")
	if at, ok := uuidV7Time(id); ok {
		for _, d := range []int{0, -1, 1} {
			day := at.AddDate(0, 0, d).Local()
			if p := rolloutsOf(filepath.Join(sessions, day.Format("2006"), day.Format("01"), day.Format("02"))).find(id, path); p != "" {
				return p
			}
		}
	}
	for _, r := range codexDaysOf(sessions) {
		if p := r.find(id, path); p != "" {
			if _, err := os.Lstat(p); err == nil { // else archived or deleted since
				return p
			}
		}
	}
	return rolloutsOf(filepath.Join(home, "archived_sessions")).find(id, path)
}
