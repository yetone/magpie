package plugin

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/helperexe"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/ownenv"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/shelf"
	"github.com/yetone/magpie/internal/steady"
)

//go:embed host.js
var hostJS []byte

// piJS loads pi's extensions as plugins; host.js imports it when a plugin
// is pi's.
//
//go:embed pi.js
var piJS []byte

// opensJS is preloaded into the host and the Bun scripts it starts: it
// refuses a command that would open an empty target, which opens the
// program's own folder (plugin-work) in Explorer instead.
//
//go:embed opens.js
var opensJS []byte

// message is a line the host writes.
type message struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	Event   string            `json:"event"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Data    string            `json:"data"`
	// raw is Data decoded, filled by push so the body reads it without
	// decoding the same frame a second time. It is never on the wire.
	raw []byte
	// kept is the frame buffer raw is in, when chunkFrame took it from
	// frameBufs: the body that reads raw gives it back. Never on the wire.
	kept *[]byte
	// why is Error of a call the host never answered: the error that ended
	// it, as itself (failed). Never on the wire.
	why      error
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Said     string `json:"said"`
	Level    string `json:"level"`
	Message  string `json:"message"`
	Title    string `json:"title"`
	Variant  string `json:"variant"`
	Count    int    `json:"count"`
	// Pid is a "born" event's process: the host asks when it started
	Pid int `json:"pid"`
	// Spec is a "loading" event's plugin, the one whose load is next; ""
	// says the loads begin (about in host.js)
	Spec string `json:"spec"`
	// Again is an "auth" event's account signed in already and only
	// saved again: a token renewed, a field its plugin keeps beside it
	Again bool `json:"again"`
	// Loads is a "load" event's models and how busy each is, a percent;
	// -1 clears one (magpie.load in host.js)
	Loads map[string]float64 `json:"loads"`
	// Tags is a "tag" event's models and the tag each shows now, "" for
	// none; nil gives the model its listed tag back (magpie.tag in host.js)
	Tags map[string]*string `json:"tags"`
	// Usage is a "usage" event's request, one the plugin sent its vendor
	// on its own (magpie.usage in host.js)
	Usage *OwnCall `json:"usage"`
	// Done and Total are a "cliProgress" event's bytes: how much of the
	// CLI a plugin installs it has downloaded, of how much (0 when its
	// server doesn't say)
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

// OwnCall is a request a plugin sent its vendor on its own, outside any
// request magpie handed it, as it reported it (magpie.usage in host.js):
// Devin's cache keepalive ping (plugins#592). Kind says what it was for
// ("cache_keepalive"), Model is the model's id as magpie handed it to the
// plugin, Input the prompt's tokens without the cache's, Status the
// vendor's (0 for none) and Millis how long it took.
type OwnCall struct {
	Kind       string `json:"kind"`
	Model      string `json:"model"`
	Input      int    `json:"input"`
	Output     int    `json:"output"`
	CacheRead  int    `json:"cacheRead"`
	CacheWrite int    `json:"cacheWrite"`
	Status     int    `json:"status"`
	Millis     int64  `json:"ms"`
	Error      string `json:"error"`
}

type callState uint8

const (
	callSending callState = iota
	callActive
	callDraining
	callAborting
	callReleased
)

type callEvent uint8

const (
	callAccepted callEvent = iota
	callAnswered
	callCancelled
	callConsumed
	callAbortWritten
	callHostFailed
)

type call struct {
	done   chan message // the answer
	closed atomic.Bool  // done has been answered

	// A fetch's head and chunks wait here, in the order they came, until
	// the body's reader takes them: the host's reader queues them without
	// ever waiting on one request's consumer (see push).
	stream      bool
	cancellable bool   // asynchronous I/O of its own, without a stream slot: an aborted call is told to the host
	what        string // what it is for, under the host's mu (waitingOn)
	mu          sync.Mutex
	queue       []message     // from qhead on: what is queued
	qhead       int           // the next one pop takes; the slots before it are spent
	queued      int           // the queued chunks' decoded bytes
	over        error         // why the call was given up on
	stopped     bool          // the call is over for good: nothing more is queued
	wake        chan struct{} // buffered 1: something was queued, or the call is over

	// window is this call's credit in charged bytes (a frame's payload plus
	// frameOverhead) and owed is how much of it the child has spent and the
	// reader has not yet given back: the child sends no more than window-owed,
	// so the queue stays within the window however slow the reader is. A child
	// that sends past it broke the protocol (see push).
	window int
	owed   int
	// headed is whether the reply's head has been queued: a second one is a
	// broken child, not another free line.
	headed bool

	// h and id are how the call is given up: the child is told to stop its
	// fetch only while the call is still the host's.
	h  *host
	id int64

	// The host lock owns lifecycle transitions; the queue lock also protects
	// the persistent answer so notifications never own the vendor outcome.
	state    callState
	terminal *message

	// stopCancel stops the context.AfterFunc that gives the call up when its
	// request's context ends, so a body nothing reads or closes still stops
	// the upstream fetch. It is cleared the once it is called.
	stopCancel func() bool
}

// The credit window bounds one call's queue; the budget bounds every live
// call's windows together, so the host admits at most streamBudget/streamWindow
// streaming calls at once (see begin). Both count charged bytes: a frame's
// payload plus frameOverhead, so the window bounds a backlog's frame metadata
// as well as its bytes (the base64 on the wire, about 4/3 of the payload, is
// held besides). The child splits its frames to maxFrame and spends its window
// frame by frame, so a compliant child never sends past the window. callLimit
// bounds every live or retiring call together, so the control backlog (at most
// one entry a call) is bounded too. Tests lower them.
var (
	streamWindow = 512 << 10
	streamBudget = 64 << 20
	maxFrame     = 64 << 10
	// frameOverhead is what one queued frame costs the window besides its
	// bytes: the message struct, its base64 string header and the decoded
	// slice behind it. Without it a producer of 1-byte frames could keep a
	// window's worth of tiny structs queued — bytes are not the only memory
	// a backlog holds. It is charged in the same units as the window, so both
	// sides count one number.
	frameOverhead = 2048
	rpcReserve    = 64
	// maxWireLine bounds one line the child writes: a frame's base64 is well
	// under it, so a child that never ends a line fails the host rather than
	// making it allocate without bound. The child is told it at init
	// (lineMax): an answer longer than it fails its own call there instead,
	// and a gateway begin no hook changed sends no body back (#5699).
	maxWireLine = 32 << 20
	// streamWait is how long a fetch waits for a stream's window to come
	// free when the budget's are all held, while its request lives. Past
	// the budget a fetch used to fail at once (errTooManyCalls), and the
	// gateway counted that as a 502 and tried again: 192 streams at once
	// through one plugin gave 298 local refusals that never reached the
	// vendor (#3890).
	streamWait = time.Minute
	// maxHeadBytes and maxHeadEntries are magpie's own head-envelope policy,
	// not HTTP's: a fetch's head carries at most maxHeadBytes of header bytes
	// (the UTF-8 bytes of every name and value, plus headEntryCost an entry)
	// and maxHeadEntries entries, counted the same on both sides. It keeps a
	// vendor's unbounded header set from being a free 0-charge line. A head
	// handed to its caller is the caller's to hold besides.
	maxHeadBytes   = 64 << 10
	maxHeadEntries = 256
	headEntryCost  = 4 // a name/value pair's JSON punctuation
	// ErrTooManyCalls is returned when magpie's local plugin host cannot admit
	// another call within streamWait because all local call or stream slots are
	// occupied (#10946). It is local host capacity, never an upstream provider
	// failure or overload, and must not contain vendor-overload words.
	ErrTooManyCalls    = errors.New("magpie local plugin host capacity reached: all plugin call slots are busy")
	errTooManyCalls    = ErrTooManyCalls
	errProtocolOverrun = errors.New("the plugin sent more of a reply than the host credited; that request was given up on")
	errHostGone        = errors.New("the plugin host is gone")
	// errHostStopping is a call a host turned away because it was being
	// stopped: retired while it answered nothing, or ended. Nothing of the
	// call was written, so it goes to the host that took over (onHost).
	errHostStopping = errors.New("the plugin host was being replaced when the call came")
	errLineTooLong  = errors.New("the plugin host sent a line longer than the host reads")
)

// callLimit is the most calls (streaming, RPC or retiring) the host holds at
// once. It follows from the budget: the streaming share of it plus a reserve
// for RPCs, so the control backlog is bounded by it.
func callLimit() int { return streamLimit() + rpcReserve }

// streamLimit is how many streaming calls the budget's windows allow at once:
// each holds one window of credit, so their queues together stay within the
// budget. It is counted apart from the call limit, so the RPC reserve is never
// spent on one more stream.
func streamLimit() int { return streamBudget / streamWindow }

// push queues m for the call's reader, without waiting for it. It is false
// when the call was given up on and m was not taken: a compliant child never
// sends past the call's window, so this is a call already stopped, or a child
// that broke the protocol (see errProtocolOverrun).
func (c *call) push(m message) bool {
	c.h.mu.Lock()
	if c.state != callActive {
		c.h.mu.Unlock()
		return false
	}
	c.mu.Lock()
	if c.stopped || c.over != nil {
		c.mu.Unlock()
		c.h.mu.Unlock()
		return false
	}
	cost := 0
	switch m.Event {
	case "head":
		// exactly one head, and it is free: a repeat would be an unbounded
		// run of zero-cost lines. Its headers are capped by magpie's own
		// envelope, so an unbounded header set is not a free line either.
		if c.headed || len(m.Headers) > maxHeadEntries || headCost(m.Headers) > maxHeadBytes {
			return c.rejectFrameLocked()
		}
		c.headed = true
	case "chunk":
		// a chunk carries the reply's bytes: it must be base64 of one to
		// maxFrame bytes. An empty, malformed or oversized frame is refused
		// before it is queued, so a flood of empty chunks cannot grow the
		// queue without spending the window. The frame is decoded once, here,
		// so the body reads it without decoding the same bytes again.
		// chunkFrame decoded a frame in host.js's shape as it read it;
		// another is decoded here. The base64 is not queued beside it.
		raw := m.raw
		if raw == nil {
			var err error
			if raw, err = base64.StdEncoding.DecodeString(m.Data); err != nil {
				return c.rejectFrameLocked()
			}
		}
		if len(raw) == 0 || len(raw) > maxFrame {
			return c.rejectFrameLocked()
		}
		m.raw, m.Data = raw, ""
		cost = len(raw) + frameOverhead
	default:
		// an event the host does not know: refuse it rather than queue it for
		// free
		return c.rejectFrameLocked()
	}
	if c.window > 0 && c.owed+cost > c.window {
		// more than the window ahead of the reader: the child broke the
		// protocol. The call is given up on and its queue dropped, rather
		// than growing without bound.
		return c.rejectFrameLocked()
	}
	c.queue = append(c.queue, m)
	c.queued += len(m.raw)
	c.owed += cost
	c.mu.Unlock()
	c.h.mu.Unlock()
	c.notify()
	return true
}

func (c *call) rejectFrameLocked() bool {
	c.mu.Unlock()
	stop := c.transitionLocked(callCancelled, errProtocolOverrun, nil)
	c.h.mu.Unlock()
	if stop != nil {
		stop()
	}
	return false
}

// pop takes the next chunk queued for the call; false when none is queued.
// A queue read empty keeps its array for the next frames: a stream whose
// reader keeps up queues and pops a frame at a time, and made the array
// again for each one.
func (c *call) pop() (message, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.qhead == len(c.queue) {
		return message{}, false
	}
	m := c.queue[c.qhead]
	c.queue[c.qhead] = message{} // let the chunk's data go with the chunk
	c.qhead++
	if c.qhead == len(c.queue) {
		c.queue, c.qhead = c.queue[:0], 0
	}
	c.queued -= len(m.raw)
	return m, true
}

// credit gives back the bytes the reader took, so the child may send that much
// more of this call's reply. It is what keeps a slow reader's upstream paused
// and a fast reader's flowing, without the host ever cutting a reply short.
func (c *call) credit(n int) {
	if n <= 0 {
		return
	}
	c.mu.Lock()
	if c.stopped || c.over != nil {
		c.mu.Unlock()
		return
	}
	if n > c.owed {
		n = c.owed
	}
	c.owed -= n
	c.mu.Unlock()
	if n > 0 {
		c.h.credit(c, n)
	}
}

// givenUp is why the call's backlog passed its limit, nil for one it didn't.
func (c *call) givenUp() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.over
}

// watchCtx arms the context watcher that gives the call up when its request's
// context ends, so a body nothing reads or closes still stops the upstream
// fetch. The watcher is registered under h.mu and the callback settles outside
// it, so a context already cancelled can fire before stopCancel is set without
// racing it.
func (c *call) watchCtx(ctx context.Context) {
	stop := context.AfterFunc(ctx, func() { c.settle(context.Cause(ctx)) })
	c.h.mu.Lock()
	if c.state == callReleased || c.state == callAborting {
		c.h.mu.Unlock()
		stop()
		return
	}
	c.stopCancel = stop
	c.h.mu.Unlock()
}

// transitionLocked owns cleanup under h.mu, always taking c.mu after it.
// The returned watcher detachment runs outside both locks. A retiring call
// stays registered until its abort write is acknowledged, even when the
// control loop has already taken its work out of the control map.
func (c *call) transitionLocked(event callEvent, why error, answer *message) func() bool {
	if c.state == callReleased {
		return nil
	}
	if event == callAccepted {
		if c.state == callSending {
			c.state = callActive
		}
		return nil
	}
	if event == callAnswered && c.state != callActive ||
		event == callHostFailed && c.state == callDraining ||
		event == callAbortWritten && c.state != callAborting ||
		event == callConsumed && c.state == callAborting ||
		event == callCancelled && c.state == callAborting {
		return nil
	}
	c.mu.Lock()
	if event == callAnswered {
		c.terminal = answer
		c.state = callDraining
	} else {
		if c.state != callDraining && c.over == nil {
			c.over = why
		}
		c.queue, c.qhead, c.queued, c.owed = nil, 0, 0, 0
		if c.terminal == nil && why != nil {
			m := message{Error: &struct {
				Message string `json:"message"`
			}{c.over.Error()}, why: c.over}
			c.terminal = &m
		}
		if event == callCancelled && c.state == callActive && (c.stream || c.cancellable) {
			c.state = callAborting
		} else {
			c.state = callReleased
		}
	}
	c.stopped = true
	if c.terminal != nil && c.closed.CompareAndSwap(false, true) {
		c.done <- *c.terminal
	}
	c.mu.Unlock()
	c.h.ctrlMu.Lock()
	delete(c.h.ctrl, c.id)
	if c.state == callAborting {
		c.h.ctrl[c.id] = &ctrl{c: c, abort: true}
		c.h.wakeCtrl()
	}
	c.h.ctrlMu.Unlock()
	if c.state != callAborting {
		delete(c.h.calls, c.id)
	}
	if c.state == callReleased {
		c.h.releaseSlot(c)
	}
	// Readers may consume wake, so lifecycle changes broadcast to every
	// writer-room waiter rather than competing for a reader notification.
	if c.h.outSpace != nil {
		close(c.h.outSpace)
		c.h.outSpace = nil
	}
	c.notify()
	if c.state == callDraining {
		return nil
	}
	stop := c.stopCancel
	c.stopCancel = nil
	return stop
}

func (c *call) transition(event callEvent, why error, answer *message) {
	c.h.mu.Lock()
	stop := c.transitionLocked(event, why, answer)
	c.h.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (c *call) settle(why error) { c.transition(callCancelled, why, nil) }
func (c *call) release()         { c.transition(callConsumed, nil, nil) }

// failed is m's Error. One that ended a call the host never answered is given
// as itself, whichever of the call's channels its waiter woke by: a caller
// asks for ErrHostStuck by errors.Is, not by its words.
func (m *message) failed() error {
	if m.why != nil {
		return m.why
	}
	return errors.New(m.Error.Message)
}

func (c *call) result() *message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.terminal
}

// notify wakes the call's reader, without waiting for it.
func (c *call) notify() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// host is one Bun process running host.js.
type host struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	// out carries messages to the single writer goroutine that owns the
	// child's stdin. A caller enqueues and returns, so it is never parked in
	// a blocked write; the queue is bounded by the call limit, so a wedged
	// child applies backpressure instead of growing the backlog.
	out      chan writeReq
	outSpace chan struct{}
	mu       sync.Mutex
	calls    map[int64]*call
	next     int64
	dead     chan struct{}
	err      error
	loaded   []Loaded
	// unsafe is why a provider is sent nothing by this host: the version of
	// its plugin the host loaded has a hole (Unsafe). It is the host's, not
	// asked of the disk at each request: an update writes the new version
	// there before the host running the old one is replaced.
	unsafe map[string]error
	// loading is the "loading" events so far, under mu (whileLoading)
	loading []string
	// renewing is how many sign-ins the host is renewing: stop lets them
	// end, their new tokens saved, before it kills the host
	renewing atomic.Int32
	// heard counts what the host has said. watched, under mu, says it has
	// started, and watching that watchStuck is looking after it.
	heard    atomic.Int64
	watched  bool
	watching bool
	// slots bounds every live or retiring call together (see callLimit), so
	// neither the calls nor the control backlog can grow without bound.
	slots chan struct{}
	// streams bounds the streaming calls to the budget's windows (see
	// streamLimit), counted apart from slots so the RPC reserve is kept.
	streams chan struct{}
	// ctrl is the control work waiting for the child: credit to give back
	// and fetches to abort. One goroutine (ctrlLoop) writes it, so a fetch's
	// reader never blocks on the child's stdin; the backlog is bounded by
	// slots, one entry a call, so no control message is dropped.
	ctrlMu   sync.Mutex
	ctrl     map[int64]*ctrl
	ctrlWake chan struct{}
	// ctx ends when the host does, so a control write waiting on the child
	// gives up rather than parking on a host that is gone.
	ctx    context.Context
	cancel context.CancelFunc
	// maxLine overrides maxWireLine for this host; tests lower it.
	maxLine int
	// stopping is set, under mu, before the child's stdin is closed: admit
	// takes no call after it. A caller handed the host just before it was
	// retired idle had its call written to the closed stdin (#9495).
	// stopCh is closed once when stopping transitions to true so callers
	// waiting on full call/stream slots wake immediately (#10946).
	stopping bool
	stopCh   chan struct{}
	// failOnce makes the one failure that ends the host run once, whatever
	// noticed it (the stdout reader or the stdin writer).
	failOnce sync.Once
	// proxy is the proxy the host was started with (hostProxy), which
	// host.js keeps for its life; proxyAt is when get last compared it
	// with magpie's now (proxyMoved), zero for a host not started here.
	proxy   string
	proxyAt time.Time
	// addr is the gateway's address the host was told (hostAddr), key
	// the key (HostKey)
	addr, key string
	// started is when its child was started; zero in the tests' fake
	// hosts (staleWait)
	started time.Time
	// output is the child's stdout and stderr, read apart from its Wait,
	// and waited gives what that Wait said; both are nil in the tests'
	// fake hosts, which have no child
	output *proc.Output
	waited func() error
	// tree is the child with what it starts (Output.StartTree), ended
	// together; nil in the fake hosts
	tree *proc.Tree
	// stderrTail keeps the last few stderr lines the child wrote before
	// quitting, so quitErr can show why it exited instead of bare exit
	// status 1 (#10291). stderrDone closes once drainStderrTo returns.
	stderrMu    sync.Mutex
	stderrTail  []string
	stderrBytes int
	stderrDone  chan struct{}
}

// wait is the child's end: what Wait said, once it has ended and the
// reader is done with its stdout.
func (h *host) wait() error {
	if h.waited == nil {
		return h.cmd.Wait()
	}
	return h.waited()
}

// reap ends the host the moment its child ends, not once its stdout
// does. A program the host started that kept the host's stdout (a
// plugin's Bun.spawn given a copy of fd 1, a daemon it left behind) held
// the pipe open past the host's end, so the reader never reached EOF,
// the child was never waited for, and every host stopped left a
// <defunct> magpie-bun behind until magpie quit (acezan on Discord: 57
// after 47 hours as a systemd service). proc.Output waits for the child
// at once and closes the pipe a moment later, which ends the reader too.
func (h *host) reap() {
	h.fail(h.quitErr(h.wait()))
	live.Lock()
	delete(live.hosts, h)
	live.Unlock()
}

// live are the hosts started and not yet reaped, the retired ones on their
// way out among them.
var live = struct {
	sync.Mutex
	hosts map[*host]bool
	// ended is set by EndHosts: no host starts after it
	ended bool
	// efficient puts running and newly started hosts in Windows' EcoQoS
	efficient bool
}{hosts: map[*host]bool{}}

// errHostsEnded is a host asked for once EndHosts has run.
var errHostsEnded = errors.New("magpie is restarting; the plugins are back in a moment")

// EndHosts stops every plugin host, waits until each has been waited for,
// and starts none after: what magpie runs before it puts a new version in
// its own place (update.Restart). A host still running at the exec was one
// nothing waited for after it, so each restart to update (magpie web's
// AutoRestart) left one <defunct> magpie-bun under magpie's pid for as long
// as it ran (#3285, found by skygunner and AAEE86; acezan on Discord saw
// 57 after 47 hours as a systemd service).
func EndHosts() {
	live.Lock()
	live.ended = true
	hs := make([]*host, 0, len(live.hosts))
	for h := range live.hosts {
		hs = append(hs, h)
	}
	live.Unlock()
	hostMu.Lock()
	current = nil
	hostMu.Unlock()
	var wg sync.WaitGroup
	for _, h := range hs {
		wg.Go(func() {
			h.stop()
			_ = h.wait()
		})
	}
	wg.Wait()
}

// quitErr is the error of a host whose child ended with err.
func quitErr(err error) error {
	if err == nil {
		err = errors.New("the plugin host quit")
	}
	return fmt.Errorf("the plugin host quit: %v", err)
}

const (
	stderrTailLines = 6
	stderrTailBytes = 1024
	stderrLineCap   = 300
	stderrTailWait  = 200 * time.Millisecond
)

func (h *host) recordStderr(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if len(line) > stderrLineCap {
		cut := stderrLineCap
		for cut > 0 && line[cut]&0xc0 == 0x80 {
			cut--
		}
		line = line[:cut] + "…"
	}
	h.stderrMu.Lock()
	h.stderrTail = append(h.stderrTail, line)
	h.stderrBytes += len(line)
	for len(h.stderrTail) > stderrTailLines || (len(h.stderrTail) > 1 && h.stderrBytes > stderrTailBytes) {
		h.stderrBytes -= len(h.stderrTail[0])
		h.stderrTail = h.stderrTail[1:]
	}
	h.stderrMu.Unlock()
}

func (h *host) stderrSummary() string {
	if h.stderrDone != nil {
		// Wait briefly for drainStderrTo to finish reading buffered bytes
		// after process exit, without stalling if a grandchild holds stderr.
		select {
		case <-h.stderrDone:
		case <-time.After(stderrTailWait):
		}
	}
	h.stderrMu.Lock()
	defer h.stderrMu.Unlock()
	if len(h.stderrTail) == 0 {
		return ""
	}
	return strings.Join(h.stderrTail, "; ")
}

func (h *host) quitErr(err error) error {
	base := quitErr(err)
	if tail := h.stderrSummary(); tail != "" {
		return fmt.Errorf("%w (%s)", base, tail)
	}
	return base
}

// lineLimit is the longest line this host reads from the child.
func (h *host) lineLimit() int {
	if h.maxLine > 0 {
		return h.maxLine
	}
	return maxWireLine
}

// headCost is a head's header cost: the UTF-8 bytes of every name and value,
// plus headEntryCost an entry. The child's side counts the same, so neither
// counts JSON escaping the other does not (a Link header's angle brackets, say)
// and a head one side takes is not refused by the other.
func headCost(h map[string]string) int {
	n := 0
	for k, v := range h {
		n += len(k) + len(v) + headEntryCost
	}
	return n
}

// ctrl is a call's pending control work: credit coalesces, an abort is once.
type ctrl struct {
	c      *call
	abort  bool
	credit int
}

// writeReq is one message for the writer: its result goes to done, when the
// sender needs it (a control abort, whose slot comes back once it is written).
type writeReq struct {
	b []byte
	// body goes after b as it is (fetchLine): the caller's own bytes, which
	// nothing writes into
	body []byte
	// rest is what of the line comes after b, nil for a line that is all in
	// b: a long value of the caller's own, and the line's end (hostLine)
	rest [2][]byte
	done chan error
}

// piece is how much of a line with a body is written at once: as much as a
// pipe takes, so a body in pieces is no more writes than one whole.
const piece = 64 << 10

var lineBufs = shelf.Of[bufio.Writer]{New: func() *bufio.Writer { return bufio.NewWriterSize(nil, piece) }}

// writeTo writes the line to w, one with a body a piece at a time.
func (r writeReq) writeTo(w io.Writer) error {
	if len(r.body) == 0 {
		_, err := w.Write(r.b)
		for _, b := range r.rest {
			if err == nil && len(b) > 0 {
				_, err = w.Write(b)
			}
		}
		return err
	}
	buf := lineBufs.Get()
	defer func() {
		buf.Reset(nil)
		lineBufs.Put(buf)
	}()
	buf.Reset(w)
	buf.Write(r.b)
	for b := range slices.Chunk(r.body, piece) {
		if _, err := buf.Write(b); err != nil {
			return err
		}
	}
	for _, b := range r.rest {
		buf.Write(b)
	}
	return buf.Flush()
}

// Loaded is how a plugin fared when the host loaded it.
type Loaded struct {
	Spec  string `json:"spec"`
	Error string `json:"error,omitempty"`
	// Ended is the call by which it would have ended the host while it
	// loaded, "process.exit(1)" (refuse in host.js), Error saying so
	Ended string `json:"ended,omitempty"`
	// Crashed says the host died as it loaded, and was started without it
	// (startWithout), Error saying how
	Crashed bool `json:"crashed,omitempty"`
	// Provides are the provider ids its auth hooks sign in to
	Provides []string `json:"provides,omitempty"`
	// ServedBy is, for each of them another plugin signs in to and
	// serves, that plugin's spec: the host runs one plugin per provider
	// id (Prefer)
	ServedBy map[string]string `json:"servedBy,omitempty"`
	// Tools are the tools its tool hook gives (tools.go)
	Tools []Tool `json:"tools,omitempty"`
	// Searches are the web search APIs its search hook gives (search.go)
	Searches []SearchDef `json:"searches,omitempty"`
	// ReadsSkills says its package.json's magpie.permissions asks for
	// SkillsRead, and it gives tools: they are told the calling agent's
	// Library skills (tools.go)
	ReadsSkills bool `json:"readsSkills,omitempty"`
	// Files are, for a plugin added by its path, the files of its folder
	// the host loaded as modules (withFiles in host.js); none is unknown
	Files []string `json:"files,omitempty"`
}

// Clash is a provider id more than one plugin signs in to. The host runs
// one of them for it: the one the user picked (Prefer), else the last in
// plugins.json, as OpenCode does. The others' sign-in to it goes unused.
type Clash struct {
	ID string `json:"id"` // the provider id, OpenCode's
	By string `json:"by"` // the spec of the plugin that serves it
	// With are the other plugins that sign in to it
	With []string `json:"with"`
}

// Clashes are the provider ids each loaded plugin shares with another,
// by the plugin's spec.
func Clashes(loaded []Loaded) map[string][]Clash {
	who := map[string][]string{}
	var ids []string
	for _, l := range loaded {
		for _, id := range l.Provides {
			if who[id] == nil {
				ids = append(ids, id)
			}
			who[id] = append(who[id], l.Spec)
		}
	}
	out := map[string][]Clash{}
	for _, id := range ids {
		specs := who[id]
		if len(specs) < 2 {
			continue
		}
		by := ""
		for _, l := range loaded {
			if slices.Contains(specs, l.Spec) && l.ServedBy[id] == "" {
				by = l.Spec
			}
		}
		for _, s := range specs {
			out[s] = append(out[s], Clash{ID: id, By: by, With: slices.DeleteFunc(slices.Clone(specs), func(x string) bool { return x == s })})
		}
	}
	return out
}

// hostLock is a lock a caller stops waiting for when its context ends: a
// host starting holds it while its Bun downloads (bunReadyWait at most),
// and a request is not held past its own deadline behind that (#6735).
type hostLock chan struct{}

func (l hostLock) Lock() { l <- struct{}{} }

func (l hostLock) TryLock() bool {
	select {
	case l <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l hostLock) LockCtx(ctx context.Context) error {
	select {
	case l <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l hostLock) Unlock() {
	select {
	case <-l:
	default:
		panic("plugin: unlock of unlocked hostMu")
	}
}

var (
	hostMu  = make(hostLock, 1)
	current *host
	// generation counts the hosts started, so a caller can tell a
	// restart happened (the provider cache is then stale)
	generation atomic.Int64
	// onChange are told a sign-in or the plugins changed.
	onChange   []func()
	onChangeMu sync.Mutex
	// onChangeNow are run before changed or listed returns (OnChangeNow)
	onChangeNow []func()
)

// telling counts the hooks told of a change or of a sign-in (OnChange,
// OnSignIn) that are still running, for Told. It is a count, not a WaitGroup: a host can tell a change while
// Told waits.
var telling struct {
	sync.Mutex
	*sync.Cond
	n int
}

func init() { telling.Cond = sync.NewCond(&telling.Mutex) }

// OnChange registers f to be told when a plugin sign-in or the plugins
// change (a sign-in saved or refreshed, a plugin added).
func OnChange(f func()) {
	onChangeMu.Lock()
	onChange = append(onChange, f)
	onChangeMu.Unlock()
}

// OnChangeNow registers f to be run at once when a plugin sign-in, the
// plugins or their listing change, before anything after it is answered:
// an "auth" event is read before the reply to the sign-in that saved it,
// so a look made once the sign-in returns doesn't get what was built
// before it (#2449). OnChange's are told in the background, where a busy
// machine may run them after that look. f must be quick: the host's
// replies wait for it.
func OnChangeNow(f func()) {
	onChangeMu.Lock()
	onChangeNow = append(onChangeNow, f)
	onChangeMu.Unlock()
}

var (
	onSignInMu sync.Mutex
	onSignIn   func(provider, account, said string)
)

// OnSignIn registers f to be told what a plugin said, outside an answer,
// its account's sign-in is: "expired", "kept" or "renewed" (a models
// hook's error saying it).
func OnSignIn(f func(provider, account, said string)) {
	onSignInMu.Lock()
	onSignIn = f
	onSignInMu.Unlock()
}

var (
	onUsageMu sync.Mutex
	onUsage   func(provider, account string, u OwnCall)
)

// OnUsage registers f to be told of each request a plugin reported it
// sent on its own (OwnCall): its provider id and the account key it was
// sent for. f is told in the background.
func OnUsage(f func(provider, account string, u OwnCall)) {
	onUsageMu.Lock()
	onUsage = f
	onUsageMu.Unlock()
}

var (
	onListedMu sync.Mutex
	onListed   []func()
)

// OnListed registers f to be told when the plugins have listed their
// providers and models anew and the list is another than the one kept
// before: a plugin signed in to lists its account's models only once the
// host has answered, after OnChange was told of the sign-in.
func OnListed(f func()) {
	onListedMu.Lock()
	onListed = append(onListed, f)
	onListedMu.Unlock()
}

var (
	onRelistedMu sync.Mutex
	onRelisted   []func(before, now []Provider)
)

// OnRelisted registers f to be told the providers kept before and those
// kept now each time the listing in the background, after a sign-in, a
// sign-out, a plugin's change or its options (Cached), keeps another
// list. f runs before that listing is done (Refreshed), so a model gone
// with a removed account has left the picks by then. A listing asked for
// (Providers: Fetch models, the hourly relist) is its caller's to compare.
func OnRelisted(f func(before, now []Provider)) {
	onRelistedMu.Lock()
	onRelisted = append(onRelisted, f)
	onRelistedMu.Unlock()
}

func relisted(before, now []Provider) {
	onRelistedMu.Lock()
	fs := append([]func(before, now []Provider){}, onRelisted...)
	onRelistedMu.Unlock()
	for _, f := range fs {
		f(before, now)
	}
}

func listed() {
	changedNow()
	onListedMu.Lock()
	fs := append([]func(){}, onListed...)
	onListedMu.Unlock()
	for _, f := range fs {
		tell(f)
	}
}

func changed() { changedBy(false) }

// changedBy is changed, told by the host (a sign-in a plugin or its
// sign-in saved) or by magpie itself: what the host tells starts a
// listing again only at the pace relistWait allows (forgetProvidersBy).
func changedBy(host bool) {
	forgetProvidersBy(host)
	tellChanged()
}

// savedAgain is told of the sign-in at account, of the plugin provider
// named, saved again by the host: a token renewed, a field the plugin
// keeps beside it. The sign-ins are read again and what is built on them
// follows (OnChange), but the plugins are not asked their lists again
// for it, unless that account's last list failed, when the sign-in just
// saved may be what it lacked. Every plugin was asked again for each
// such save, and a models hook that saves its sign-in as it is asked
// then had every plugin listed again at once, over and over: 5 GB of
// model lists and catalogs in minutes (JackChen on Discord).
func savedAgain(provider, account string) {
	if listFailed(provider, account) {
		forgetProvidersBy(true)
	}
	tellChanged()
}

// addedOrRemoved is changedBy(true) for the host's word that the account
// at key of the plugin provider named was signed in to or out of: one
// signed in to is asked its list (listScope.ask), though its provider
// acts only when asked (ListingAskedOnly). A sign-out asks the provider's
// other accounts nothing.
func addedOrRemoved(provider, account string) {
	var ask []string
	filememo.Look(AuthPath())
	if _, ok := authRaw()[account]; ok && provider != "" {
		ask = append(ask, provider)
	}
	forgetListing(true, nil, ask...)
	tellChanged()
}

func tellChanged() {
	changedNow()
	onChangeMu.Lock()
	fs := append([]func(){}, onChange...)
	onChangeMu.Unlock()
	for _, f := range fs {
		tell(f)
	}
}

func changedNow() {
	// the sign-ins are read again, even by a request holding the files it
	// read (filememo.Hold): a sign-in just saved is in what comes next
	filememo.Look(AuthPath())
	onChangeMu.Lock()
	fs := append([]func(){}, onChangeNow...)
	onChangeMu.Unlock()
	for _, f := range fs {
		f()
	}
}

// tell runs a hook in the background, counted in telling until it ends.
func tell(f func()) {
	telling.Lock()
	telling.n++
	telling.Unlock()
	go func() {
		defer func() {
			telling.Lock()
			if telling.n--; telling.n == 0 {
				telling.Broadcast()
			}
			telling.Unlock()
		}()
		f()
	}()
}

// Restart stops the host, so the next call starts one with the plugins
// as they are now. A host answering calls (a reply streaming, a sign-in
// waiting for its browser) finishes them first, while the calls made
// from now on go to the new one: a plugin updating never cuts a reply.
func Restart() { RestartFor() }

// RestartFor is Restart for a change of the plugins in specs alone (an
// install, an update, a removal, a switch): the next listing asks only
// their providers, and every other plugin's keep the lists they told
// (listScope). No spec is every plugin, as Restart. Each update had
// every plugin listed again, every vendor asked.
func RestartFor(specs ...string) {
	// one of them the host died loading is given another try
	letIn(specs...)
	lookAgain()
	// the next host loads the plugins as they are now: what this magpie
	// installed is not another magpie's change (checkList)
	seeList(true)
	hostMu.Lock()
	h := current
	current = nil
	hostMu.Unlock()
	if h != nil {
		h.retire()
	}
	if len(specs) == 0 {
		specs = nil
	}
	forgetListing(false, specs)
	tellChanged()
}

// retireWait is how long a retired host may go on answering its calls.
var retireWait = 10 * time.Minute

// retiring are the hosts finishing their calls before they stop.
var retiring = map[*host]bool{}

// retire stops h now when it answers no call, else once it has answered
// them (retireWait at most), in the background.
func (h *host) retire() {
	if h.stopIfIdle() {
		return
	}
	hostMu.Lock()
	retiring[h] = true
	hostMu.Unlock()
	go func() {
		defer func() {
			hostMu.Lock()
			delete(retiring, h)
			hostMu.Unlock()
		}()
		end := time.Now().Add(retireWait)
		for time.Now().Before(end) {
			if h.stopIfIdle() {
				return
			}
			select {
			case <-h.dead:
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
		h.stop()
	}()
}

// stopIfIdle stops h when it answers no call. A slot is held by every live
// or retiring call, so a call whose body is still draining counts too. The
// check and the stop are one step under h.mu, where admit takes a slot: a
// call admitted after it was found idle is never written to a closed stdin.
func (h *host) markStopping() {
	if !h.stopping {
		h.stopping = true
		if h.stopCh != nil {
			close(h.stopCh)
		}
	}
}

func (h *host) isStopping() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stopping
}

func (h *host) stopIfIdle() bool {
	h.mu.Lock()
	idle := len(h.slots) == 0
	if idle {
		h.markStopping()
	}
	h.mu.Unlock()
	if idle {
		h.stop()
	}
	return idle
}

// Running is whether a host is up.
func Running() bool {
	hostMu.Lock()
	defer hostMu.Unlock()
	return current != nil && current.alive()
}

// Warm starts the host if none is up and Bun is here, or was until a
// magpie update outgrew it (bunOutgrown). A plugin's page in
// the window whose plugin has a part for the host too (a local service
// its page goes to, as Magiczerowxy/magpie-chat's does) is served by the
// host, which is otherwise started only by a call: at launch, while the
// providers are first read, and after every Restart (a plugin installed,
// updated or set, a Bun update) only once something asks a plugin again.
// Opening such a page is that ask. A host that is up goes through get
// too, so one started before the gateway moved (hostAddr) is started
// again with the address the page's service needs.
func Warm(ctx context.Context) error {
	if !Running() {
		if bunOutgrown() {
			// all of the download, as long as ctx lets it, not the
			// bunReadyWait a call gives it: nothing asks again once a
			// page is open, and its service would stay down
			if _, err := Bun(ctx); err != nil {
				return err
			}
		} else if !HasBun() {
			return nil
		}
	}
	_, err := get(ctx)
	return err
}

// gone is why the host ended: what failed it (the child's exit, with its
// stderr's tail), or errHostGone. Only for a caller that has seen h.dead
// closed: fail sets h.err before it closes dead, and never again after.
func (h *host) gone() error {
	if h.err != nil {
		return h.err
	}
	return errHostGone
}

func (h *host) alive() bool {
	select {
	case <-h.dead:
		return false
	default:
		return true
	}
}

// StopRenewing is how long a stopped host that is renewing a sign-in has
// in all: past the 30s a plugin gives a vendor to answer a renewal
// (WorkBuddy's, MiniMax's). At 15s an answer that took longer was lost with
// the host.
const StopRenewing = 35 * time.Second

// stopWait is how long a stopped host has to finish its calls; while it
// is renewing a sign-in it has up to stopRenewing in all, since a vendor
// that rotates its refresh token has already spent the old one, and the
// account is signed out unless the new one is saved. A renewal a plugin
// makes in a request under client.auth.lock counts too (host.js'
// renewsNow); one that has asked the vendor nothing yet doesn't, and a host
// being stopped starts none.
var (
	stopWait     = 2 * time.Second
	stopRenewing = StopRenewing
)

// endNow is closed by EndNow.
var (
	endNow     = make(chan struct{})
	endNowOnce sync.Once
)

// EndNow has EndHosts wait for nothing more, a sign-in being renewed
// included: magpie was told to quit again while it waited.
func EndNow() { endNowOnce.Do(func() { close(endNow) }) }

func (h *host) stop() {
	h.mu.Lock()
	h.markStopping()
	h.mu.Unlock()
	h.in.Close()
	start := time.Now()
	wait := time.NewTimer(stopWait)
	defer wait.Stop()
	select {
	case <-h.dead:
		return
	case <-wait.C:
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for h.renewing.Load() > 0 && time.Since(start) < stopRenewing {
		select {
		case <-h.dead:
			return
		case <-endNow:
			h.kill()
			return
		case <-tick.C:
		}
	}
	h.kill()
}

// kill ends the host's child and every process it started: a plugin's
// headless browser or daemon outlived a host killed alone, with no parent
// to end it (620 msedge.exe and 57GB of temp profiles in an hour on one
// Windows machine, #5402). The tree is the host's session on Unix and its
// job on Windows (proc.StartTree), so nothing outside it is reached.
func (h *host) kill() {
	if h.tree != nil {
		h.tree.Kill()
		return
	}
	if h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
	}
}

// hostFile is host.js written where Bun can run it.
func hostFile() (string, error) { return hostScript("host", hostJS) }

// hostScript is a script of the host written where Bun can run it, named
// by what it holds.
func hostScript(name string, js []byte) (string, error) {
	sum := sha256.Sum256(js)
	dir := filepath.Join(filepath.Dir(catalog.CachePath()), "plugin-host")
	p := filepath.Join(dir, name+"-"+hex.EncodeToString(sum[:6])+".js")
	if b, err := steady.ReadFile(p); err == nil && bytes.Equal(b, js) {
		return p, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := steady.WriteFile(p, js, 0o644); err != nil {
		// Another instance may have put the same script there and opened
		// it for Bun, so Windows won't let us rename ours over it.
		if b, readErr := steady.ReadThere(p); readErr != nil || !bytes.Equal(b, js) {
			return "", err
		}
	}
	return p, nil
}

// get is the running host, started (Bun downloaded, the plugins loaded)
// when there is none.
func get(ctx context.Context) (*host, error) {
	checkList()
	if err := hostMu.LockCtx(ctx); err != nil {
		if e := bunNotReadyNow(err); e != nil {
			return nil, e
		}
		return nil, fmt.Errorf("waiting for the plugin host: %w", err)
	}
	defer hostMu.Unlock()
	return getLocked(ctx)
}

// getLocked requires hostMu. Gateway hooks bound both the lock wait and
// startup with their request-hook budget.
func getLocked(ctx context.Context) (*host, error) {
	if current == nil {
		hostStale.Store(false)
	} else if hostStale.Load() {
		if wait := staleWait(current); wait > 0 {
			// the plugins keep changing: this host goes on until it has
			// lived its wait (staleWait), then the change is taken
			staleLater(wait)
		} else if hostStale.Swap(false) {
			staleRetired(current)
			go current.retire()
			current = nil
		}
	}
	if current != nil && current.alive() && current.proxyMoved() {
		go current.retire()
		current = nil
	}
	if current != nil && current.alive() {
		return current, nil
	}
	h, err := start(ctx)
	if err != nil {
		return nil, err
	}
	current = h
	return h, nil
}

// stale counts the hosts in a row a change to the plugins replaced
// young (staleRetired), and holds the timer that takes a change once the
// host has lived its wait (staleLater). Under hostMu.
var stale struct {
	n     int
	timer *time.Timer
}

// staleYoung is how long after its wait a host must have lived for its
// replacement not to count as one more in a row; staleFloor is the first
// wait, from the third host in a row on, doubled each one after, up to
// staleCap. A var for the tests.
var (
	staleYoung = 15 * time.Second
	staleFloor = 5 * time.Second
	staleCap   = 5 * time.Minute
)

// staleNeed is how long a host must live before a change to the plugins
// replaces it, after n hosts in a row replaced young: none for the first
// two, so an edit to a plugin is taken at once.
func staleNeed(n int) time.Duration {
	if n < 2 {
		return 0
	}
	d := staleFloor
	for i := 2; i < n && d < staleCap; i++ {
		d *= 2
	}
	return min(d, staleCap)
}

// staleWait is how much longer h goes on before a change to the plugins
// replaces it. A plugin that writes into its own files as it starts, or
// anything else that changes them each time the host starts, had a new
// host started every few seconds for as long as magpie ran, every other
// plugin with it (lzyleo on Discord). A host not started here (the
// tests' fakes) has none.
func staleWait(h *host) time.Duration {
	if h.started.IsZero() {
		return 0
	}
	return staleNeed(stale.n) - time.Since(h.started)
}

// staleRetired counts h, replaced by a change to the plugins.
func staleRetired(h *host) {
	if !h.started.IsZero() && time.Since(h.started) < staleNeed(stale.n)+staleYoung {
		stale.n++
	} else {
		stale.n = 0
	}
	if stale.timer != nil {
		stale.timer.Stop()
		stale.timer = nil
	}
}

// staleLater takes the change to the plugins once wait has passed, the
// host asked for again then.
func staleLater(wait time.Duration) {
	if stale.timer != nil {
		return
	}
	log.Printf("plugin: the plugins keep changing (%d hosts in a row); the next host starts in %s", stale.n, wait.Round(time.Second))
	var t *time.Timer
	t = time.AfterFunc(wait, func() {
		hostMu.Lock()
		mine := stale.timer == t
		if mine {
			stale.timer = nil
		}
		hostMu.Unlock()
		if mine {
			changed()
		}
	})
	stale.timer = t
}

// staleStop forgets the hosts replaced in a row, and the change waiting.
func staleStop() {
	hostMu.Lock()
	if stale.timer != nil {
		stale.timer.Stop()
		stale.timer = nil
	}
	stale.n = 0
	hostMu.Unlock()
}

func start(ctx context.Context) (*host, error) {
	bun, err := hostBun(ctx)
	if err != nil {
		return nil, err
	}
	h, crashed, err := startOn(ctx, bun)
	var died *loadDeath
	loading := errors.As(err, &died)
	if crashed {
		err = whyDied(ctx, bun, err)
	}
	if err == nil || !crashed {
		// a Bun that can't be started at all isn't fallen back from: the
		// one before is the same build for this system, and setting this
		// one aside would mark a good version bad (#1877)
		return h, cantStart(bun, err)
	}
	if os.Getenv("MAGPIE_BUN") == "" {
		// the Bun magpie last took died starting the host: the one before
		// it, and the new one set aside when that one starts it
		if prev, ok := fallBack(); ok {
			if h, _, perr := startOn(ctx, prev); perr == nil {
				setAside(filepath.Base(filepath.Dir(bun)), fmt.Sprintf("the plugin host died on it: %s", err))
				return h, nil
			}
		}
	}
	if loading {
		// it ran, and died once its plugins loaded: one of them ended it
		if h, werr := startWithout(ctx, bun); werr == nil {
			return h, nil
		}
	}
	return nil, cantStart(bun, err)
}

var (
	catalogSyncing  sync.WaitGroup
	catalogCancelMu sync.Mutex
	catalogCancels  = map[int]context.CancelFunc{}
	catalogCancelID int
	syncCatalog     = catalog.SyncIfMissing // a var for tests
)

func cancelCatalogSyncs() {
	catalogCancelMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(catalogCancels))
	for _, c := range catalogCancels {
		cancels = append(cancels, c)
	}
	catalogCancels = map[int]context.CancelFunc{}
	catalogCancelMu.Unlock()
	for _, c := range cancels {
		c()
	}
	catalogSyncing.Wait()
}

// startOn starts the host on the bun given, its plugins loaded side by
// side; crashed is whether it died before it started.
func startOn(ctx context.Context, bun string) (*host, bool, error) {
	return startWith(ctx, bun, nil)
}

// startWith is startOn, for a search the plugins loaded one at a time.
func startWith(ctx context.Context, bun string, search *crashSearch) (*host, bool, error) {
	oneByOne := search != nil
	if !oneByOne {
		search = &crashSearch{}
	}
	js, err := hostFile()
	if err != nil {
		return nil, false, err
	}
	pi, err := hostScript("pi", piJS)
	if err != nil {
		return nil, false, err
	}
	opens, err := hostScript("opens", opensJS)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return nil, false, err
	}
	catalog.Seed() // the shipped copy, read until models.dev answers
	if catalog.Source() == "" {
		// a plugin's provider has the models models.dev lists for it, as in
		// OpenCode; sync in the background so starting the host never stalls
		// on models.dev (#1922, #1928).
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		catalogCancelMu.Lock()
		catalogCancelID++
		id := catalogCancelID
		catalogCancels[id] = cancel
		catalogCancelMu.Unlock()

		catalogSyncing.Add(1)
		go func() {
			defer catalogSyncing.Done()
			defer func() {
				catalogCancelMu.Lock()
				delete(catalogCancels, id)
				catalogCancelMu.Unlock()
				cancel()
			}()
			if err := syncCatalog(cctx); err == nil {
				forgetProviders()
			}
		}()
	}
	// what the host is about to load from, for noteFiles to rebase on
	seen, seenParts := seenStampParts()
	// the host outlives the request that started it
	proxy := hostProxy(env()) // what bunCommand gives it
	cmd := bunCommand(context.Background(), bun, settings.Dir(), "run", "--preload", opens, js)
	addr, key := hostAddr(cmd.Env), HostKey()
	log.Printf("plugin: host starts with %s", netLine(cmd.Env))
	cmd.Env = hostEnv(cmd.Env)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, false, err
	}
	// stdout and stderr are read apart from Wait (proc.Output), so the
	// child is reaped when it ends, whatever holds a copy of them
	output, err := proc.NewOutput(cmd)
	if err != nil {
		return nil, false, err
	}
	// started and counted live under one lock, so EndHosts misses none
	live.Lock()
	if live.ended {
		live.Unlock()
		output.Close()
		return nil, false, errHostsEnded
	}
	// in a tree of its own: what its plugins start is ended with it
	tree, waited, err := output.StartTree(cmd)
	if err != nil {
		live.Unlock()
		return nil, false, err
	}
	if live.efficient {
		tree.SetEfficiencyMode(true)
	}
	hctx, hcancel := context.WithCancel(context.Background())
	h := &host{
		cmd: cmd, in: in,
		calls:      map[int64]*call{},
		dead:       make(chan struct{}),
		stopCh:     make(chan struct{}),
		slots:      make(chan struct{}, callLimit()),
		streams:    make(chan struct{}, streamLimit()),
		out:        make(chan writeReq, callLimit()),
		ctrl:       map[int64]*ctrl{},
		ctrlWake:   make(chan struct{}, 1),
		ctx:        hctx,
		cancel:     hcancel,
		proxy:      proxy,
		proxyAt:    time.Now(),
		started:    time.Now(),
		addr:       addr,
		key:        key,
		output:     output,
		waited:     waited,
		tree:       tree,
		stderrDone: make(chan struct{}),
	}
	live.hosts[h] = true
	live.Unlock()
	go func() {
		defer close(h.stderrDone)
		drainStderrTo(output.Err, h.recordStderr)
		output.ErrRead()
	}()

	forgetTags() // a tag is what the running plugin says, before it says any
	go h.read(output.Out)
	go h.reap()
	go h.writerLoop()
	go h.ctrlLoop()
	generation.Add(1)

	l := Load()
	type item struct {
		Spec    string         `json:"spec"`
		Target  string         `json:"target"`
		Options map[string]any `json:"options,omitempty"`
		Gateway string         `json:"gateway,omitempty"`
		// Path asks the host which of its files it loaded (Loaded.Files)
		Path bool `json:"path,omitempty"`
	}
	var items []item
	var held []Loaded
	keepLeftOut()
	moved := MovedServices(l)
	for _, e := range l.Plugins {
		// a plugin that is only gateway middleware or an agent runs in
		// magpie (internal/middleware, internal/agentplug), not here
		if e.Off || InMagpieOnly(Target(e.Spec)) {
			continue
		}
		// one of the user's own whose files can't be read now (onPath)
		// would hold Bun's import of it, and every plugin with it: it is
		// left out until it can be read, which changes pathsStamp and
		// starts the host again
		if why := Held(Target(e.Spec)); why != "" {
			held = append(held, Loaded{Spec: e.Spec, Error: why})
			continue
		}
		// one the host died loading, as it was then (startWithout)
		if why := cmp.Or(search.out[e.Spec], leftOutFor(e.Spec, bun)); why != "" {
			held = append(held, Loaded{Spec: e.Spec, Error: why, Crashed: true})
			continue
		}
		if why := Unsafe(e); why != nil {
			id, _ := safeFrom(why.Package)
			if h.unsafe == nil {
				h.unsafe = map[string]error{}
			}
			h.unsafe[id] = why
		}
		items = append(items, item{e.Spec, Target(e.Spec), hostOptions(Target(e.Spec), e.Options, moved[e.Spec]), Gateway(Target(e.Spec)), IsPath(e.Spec)})
	}
	var res struct {
		Plugins []Loaded `json:"plugins"`
	}
	ictx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	catalogPath := catalog.Source()
	if catalogPath == "" {
		catalogPath = catalog.CachePath()
	}
	opts := settings.Load().PluginOptions
	err = h.call(ictx, "init", map[string]any{
		"authPath":      AuthPath(),
		"modelsDevPath": catalogPath,
		"piPath":        pi,
		"directory":     settings.Dir(),
		"config":        l.Config,
		"prefer":        l.Prefer,
		"options":       opts,
		"plugins":       items,
		"oneByOne":      oneByOne,
		"ahead":         search.ahead,
		"loadMillis":    loadWait().Milliseconds(),
		"listMillis":    pluginListWait.Milliseconds(),
		// this host's own start, for the locks it makes (lockRenew)
		"born":           proc.StartStamp(h.cmd.Process.Pid),
		"lockMillis":     renewLockWait.Milliseconds(),
		"lockTickMillis": renewLockTick.Milliseconds(),
		"lineMax":        h.lineLimit(),
		"heavy": map[string]any{
			"mb":          heavyBound(),
			"afterMillis": heavyAfter.Milliseconds(),
			"everyMillis": heavyEvery.Milliseconds(),
		},
		"rest": map[string]any{
			"quietMillis": restQuiet.Milliseconds(),
			"everyMillis": restEvery.Milliseconds(),
		},
	}, &res)
	if err != nil {
		crashed := !h.alive()
		if crashed {
			err = h.whileLoading(err)
		}
		h.stop()
		return nil, crashed, fmt.Errorf("starting plugins: %w", err)
	}
	res.Plugins = append(res.Plugins, held...)
	h.loaded = res.Plugins
	noteFiles(res.Plugins, seen, seenParts, h.started)
	noteLoaded(res.Plugins)
	noteHanded(opts)
	noteTools(res.Plugins)
	noteSearches(res.Plugins)
	for _, p := range res.Plugins {
		if p.Error != "" {
			log.Printf("plugin %s didn't load: %s", p.Spec, p.Error)
		}
	}
	h.mu.Lock()
	h.watched = true
	h.mu.Unlock()
	return h, false, nil
}

// ServePages sets whether this magpie's host runs the services plugins'
// pages talk to (magpie.page.service), true until it is set. The app,
// magpie web, serve, tray and tui do; a command such as magpie plugin
// update doesn't, and its host may start while the app's host holds the
// service's port: a plugin that waits for its port then holds the
// command up, and goes on trying it in the background, to take it from
// the app's host when that restarts (#5187).
func ServePages(on bool) { noPageServices.Store(!on) }

var noPageServices atomic.Bool

// hostOptions are the options the host hands the plugin at target. In a
// magpie that runs no page services, a service the plugin's option
// moves is moved to a free port of its own, so the plugin's other parts
// load at once beside the app's host holding the real one. In one that
// does, a service another plugin's shares a port with runs where moved
// puts it (MovedServices), as its page is told. One no option moves is
// handed the plugin's options as they are.
func hostOptions(target string, options map[string]any, moved *MovedService) map[string]any {
	if !noPageServices.Load() {
		return moved.Apply(options)
	}
	w, _ := Window(target)
	if w == nil || w.Page == nil || w.Page.Service == nil || w.Page.Service.Option == "" {
		return options
	}
	port, err := freePort()
	if err != nil {
		return options
	}
	out := make(map[string]any, len(options)+1)
	maps.Copy(out, options)
	out[w.Page.Service.Option] = float64(port)
	return out
}

// freePort is a TCP port on 127.0.0.1 nothing listens on just now.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// pluginLoadWait bounds one plugin's load in the host, and
// pluginListWait one provider's model list in a listing: a plugin stuck on
// its vendor (a sign-in refused and tried again) is given up on by itself,
// within init's and refreshDeadline's own bounds, rather than holding up
// every plugin loaded or listed with it. Tests shorten them; a load's is
// loadWait's own unless one does.
var (
	pluginLoadWait time.Duration
	pluginListWait = 20 * time.Second
)

// loadWait is how long one plugin's load is given: 20 seconds, and a minute
// in a test binary. On a machine busy with other suites the repo's fake
// plugin took over 20s to load, and the test found no plugin to sign in to
// (TestAgyTUIGeminiPoolOutKeepsClaudeOnTheAccount).
func loadWait() time.Duration {
	switch {
	case pluginLoadWait > 0:
		return pluginLoadWait
	case os.Getenv(testSandbox) != "":
		return time.Minute
	}
	return 20 * time.Second
}

// heavyMB is how much memory a host may hold before it is replaced:
// past it, and still past it after a full collection, the host says so
// ("heavy") and a new host takes the calls made from then on while the
// old one finishes its own (recycle). A plugin that holds on to what
// its requests leave behind grows the shared host until the system ends
// it: 783 MiB after 2h25m on a small Linux server, where the kernel's
// OOM killer took it, with four plugins and their requests going through
// it. Measured with every plugin of that report loaded and 3000 600KB
// requests, 4 at a time, a host holds 84 to 236 MiB, so the bound leaves
// room for that twice over. The host checks every heavyEvery, once it
// has been up heavyAfter; tests shorten all three.
var (
	heavyMB    = 512
	heavyAfter = 10 * time.Minute
	heavyEvery = time.Minute
)

// restQuiet is how long the host is asked nothing before it gives its
// memory back (host.js restLater), restEvery the least time from one such
// rest to the next; tests shorten both.
var (
	restQuiet = 30 * time.Second
	restEvery = 5 * time.Minute
)

// heavyBound is the host's memory bound, in MiB: heavyMB, or half of what
// magpie's processes may use when that is less (a container's limit,
// proc.MemLimit), heavyFloorMB at least. heavyMB alone is the whole of a
// 512 MiB container, so a host growing in one was ended by the kernel's
// OOM killer, magpie with it, before it was ever replaced (precis1onz on
// X). Half leaves the other half to magpie and the Claude Code it runs.
func heavyBound() int {
	limit, _ := heavyMemLimit()
	if limit <= 0 {
		return heavyMB
	}
	return min(heavyMB, max(int(limit>>21), heavyFloorMB))
}

// heavyFloorMB is the least heavyBound gives: a host with a few plugins
// holds ~60 MiB before its first request.
const heavyFloorMB = 128

// heavyMemLimit is what heavyBound reads the limit from; a var for tests.
var heavyMemLimit = proc.MemLimit

// recycle replaces h, when it is still the host calls go to, as a plugin
// update does (Restart): the calls h is answering finish on it, and the
// next call starts a new host. recycles counts the hosts it replaced.
func (h *host) recycle() {
	hostMu.Lock()
	if current != h {
		hostMu.Unlock()
		return
	}
	current = nil
	hostMu.Unlock()
	recycles.Add(1)
	h.retire()
	changed()
}

var recycles atomic.Int64

// logLineCap is how much of one line of a plugin's magpie logs. A line used
// to be logged whole up to 4 MiB, most of app.log's 5 (applog.Limit), so two
// of them left nothing else in it.
const logLineCap = 16 << 10

// drainStderr logs the child's stderr a line at a time, each up to
// logLineCap, and reads it to its end, so the child is never left blocked on
// a pipe nobody reads.
func drainStderr(r io.Reader) {
	drainStderrTo(r, nil)
}

func drainStderrTo(r io.Reader, onLine func(string)) {
	br := bufio.NewReaderSize(r, logLineCap)
	for {
		part, err := br.ReadSlice('\n')
		got := len(part)
		// the next read writes over part
		line := string(bytes.TrimSuffix(bytes.TrimSuffix(part, []byte("\n")), []byte("\r")))
		size := len(line)
		for errors.Is(err, bufio.ErrBufferFull) {
			part, err = br.ReadSlice('\n')
			got += len(part)
			size += len(bytes.TrimSuffix(part, []byte("\n")))
		}
		if got > 0 {
			line = cutTo(line, logLineCap, size)
			log.Printf("plugin: %s", line)
			if onLine != nil {
				onLine(line)
			}
		}
		if err != nil {
			return
		}
	}
}

// cutLog is s, a plugin's message for the log, up to logLineCap.
func cutLog(s string) string { return cutTo(s, logLineCap, len(s)) }

// cutTo is s, the start of a text of size bytes, up to max bytes and whole
// characters, saying how much of the text is left out.
func cutTo(s string, max, size int) string {
	if len(s) > max {
		s = s[:max]
	}
	if size <= len(s) {
		return s
	}
	for n := 1; n < utf8.UTFMax && n <= len(s); n++ {
		if c := s[len(s)-n]; utf8.RuneStart(c) {
			if !utf8.FullRuneInString(s[len(s)-n:]) {
				s = s[:len(s)-n]
			}
			break
		}
	}
	return fmt.Sprintf("%s… (%d more bytes)", s, size-len(s))
}

// readBuf is the size of the reader on the host's stdout. host.js sends a
// reply's bytes in frames of at most 64 KiB (MAX_FRAME), ~88 KB once in
// base64 and a chunk line, so one ReadSlice holds every frame; a longer
// line is read in parts by readLine. It was 1 MiB, held by every host for
// as long as it ran, and written through by a stream's frames.
const readBuf = 128 << 10

func (h *host) read(out io.Reader) {
	r := bufio.NewReaderSize(out, readBuf)
	for {
		line, err := readLine(r, h.lineLimit())
		if len(line) > 0 {
			h.heard.Add(1)
			// a line that isn't a chunk frame is unmarshalled into a message
			// of its own: one the frames share would be on the heap, made
			// again for every frame
			if m, ok := chunkFrame(line); ok {
				h.dispatch(m)
			} else {
				var j message
				if json.Unmarshal(line, &j) == nil {
					h.dispatch(j)
				}
			}
		}
		if errors.Is(err, errLineTooLong) {
			// a child that never ends a line: stop it rather than allocate
			h.fail(fmt.Errorf("the plugin host sent a line longer than %d bytes", h.lineLimit()))
			h.kill()
			break
		}
		if err != nil {
			break
		}
	}
	if h.output != nil {
		h.output.OutRead()
	}
	h.fail(h.quitErr(h.wait()))
}

var (
	chunkHead = []byte(`{"id":`)
	chunkMid  = []byte(`,"event":"chunk","data":"`)
)

