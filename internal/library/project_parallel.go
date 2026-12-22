package library

import (
	"os"
	"runtime"
	"strings"
	"sync"
)

// syncWorkersFn is syncWorkers; tests swap it to force bounded parallelism
// regardless of runner CPU count.
var syncWorkersFn = syncWorkers

// syncWorkers caps project/worktree filesystem concurrency so foreground
// syncs saturate metadata I/O without spiking CPU or AV contention, and
// background KeepLinked runs stay unobtrusive.
func syncWorkers(background bool) int {
	return syncWorkersForCPU(runtime.NumCPU(), background)
}

func syncWorkersForCPU(numCPU int, background bool) int {
	if background {
		if numCPU <= 2 {
			return 1
		}
		return 2
	}
	n := numCPU / 2
	if n < 1 {
		return 1
	}
	if n > 6 {
		return 6
	}
	return n
}

// runBounded executes n independent tasks using up to workers goroutines.
// When workers <= 1 or n <= 1 it runs inline with no goroutines. Any panic
// in a worker is recovered, all workers finish, and the first panic is
// re-panicked on the caller goroutine.
func runBounded(n, workers int, fn func(i int)) {
	if n <= 0 {
		return
	}
	if workers <= 1 || n == 1 {
		for i := range n {
			fn(i)
		}
		return
	}
	if workers > n {
		workers = n
	}
	ch := make(chan int, n)
	for i := range n {
		ch <- i
	}
	close(ch)

	var (
		wg        sync.WaitGroup
		panicMu   sync.Mutex
		panicked  bool
		firstPVal any
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					panicMu.Lock()
					if !panicked {
						panicked = true
						firstPVal = r
					}
					panicMu.Unlock()
				}
				wg.Done()
			}()
			for i := range ch {
				fn(i)
			}
		}()
	}
	wg.Wait()
	if panicked {
		panic(firstPVal)
	}
}

// runWithPool executes n independent tasks using the current goroutine plus
// any immediately available slots from sem (never blocking on sem, so nested
// calls such as syncProjects -> syncTrees cannot deadlock). Any panic in a
// helper worker is recovered and re-panicked on the caller goroutine once
// all helpers have released their slots.
func runWithPool(n int, sem chan struct{}, fn func(i int)) {
	if n <= 0 {
		return
	}
	if n == 1 || sem == nil || cap(sem) <= 1 {
		for i := range n {
			fn(i)
		}
		return
	}
	ch := make(chan int, n)
	for i := range n {
		ch <- i
	}
	close(ch)

	var (
		wg        sync.WaitGroup
		panicMu   sync.Mutex
		panicked  bool
		firstPVal any
	)
	// Always wait for spawned helpers (releasing their sem slots) even if the
	// caller itself panics while draining ch.
	defer wg.Wait()

	// Spawn helpers only for immediately free slots; the caller itself also
	// drains ch so progress is always guaranteed even when all slots are busy.
	for spawned := 0; spawned < n-1; spawned++ {
		select {
		case sem <- struct{}{}:
			wg.Add(1)
			go func() {
				defer func() {
					if r := recover(); r != nil {
						panicMu.Lock()
						if !panicked {
							panicked = true
							firstPVal = r
						}
						panicMu.Unlock()
					}
					<-sem
					wg.Done()
				}()
				for i := range ch {
					fn(i)
				}
			}()
		default:
			spawned = n // no free slot right now
		}
	}
	for i := range ch {
		fn(i)
	}
	wg.Wait()
	if panicked {
		panic(firstPVal)
	}
}

// prewarmProjectHashes computes l.libHash once per unique copied library
// skill referenced by projects so concurrent project/worktree workers never
// hash the same source skill twice.
func (l *Library) prewarmProjectHashes(workers int) {
	seen := map[string]bool{}
	var names []string
	addSkill := func(name string) {
		if seen[name] {
			return
		}
		if s := l.skill(name); s == nil || s.Dangling {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	for _, p := range l.Projects {
		for name, agents := range p.Skills {
			if p.Copy || anyProjectCopy(agents) {
				addSkill(name)
			}
		}
		for pname, agents := range p.Plugins {
			b := l.plugin(pname)
			if b == nil || b.Off {
				continue
			}
			if p.Copy || anyProjectCopy(agents) {
				for _, n := range b.Skills {
					if s := l.skill(n); s != nil && s.Bundle == b.Name {
						addSkill(n)
					}
				}
			}
		}
	}
	runBounded(len(names), workers, func(i int) {
		l.libHash(names[i])
	})
}

func anyProjectCopy(agents []string) bool {
	for _, id := range agents {
		if projectCopies(id) {
			return true
		}
	}
	return false
}

// projectsUseSpecAgents reports whether any project (directly or through an
// enabled plugin) assigns a skill to an agent that requires specNames.
func (l *Library) projectsUseSpecAgents() bool {
	hasSpec := func(agents []string) bool {
		for _, id := range agents {
			if specAgents[id] {
				return true
			}
		}
		return false
	}
	for _, p := range l.Projects {
		for _, agents := range p.Skills {
			if hasSpec(agents) {
				return true
			}
		}
		for pname, agents := range p.Plugins {
			b := l.plugin(pname)
			if b == nil || b.Off || len(b.Skills) == 0 {
				continue
			}
			if hasSpec(agents) {
				return true
			}
		}
	}
	return false
}

// projectRepoGroups groups project indices that share a git repository (or
// refer to the same folder) so projects sharing .git/info/exclude or worktree
// folders stay serialized while independent repositories run concurrently.
func projectRepoGroups(projects []*Project) [][]int {
	return projectRepoGroupsForOS(projects, runtime.GOOS == "windows" || runtime.GOOS == "darwin")
}

func projectRepoGroupsForOS(projects []*Project, foldCase bool) [][]int {
	type repoGroup struct {
		indices []int
		isGit   bool
		fi      os.FileInfo
	}
	byKey := map[string]int{}
	var groups []repoGroup
	for i, p := range projects {
		statPath := realDir(p.Dir)
		isGit := false
		prefix := "dir:"
		if g, ok := gitOf(p.Dir); ok {
			statPath = realDir(g.Common)
			isGit = true
			prefix = "git:"
		}
		norm := statPath
		if foldCase {
			norm = strings.ToLower(norm)
		}
		key := prefix + norm
		if gi, ok := byKey[key]; ok {
			groups[gi].indices = append(groups[gi].indices, i)
			continue
		}
		fi, err := os.Stat(statPath)
		matched := -1
		if err == nil {
			for gi := range groups {
				if groups[gi].isGit == isGit && groups[gi].fi != nil && os.SameFile(fi, groups[gi].fi) {
					matched = gi
					break
				}
			}
		}
		if matched >= 0 {
			byKey[key] = matched
			groups[matched].indices = append(groups[matched].indices, i)
			continue
		}
		byKey[key] = len(groups)
		groups = append(groups, repoGroup{indices: []int{i}, isGit: isGit, fi: fi})
	}
	out := make([][]int, len(groups))
	for i := range groups {
		out[i] = groups[i].indices
	}
	return out
}
