// Package middleware runs the gateway middleware plugins declare: a
// module with onRequest, onAccount, onProvider, onEvent and onResponse
// hooks that the gateway calls on every request an agent sends it, each
// account and provider it tries the request on, every event of the reply's
// stream and every whole reply.
//
// It runs in the gateway's own process, in moejs, a JavaScript engine
// written in Go: a hook on one streamed event costs about a microsecond,
// where a round trip to the plugin host's Bun costs tens of them, and a
// reply streams thousands of events. Each middleware is compiled once;
// each request takes a runtime of its own from the middleware's pool, so
// requests run their hooks in parallel and a request's hooks share its
// ctx.state.
package middleware

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/jsmod"
	"github.com/yetone/magpie/internal/plugin"
)

// How long a hook may run before it is stopped and its input kept as it
// was. They are wall-clock, so they are far past what a hook takes: on a
// busy machine a hook waits for a CPU as well as running, and one cut
// short sends the request as the agent wrote it. A middleware that
// rewrites the prompt then breaks the vendor's prompt cache for that turn,
// so every hook that ran out under load was a cache miss (ZoeCats on
// Discord: plugins failing under high CPU, cache hits to 0%). Measured on
// Windows (32 threads, 64 busy processes), history-trim on a 6 MB body
// took 118ms median and 1.4s at most; idle, 74ms and 111ms. A hook that
// does run out sits out the rest of its request (Run.out), so a stuck one
// costs a request one limit, not one per try or event.
//
// requestLimit is for the hooks that decide what is sent and to whom:
// onRequest and onProvider shape the body that goes upstream, and
// onAccount which account it goes to. A request would rather wait than
// miss the cache: one of these cut short changes the prompt's prefix or
// the account whose cache it is (and an onAccount cut short also leaves
// its middleware's onProvider out of the request), so a missed turn is
// paid in full input tokens. loadLimit is as long, as a runtime is loaded
// on the request's path whenever the middleware's pool has none ready
// (concurrent requests, or a GC that emptied it), and a load cut short
// fails those hooks open the same way. responseLimit (a whole reply) and
// eventLimit (one event of a stream) change only what the agent is given
// back, never the prefix the vendor has cached, and hold the reply while
// they run.
var (
	requestLimit  = 15 * time.Second
	responseLimit = 5 * time.Second
	eventLimit    = time.Second
	loadLimit     = 15 * time.Second
)

var errTimeout = errors.New("took too long")

// mw is one middleware, compiled.
type mw struct {
	spec, name string
	mod        *moejs.Module
	onReq      moejs.Hook
	onProv     moejs.Hook
	onAcct     moejs.Hook
	onEv       moejs.Hook
	onResp     moejs.Hook
	hasReq     bool
	hasProv    bool
	hasAcct    bool
	hasEv      bool
	hasResp    bool
	// events are the stream events onEvent is called for, by name; nil
	// is every one
	events  map[string]bool
	options []byte // the plugin's options, as JSON
	pool    sync.Pool
	// strats are its strategies and onUse its onUsage (points.go), which
	// run in pt
	strats []strat
	onUse  moejs.Hook
	hasUse bool
	pt     *points

	calls, nanos, failures atomic.Int64
	orders, rows, dropped  atomic.Int64 // strategy calls, onUsage calls, rows dropped
	lastErr                atomic.Pointer[string]
	logged                 atomic.Int64 // lines logged this minute, and the minute
}

// set is the middleware in force, in plugins.json's order.
type set struct {
	stamp string
	list  []*mw
	errs  map[string]string // by spec: why it didn't load
	// hooked: some module of list has onRequest, onAccount, onProvider,
	// onEvent or onResponse
	hooked      bool
	droppedSaid atomic.Int64
}

var (
	loadMu    sync.Mutex
	cur       atomic.Pointer[set]
	nextCheck atomic.Int64
	// checkedGen is filememo's generation when current last looked
	checkedGen atomic.Uint64
)