// chunkFrame is the chunk frame in line when it has exactly the shape
// host.js's chunkLine writes, {"id":N,"event":"chunk","data":"…"}, with
// nothing in the data JSON would escape: the reply's bytes come in these,
// and encoding/json scanned every base64 byte of each, several times what
// decoding them costs. Any other line is not one, and is unmarshalled; push
// checks the data is base64 of a frame's size either way.
//
// The frame's bytes are decoded from line itself into a slice of exactly
// their size: that slice is the one allocation a frame costs. Its base64
// is never copied into a string, and data that doesn't decode is left to
// encoding/json, which push refuses as before.
func chunkFrame(line []byte) (message, bool) {
	line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
	rest, ok := bytes.CutPrefix(line, chunkHead)
	if !ok {
		return message{}, false
	}
	i := bytes.IndexByte(rest, ',')
	if i <= 0 || i > 18 {
		return message{}, false
	}
	var id int64
	for _, c := range rest[:i] {
		if c < '0' || c > '9' {
			return message{}, false
		}
		id = id*10 + int64(c-'0')
	}
	data, ok := bytes.CutPrefix(rest[i:], chunkMid)
	if !ok {
		return message{}, false
	}
	data, ok = bytes.CutSuffix(data, []byte(`"}`))
	if !ok || bytes.IndexByte(data, '"') >= 0 || bytes.IndexByte(data, '\\') >= 0 {
		return message{}, false
	}
	kept := frameBuf(decodedLen(data))
	n, err := base64.StdEncoding.Decode(*kept, data)
	if err != nil {
		freeFrameBuf(kept)
		return message{}, false
	}
	return message{ID: id, Event: "chunk", raw: (*kept)[:n], kept: kept}, true
}

