package agent

import (
	"fmt"
	"log"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Finding an agent stats, opens and lists its files and folders, and an
// open that never returns held whoever asked: on a Mac whose approval of
// access to another app's data is stuck, an open of a folder under
// Application Support/Google never returned, and the Library tab, `magpie
// library` and the app's shutdown waited on it for good (tburman, #8245).
// A look is now made on a goroutine of its own, and one that hasn't
// answered in detectWait gives what the last look of the same agent and
// files answered: a look that hangs is no answer, so it never turns an
// agent found before into one not installed. With no look answered yet the
// answer is unknown: Detected says not found, which hides a row for the
// pass, and DetectedKnown says which agents it couldn't tell, so what
// writes every agent's settings (a backup, a sync, a profile) stops rather
// than writing them as missing. A look still out isn't started again:
// every later pass waits out what is left of its detectWait, then answers
// at once, until it returns. A look never asks for another in a look of
// its own (SharedHere's checks SharedRead's with sharedRead, and Copilot
// CLI's sharedApp VS Code's with detected): bounded apart, the inner one
// would answer "no" for want of time first, and the outer would keep that
// "no" as its answer. proc's reach does the same for PATH folders, but
// asks a folder named beforehand, where an agent's look opens what it
// finds (a glob's matches, a config's links).

// detectWait is how long a look has to answer. A var for the tests,
// which set it under detects' lock (waitFor).
var detectWait = 3 * time.Second

var detects = struct {
	sync.Mutex
	out  map[string]*detectRun // a look not returned yet, by key
	last map[string]bool       // what the last look that returned answered
}{out: map[string]*detectRun{}, last: map[string]bool{}}

type detectRun struct {
	done     chan struct{}
	deadline time.Time
	ok       bool   // set before done closes
	panicked any    // what the look panicked with, given to whoever waits
	stack    []byte // where it panicked
}

// answer is f, a look at whether the agent is here (what names it), on a
// goroutine of its own bounded by detectWait; known is false when it
// hasn't answered in time and no look of it has before. Agents are built
// again for every list, so a look is known by the agent's id and the
// files it looks at, not by the *Agent.
//
// While a request holds the catalog (provider.Held) a look is made once:
// the window's state, its Providers page and its drift each asked every
// agent again, and the state asked again in RanBy, each a goroutine, a
// timer and a few stats an agent, ~150 agents a request. A write of
// magpie's own (filememo.Forget, provider.Changed) has it looked at
// again at once, and one made by someone else is seen within heldFor.
func (a *Agent) answer(what string, f func() bool) (ok, known bool) {
	key := strings.Join([]string{"agent look", what, a.ID, a.WSL, a.Path, a.Dir, a.Bin}, "\x00")
	r := provider.Held(key, func() *lookAnswer {
		ok, known := a.look(key, f)
		return &lookAnswers[b2i(ok)][b2i(known)]
	})
	return r.ok, r.known
}

// lookAnswer is what answer gives, one of lookAnswers: held as a pointer
// to one of four, it costs no allocation of its own.
type lookAnswer struct{ ok, known bool }

var lookAnswers = [2][2]lookAnswer{{{false, false}, {false, true}}, {{true, false}, {true, true}}}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// look is answer's look, made now.
func (a *Agent) look(key string, f func() bool) (ok, known bool) {
	detects.Lock()
	l := detects.out[key]
	if l == nil {
		l = &detectRun{done: make(chan struct{}), deadline: time.Now().Add(detectWait)}
		detects.out[key] = l
		go l.run(key, f)
	}
	detects.Unlock()
	t := time.NewTimer(time.Until(l.deadline))
	defer t.Stop()
	select {
	case <-l.done:
		return l.result(), true
	case <-t.C:
	}
	select {
	case <-l.done:
		return l.result(), true
	default:
	}
	detects.Lock()
	defer detects.Unlock()
	ok, known = detects.last[key]
	return ok, known
}

func (l *detectRun) run(key string, f func() bool) {
	defer close(l.done)
	defer func() {
		p := recover()
		detects.Lock()
		if p != nil {
			l.panicked, l.stack = p, debug.Stack()
		} else {
			detects.last[key] = l.ok
		}
		if detects.out[key] == l {
			delete(detects.out, key)
		}
		detects.Unlock()
	}()
	l.ok = f()
}

// result is what the look answered; a panic in it is the asker's, as it
// was when the look ran on the asker's own goroutine, with where it was
// raised logged first, since the asker's stack doesn't show it.
func (l *detectRun) result() bool {
	if l.panicked != nil {
		log.Printf("agent: a look at whether an agent is here panicked: %v\n%s", l.panicked, l.stack)
		panic(l.panicked)
	}
	return l.ok
}

// DetectedKnown is Detected, or an error naming the agents whose look
// hasn't answered with none answered before: unknown, not missing. What
// writes down every agent's settings (backup.Collect, profile.Snapshot)
// stops on it, rather than writing such an agent as not here.
func DetectedKnown() ([]*Agent, error) {
	var out []*Agent
	var unknown []string
	for _, a := range All() {
		ok, known := a.DetectedAnswer()
		if !known {
			unknown = append(unknown, a.Name)
			continue
		}
		if ok && !a.Nested {
			out = append(out, a)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return out, fmt.Errorf("can't tell whether these agents are here (no answer in %s): %s", detectWait, strings.Join(unknown, ", "))
	}
	return out, nil
}