// current is the middleware in force, loaded again when plugins.json or a
// middleware's file changed, which is looked at once a second, and at
// once after magpie wrote a file of its own.
func current() *set {
	s := cur.Load()
	now := time.Now().UnixNano()
	n := nextCheck.Load()
	g := filememo.Gen()
	if s != nil && g == checkedGen.Load() && (now < n || !nextCheck.CompareAndSwap(n, now+int64(time.Second))) {
		return s
	}
	checkedGen.Store(g)
	st := stamp()
	if s != nil && s.stamp == st {
		return s
	}
	loadMu.Lock()
	defer loadMu.Unlock()
	if s := cur.Load(); s != nil && s.stamp == st {
		return s
	}
	s = load(st)
	cur.Store(s)
	return s
}

// Reload drops the middleware loaded, so the next request loads it again.
func Reload() {
	loadMu.Lock()
	cur.Store(nil)
	loadMu.Unlock()
}

type found struct {
	e    plugin.Entry
	file string
}

func middlewares() []found {
	var out []found
	for _, e := range plugin.Load().Plugins {
		if e.Off {
			continue
		}
		if file, _ := plugin.Middleware(plugin.Target(e.Spec)); file != "" {
			out = append(out, found{e, file})
		}
	}
	return out
}

// stamp changes when plugins.json or a middleware's file does.
func stamp() string {
	var b strings.Builder
	b.WriteString(plugin.ListStamp())
	for _, f := range middlewares() {
		b.WriteString("|" + f.file)
		if fi, err := plugin.StatAt(plugin.Target(f.e.Spec), f.file); err == nil {
			fmt.Fprint(&b, ":", fi.ModTime().UnixNano(), ":", fi.Size())
		}
	}
	return b.String()
}

func load(st string) *set {
	s := &set{stamp: st, errs: map[string]string{}}
	for _, f := range middlewares() {
		m, err := compile(f.e, f.file)
		if err != nil {
			s.errs[f.e.Spec] = err.Error()
			log.Printf("middleware %s didn't load: %v", plugin.Name(f.e.Spec), err)
			continue
		}
		s.list = append(s.list, m)
		s.hooked = s.hooked || m.hasReq || m.hasAcct || m.hasProv || m.hasEv || m.hasResp
	}
	return s
}

// compile compiles the middleware in file and the modules it imports,
// which are files beside it: there is no node_modules here, so a package
// is bundled into the middleware.
func compile(e plugin.Entry, file string) (*mw, error) {
	root := filepath.Dir(file)
	if t := plugin.Target(e.Spec); t != file {
		root = t
	}
	// through plugin.OnPath: a plugin of the user's own whose files
	// can't be read now keeps the module last compiled from them
	mod, err := plugin.OnPath(plugin.Target(e.Spec), "middleware:"+file, func() (*moejs.Module, error) {
		return jsmod.Compile(root, file, "a middleware")
	})
	if err != nil {
		return nil, err
	}
	m := &mw{spec: e.Spec, name: plugin.Name(e.Spec), mod: mod, options: []byte("{}")}
	if len(e.Options) > 0 {
		if b, err := jsonMarshal(e.Options); err == nil {
			m.options = b
		}
	}
	// a runtime of its own says which hooks it has, and is the pool's first
	in, err := m.newInst()
	if err != nil {
		return nil, err
	}
	m.onReq, m.hasReq = in.hook("onRequest")
	m.onProv, m.hasProv = in.hook("onProvider")
	m.onAcct, m.hasAcct = in.hook("onAccount")
	m.onEv, m.hasEv = in.hook("onEvent")
	m.onResp, m.hasResp = in.hook("onResponse")
	if err := m.discover(in); err != nil {
		return nil, err
	}
	if !m.hasReq && !m.hasAcct && !m.hasProv && !m.hasEv && !m.hasResp && len(m.strats) == 0 && !m.hasUse {
		return nil, errors.New("exports none of onRequest, onAccount, onProvider, onEvent, onResponse, strategies and onUsage")
	}
	if names, ok := in.strings("events"); ok {
		m.events = map[string]bool{}
		for _, n := range names {
			m.events[n] = true
		}
	}
	m.pool.Put(in)
	return m, nil
}

// inst is one runtime of a middleware.
type inst struct {
	m     *mw
	rt    *moejs.Runtime
	timer *time.Timer
	mu    sync.Mutex
	armed bool // a call is running, which the timer may stop
	fired bool
	// done is closed by the timer's func once it has said whether it
	// fired; disarm waits on it, so no interrupt outlives the call its
	// timer was set for (#3742)
	done chan struct{}
	run  *Run // the request it serves
}

