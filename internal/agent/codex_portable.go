package agent

import (
	"context"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// A Codex conversation magpie compacted can't go on once Codex talks to
// OpenAI itself, unless its rollout is written portable
// (sessions.PortCodexRollouts, LukeMa on X): done while magpie runs, for
// the threads no Codex has open, and again as magpie lets Codex go (quit,
// Disconnect), for those it has just let go. Once Codex no longer goes
// through magpie, magpie's reasoning items are written so too
// (sessions.PortCodexRolloutsLeft): OpenAI won't take a thread holding
// one as the base of its next turn (hentulong on X).

// codexPortEvery is how often a running magpie makes the rollouts written
// since portable; codexPortAfter how long after it starts it first does.
var codexPortEvery, codexPortAfter = 10 * time.Minute, 2 * time.Minute

// codexPortUnwire is how long Disconnect spends on it; what is left is
// done by the next pass.
const codexPortUnwire = 3 * time.Second

// portCodexHome makes the rollouts of the Codex home dir portable, for
// up to d; left says Codex no longer goes through magpie.
func portCodexHome(dir string, d time.Duration, left bool) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	port := sessions.PortCodexRollouts
	if left {
		port = sessions.PortCodexRolloutsLeft
	}
	res, err := port(ctx, dir)
	if err != nil {
		log.Println("codex rollouts:", err)
	}
	switch {
	case !portNews(dir, res):
	case len(res.Held) == 0:
		// "0 left while a Codex has them open" read as one more line of
		// the loop (plugins#1747)
		log.Printf("codex rollouts: %d written portable", len(res.Rewritten))
	default:
		log.Printf("codex rollouts: %d written portable, %d left while a Codex has them open", len(res.Rewritten), len(res.Held))
	}
}

// portHeld is, by Codex home, the rollouts the last pass left while a
// Codex had them open.
var portHeld = struct {
	sync.Mutex
	by map[string]string
}{by: map[string]string{}}

// portNews says whether a pass over dir did something the log hasn't
// said: wrote a rollout, or left other rollouts open than the pass
// before. A thread open in a Codex for hours is tried again each pass,
// and was said again each ten minutes (plugins#1747). A pass that didn't
// look at everything (another magpie's pass had the lock, or its time
// ran out) knows only part of what is open, and leaves what the log
// said as it was: taken as nothing open, the next pass said it again.
func portNews(dir string, res sessions.CodexPort) bool {
	if !res.Done {
		return len(res.Rewritten) > 0
	}
	held := strings.Join(slices.Sorted(slices.Values(res.Held)), "\n")
	portHeld.Lock()
	before, seen := portHeld.by[dir]
	portHeld.by[dir] = held
	portHeld.Unlock()
	return len(res.Rewritten) > 0 || held != "" && (!seen || held != before)
}

// PortCodexRollouts makes this machine's Codex rollouts portable, for up
// to d: as magpie quits.
func PortCodexRollouts(d time.Duration) {
	if home, err := os.UserHomeDir(); err == nil {
		portCodexHome(here(home).codexHome(), d, codexLeft(home))
	}
}

// codexLeft says this machine's Codex doesn't go through magpie: neither
// routed to it nor failing over by it.
func codexLeft(home string) bool {
	a := codex(home)
	return !(a.Routed != nil && a.Routed()) && !(a.FailingOver != nil && a.FailingOver())
}

// KeepCodexRolloutsPortable makes this machine's Codex rollouts portable
// every so often until ctx ends.
func KeepCodexRolloutsPortable(ctx context.Context) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := here(home).codexHome()
	wait := codexPortAfter
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = codexPortEvery
		// a pass that is cut short goes on from where it was next time
		portCodexHome(dir, codexPortEvery/2, codexLeft(home))
	}
}