// frameBufs hold the buffers frames are decoded into, by size: class i
// holds buffers of 512<<i bytes, up to maxFrame. A body gives a frame's
// buffer back once it has copied every byte out, so a stream reads its
// frames through a few buffers instead of allocating one a frame. A
// buffer waits in a pool only until the GC after next, like any
// sync.Pool's.
var frameBufs [frameClasses]sync.Pool

const (
	frameSmallest = 512
	frameClasses  = 8 // 512 B … 64 KiB
)

// frameBuf is a buffer of n bytes from the smallest class that holds n.
// A frame past maxFrame, which push refuses, gets a buffer of its own.
func frameBuf(n int) *[]byte {
	if n > frameSmallest<<(frameClasses-1) {
		b := make([]byte, n)
		return &b
	}
	c := 0
	for frameSmallest<<c < n {
		c++
	}
	if p, _ := frameBufs[c].Get().(*[]byte); p != nil {
		*p = (*p)[:n]
		return p
	}
	b := make([]byte, n, frameSmallest<<c)
	return &b
}

// freeFrameBuf gives a buffer frameBuf made back to its class. Only the
// one reader of its bytes calls it, once it is done with them.
func freeFrameBuf(p *[]byte) {
	c := 0
	for c < frameClasses && frameSmallest<<c != cap(*p) {
		c++
	}
	if c < frameClasses {
		frameBufs[c].Put(p)
	}
}

