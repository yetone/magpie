package agent

import (
	"sync"

	"github.com/yetone/magpie/internal/provider"
)

// movesMadeBy is the stash's record of the version whose app made
// start-up's moves before its window.
const movesMadeBy = "start.moves"

// moves holds the ones a start left for behind the window (StartMoves).
var moves struct {
	sync.Mutex
	left bool
}

// StartMoves brings what older versions wrote into the agents' files up to
// what this one reads (MoveOld), and the providers saved on a
// subscription's id off it (MoveOffAccountIDs), at start-up.
//
// Nothing is left to move on nearly every start, and finding that out
// builds the whole list of agents, which the app's window waited for. So
// an app that already ran as this version leaves MoveOld to MakeMoves,
// behind the window; a file an older magpie wrote since then, or a backup
// put back, is moved there. The first start of a version makes the moves
// first, as every command does: the page never shows a name from before
// them. So does a start with a provider to move off a subscription's id,
// whose agents are found by the names MoveOld writes.
func StartMoves(version string, window bool) {
	if window && unstashPeek(movesMadeBy) == version && len(provider.OnAccountIDs()) == 0 {
		moves.Lock()
		moves.left = true
		moves.Unlock()
		return
	}
	MoveOld()
	MoveOffAccountIDs()
	if window {
		stash(map[string]string{movesMadeBy: version})
	}
}

// MakeMoves makes the moves StartMoves left, once. Whatever writes the
// agents' files by itself as the app starts (SyncCatalog, RewireOnStart)
// calls it first, so no two of them write one file at a time.
func MakeMoves() {
	moves.Lock()
	defer moves.Unlock()
	if !moves.left {
		return
	}
	moves.left = false
	// the providers and settings read once for every agent's fields
	defer provider.Hold()()
	MoveOld()
}

// startAgents is the agents the moves look in: local, a var so a test can
// count how often the list is built.
var startAgents = local

// MoveOld makes the moves in the agents' files: the names from before
// magpie was called magpie (renameLegacy), then Cursor's and Antigravity's
// ids at an effort (moveEfforts: cursor/grok-4.7-low → cursor/grok-4.7,
// antigravity/gemini-3.7-flash-high → antigravity/gemini-3.7-flash). The
// list of agents is built once for them all, and again only after one
// that wrote: what fields an agent has can hang on what its file says.
func MoveOld() {
	agents := startAgents()
	for _, move := range []func([]*Agent) bool{
		renameLegacy,
		func(as []*Agent) bool { return moveEfforts(as, "cursor", provider.CursorBase) },
		func(as []*Agent) bool { return moveEfforts(as, "antigravity", provider.AntigravityBase) },
	} {
		if move(agents) {
			agents = startAgents()
		}
	}
}
