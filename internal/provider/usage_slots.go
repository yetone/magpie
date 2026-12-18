package provider

import (
	"context"
	"sync"
	"time"
)

// How many accounts' allowances are read from one vendor at once.
//
// zaizai on Discord (12-18) has 400+ ChatGPT accounts. A refresh read
// every one of them at once: 400 connections to chatgpt.com together,
// through the same proxy. Many failed with "couldn't reach chatgpt.com
// for the usage read" (the card's "Couldn't reach ChatGPT — check the
// network or the proxy"), while other accounts on the same proxy read.
// A proxy, or the vendor's edge, turns away part of such a burst. The
// try again on a connection of its own (accountGet) met the same burst.
//
// usageReadsAtOnce is 6 because a browser opens at most 6 connections to
// one host over HTTP/1.1 (Chrome, Firefox and Safari alike), and the
// ChatGPT backend is read over HTTP/1.1 (codexBackend). Six at a time is
// what a proxy and the vendor see from any one client. An agent with up to
// six accounts reads all of them at once, as before.
const usageReadsAtOnce = 6

// usageSlots are usageReadsAtOnce slots for each vendor host
// (usageHost), shared by every read in this magpie: a Usage page refresh,
// LoginUsage, a warm-up and a gateway poll that run together share one
// bound.
var usageSlots struct {
	sync.Mutex
	m map[string]chan struct{}
}

// usageSlotKey marks a read's ctx with the host whose slot it holds. A
// read that reads another account of the same host inside it takes no
// second slot, so it can't wait on itself.
type usageSlotKey struct{}

// usageHost is the vendor host account l's allowance is read from. Codex
// and ChatGPT API accounts are both read at chatgpt.com, and Gemini CLI and
// Antigravity accounts both at Google's Code Assist backend (cloudcode-pa).
// Every other agent, a plugin's included, is its own.
func usageHost(l Login) string {
	switch l.Agent {
	case "codex", ChatGPTAPIID:
		return "chatgpt.com"
	case "gemini", "antigravity":
		return "cloudcode-pa"
	}
	return l.Agent
}

// takeUsageSlot waits for one of the slots of l's host and returns what
// frees it. The release may be called more than once. ok is false when ctx
// ends first; the read then goes on without a slot and fails at once.
func takeUsageSlot(ctx context.Context, l Login) (_ context.Context, release func(), ok bool) {
	host := usageHost(l)
	if held, _ := ctx.Value(usageSlotKey{}).(string); held == host {
		return ctx, func() {}, true
	}
	usageSlots.Lock()
	if usageSlots.m == nil {
		usageSlots.m = map[string]chan struct{}{}
	}
	s := usageSlots.m[host]
	if s == nil {
		s = make(chan struct{}, usageReadsAtOnce)
		usageSlots.m[host] = s
	}
	usageSlots.Unlock()
	var once sync.Once
	free := func() { once.Do(func() { <-s }) }
	held := context.WithValue(ctx, usageSlotKey{}, host)
	select {
	case s <- struct{}{}:
		return held, free, true
	default:
	}
	resume := queued(ctx)
	defer resume()
	select {
	case s <- struct{}{}:
		return held, free, true
	case <-ctx.Done():
		return ctx, func() {}, false
	}
}

// usageQueueLongest is the longest a refresh waits for all its reads,
// those waiting for a slot included. 400 accounts, six at a time, at
// about a second each, take about 70 seconds. A read still waiting when it
// is up is given up on (its last reading kept), and goes on in the
// background for the next look.
var usageQueueLongest = 3 * time.Minute

type queueDeadlineKey struct{}

// queueDeadline is a refresh's deadline: it ends whole after it began, as
// a context.WithTimeout would, but its clock stops while any of
// its reads waits for a slot (queued) and starts over at whole once none
// is waiting. Every read starts with its full time, however many accounts
// are read before it. A refresh where nothing waits ends as it did before.
// It ends at longest whatever happens. Its Err is DeadlineExceeded, so a
// read it cuts short keeps its last reading as before (passing).
type queueDeadline struct {
	context.Context // for Value; never ends (WithoutCancel)
	whole           time.Duration
	done            chan struct{}

	mu      sync.Mutex
	err     error
	waiting int
	clock   *time.Timer
	longest *time.Timer
}

// withQueueDeadline is parent, without its cancellation, under a
// queueDeadline of whole, ending at longest at the latest.
func withQueueDeadline(parent context.Context, whole, longest time.Duration) (context.Context, context.CancelFunc) {
	q := &queueDeadline{Context: context.WithoutCancel(parent), whole: whole, done: make(chan struct{})}
	q.mu.Lock()
	q.clock = time.AfterFunc(whole, func() { q.end(context.DeadlineExceeded) })
	q.longest = time.AfterFunc(longest, func() { q.end(context.DeadlineExceeded) })
	q.mu.Unlock()
	return q, func() { q.end(context.Canceled) }
}

func (q *queueDeadline) end(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return
	}
	q.err = err
	q.clock.Stop()
	q.longest.Stop()
	close(q.done)
}

func (q *queueDeadline) Deadline() (time.Time, bool) { return time.Time{}, false }
func (q *queueDeadline) Done() <-chan struct{}       { return q.done }

func (q *queueDeadline) Err() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.err
}

func (q *queueDeadline) Value(key any) any {
	if key == (queueDeadlineKey{}) {
		return q
	}
	return q.Context.Value(key)
}

func (q *queueDeadline) String() string { return "provider.queueDeadline" }

// queued stops the clock of the refresh ctx is part of, if any, while one
// of its reads waits for a slot. The returned func starts it again.
func queued(ctx context.Context) (resume func()) {
	q, _ := ctx.Value(queueDeadlineKey{}).(*queueDeadline)
	if q == nil {
		return func() {}
	}
	q.mu.Lock()
	q.waiting++
	if q.waiting == 1 && q.err == nil {
		q.clock.Stop()
	}
	q.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			q.mu.Lock()
			q.waiting--
			if q.waiting == 0 && q.err == nil {
				q.clock.Reset(q.whole)
			}
			q.mu.Unlock()
		})
	}
}
