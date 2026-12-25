package gui

import (
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// codexEffortOf and codexEffortHas are usage's, held by tests.
var (
	codexEffortOf  = usage.CodexModelEffort
	codexEffortHas = usage.CodexModelEffortHas
)

// effortFirstWait is how long a Sessions answer waits for a period's first
// Codex effort before it goes without it.
var effortFirstWait = 2 * time.Second

// effortFirsts are the periods whose first effort is being built for a page.
var effortFirsts struct {
	sync.Mutex
	m map[usage.Period]chan struct{}
}

// effortAsked is whether r's answer is to name each Codex thread's models
// and effort (model_effort): not with ?effort=0, which magpie's own pages
// say, as they draw none of it. Building it reads every call in the
// request index, and its answer and the parts it reads were ~19 of the
// ~99 MB the main process held while the Sessions page was open.
func effortAsked(r *http.Request) bool { return r.URL.Query().Get("effort") != "0" }

// codexEffortNow is p's Codex effort for a page's answer, or nil while
// its first is built. That first is the ledger of all history: after an
// update that re-keys the request index (rowSource), every call file is
// read again for it, and a first Sessions open on a long history waited
// minutes for it (Norethcy on X). The page is answered without the
// effort meanwhile, and a later ask has it (listTag.effort).
//
// It isn't begun while the warm-up is under way, in turn with the pages'
// reads (coldTurns); once that is over it is begun here, and waited for at
// most effortFirstWait. magpie's own pages don't ask for it (effortAsked).
func codexEffortNow(p usage.Period) map[string][]sessions.ModelEffort {
	if codexEffortHas(p) {
		return codexEffortOf(p)
	}
	if coldTurnsTaken && !coldTurns.over.Load() {
		return nil
	}
	effortFirsts.Lock()
	done := effortFirsts.m[p]
	if done == nil {
		done = make(chan struct{})
		if effortFirsts.m == nil {
			effortFirsts.m = map[usage.Period]chan struct{}{}
		}
		effortFirsts.m[p] = done
		go func() {
			defer func() {
				effortFirsts.Lock()
				delete(effortFirsts.m, p)
				effortFirsts.Unlock()
				close(done)
			}()
			underTightGC(func() { codexEffortOf(p) })
		}()
	}
	effortFirsts.Unlock()
	t := time.NewTimer(effortFirstWait)
	defer t.Stop()
	select {
	case <-done:
		return codexEffortOf(p)
	case <-t.C:
		return nil
	}
}

func addCodexModelEffort(s *sessions.Session, byThread map[string][]sessions.ModelEffort) {
	seenCodexModelEffort(s, byThread)
	if s.Agent == "codex" {
		s.ModelEffort = slices.Clone(s.ModelEffort)
	}
}

// seenCodexModelEffort is addCodexModelEffort with byThread's own list, for
// a row that is only read.
func seenCodexModelEffort(s *sessions.Session, byThread map[string][]sessions.ModelEffort) {
	if s.Agent != "codex" {
		return
	}
	if s.Role == "" {
		s.Role = "unknown"
	}
	s.ModelEffort = byThread[s.ID]
}

// addCodexSummaryModelEffort gives a top row its conversation's models
// and efforts: its subagent threads are summed into it (Threads), as
// their tokens are.
func addCodexSummaryModelEffort(s *sessions.Summary, byThread map[string][]sessions.ModelEffort) {
	if s.Agent != "codex" {
		return
	}
	if s.Role == "" {
		s.Role = "unknown"
	}
	ids := s.Threads()
	if len(ids) == 1 {
		s.ModelEffort = slices.Clone(byThread[s.ID])
		return
	}
	rows := make([][]sessions.ModelEffort, len(ids))
	for i, id := range ids {
		rows[i] = byThread[id]
	}
	s.ModelEffort = sessions.SumModelEffort(rows...)
}
