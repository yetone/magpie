package sessions

import (
	"sort"
	"time"
)

// Each cache retains at most eight files and 8192 index entries.
// Recent sources take priority over idle windows, then compete by expected
// reparse cost (reparseCost). Cold-only historical Claude sources keep no
// window; an already retained idle window can use spare capacity. Codex
// still expires.
//
// A Codex window lives an hour past its file's last change, as a working
// Claude one does. At five minutes, the turn after any longer pause read
// the whole rollout again from its first line, for the summary and the
// calls alike (#4369: a 21 MB real rollout read whole for one line). The
// windows held are bounded as before (revisionFiles, revisionEntries,
// revisionActiveFiles): only how long an idle one is held grew, so the
// most held is what one working session held already.
const revisionIdle = time.Hour
const revisionFiles = 8
const revisionEntries = 8192

// A Codex session being written keeps its window even past the shared
// budget. Its index holds every call (about six entries each), so a session
// over ~1,400 calls lost it, and every append (each turn, each poll that
// read it) parsed the whole rollout again from its first line: a full core
// while Codex ran (yetone/magpie-releases#24). The full parse built the same
// index each time anyway, so keeping it costs no more at its peak. At most
// revisionActiveFiles such windows, each up to revisionActiveEntries, and
// only while the file changed in the last revisionIdle.
const revisionActiveFiles = 2
const revisionActiveEntries = 16 * revisionEntries

// A pause longer than five minutes must not demote a large working session
// behind tiny subagent logs. After an hour, recent work takes priority; idle
// Claude windows are not discarded unless that capacity is actually needed.
const revisionWorking = time.Hour

// revisionHot is the youngest age reparseCost counts: a file written in
// the last minute is as likely to be written again as one written now.
const revisionHot = time.Minute

// reparseCost is what losing c's window is expected to cost: its size, as
// a lost window reads the file again from its first line on its next
// change, over its age, as how soon that change is likely. Size alone
// ranked eight larger sessions idle for twenty minutes ahead of the one
// being written: with fifteen Claude Code sessions open, a 109 MB one
// lost its window and was read whole again on every line it got (62 ms
// a line; parses were a fifth of magpie's CPU while it ran).
func (c revisionCandidate) reparseCost(now time.Time) float64 {
	age := now.UnixNano() - c.mod
	if age < int64(revisionHot) {
		age = int64(revisionHot)
	}
	return float64(c.size) / float64(age)
}

func workingRevision(mod int64, now time.Time) bool {
	return mod >= now.Add(-revisionWorking).UnixNano()
}

func recentRevision(mod int64, weight int, now time.Time) bool {
	return weight > 0 && weight <= revisionActiveEntries && mod >= now.Add(-revisionIdle).UnixNano()
}

func (s *codexUsageState) weight() int {
	if s == nil {
		return 0
	}
	return len(s.Entries) + len(s.Intervals) + len(s.Responses) + len(s.Models) + len(s.Compactions) + len(s.CounterBases)
}
func (s *claudeUsageState) weight() int {
	if s == nil {
		return 0
	}
	if w := s.weighed.Load(); w > 0 {
		return int(w - 1)
	}
	n := s.countWeight()
	s.weighed.Store(int64(n) + 1)
	return n
}

func (s *claudeUsageState) countWeight() int {
	n := len(s.Messages)
	for _, branches := range s.Messages {
		for _, m := range branches {
			n += 1 + len(m.Previous) + len(m.Tools) + len(m.Blocks)
			for _, tool := range m.Tools {
				n += len(tool.Previous)
			}
			if n > revisionEntries {
				return n
			}
		}
	}
	return n
}
func (s *state) revisionWeight() int { return s.Codex.weight() + s.Claude.weight() }
func (s *state) withoutRevisions() *state {
	if s.Codex == nil && s.Claude == nil {
		return s
	}
	c := *s
	c.Codex, c.Claude = nil, nil
	return &c
}
func (s *callFile) revisionWeight() int {
	if s.CX == nil {
		return s.Claude.weight()
	}
	return s.Claude.weight() + s.CX.Usage.weight() + len(s.CX.Contexts) + len(s.CX.Turns) + len(s.CX.Timings)
}
func (s *callFile) withoutRevisions() *callFile {
	if s.CX == nil && s.Claude == nil {
		return s
	}
	c := *s
	c.CX, c.Claude = nil, nil
	return &c
}

type revisionCandidate struct {
	path    string
	mod     int64
	weight  int
	size    int64
	bounded bool
}

func (c revisionCandidate) eligible(now time.Time) bool {
	if c.bounded {
		return c.weight > 0 && c.weight <= claudeRevisionEntries
	}
	return recentRevision(c.mod, c.weight, now)
}