// decodedLen is how many bytes padded base64 data decodes to, its padding
// counted out: DecodedLen's two more would put a 64 KiB frame a page
// past 64 KiB. Data that turns out shorter only leaves the slice longer.
func decodedLen(data []byte) int {
	n := base64.StdEncoding.DecodedLen(len(data))
	if len(data)%4 == 0 {
		for i := len(data) - 1; i >= len(data)-2 && i >= 0 && data[i] == '='; i-- {
			n--
		}
	}
	return n
}

// readLine reads one '\n'-terminated line, at most max bytes, so a child that
// never ends a line cannot make the host allocate without bound. It is
// errLineTooLong once max is passed. A line that fits in r's buffer, every
// chunk frame host.js writes, is that buffer, not a copy: it is good until
// r's next read, and its reader copies out what it keeps.
func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if line == nil && !errors.Is(err, bufio.ErrBufferFull) {
			if len(part) > max {
				return nil, errLineTooLong
			}
			return part, err
		}
		if len(line)+len(part) > max {
			return nil, errLineTooLong
		}
		line = append(line, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return line, err
	}
}

// dispatch hands a message from the child to its call, or to the host when
// it is the host's own (ID 0). Neither the host's events nor an answer is
// in a frame's path: what they keep of m is taken in their own functions
// and branches, so a frame's message stays off the heap.
func (h *host) dispatch(m message) {
	if m.ID == 0 {
		h.hostEvent(m)
		return
	}
	h.mu.Lock()
	c := h.calls[m.ID]
	h.mu.Unlock()
	if c == nil {
		return
	}
	if m.Event != "" {
		if c.stream {
			c.push(m)
		}
		return
	}
	answer := m
	c.transition(callAnswered, nil, &answer)
}

