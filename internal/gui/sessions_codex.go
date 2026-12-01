package gui

import (
	"slices"

	"github.com/yetone/magpie/internal/sessions"
)

func addCodexModelEffort(s *sessions.Session, byThread map[string][]sessions.ModelEffort) {
	if s.Agent != "codex" {
		return
	}
	if s.Role == "" {
		s.Role = "unknown"
	}
	s.ModelEffort = slices.Clone(byThread[s.ID])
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