// afterFunc is time.AfterFunc; a test holds the func it runs.
var afterFunc = time.AfterFunc

func (m *mw) newInst() (*inst, error) {
	in := &inst{m: m, rt: moejs.NewRuntime(moejs.Options{})}
	in.timer = afterFunc(time.Hour, func() {
		in.mu.Lock()
		if in.armed {
			in.fired = true
			in.rt.Interrupt(errTimeout)
		}
		done := in.done // the func the timer runs closes it, once it has
		// said whether it fired: disarm waits on it (#3742)
		in.mu.Unlock()
		if done != nil {
			close(done)
		}
	})
	in.timer.Stop()
	if err := in.rt.SetGlobal("console", in.console()); err != nil {
		return nil, err
	}
	in.arm(loadLimit)
	err := in.rt.Load(m.mod)
	if in.disarm() {
		err = errTimeout
	}
	if err != nil {
		return nil, err
	}
	return in, nil
}

func (m *mw) get() (*inst, error) {
	if in, ok := m.pool.Get().(*inst); ok {
		return in, nil
	}
	return m.newInst()
}

func (m *mw) put(in *inst) {
	in.run = nil
	in.rt.ReleaseCallData()
	m.pool.Put(in)
}

func (in *inst) arm(d time.Duration) {
	in.mu.Lock()
	in.armed, in.fired = true, false
	in.done = make(chan struct{})
	in.mu.Unlock()
	in.timer.Reset(d)
}

// disarm ends what arm began, and says whether the timer stopped it. The
// timer's func can be on its way to Interrupt as the call it was set for
// ends, and Stop doesn't wait for it; an interrupt that lands then would
// stop the runtime's next call, which had its own time left (#3742). So
// disarm waits for the func once Stop says it has begun, then clears the
// interrupt it gave.
func (in *inst) disarm() bool {
	if !in.timer.Stop() {
		<-in.done
	}
	in.mu.Lock()
	in.armed = false
	fired := in.fired
	in.mu.Unlock()
	if fired {
		in.rt.ClearInterrupt()
	}
	return fired
}

// call calls h with the time it has, and settles the promise an async
// hook returns: there is nothing for one to wait on, so it has settled by
// the time the call returns, unless it waits on a promise that never does.
func (in *inst) call(h moejs.Hook, limit time.Duration, args ...moejs.Value) (moejs.Value, error) {
	in.arm(limit)
	v, err := in.rt.Call(h, args...)
	if in.disarm() {
		err = errTimeout
	}
	if err != nil {
		return v, err
	}
	switch st, res, ok := moejs.PromiseResult(v); {
	case !ok:
		return v, nil
	case st == moejs.PromiseFulfilled:
		return res, nil
	case st == moejs.PromiseRejected:
		return v, fmt.Errorf("rejected: %s", in.text(res))
	default:
		return v, errors.New("returned a promise that never settled")
	}
}

// hook is the export name, or default's member name, when it's a function.
func (in *inst) hook(name string) (moejs.Hook, bool) {
	if h, err := in.m.mod.Hook(name); err == nil {
		if ok, _ := in.rt.Has(h); ok {
			return h, true
		}
	}
	if h, err := in.m.mod.Hook("default", name); err == nil {
		if ok, _ := in.rt.Has(h); ok {
			return h, true
		}
	}
	return moejs.Hook{}, false
}

// strings is the export name, or default's member name, as strings.
func (in *inst) strings(name string) ([]string, bool) {
	v, ok := in.rt.Export(name)
	if !ok || v.IsUndefined() {
		d, ok := in.rt.Export("default")
		if !ok || !d.IsObject() {
			return nil, false
		}
		if v, _ = in.rt.Get(d, name); v.IsUndefined() {
			return nil, false
		}
	}
	g, err := in.rt.ToGo(v)
	if err != nil {
		return nil, false
	}
	list, ok := g.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out, true
}