// hostEvent is a message the host sends of its own, not a call's.
func (h *host) hostEvent(m message) {
	switch m.Event {
	case "auth":
		if m.Again {
			savedAgain(m.Provider, m.Account)
		} else {
			addedOrRemoved(m.Provider, m.Account)
		}
	case "recovered":
		// the host read plugin-auth.json from its last good
		// generation (#1505): the GUI says so
		lastgood.Noted(AuthPath(), m.Said)
	case "renewing":
		h.renewing.Store(int32(m.Count))
	case "born":
		// not here: a host whose input is full would hold up its output
		go h.tellBorn(m.Pid, m.Count)
	case "loading":
		h.mu.Lock()
		h.loading = append(h.loading, m.Spec)
		h.mu.Unlock()
	case "signIn":
		onSignInMu.Lock()
		f := onSignIn
		onSignInMu.Unlock()
		if f != nil {
			// counted, so Told waits for it: it writes the
			// account's lapse into logins.json (#1935)
			tell(func() { f(m.Provider, m.Account, m.Said) })
		}
	case "load":
		noteLoads(m.Provider, m.Account, m.Loads, time.Now())
	case "tag":
		noteTags(m.Provider, m.Tags)
	case "usage":
		onUsageMu.Lock()
		f := onUsage
		onUsageMu.Unlock()
		if f != nil && m.Usage != nil && m.Provider != "" {
			u := *m.Usage
			tell(func() { f(m.Provider, m.Account, u) })
		}
	case "cliProgress":
		toldCLIProgress(m.Provider, m.Done, m.Total)
	case "toast":
		log.Printf("plugin: %s", cutLog(m.Title+" "+m.Message))
	case "log":
		log.Printf("plugin [%s]: %s", cutTo(m.Level, 32, len(m.Level)), cutLog(m.Message))
	case "heavy":
		log.Printf("plugin: the host holds %d MiB after a collection; a new one takes the next calls", m.Count)
		go h.recycle()
	}
}

// tellBorn answers the host's question n: when process pid started
// (proc.StartStamp), so a renewal lock is judged by the process that made
// it and not by a pid given out again (host.js holding).
func (h *host) tellBorn(pid, n int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = h.enqueue(ctx, map[string]any{"method": "born", "params": map[string]any{"n": n, "born": proc.StartStamp(pid)}})
}

// enqueue hands one message to the writer goroutine. It waits only for room in
// the bounded queue, honoring ctx and the host's own end, so a caller is never
// parked in a blocked write and a host that is gone makes it return. Messages
// keep their order, so an abort is written after the fetch it belongs to.
func (h *host) enqueue(ctx context.Context, v any) error {
	return h.enqueueDone(ctx, v, nil)
}

// enqueueDone is enqueue, asking the writer to report the write's result on
// done (nil for a write that succeeded).
func (h *host) enqueueDone(ctx context.Context, v any, done chan error) error {
	return h.enqueueCall(ctx, v, done, nil)
}

