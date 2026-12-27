package gateway

import (
	"fmt"
	"log"
	"sync"

	"github.com/yetone/magpie/internal/proc"
)

// A Claude Code run is kept for its conversation's next turn, turn after
// turn, for days on a service that is never restarted, and nothing bounded
// what one process grew to: claudeRoom bounds how many run, not how large
// each is. On a 31 GiB host one reached 8 GiB resident after four days of
// a large conversation, and the kernel's OOM killer took the machine's
// other work with it (#3256). Once a turn is over, a run holding more than
// claudeRunBudget is let go instead of kept: its session is shelved, and
// the next turn resumes it in a new Claude Code, which asks Anthropic the
// same cached prefix.
//
// The budget is an eighth of what magpie's processes may use (memLimit on
// Linux, the computer's memory elsewhere), claudeRunFloor at least, and
// half of it at most: the floor alone was twice a 512 MiB container, so
// there a run grew until the kernel's OOM killer ended the container
// before it was ever let go (precis1onz on X). Where neither is known,
// claudeRunUnknown. A Claude Code holds ~100 MiB of its own at the start
// (claudeRoom).
const (
	claudeRunFloor   = 1 << 30
	claudeRunUnknown = 4 << 30
)

// claudeRunRSS reads a run's resident memory, for tests to give one.
var claudeRunRSS = func(t *proc.Tree) (int64, bool) { return t.RSS() }

var runBudget struct {
	sync.Once
	n   int64
	why string
}

// claudeRunBudget is the most a Claude Code run may hold resident and
// still be kept for its next turn, and what sized it.
func claudeRunBudget() (int64, string) {
	runBudget.Do(func() {
		limit, why := memLimit(memGOOS, memRoot)
		if limit <= 0 && memOwn() {
			limit, why = proc.MemTotal(), "the computer's memory"
		}
		if limit <= 0 {
			runBudget.n, runBudget.why = claudeRunUnknown, "memory not known"
			return
		}
		runBudget.n = min(max(limit/8, claudeRunFloor), limit/2)
		runBudget.why = fmt.Sprintf("an eighth of %d MiB (%s), %d MiB at least, half at most", limit>>20, why, claudeRunFloor>>20)
	})
	return runBudget.n, runBudget.why
}

// sizeUp reads what the run holds once its turn is over, off the
// request, and lets it go past claudeRunBudget times share/2 (2 a whole
// turn, 3 a run that waits on tool calls): letGo is given why, and lets it
// go if it still waits where its turn left it. What it holds is logged
// either way: a run's growth across turns is in the log, for an OOM to be
// put down to the process it was. One waiting on its caller's tool
// results has no session to shelve there: let go, it is started anew with
// the whole conversation, which Anthropic's cache has not seen, so it is
// let go only past half as much again.
//
// The reading asks the system about the run's processes, and that can
// hang where nothing ends it: `ps -A` on a Mac with a stale NFS mount sat
// in the kernel past its kill. Read before the request's handler returned,
// it held the request's slot for good, one more each turn, until every
// request waited and was refused (mayne_wong on X). The run is kept, or
// left waiting, first; a reading that comes late, or never, holds nothing.
func (r *subscriptionRun) sizeUp(share int64, letGo func(why string)) {
	r.mu.Lock()
	t := r.tree
	r.mu.Unlock()
	if t == nil {
		return
	}
	// read here, on the request: a test's own are put back as it ends
	read, start := claudeRunRSS, sizeUpStart
	budget, why := claudeRunBudget()
	budget = budget * share / 2
	pid := r.pid()
	start(func() {
		rss, ok := read(t)
		if !ok {
			return
		}
		log.Printf("claude: Claude Code pid %d (%s) holds %d MiB after its turn; %d MiB may be kept (%s)", pid, r.model, rss>>20, budget>>20, why)
		if rss <= budget {
			return
		}
		letGo(fmt.Sprintf("its Claude Code held %d MiB, over the %d MiB a run may hold to be kept (%s)", rss>>20, budget>>20, why))
	})
}

// sizeUpStart runs a sizeUp reading beside the request; a var so a test
// can wait for its readings, and what they let go, before it ends.
var sizeUpStart = func(read func()) {
	go func() {
		defer contained("a look at Claude Code's memory")
		read()
	}()
}

// pid is the run's Claude Code process id, 0 before it starts. It is
// read once tree is set under mu: cmd.Process is written by cmd.Start,
// which a list of the runs may be reading through.
func (r *subscriptionRun) pid() int {
	r.mu.Lock()
	t := r.tree
	r.mu.Unlock()
	if t == nil || r.cmd == nil || r.cmd.Process == nil {
		return 0
	}
	return r.cmd.Process.Pid
}

// letGoOversized lets go of a run whose turn was whole and that holds too
// much to be kept (sizeUp), if it still waits at key, where keepIdle left
// it: its session is shelved there, as one let go past idleMost is, so the
// next turn resumes it in a new Claude Code. One taken for its next turn
// meanwhile is read again once that is over.
func (b *subscriptionBridge) letGoOversized(r *subscriptionRun, key, why string) {
	b.mu.Lock()
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed || r.idleKey != key || b.idle[key] != r {
		b.mu.Unlock()
		return
	}
	delete(b.idle, key)
	b.shelve(r, false)
	r.idleKey = ""
	b.mu.Unlock()
	log.Printf("claude: Claude Code pid %d (%s) is let go: %s; its conversation's next turn resumes its session in a new one", r.pid(), r.model, why)
	r.abortFor(why)
}