// text is v as console.log prints it: a string as it is, else JSON.
func (in *inst) text(v moejs.Value) string {
	if v.IsString() {
		if s, err := in.rt.Realm().ToString(v); err == nil {
			return s.GoString()
		}
	}
	if b, err := in.rt.AppendJSON(nil, v); err == nil && len(b) > 0 {
		return string(b)
	}
	if s, err := in.rt.Realm().ToString(v); err == nil {
		return s.GoString()
	}
	return "?"
}

func (in *inst) console() map[string]any {
	say := func(level string) moejs.NativeFunc {
		return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			parts := make([]string, len(args))
			for i, a := range args {
				parts[i] = in.text(a)
			}
			in.m.say(level, strings.Join(parts, " "))
			return moejs.Undefined(), nil
		}
	}
	return map[string]any{"log": say("info"), "info": say("info"), "debug": say("debug"), "warn": say("warn"), "error": say("error")}
}

// linesAMinute is how many lines a middleware may log a minute, so one
// that logs every event doesn't fill magpie's log.
const linesAMinute = 60

func (m *mw) say(level, msg string) {
	minute := time.Now().Unix() / 60
	for {
		v := m.logged.Load()
		n, at := v&0xffff, v>>16
		if at != minute {
			n = 0
		}
		if n >= linesAMinute {
			return
		}
		if m.logged.CompareAndSwap(v, minute<<16|(n+1)) {
			break
		}
	}
	if len(msg) > 2000 {
		msg = msg[:2000] + "…"
	}
	log.Printf("middleware %s [%s]: %s", m.name, level, msg)
}

// fail notes a hook that failed, whose input goes on as it was.
func (m *mw) fail(hook string, err error) {
	m.failures.Add(1)
	msg := hook + ": " + errText(err)
	m.lastErr.Store(&msg)
	m.say("error", msg)
}

func errText(err error) string {
	var exc *moejs.Exception
	if errors.As(err, &exc) {
		return exc.Name() + ": " + exc.Message()
	}
	return err.Error()
}

// State is a middleware as the Plugins page shows it.
type State struct {
	Hooks    []string `json:"hooks"`
	Events   []string `json:"events,omitempty"`
	Error    string   `json:"error,omitempty"` // why it didn't load
	Calls    int64    `json:"calls"`
	AvgMicro float64  `json:"avgMicros"`
	Failures int64    `json:"failures"`
	Last     string   `json:"lastError,omitempty"`
	// Strategies are the routings it serves ("<plugin>/<name>"), Orders
	// how many times they were asked; Usage says it has onUsage, Rows how
	// many rows it was given and Dropped how many it missed, the queue
	// full
	Strategies []string `json:"strategies,omitempty"`
	Orders     int64    `json:"orders,omitempty"`
	Usage      bool     `json:"usage,omitempty"`
	Rows       int64    `json:"rows,omitempty"`
	Dropped    int64    `json:"dropped,omitempty"`
}

// States are the middleware plugins, by spec.
func States() map[string]State {
	s := current()
	out := map[string]State{}
	for spec, e := range s.errs {
		out[spec] = State{Hooks: []string{}, Error: e}
	}
	for _, m := range s.list {
		st := State{Hooks: []string{}, Calls: m.calls.Load(), Failures: m.failures.Load()}
		for _, h := range []struct {
			ok   bool
			name string
		}{{m.hasReq, "onRequest"}, {m.hasAcct, "onAccount"}, {m.hasProv, "onProvider"}, {m.hasEv, "onEvent"}, {m.hasResp, "onResponse"}} {
			if h.ok {
				st.Hooks = append(st.Hooks, h.name)
			}
		}
		for _, x := range m.strats {
			st.Strategies = append(st.Strategies, m.routing(x.name))
		}
		st.Orders, st.Usage, st.Rows, st.Dropped = m.orders.Load(), m.hasUse, m.rows.Load(), m.dropped.Load()
		for n := range m.events {
			st.Events = append(st.Events, n)
		}
		sort.Strings(st.Events)
		if st.Calls > 0 {
			st.AvgMicro = float64(m.nanos.Load()) / float64(st.Calls) / 1e3
		}
		if p := m.lastErr.Load(); p != nil {
			st.Last = *p
		}
		out[m.spec] = st
	}
	return out
}