// enqueueCall commits acceptance with the lifecycle while holding h.mu.
// Waiting for writer room owns no lifecycle lock, so cancellation can
// release an unsent call and the next attempt cannot enqueue it.
func (h *host) enqueueCall(ctx context.Context, v any, done chan error, c *call) error {
	return h.enqueueOwned(ctx, v, done, c, callSending)
}

func (h *host) enqueueOwned(ctx context.Context, v any, done chan error, c *call, state callState) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return h.enqueueLine(ctx, writeReq{b: append(b, '\n'), done: done}, c, state)
}

// creditLine is the credit of n bytes to call id, as the line the host
// reads, byte for byte what json.Marshal wrote of it. A stream gives one
// every quarter window it reads, and json.Marshal took two maps and a
// dozen allocations a credit; this is one, the line itself.
func creditLine(id int64, n int) []byte {
	b := make([]byte, 0, len(`{"method":"credit","params":{"id":,"n":}}`)+2*20+1)
	b = strconv.AppendInt(append(b, `{"method":"credit","params":{"id":`...), id, 10)
	b = strconv.AppendInt(append(b, `,"n":`...), int64(n), 10)
	return append(b, "}}\n"...)
}

// fetchLine is Fetch's call id for r, as the line the host reads, and its
// body after the line as the bytes it is, params.bytes of them and a
// newline. In the line, in base64, a body was a third more to write and to
// read, and the host held it as the line, the string parsed out of it and the
// bytes of that, all before it had the text a plugin's fetch is given.
func fetchLine(id int64, r FetchRequest) (writeReq, error) {
	head, err := json.Marshal(map[string]any{"id": id, "method": "fetch", "params": r})
	if err != nil {
		return writeReq{}, err
	}
	// head ends in params' "}" and the call's: window and bytes go before
	// them
	head = append(head[:len(head)-2], `,"window":`+strconv.Itoa(streamWindow)...)
	if len(r.Body) == 0 {
		return writeReq{b: append(head, "}}\n"...)}, nil
	}
	head = append(head, `,"bytes":`+strconv.Itoa(len(r.Body))...)
	return writeReq{
		b:    append(head, "}}\n"...),
		body: r.Body,
		rest: [2][]byte{[]byte("\n")},
	}, nil
}

// callLine is the line of call id: params marshalled with it, or, when
// they were built as a line's already (paramsBuf), the call's head
// written into the room left before them, the body not copied again.
func callLine(id int64, method string, params any) (writeReq, error) {
	p, ok := params.(lineParams)
	if !ok {
		b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		return writeReq{b: append(b, '\n')}, err
	}
	m, err := json.Marshal(method)
	if err != nil {
		return writeReq{}, err
	}
	var at [lineHead]byte
	head := strconv.AppendInt(append(at[:0], `{"id":`...), id, 10)
	head = append(append(head, `,"method":`...), m...)
	head = append(head, `,"params":`...)
	req := writeReq{b: p.b}
	if p.shared == nil {
		req.b = append(req.b, "}\n"...)
	} else {
		req.rest = [2][]byte{p.shared, append(p.end, "}\n"...)}
	}
	if len(head) > lineHead {
		req.b = slices.Concat(head, req.b[lineHead:])
		return req, nil
	}
	start := lineHead - len(head)
	copy(req.b[start:], head)
	req.b = req.b[start:]
	return req, nil
}

// lineHead is the room a paramsBuf leaves before its params for a call's
// head: {"id":…,"method":"gatewayRequest","params": fits in it.
const lineHead = 64

// lineParams is a call's params object as JSON, compacted, after
// lineHead bytes of room for the head of the line it goes in. With shared
// set, b ends where that value goes and end is what comes after it.
type lineParams struct{ b, shared, end []byte }

// paramsBuf builds a call's params with raw JSON values written straight
// into the line they go in, compacted: json.Marshal took a RawMessage
// through a buffer grown to it twice over, copied it out, and once more
// for the line's newline, so a hook's request and reply were some five
// times their size on every request a gateway hook saw. One value may be
// left where it is (shared).
type paramsBuf struct{ b, shared, end []byte }

// shareMin is the shortest value left where it is: a shorter one costs less
// to copy than to write on its own.
const shareMin = 32 << 10

// newParams is a paramsBuf with room for size bytes of raw values.
func newParams(size int) *paramsBuf {
	b := make([]byte, lineHead+1, lineHead+size+512)
	b[lineHead] = '{'
	return &paramsBuf{b: b}
}

// raw puts key's value v in, compacted, as json.Marshal puts a
// RawMessage (a nil one is null). It says false, and puts nothing in,
// when v isn't JSON.
func (p *paramsBuf) raw(key string, v []byte) bool {
	if v == nil {
		v = []byte("null")
	}
	b := p.last()
	mark := len(*b)
	*b = append(append(append(*b, '"'), key...), `":`...)
	buf := bytes.NewBuffer(*b)
	if json.Compact(buf, v) != nil {
		*b = (*b)[:mark]
		return false
	}
	*b = append(escapeSeps(buf.Bytes(), mark), ',')
	return true
}

// last is the piece of the line the next value goes in.
func (p *paramsBuf) last() *[]byte {
	if p.shared != nil {
		return &p.end
	}
	return &p.b
}

// share puts key's value v in, after the raw ones, without a copy: the
// line's writer writes v itself, so v must not change until it has. An
// agent's request is its whole conversation, ~1 MB on every turn, and was
// checked and copied for the hooks before it went out and again with its
// reply. One value of a line can be, one the caller knows to be valid JSON
// (another would spoil the line, and with it the host every plugin shares)
// and shareable.
func (p *paramsBuf) share(key string, v []byte) {
	p.b = append(append(append(p.b, '"'), key...), `":`...)
	p.shared, p.end = v, append(make([]byte, 0, 512), ',')
}

// shareable reports a JSON value worth leaving where it is that can go in a
// line as it stands.
func shareable(v []byte) bool { return len(v) >= shareMin && !endsLine(v) }

// endsLine reports a character in b that ends a line, to some reader. In
// JSON the first two are only ever between values, which raw closes up.
func endsLine(b []byte) bool {
	return bytes.IndexByte(b, '\n') >= 0 || bytes.IndexByte(b, '\r') >= 0 ||
		bytes.Contains(b, lineSep) || bytes.Contains(b, paraSep)
}

// escapeSeps writes each U+2028 and U+2029 in b[from:] as \u2028 and
// \u2029, as json.Marshal does, so no reader of the host's lines takes
// either for the end of one. It moves the bytes after each one along in
// place, from the end, and copies nothing when there are none.
func escapeSeps(b []byte, from int) []byte {
	n := bytes.Count(b[from:], lineSep) + bytes.Count(b[from:], paraSep)
	if n == 0 {
		return b
	}
	r := len(b)
	b = slices.Grow(b, 3*n)[:r+3*n]
	w := len(b)
	for n > 0 {
		i := from + bytes.LastIndex(b[from:r], lineSep[:2])
		if b[i+2] != lineSep[2] && b[i+2] != paraSep[2] {
			// another character with these two bytes: keep looking before it
			k := r - i
			copy(b[w-k:w], b[i:r])
			w, r = w-k, i
			continue
		}
		last := b[i+2]
		k := r - (i + 3)
		copy(b[w-k:w], b[i+3:r])
		w -= k + 6
		copy(b[w:], `\u2028`)
		if last == paraSep[2] {
			b[w+5] = '9'
		}
		r = i
		n--
	}
	return b
}

var lineSep, paraSep = []byte("\u2028"), []byte("\u2029")

// with is the params: what raw put in, then small's members.
func (p *paramsBuf) with(small map[string]any) (lineParams, error) {
	rest, err := json.Marshal(small)
	if err != nil {
		return lineParams{}, err
	}
	b := p.last()
	if len(rest) == 2 { // {}
		*b = append(bytes.TrimSuffix(*b, []byte(",")), '}')
	} else {
		*b = append(*b, rest[1:]...)
	}
	return lineParams{p.b, p.shared, p.end}, nil
}

// enqueueLine is enqueueOwned for a call already a line.
func (h *host) enqueueLine(ctx context.Context, req writeReq, c *call, state callState) error {
	for {
		h.mu.Lock()
		if !h.alive() {
			h.mu.Unlock()
			return h.gone()
		}
		if err := ctx.Err(); err != nil {
			h.mu.Unlock()
			return err
		}
		if c != nil && c.state != state {
			h.mu.Unlock()
			if err := c.givenUp(); err != nil {
				return err
			}
			return errHostGone
		}
		select {
		case h.out <- req:
			if c != nil && state == callSending {
				c.transitionLocked(callAccepted, nil, nil)
			}
			h.mu.Unlock()
			return nil
		default:
		}
		if h.outSpace == nil {
			h.outSpace = make(chan struct{})
		}
		space := h.outSpace
		h.mu.Unlock()
		select {
		case <-space:
		case <-ctx.Done():
			return ctx.Err()
		case <-h.dead:
			return h.gone()
		}
	}
}

func (h *host) tookWrite() {
	h.mu.Lock()
	if h.outSpace != nil {
		close(h.outSpace)
		h.outSpace = nil
	}
	h.mu.Unlock()
}

// writerLoop is the one goroutine that writes the child's stdin, until the
// host is gone or a write fails. A failed write fails the host, so nobody
// waiting on a write result is left waiting for a host that is already gone.
// Not once it is being stopped: a request given up on as magpie quits sends an
// abort after the input was closed, and the host was taken for gone in the
// middle of a renewal, with nobody left waiting for it.
func (h *host) writerLoop() {
	fed := &fedWriter{h: h}
	for {
		select {
		case <-h.dead:
			return
		case req := <-h.out:
			h.tookWrite()
			if !h.alive() {
				if req.done != nil {
					req.done <- h.gone()
				}
				return
			}
			fed.n = 0
			err := req.writeTo(fed)
			if err != nil && h.isStopping() {
				// stop closed its input: it isn't gone yet, it may be saving a
				// sign-in, and its output says when it is
				if req.done != nil {
					req.done <- err
				}
				continue
			}
			if err != nil {
				// End the host before the writer's caller hears of it, so a
				// caller freed by the failure finds the host already dead.
				h.fail(fmt.Errorf("writing to the plugin host: %w", err))
			}
			if req.done != nil {
				req.done <- err
			}
			if err != nil {
				return
			}
		}
	}
}

// fail ends the host once: its context and dead channel, every message still
// queued for the writer answered with err, and every incomplete call let go —
// so no caller waits for a write that will never come, and a body nothing reads
// or closes cannot keep its buffer or slot.
func (h *host) fail(err error) {
	h.failOnce.Do(func() {
		h.mu.Lock()
		if h.err == nil {
			h.err = err
		}
		why := h.err
		close(h.dead)
		var stops []func() bool
		for _, c := range h.calls {
			if stop := c.transitionLocked(callHostFailed, why, nil); stop != nil {
				stops = append(stops, stop)
			}
		}
		h.mu.Unlock()
		for _, stop := range stops {
			stop()
		}
		h.cancel()
		h.dropCtrl()
	drain:
		for {
			select {
			case req := <-h.out:
				if req.done != nil {
					req.done <- err
				}
			default:
				break drain
			}
		}
	})
}

// credit queues the bytes the reader gave back for a call. The control loop
// coalesces them with any already waiting, so a fast reader's many small
// credits become one write.
func (h *host) credit(c *call, n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ctrlMu.Lock()
	if !h.alive() || c.state != callActive {
		h.ctrlMu.Unlock()
		return
	}
	ct := h.ctrl[c.id]
	if ct == nil {
		ct = &ctrl{c: c}
		h.ctrl[c.id] = ct
	}
	ct.credit += n
	h.ctrlMu.Unlock()
	h.wakeCtrl()
}

// abort queues a fetch to stop. It is not dropped: the call keeps its slot
// until the abort is written (or the host dies), so a child that stopped
// reading its stdin cannot grow the backlog past the call limit.
func (h *host) abort(c *call) {
	c.settle(context.Canceled)
}

func (h *host) wakeCtrl() {
	select {
	case h.ctrlWake <- struct{}{}:
	default:
	}
}

// ctrlLoop is the one goroutine that writes control work to the child, until
// the host is gone.
func (h *host) ctrlLoop() {
	for {
		select {
		case <-h.dead:
			h.dropCtrl()
			return
		case <-h.ctrlWake:
		}
		h.pumpCtrl()
	}
}

// pumpCtrl writes the control work waiting, an abort before a credit, until
// none is left. A call settling with an abort owed keeps its slot until that
// abort's write is known (written, or failed with the host), so a child that
// stopped reading its stdin cannot grow the backlog past the call limit.
func (h *host) pumpCtrl() {
	for {
		h.ctrlMu.Lock()
		var ct *ctrl
		for id, v := range h.ctrl {
			ct = v
			delete(h.ctrl, id)
			break
		}
		h.ctrlMu.Unlock()
		if ct == nil {
			return
		}
		if ct.abort {
			done := make(chan error, 1)
			if err := h.enqueueOwned(h.ctx, map[string]any{"method": "abort", "params": map[string]any{"id": ct.c.id}}, done, ct.c, callAborting); err == nil {
				select {
				case <-done:
				case <-h.dead:
				}
			}
			ct.c.transition(callAbortWritten, nil, nil)
		}
		if ct.credit > 0 {
			_ = h.enqueueLine(h.ctx, writeReq{b: creditLine(ct.c.id, ct.credit)}, ct.c, callActive)
		}
	}
}

// dropCtrl drops work after lifecycle transitions have released failed calls.
func (h *host) dropCtrl() {
	h.ctrlMu.Lock()
	defer h.ctrlMu.Unlock()
	for id := range h.ctrl {
		delete(h.ctrl, id)
	}
}

// begin takes a call's admission slot and registers it. It is errTooManyCalls
// when the host already holds its limit of live and retiring calls, so a new
// call fails clearly rather than a legitimate accepted reply being cut short.
func (h *host) begin(stream bool) (int64, *call, error) {
	if stream {
		// a stream holds one window of the budget as well as a call slot, so
		// the RPC reserve is never spent on one more stream
		select {
		case h.streams <- struct{}{}:
		default:
			return 0, nil, errTooManyCalls
		}
	}
	return h.admit(stream)
}

