package memdistill

import (
	"slices"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/sessions"
)

// Memories found before a program's words were told from the user's
// (#9006) may rest on an orchestrator's prompt, a scheduled task's or a
// headless run's, read as the user's: a profile, a rule, a fact everyone
// is given. Mark finds them once and tags them memory.Automated, so the
// Memory tab's search lists them and the user archives what they don't
// want. Nothing is deleted, archived or moved for them: what the user
// kept, or another conversation confirmed, stays where it is.

// marks is the pass Mark makes; State.Marked below it runs it again.
const marks = 1

// markListed is how many of the latest sessions Mark looks for a memory's
// own in: more than a run reads (Listed), so what was read before the
// listing moved on is found too.
const markListed = 5000

// marked are the agents whose files say what wrote a user turn
// (sessions.Part.By); a memory from any other's is left as it is.
var marked = []string{"claude", "codex"}

var markList = func() []sessions.Session { return sessions.List(markListed) }

// Mark tags memory.Automated each memory distilled from words a program
// wrote, as the session it came from says now: its quote is in a
// program's turn and no user's, or, with no quote found, no user wrote in
// that session at all. n is how many it tagged. A session not found on
// this computer, or not read, leaves its memories as they are. It records
// the pass in distill.json, so it runs once.
func Mark() (n int, err error) {
	ms, _, err := memory.All()
	if err != nil {
		return 0, err
	}
	need := map[string]bool{}
	for _, m := range ms {
		if m.Origin != memory.FromInferred {
			continue
		}
		for _, src := range m.Sources {
			if src.By == "" && src.Session != "" && slices.Contains(marked, src.Agent) {
				need[src.Agent+"/"+src.Session] = true
			}
		}
	}
	their := map[string]words{}
	if len(need) > 0 {
		for _, s := range markList() {
			if !need[key(s)] || s.Gateway {
				continue
			}
			tr, err := read(s)
			if err != nil {
				continue
			}
			their[key(s)] = said(tr)
		}
	}
	n, err = memory.MarkDriven(func(src memory.Source) string {
		w, ok := their[src.Agent+"/"+src.Session]
		if !ok {
			return ""
		}
		if by, ok := w.whose(bare(src.Quote)); ok {
			return by
		}
		if w.user == "" {
			return w.by
		}
		return ""
	})
	if err != nil {
		return n, err
	}
	_, err = change(func(s *State) { s.Marked = marks })
	return n, err
}
