package artifact

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// A run on a thread and a session's turn end where they began: in the
// magpie that started them, which writes down how. One that quit in a hurry
// or crashed didn't, and nothing else would: the thread said its agent was
// at work for good, and Stop had nothing to stop. So each says which magpie
// has it, and reads as over once that one is gone.

// me is this process, as Run.By has it: its pid, and when it started, for a
// pid is soon another process's (after a restart, or in a container, where
// each magpie has the same one).
var me = sync.OnceValue(func() string {
	at, err := proc.Started(os.Getpid())
	if err != nil {
		at = time.Now()
	}
	return fmt.Sprintf("%d@%d", os.Getpid(), at.UnixMilli())
})

// unsaidFor is how long a run is believed when who has it can't be known: an
// older magpie's, which didn't say, or a system that doesn't tell when a
// process started. A run takes 20 minutes at most (the gateway's sendFor),
// and one that waited longer for its turn says so again as it starts.
const unsaidFor = 25 * time.Minute

// startedAt is when the process pid started; a var so tests can have one
// quit while what it wrote is read.
var startedAt = proc.Started

// atWork is whether the magpie by, which began something at at, still runs.
func atWork(by string, at time.Time) bool {
	if by == me() {
		return true
	}
	var pid int
	var ms int64
	if _, err := fmt.Sscanf(by, "%d@%d", &pid, &ms); err != nil {
		return time.Since(at) < unsaidFor
	}
	if pid == os.Getpid() {
		return false
	}
	began, err := startedAt(pid)
	if errors.Is(err, proc.ErrNoStart) {
		return time.Since(at) < unsaidFor
	}
	// Linux counts from the boot's second, which moves with the clock
	return err == nil && began.Sub(time.UnixMilli(ms)).Abs() < 5*time.Second
}

// RunHere is whether this process still has the run of artifact id's thread
// tid, at work or waiting; the gateway sets it. A run that ended and whose
// end couldn't be written (a full disk) said its agent was at work until
// magpie quit, with nothing for Stop to stop.
var RunHere func(id, tid string) bool

// lost is whether r, thread tid's, says it is at work or waits and isn't.
func (r *Run) lost(id, tid string) bool {
	if !r.unended() {
		return false
	}
	return !atWork(r.By, r.At) || r.By == me() && RunHere != nil && !RunHere(id, tid)
}

// left puts r, thread tid's, into gone when it is lost, by that id.
func (r *Run) left(gone map[string]string, id, tid string) map[string]string {
	if !r.lost(id, tid) {
		return gone
	}
	return leftOut(gone, tid, r.By, r.At)
}

// leftOut puts what by began at at into gone by its id, as what tells it from
// a later one there.
func leftOut(gone map[string]string, id, by string, at time.Time) map[string]string {
	if gone == nil {
		gone = map[string]string{}
	}
	gone[id] = by + " " + at.Format(time.RFC3339Nano)
	return gone
}

// quit is r as it reads once it is lost.
func (r *Run) quit() *Run {
	return &Run{Agent: r.Agent, State: "failed", Error: QuitEarly, At: r.At}
}

// sure is what read reads, and what in it is lost, as the function lost
// finds it. A run lets go only once its end is saved. But one that ended
// between the read and the look for it looked lost too, and its thread said
// for a moment that its agent had quit (#11343). So what looks lost is read
// again: it is when it still reads as it did, and what began or ended
// meanwhile is looked at anew.
func sure[F any](read func() (F, error), lost func(F) map[string]string) (F, map[string]string, error) {
	var before map[string]string
	for {
		f, err := read()
		if err != nil {
			return f, nil, err
		}
		gone, again := lost(f), false
		for id, which := range gone {
			if before[id] != which {
				again = true
			}
		}
		if !again {
			return f, gone, nil
		}
		before = gone
	}
}

// TellRuns has artifact id's viewers read its threads again, for a run that
// is over with nothing written.
func TellRuns(id string) { tell(Change{Artifact: id, Comments: true}) }

// QuitEarly is why a run failed whose agent wrote nothing readable, or
// whose magpie quit. shell.js has it in every language.
const QuitEarly = "It quit before answering."