// beginStream is begin for a fetch: while the budget's stream windows or total
// call slots are all held it waits for them to come free, for streamWait at
// most and only while ctx lives, rather than failing a request that would have
// run a moment later (#3890, #10946). The wait is outside h.mu.
func (h *host) beginStream(ctx context.Context) (int64, *call, error) {
	return h.beginWait(ctx, true)
}

// beginWait waits up to streamWait for a stream window (when stream is true)
// and a call slot, honoring ctx cancellation, host death, and host stopping,
// then registers the call under h.mu.
func (h *host) beginWait(ctx context.Context, stream bool) (int64, *call, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, context.Cause(ctx)
	}
	var (
		t        *time.Timer
		deadline <-chan time.Time
	)
	waitFor := func(ch chan struct{}) error {
		select {
		case ch <- struct{}{}:
			return nil
		default:
		}
		if t == nil {
			t = time.NewTimer(streamWait)
			deadline = t.C
		}
		select {
		case ch <- struct{}{}:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-h.dead:
			return h.gone()
		case <-h.stopCh:
			return errHostStopping
		case <-deadline:
			return ErrTooManyCalls
		}
	}
	defer func() {
		if t != nil {
			t.Stop()
		}
	}()
	if stream {
		if err := waitFor(h.streams); err != nil {
			return 0, nil, err
		}
	}
	if err := waitFor(h.slots); err != nil {
		if stream {
			<-h.streams
		}
		return 0, nil, err
	}
	return h.register(stream)
}

// register records a call whose call slot (and stream window, if stream) is
// already held.
func (h *host) register(stream bool) (int64, *call, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping || !h.alive() {
		<-h.slots
		if stream {
			<-h.streams
		}
		if h.stopping {
			return 0, nil, errHostStopping
		}
		return 0, nil, h.gone()
	}
	c := &call{done: make(chan message, 1), stream: stream, wake: make(chan struct{}, 1), state: callSending}
	if stream {
		c.window = streamWindow
	}
	h.next++
	id := h.next
	c.h, c.id = h, id
	h.calls[id] = c
	h.watchLocked()
	return id, c, nil
}

// admit registers a call whose stream window, if it is a stream, is taken,
// failing immediately with ErrTooManyCalls when all call slots are occupied.
func (h *host) admit(stream bool) (int64, *call, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping || !h.alive() {
		if stream {
			<-h.streams
		}
		if h.stopping {
			return 0, nil, errHostStopping
		}
		return 0, nil, h.gone()
	}
	c := &call{done: make(chan message, 1), stream: stream, wake: make(chan struct{}, 1), state: callSending}
	if stream {
		c.window = streamWindow
	}
	select {
	case h.slots <- struct{}{}:
	default:
		if stream {
			<-h.streams
		}
		return 0, nil, ErrTooManyCalls
	}
	h.next++
	id := h.next
	c.h, c.id = h, id
	h.calls[id] = c
	h.watchLocked()
	return id, c, nil
}

// releaseSlot is called only by the transition that enters released.
func (h *host) releaseSlot(c *call) {
	<-h.slots
	if c.stream {
		<-h.streams
		noteFetch() // a request ended: the plugins are quiet from now (updatewait.go)
	}
}

// keepsSignIn are the calls that end in an account being kept.
var keepsSignIn = map[string]bool{"callback": true, "apiKey": true, "importFiles": true}

// lastWordWait is how long a sign-in given up waits for the host to say
// what became of it. The host answers as it reads the abort; only one whose
// thread is held takes longer.
var lastWordWait = 5 * time.Second

// lastWord gives up c, a sign-in's last step, and waits for what the host
// says of it: nil when it says nothing in time. The step's account is kept
// in the host, so a caller told "cancelled" while the abort was still on
// its way could find the account kept after that (#5532). Whichever comes
// first is what the caller is told: the abort, and nothing is kept, or the
// account, and the cancel came too late.
func (h *host) lastWord(c *call) *message {
	ctx, cancel := context.WithTimeout(context.Background(), lastWordWait)
	defer cancel()
	if err := h.enqueueOwned(ctx, map[string]any{"method": "abort", "params": map[string]any{"id": c.id}}, nil, c, callActive); err != nil {
		// answered as the caller gave up, or the host is gone
		return c.result()
	}
	select {
	case m := <-c.done:
		return &m
	case <-h.dead:
		return c.result()
	case <-ctx.Done():
		return nil
	}
}

// call asks the host method with params and reads its answer into out.
func (h *host) call(ctx context.Context, method string, params, out any) error {
	id, c, err := h.beginWait(ctx, false)
	if err != nil {
		return err
	}
	c.mu.Lock()
	// An ordinary RPC is cancellable too: a caller whose context ends has
	// the host told, so its plugin work is not left running unseen (#4678).
	// A gateway request and a sign-in's steps were already; now every other
	// call but init is as well, and a sign-in cancelled or timed out still
	// saves nothing the plugin answers after (#5016). init is the exception:
	// a start that overruns is stopped whole, and aborting it would only
	// interrupt its own load.
	c.cancellable = method != "init"
	c.mu.Unlock()
	h.called(c, method)
	line, err := callLine(id, method, params)
	if err == nil {
		err = h.enqueueLine(ctx, line, c, callSending)
	}
	if err != nil {
		c.settle(err)
		return err
	}
	select {
	case m := <-c.done:
		c.release()
		if m.Error != nil {
			return m.failed()
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		if keepsSignIn[method] {
			if m := h.lastWord(c); m != nil && m.Error == nil {
				c.release()
				if out != nil && len(m.Result) > 0 {
					return json.Unmarshal(m.Result, out)
				}
				return nil
			}
		}
		c.settle(ctx.Err())
		return ctx.Err()
	case <-h.dead:
		// the host is gone: a waiter must not be left waiting for an answer
		// that will never come, even with a context that never ends
		m := c.result()
		c.release()
		if m != nil {
			if m.Error != nil {
				return m.failed()
			}
			if out != nil && len(m.Result) > 0 {
				return json.Unmarshal(m.Result, out)
			}
			return nil
		}
		return h.gone()
	}
}

// Call starts the host if need be and asks it method.
func Call(ctx context.Context, method string, params, out any) error {
	return callWithTimeout(ctx, method, params, out, 0)
}

// Background listings allow the host its own startup budget. The optional
// timeout begins only after initialization and bounds just the requested RPC.
func callWithTimeout(ctx context.Context, method string, params, out any, timeout time.Duration) error {
	// a read the user didn't ask for, held back (#1518): the plugin isn't
	// asked either, nor does its host start for it
	if err := netproxy.Held(ctx); err != nil {
		return err
	}
	startup := ctx
	if timeout > 0 {
		startup = context.WithoutCancel(ctx)
	}
	return onHost(func() (*host, error) { return get(startup) }, func(h *host) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		ctx := ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		return h.call(ctx, method, params, out)
	})
}

// onHost runs do on the host get hands out, and on the next one get hands
// out when that host was being stopped before do's call was admitted
// (errHostStopping): a plugin update, a heavy host replaced (recycle) or a
// moved proxy retires the host between get and the call, and nothing of
// the call was sent, so the host that took over answers it. The same host
// handed out again is not asked again.
func onHost(get func() (*host, error), do func(*host) error) error {
	var last *host
	for {
		h, err := get()
		if err != nil {
			return err
		}
		if h == last {
			return errHostStopping
		}
		last = h
		if err := do(h); !errors.Is(err, errHostStopping) {
			return err
		}
	}
}

// Plugins is how each plugin fared when the host loaded it, starting the
// host if need be.
func Plugins(ctx context.Context) ([]Loaded, error) {
	h, err := get(ctx)
	if err != nil {
		return nil, err
	}
	return h.loaded, nil
}

// FetchRequest is a request a provider's plugin makes.
type FetchRequest struct {
	Provider string            `json:"provider"`
	Account  string            `json:"account,omitempty"` // the provider's first when ""
	Model    string            `json:"model"`
	NPM      string            `json:"npm"`
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
	Body     []byte            `json:"-"`
	Session  string            `json:"session,omitempty"`
	// Proxy is the provider's or the account's own proxy (netproxy.With):
	// "direct", or its URL; "" follows magpie's. Fetch takes it from ctx
	// when it isn't set.
	Proxy string `json:"proxy,omitempty"`
	// Bare is a request of magpie's own, for no plugin's provider, that
	// goes through the host for Bun's fetch (Zen's free tier): it is sent
	// as it is, and no plugin's sign-in or fetch takes it over. Without it
	// a request for a provider no loaded plugin serves is refused
	// (NotLoadedError).
	Bare bool `json:"bare,omitempty"`
}

// proxyOf is the proxy ctx names for the host: "" when it names none,
// "direct", or the proxy's URL (a SOCKS5 one bridged, as Bun can't use it).
func proxyOf(ctx context.Context) string { return forHost(netproxy.Choice(ctx)) }

// forHost is a proxy choice (netproxy.With's) as the host takes it.
func forHost(choice string) string {
	switch c := strings.TrimSpace(choice); c {
	case "", "direct":
		return c
	default:
		if u, err := netproxy.Parse(c); err == nil {
			return netproxy.ForBun(u.String())
		}
		if settings.IsProxyRef(c) {
			// a saved proxy that is gone: the request goes nowhere, not direct
			return netproxy.DeadProxy
		}
		return c
	}
}

// hostProxy is the proxy env gives a host: its *_PROXY, as netproxy.Env
// put them there from magpie's Settings or the system's.
func hostProxy(env []string) string {
	var b strings.Builder
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(k) {
		case "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY":
			b.WriteString(e)
			b.WriteByte(0)
		}
	}
	return b.String()
}

// proxyLookEvery is how often get asks whether the proxy moved: the
// system's is read again at most every 15 seconds anyway (netproxy.System).
// A host started with none asks every 2 seconds, as netproxy reads the
// system's again then: at login the proxy app comes up after magpie
// (#1518), and the host's requests went direct until it was asked.
var (
	proxyLookEvery = 15 * time.Second
	proxyLookNone  = 2 * time.Second
)

// proxied is whether a hostProxy names a proxy at all.
func proxied(hp string) bool {
	for _, e := range strings.Split(hp, "\x00") {
		k, v, _ := strings.Cut(e, "=")
		if v != "" && !strings.EqualFold(k, "NO_PROXY") {
			return true
		}
	}
	return false
}

// proxyMoved is whether magpie's proxy is no longer the one h was started
// with (#1363): host.js reads it once, so a host started at login before
// the proxy app had set the system's went out with none for good. Grok's
// sign-in, renewed by its CLI through the host, then lapsed after every
// restart of the computer, and only a new host (moving the account back
// to the built-in and on to the plugin again) brought it back. A proxy
// changed in Settings never reached a running host either. Nor did the
// gateway's address (hostAddr): a port changed in Settings is the next
// host's. Called under hostMu.
func (h *host) proxyMoved() bool {
	every := proxyLookEvery
	if !proxied(h.proxy) {
		every = min(every, proxyLookNone)
	}
	if h.proxyAt.IsZero() || time.Since(h.proxyAt) < every {
		return false
	}
	h.proxyAt = time.Now()
	e := env()
	if p := hostProxy(e); p != h.proxy {
		log.Printf("plugin: the proxy moved, from %s to %s; a new host takes over",
			netLine(strings.Split(h.proxy, "\x00")), netLine(strings.Split(p, "\x00")))
		return true
	}
	if a := hostAddr(e); h.addr != "" && a != h.addr {
		log.Printf("plugin: the gateway moved, from %s to %s; a new host takes over", h.addr, a)
		return true
	}
	// a key asked of this computer's apps, or no longer (HostKey)
	if !h.started.IsZero() && HostKey() != h.key {
		log.Printf("plugin: the gateway's key here changed; a new host takes over")
		return true
	}
	return false
}

// netLine is a host's network settings in env as a log line says them:
// its proxy, without the user and password (netproxy.Redact), NO_PROXY,
// and what tells Bun which roots to trust. A host's TLS or proxy failure
// ("unable to get issuer certificate" for a chain that verifies outside
// it, youyo.p_10001) is read beside it.
func netLine(env []string) string {
	keys := []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY",
		"NODE_EXTRA_CA_CERTS", "NODE_USE_SYSTEM_CA", "NODE_TLS_REJECT_UNAUTHORIZED", "SSL_CERT_FILE", "SSL_CERT_DIR"}
	got := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		k = strings.ToUpper(k)
		if slices.Contains(keys, k) {
			got[k] = v // exec takes the last
		}
	}
	var parts []string
	for _, k := range keys {
		v := strings.TrimSpace(got[k])
		if v == "" {
			continue
		}
		if strings.HasSuffix(k, "_PROXY") && k != "NO_PROXY" {
			if v = netproxy.Redact(v); v == "" {
				v = "(malformed)"
			}
		}
		parts = append(parts, k+"="+v)
	}
	if !slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(p, "_PROXY=") && !strings.HasPrefix(p, "NO_PROXY=") }) {
		parts = append([]string{"no proxy"}, parts...)
	}
	return strings.Join(parts, " ")
}

// hostAddr is the gateway's address a host is told, as MAGPIE_ADDR: the
// variable's own value when magpie runs under one, else Settings' port on
// loopback. A plugin with a service of its own reaches magpie's gateway
// there: Magiczerowxy/magpie-chat's chat server asks MAGPIE_ADDR, then
// 3425, so with the port set in Settings (or a portable magpie's) its
// model list was empty and every message failed, "Unable to connect"
// (yuesh1_ on X, Magiczerowxy/magpie-chat#1). A gateway listening on
// every interface (MAGPIE_ADDR=0.0.0.0:…) is reached on loopback, as
// gateway.URL does.
func hostAddr(env []string) string {
	a := ""
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && strings.EqualFold(k, "MAGPIE_ADDR") && v != "" {
			a = v
		}
	}
	if a == "" {
		return settings.SavedAddr()
	}
	if h, p, err := net.SplitHostPort(a); err == nil && (h == "" || net.ParseIP(h) != nil && net.ParseIP(h).IsUnspecified()) {
		a = net.JoinHostPort("127.0.0.1", p)
	}
	return a
}

