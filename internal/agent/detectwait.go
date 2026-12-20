package agent

import (
	"fmt"
	"log"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	syncatomic "sync/atomic"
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
	// batch is the lookAll pass whose look this is, which hasn't begun it
	// while begun is false: whoever takes begun makes it
	batch *lookBatch
	begun syncatomic.Bool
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
	key := a.lookKey(what)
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

// lookKey is what a look of the agent at what is known by (answer).
// Agents are built again for every list, and every agent's key was
// joined again with them, ~100 strings a Providers refresh; one made
// before is given again (lookKeys) while its parts are the same.
func (a *Agent) lookKey(what string) string {
	parts := lookParts{what, a.ID, a.WSL, a.Path, a.Dir, a.Bin}
	lookKeys.RLock()
	k, ok := lookKeys.of[parts]
	lookKeys.RUnlock()
	if ok {
		return k
	}
	k = strings.Join([]string{"agent look", what, a.ID, a.WSL, a.Path, a.Dir, a.Bin}, "\x00")
	// held by copies of its own parts, not the caller's: an agent's
	// strings can be sliced out of a bigger one (a plugin's list)
	held := lookParts{strings.Clone(what), strings.Clone(a.ID), strings.Clone(a.WSL), strings.Clone(a.Path), strings.Clone(a.Dir), strings.Clone(a.Bin)}
	lookKeys.Lock()
	if lookKeys.of == nil || len(lookKeys.of) >= lookKeysCap {
		lookKeys.of = make(map[lookParts]string)
	}
	lookKeys.of[held] = k
	lookKeys.Unlock()
	return k
}

// lookParts are what a look's key is made of, besides its "agent look".
type lookParts struct{ what, id, wsl, path, dir, bin string }

// lookKeys are keys made before, by their parts: at most lookKeysCap,
// emptied when full (agents come and go with plugins and WSL distros).
var lookKeys struct {
	sync.RWMutex
	of map[lookParts]string
}

const lookKeysCap = 4096

// look is answer's look, made now.
func (a *Agent) look(key string, f func() bool) (ok, known bool) {
	detects.Lock()
	l := detects.out[key]
	if l == nil {
		l = &detectRun{done: make(chan struct{}), deadline: time.Now().Add(detectWait)}
		detects.out[key] = l
		lookGoroutines.Add(1)
		go l.run(key, f)
	} else if l.batch != nil && l.begun.CompareAndSwap(false, true) {
		// a pass's look it hasn't begun is made now, not after the
		// looks before it: one of them may be what asks (a look that
		// asks for another's answer waits on no one)
		lookGoroutines.Add(1)
		go l.batch.made(l, key, f)
	}
	detects.Unlock()
	return l.await(key)
}

// await is what the look answered, waited for until its deadline, or what
// the last look of key answered when it hasn't.
func (l *detectRun) await(key string) (ok, known bool) {
	select {
	case <-l.done:
		return l.result(), true
	default:
	}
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

// detectedAnswers is DetectedAnswer of each of all, looked at together.
// A pass over the agents (DetectedIn: a window's state poll, ~150 of
// them) made a goroutine and a timer for each, and the asker slept and
// woke for each: ~10% of a poll's CPU went to scheduling them. Now one
// goroutine looks at one agent after another (lookAll), each look bound by
// detectWait as before.
func detectedAnswers(all []*Agent) []*lookAnswer {
	keys := make([]string, len(all))
	for i, a := range all {
		keys[i] = a.lookKey("detected")
	}
	return provider.HeldAll(keys, func(miss []int) []*lookAnswer {
		looks := make([]lookOf, len(miss))
		for j, i := range miss {
			looks[j] = lookOf{keys[i], all[i].detected}
		}
		return lookAll(looks)
	})
}

// lookOf is a look to make: what it is known by, and the look.
type lookOf struct {
	key string
	f   func() bool
}

// lookStall is how long lookAll's goroutine may be at one look before
// another goroutine takes the looks after it: one look that hangs (#8245)
// holds up none of the others. A look takes microseconds; one that
// takes longer than this has a second goroutine started, nothing more.
var lookStall = 100 * time.Millisecond

// lookGoroutines counts the goroutines looks were made on, for a test.
var lookGoroutines syncatomic.Int64

// lookAll is look for each of looks, made one after another on a
// goroutine of its own. While it hasn't moved on in lookStall, another
// goroutine takes the looks not begun; at the deadline every look not
// begun gets a goroutine of its own, as look gives it, so none stays
// out unmade. A look out already (one that hung) isn't started again,
// and one asked for by another (look) before this pass begins it is
// made at once, on a goroutine of its own.
func lookAll(looks []lookOf) []*lookAnswer {
	runs := make([]*detectRun, len(looks))
	b := &lookBatch{looks: looks, ended: make(chan struct{})}
	detects.Lock()
	deadline := time.Now().Add(detectWait)
	for j, lk := range looks {
		l := detects.out[lk.key]
		if l == nil {
			l = &detectRun{done: make(chan struct{}), deadline: deadline, batch: b}
			detects.out[lk.key] = l
			b.runs = append(b.runs, l)
			b.idx = append(b.idx, j)
		}
		runs[j] = l
	}
	b.left.Store(int64(len(b.runs)))
	detects.Unlock()
	if len(b.runs) > 0 {
		b.wait(deadline)
	}
	out := make([]*lookAnswer, len(looks))
	for j, l := range runs {
		ok, known := l.await(looks[j].key)
		out[j] = &lookAnswers[b2i(ok)][b2i(known)]
	}
	return out
}

// lookBatch is lookAll's looks not out already: runs[i] is the look of
// looks[idx[i]].
type lookBatch struct {
	looks []lookOf
	runs  []*detectRun
	idx   []int
	next  syncatomic.Int64 // the next of runs to begin
	left  syncatomic.Int64 // runs not returned
	ended chan struct{}    // closed when left is 0
}

// work makes the looks not begun, one after another, until none is left.
func (b *lookBatch) work() {
	for {
		i := int(b.next.Add(1)) - 1
		if i >= len(b.runs) {
			return
		}
		b.make(i)
	}
}

// make makes the i'th look unless another has begun it.
func (b *lookBatch) make(i int) {
	if l := b.runs[i]; l.begun.CompareAndSwap(false, true) {
		lk := b.looks[b.idx[i]]
		b.made(l, lk.key, lk.f)
	}
}

// made makes l, a look of the pass whoever calls it has begun.
func (b *lookBatch) made(l *detectRun, key string, f func() bool) {
	defer func() {
		if b.left.Add(-1) == 0 {
			close(b.ended)
		}
	}()
	l.run(key, f)
}

// wait starts work and waits until every look returned or the deadline,
// starting another goroutine whenever none returned in lookStall.
func (b *lookBatch) wait(deadline time.Time) {
	lookGoroutines.Add(1)
	go b.work()
	t := time.NewTimer(min(lookStall, time.Until(deadline)))
	defer t.Stop()
	seen := b.left.Load()
	for {
		select {
		case <-b.ended:
			return
		case <-t.C:
		}
		if !time.Now().Before(deadline) {
			// what no goroutine has begun gets one of its own
			for {
				i := int(b.next.Add(1)) - 1
				if i >= len(b.runs) {
					return
				}
				if b.runs[i].begun.CompareAndSwap(false, true) {
					lk := b.looks[b.idx[i]]
					lookGoroutines.Add(1)
					go b.made(b.runs[i], lk.key, lk.f)
				}
			}
		}
		if left := b.left.Load(); left == seen && int(b.next.Load()) < len(b.runs) {
			lookGoroutines.Add(1)
			go b.work()
		} else {
			seen = left
		}
		t.Reset(min(lookStall, time.Until(deadline)))
	}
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