// Called with mu held. Reserve only windows already in memory or about to be
// parsed; an unchanged disk-only summary must not take a phantom cache slot.
func summaryRevisionWindows(todo []file, now time.Time) map[string]bool {
	candidates := make(map[string]revisionCandidate)
	for path, s := range cache {
		if s.Claude != nil {
			candidates[path] = revisionCandidate{path: path, mod: s.Mod, weight: claudeRevisionEntries, size: s.Size, bounded: true}
		}
	}
	for _, f := range todo {
		_, retained := candidates[f.path]
		if parserFor(f.agent).claude && (retained || workingRevision(f.mod.UnixNano(), now)) {
			candidates[f.path] = revisionCandidate{path: f.path, mod: f.mod.UnixNano(), weight: claudeRevisionEntries, size: f.size, bounded: true}
		}
	}
	ranked := make([]revisionCandidate, 0, len(candidates))
	for _, c := range candidates {
		ranked = append(ranked, c)
	}
	return retainedRevisions(ranked, now)
}

func retainedRevisions(candidates []revisionCandidate, now time.Time) map[string]bool {
	sort.Slice(candidates, func(i, j int) bool {
		recentI, recentJ := workingRevision(candidates[i].mod, now), workingRevision(candidates[j].mod, now)
		if recentI != recentJ {
			return recentI
		}
		if ci, cj := candidates[i].reparseCost(now), candidates[j].reparseCost(now); ci != cj {
			return ci > cj
		}
		if candidates[i].mod != candidates[j].mod {
			return candidates[i].mod > candidates[j].mod
		}
		return candidates[i].path < candidates[j].path
	})
	keep := map[string]bool{}
	used, active := 0, 0
	for _, c := range candidates {
		if !c.eligible(now) || len(keep) == revisionFiles {
			continue
		}
		if !c.bounded && c.weight > revisionEntries {
			// an active Codex session past the shared budget: outside it
			if active < revisionActiveFiles {
				keep[c.path] = true
				active++
			}
			continue
		}
		if used+c.weight > revisionEntries {
			continue
		}
		keep[c.path] = true
		used += c.weight
	}
	return keep
}

// Called with mu held. Replace snapshots instead of mutating them: a parser
// may still be reading the previous snapshot outside the metadata lock.
func trimSummaryRevisions(now time.Time) {
	var candidates []revisionCandidate
	for path, s := range cache {
		if n := s.revisionWeight(); n > 0 {
			candidates = append(candidates, revisionCandidate{path: path, mod: s.Mod, weight: n, size: s.Size, bounded: s.Claude != nil})
		}
	}
	keep := retainedRevisions(candidates, now)
	for _, c := range candidates {
		if !keep[c.path] {
			cache[c.path] = cache[c.path].withoutRevisions()
		}
	}
}

// windowMayStay says whether a Claude file's window, read from disk for
// st, could stay in memory once trimCallRevisions has run: in the row
// cache's windows, or for a source reader (ReadCallSource, which takes the
// file out of the row cache again) in the continuations'. retainedRevisions
// ranks by work, size and time, never by weight, so a window that would
// not stay at the least weight stays at none. A rebuild of the request
// cache read and decoded every Claude session's kept window (~0.9 GB of
// its ~3.4 GB allocated) to keep eight. A window left on disk is read when
// its file changes (readCalls' prepareCalls).
func windowMayStay(st *callFile, source bool) bool {
	if st == nil || st.Claude != nil || !ccCallAgent(st.Agent) {
		return true
	}
	pool := []revisionCandidate{{path: st.Path, mod: st.Mod, weight: 1, size: st.Size, bounded: true}}
	callsMu.Lock()
	if source {
		for path, entry := range callContinuations {
			if path != st.Path {
				pool = append(pool, revisionCandidate{path: path, mod: entry.state.Mod, weight: entry.state.revisionWeight(), size: entry.state.Size, bounded: entry.state.Claude != nil})
			}
		}
	} else {
		for path, s := range callCache {
			if n := s.revisionWeight(); n > 0 && path != st.Path {
				pool = append(pool, revisionCandidate{path: path, mod: s.Mod, weight: n, size: s.Size, bounded: s.Claude != nil})
			}
		}
	}
	callsMu.Unlock()
	return retainedRevisions(pool, time.Now())[st.Path]
}

// Called with callsMu held. The row cache and compact continuation cache have
// independent fixed bounds. A disk shard without a window stays disk-only.
func trimCallRevisions(now time.Time) {
	var candidates []revisionCandidate
	for path, s := range callCache {
		if n := s.revisionWeight(); n > 0 {
			candidates = append(candidates, revisionCandidate{path: path, mod: s.Mod, weight: n, size: s.Size, bounded: s.Claude != nil})
		}
	}
	keep := retainedRevisions(candidates, now)
	for _, c := range candidates {
		if !keep[c.path] {
			callCache[c.path] = callCache[c.path].withoutRevisions()
		}
	}
	candidates = candidates[:0]
	for path, entry := range callContinuations {
		candidates = append(candidates, revisionCandidate{path: path, mod: entry.state.Mod, weight: entry.state.revisionWeight(), size: entry.state.Size, bounded: entry.state.Claude != nil})
	}
	keep = retainedRevisions(candidates, now)
	order := callContinuationOrder[:0]
	for _, path := range callContinuationOrder {
		if keep[path] {
			order = append(order, path)
		} else {
			delete(callContinuations, path)
		}
	}
	callContinuationOrder = order
}