// HostKey is the key a host is told, as MAGPIE_KEY, for its calls to the
// gateway on this computer: "" while the gateway takes any key here. The
// gateway sets it (gateway.OwnKey), which this package can't import.
var HostKey = func() string { return "" }

// hostEnv is env for the host, MAGPIE_ADDR the gateway's (hostAddr), its
// *_PROXY named MAGPIE_*_PROXY: Bun
// reads *_PROXY once and puts every fetch through them, so a provider set
// to "direct" couldn't go around them. host.js gives each fetch the proxy
// they name instead. A SOCKS5 one, which Bun can't use, is bridged.
func hostEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	addr := hostAddr(env)
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		if ownenv.Is(k) {
			// opens the whole page of a `magpie web`, from another computer
			// too, updates its container or signs in to a collector: no
			// plugin has a use for them, and what one prints or sends of its
			// environment (or an agent it runs) is kept elsewhere. magpie
			// has taken them out of its own by now (ownenv.Take); this holds
			// where it hasn't. The rest is the user's own: plugins read
			// their keys there, and the agents they run push over
			// SSH_AUTH_SOCK (#12020).
			continue
		}
		switch strings.ToUpper(k) {
		case "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY":
			out = append(out, "MAGPIE_"+k+"="+netproxy.ForBun(v))
		case "NO_PROXY":
			out = append(out, "MAGPIE_"+k+"="+v)
		case "MAGPIE_ADDR":
			// an empty one is Settings' (hostAddr)
		case "MAGPIE_EXE", "MAGPIE_HELPER_EXE", "MAGPIE_LOCAL_KEY", "MAGPIE_HOST_ONLY":
			// this magpie's own, below
		default:
			out = append(out, e)
		}
	}
	out = append(out, "MAGPIE_ADDR="+addr)
	// the key a plugin's own calls to the gateway send (MAGPIE_KEY, as
	// page-usage-board's and page-account-map's servers read it), while
	// one is asked of this computer's apps too; a key of the user's own
	// in env stays
	if k := HostKey(); k != "" && !slices.ContainsFunc(out, func(e string) bool { return strings.HasPrefix(e, "MAGPIE_KEY=") && e != "MAGPIE_KEY=" }) {
		out = append(out, "MAGPIE_KEY="+k)
	}
	// and the local key alone, whatever MAGPIE_KEY is, which opens.js puts
	// on every call to the gateway a plugin's program makes with no key of
	// its own or the bare token, as most read MAGPIE_ADDR only (#10253)
	if k := HostKey(); k != "" {
		out = append(out, "MAGPIE_LOCAL_KEY="+k)
	}
	// a plugin that drives an agent's interactive mode runs
	// `$MAGPIE_EXE tui-helper` (internal/tuihelper) for its terminal
	if exe, err := os.Executable(); err == nil {
		out = append(out, "MAGPIE_EXE="+exe)
	}
	// and the program a release runs those helpers as (internal/helperexe),
	// to start them as directly: the two helpers alone start in half the
	// time and take ~2.5 MB less each than the whole magpie would
	if p := helperExe(); p != "" {
		out = append(out, "MAGPIE_HELPER_EXE="+p)
	}
	return oneTranspiler(out)
}

// syncTranspile has Bun turn the modules it imports into what it runs on
// its own thread. It does that on a pool of threads otherwise, and what
// each of them took stays with the process: 14 plugins left a host at rest
// with 37 MB, and with 32 MB this way.
const syncTranspile = "BUN_FEATURE_FLAG_DISABLE_ASYNC_TRANSPILER"

// oneTranspiler is the host's environment with syncTranspile set, unless
// the user's own sets it. MAGPIE_HOST_ONLY names it for host.js, which
// takes both out again before a plugin loads: Bun has read it by then, and
// a program a plugin starts is to run as it would anywhere else.
func oneTranspiler(env []string) []string {
	for _, e := range env {
		if k, _, _ := strings.Cut(e, "="); strings.EqualFold(k, syncTranspile) {
			return env
		}
	}
	return append(env, syncTranspile+"=1", "MAGPIE_HOST_ONLY="+syncTranspile)
}

// helperExe is helperexe.Path; a var for tests.
var helperExe = helperexe.Path

// Fetch sends r through the provider's plugin — its loader's fetch, or
// Bun's own when it gives none — and streams back the reply.
func Fetch(ctx context.Context, r FetchRequest) (*http.Response, error) {
	if err := netproxy.Held(ctx); err != nil {
		return nil, err
	}
	if r.Proxy == "" {
		r.Proxy = proxyOf(ctx)
	}
	var (
		h  *host
		id int64
		c  *call
	)
	err := onHost(func() (*host, error) { return get(ctx) }, func(got *host) (err error) {
		h = got
		if why := h.unsafe[r.Provider]; why != nil {
			return why
		}
		id, c, err = h.beginStream(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	noteFetch()
	h.called(c, "a request to "+r.Provider)
	line, err := fetchLine(id, r)
	if err != nil {
		c.settle(err)
		return nil, err
	}
	c.watchCtx(ctx)
	err = h.enqueueLine(ctx, line, c, callSending)
	if err != nil {
		c.settle(err)
		return nil, err
	}
	head, answer, err := c.headRead(ctx)
	if err != nil {
		// Settling either releases a completed answer or stops an active fetch.
		c.settle(err)
		return nil, notLoaded(ctx, r.Provider, err)
	}
	b := &body{h: h, id: id, c: c, ctx: ctx, answer: answer, closed: make(chan struct{})}
	res := &http.Response{
		StatusCode: head.Status,
		Status:     fmt.Sprintf("%d %s", head.Status, http.StatusText(head.Status)),
		Header:     http.Header{},
		Body:       b,
		Proto:      "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}
	for k, v := range head.Headers {
		res.Header.Set(k, v)
	}
	// the body is decoded already: fetch takes the Content-Encoding off
	res.Header.Del("Content-Encoding")
	res.Header.Del("Content-Length")
	return res, nil
}

// errBodyClosed is what a read after the body was closed gets.
var errBodyClosed = errors.New("the reply's body was closed")

// bodyIdleWait is how long a reply's body may say nothing — no byte between
// the last and the next — before its read gives the fetch up: a network that
// died mid-stream can leave a local proxy's socket open but soundless, and a
// read waiting on the plugin's next chunk then never ends (a stalled read
// ends only on a chunk, an answer, a close, a cancelled ctx or the host's
// death). The wait is between bytes, not the reply's whole length: every
// chunk resets it, so a stream a slow model feeds goes on however long it
// talks. Thirty minutes, the silence the gateway keeps a translated
// reply's client alive through (translatedQuietLongest): a reply that
// comes in one burst at its end (a model at its highest effort, a relay
// that buffers) is silent for its whole generation, past 10 minutes, and
// is not cut; a dead connection's read ends at the same bound.
var bodyIdleWait = 30 * time.Minute

// ReplyWaitForTest sets bodyIdleWait, the head's and the body's wait, to d
// until restore.
func ReplyWaitForTest(d time.Duration) (restore func()) {
	old := bodyIdleWait
	bodyIdleWait = d
	return func() { bodyIdleWait = old }
}

// headRead waits for the call's reply head, giving back the answer it read on
// the way: the body has to end with that answer too, error and all.
//
// The head is waited on for bodyIdleWait at most, as the body's silence
// is: a plugin may answer only once its vendor has sent the reply's first
// words (the Devin plugin does), so a request its vendor took and never
// answered left the head unsent, and the gateway kept the agent alive
// with keepalives and nothing else, for as long as the agent waited
// (wu_chong4136 on X: 10 to 20 minutes, until the effort or the
// conversation changed). Given up, the fetch fails with an error that
// names the wait, which the next account or the agent's retry takes up.
func (c *call) headRead(ctx context.Context) (head message, answer *message, err error) {
	idle := time.NewTimer(bodyIdleWait)
	defer idle.Stop()
	for {
		if m, ok := c.pop(); ok {
			return m, nil, nil
		}
		if err := c.givenUp(); err != nil {
			return message{}, nil, err
		}
		if m := c.result(); m != nil {
			// The head may have arrived with this answer after the empty
			// queue check above. Drain it before interpreting the answer,
			// just as when done wakes the reader below.
			if hm, ok := c.pop(); ok {
				return hm, m, nil
			}
			if m.Error != nil {
				return message{}, m, m.failed()
			}
			return message{}, m, errors.New("the plugin answered no response")
		}
		select {
		case <-c.wake:
		case m := <-c.done:
			// the answer came with the head: keep it for the body
			if hm, ok := c.pop(); ok {
				return hm, &m, nil
			}
			if m.Error != nil {
				return message{}, &m, m.failed()
			}
			return message{}, &m, errors.New("the plugin answered no response")
		case <-ctx.Done():
			return message{}, nil, ctx.Err()
		case <-c.h.dead:
			// the host is gone: no head is coming, so the fetch gives up
			// rather than waiting on a context that may never end
			continue
		case <-idle.C:
			return message{}, nil, fmt.Errorf("the plugin sent no reply in %s; that fetch was given up on", bodyIdleWait)
		}
	}
}

// body is a fetch's reply body. Its reader takes the chunks the call queued,
// in the order they came; whoever reads it does the waiting, so nothing of
// magpie's is parked while a consumer that stopped reading holds one. A
// cancelled ctx is noticed in Read and Close; a consumer that neither reads
// nor closes is not waited on, and the stall watchdog gives it up when its
// backlog passes the watermark.
type body struct {
	h      *host
	id     int64
	c      *call
	ctx    context.Context
	buf    []byte        // the chunk in hand, not yet read
	kept   *[]byte       // the frame buffer buf is in, given back once read
	frame  int           // the frame in hand's overhead, credited when it is done
	unpaid int           // credit the reader owes the child and hasn't sent (see pay)
	idle   *time.Timer   // the idle watchdog, made at the body's first wait
	answer *message      // the call's answer, once it came
	closed chan struct{} // closed when the body is closed or given up on
	once   sync.Once
}

func (b *body) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil // a read that asks for nothing reads nothing
	}
	// the idle watchdog: what waits here with no bytes in hand is ended
	// bodyIdleWait after the last one came, so a plugin gone silent mid-reply
	// (its socket half-alive on a dead network, #4934) ends the read instead
	// of holding it for ever. The wait runs only while this Read is the one
	// waiting, and every pass through the loop waits on a fresh window. A
	// Read answered from what is in hand makes no timer, and a body makes
	// one timer for all its waits, not one a wait.
	for {
		// the end comes first, every time round: a closed body reads
		// nothing more, and a cancel is not left behind what is queued
		select {
		case <-b.closed:
			return 0, errBodyClosed
		default:
		}
		if err := b.ctx.Err(); err != nil {
			b.giveUp()
			return 0, err
		}
		if len(b.buf) > 0 {
			n := copy(p, b.buf)
			b.buf = b.buf[n:]
			// the bytes are the reader's now: the child gets that much
			// credit back, so a slow reader pauses its upstream and a fast
			// one keeps it flowing
			b.pay(n)
			return n, nil
		}
		b.done()
		if m, ok := b.c.pop(); ok {
			if b.frame > 0 {
				// the frame that was in hand is done: its overhead comes back
				// with the bytes already credited for it
				b.pay(b.frame)
			}
			b.buf, b.kept = m.raw, m.kept
			b.frame = frameOverhead
			continue
		}
		if err := b.c.givenUp(); err != nil {
			b.giveUp()
			return 0, err
		}
		if b.answer != nil {
			// the answer ends the reply: its error, or the end of it
			b.c.release()
			if b.answer.Error != nil {
				return 0, b.answer.failed()
			}
			return 0, io.EOF
		}
		if m := b.c.result(); m != nil {
			b.answer = m
			continue
		}
		if b.idle == nil {
			b.idle = time.NewTimer(bodyIdleWait)
		} else {
			b.idle.Reset(bodyIdleWait)
		}
		idle := b.idle
		select {
		case <-b.c.wake:
		case m := <-b.c.done:
			// the chunks came before the answer: what is still queued is
			// read first, at the top of the loop
			b.answer = &m
		case <-b.closed:
			idle.Stop()
			return 0, errBodyClosed
		case <-b.ctx.Done():
			idle.Stop()
			b.giveUp()
			return 0, b.ctx.Err()
		case <-b.h.dead:
		case <-idle.C:
			b.giveUp()
			return 0, fmt.Errorf("the plugin sent nothing for %s; that fetch was given up on", bodyIdleWait)
		}
		// whatever the wait answered, the silence counts afresh from the
		// next wait (Go 1.23's timers: a stopped one sends nothing stale)
		idle.Stop()
	}
}

// done gives the frame buffer in hand back, once Read has copied every
// byte of it out. Only Read calls it: Close may come from another
// goroutine while Read copies, so the buffer is never given back there
// (the GC takes it).
func (b *body) done() {
	if b.kept != nil {
		freeFrameBuf(b.kept)
		b.kept, b.buf = nil, nil
	}
}

// pay owes the child n bytes of credit, and sends what is owed once it is
// a quarter of the call's window. A reader of a stream's small chunks sent
// two credits a chunk, each a line written to the child and parsed there;
// now it sends one a quarter window. The child is held only when less than
// frameOverhead of its window is left. What it has out is what is queued or
// on its way, and what is owed: with nothing queued or on its way, that is
// less than a quarter window, so a reader waiting is never waiting on it.
func (b *body) pay(n int) {
	b.unpaid += n
	if b.unpaid >= b.c.window/4 {
		b.c.credit(b.unpaid)
		b.unpaid = 0
	}
}

// Close gives the call up: what a consumer that stopped reading, or is
// through, calls. It never waits on the child.
func (b *body) Close() error {
	b.giveUp()
	return nil
}

// giveUp ends the call once, however many of the body's paths get there: what
// it queued is dropped, and the child is told to stop the fetch if this is
// what took the call out of the host's hands.
func (b *body) giveUp() {
	b.once.Do(func() {
		close(b.closed)
		why := errBodyClosed
		if err := context.Cause(b.ctx); err != nil {
			why = err
		}
		b.c.settle(why)
	})
}
