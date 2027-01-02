package plugin

import (
	"context"
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/gwmw"
)

// Gateway is the asynchronous request-hook entry a package runs in Bun:
// package.json magpie.hooks, or a *.hooks.{js,mjs,ts,mts} file. Unlike
// middleware (magpie.middleware/magpie.gateway, *.gateway.js), it can await
// I/O and observe the completed exchange; the names never overlap, so one
// file is never loaded as both.
func Gateway(target string) string {
	st, err := statAt(target, target)
	if err != nil {
		return ""
	}
	if !st.IsDir() {
		base := strings.ToLower(filepath.Base(target))
		// Bun runs TypeScript directly, so a hook may be a .ts file.
		for _, ext := range []string{".hooks.js", ".hooks.mjs", ".hooks.ts", ".hooks.mts"} {
			if strings.HasSuffix(base, ext) {
				return target
			}
		}
		return ""
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil {
		return ""
	}
	return hooksIn(target, b)
}

// hooksIn is the request-hook entry b names, the package.json of the
// package at target.
func hooksIn(target string, b []byte) string {
	var pkg struct {
		Magpie struct {
			Hooks string `json:"hooks"`
		} `json:"magpie"`
	}
	if json.Unmarshal(b, &pkg) != nil || strings.TrimSpace(pkg.Magpie.Hooks) == "" {
		return ""
	}
	return filepath.Join(target, filepath.FromSlash(strings.TrimSpace(pkg.Magpie.Hooks)))
}

// readsLast reports that b, a package.json, says its request hooks read
// only the last item of a request's conversation ("hooksRead": "last" beside
// "hooks"): host.js gives them no more of it, and neither their own request
// back in onResponse nor a say in the one that is sent.
func readsLast(b []byte) bool {
	var pkg struct {
		Magpie struct {
			HooksRead string `json:"hooksRead"`
		} `json:"magpie"`
	}
	return json.Unmarshal(b, &pkg) == nil && strings.TrimSpace(pkg.Magpie.HooksRead) == "last"
}

// GatewayOnly distinguishes request hooks from packages that also serve a
// provider or add an agent. Keep the provider entry rules aligned with Bun.
func GatewayOnly(target string) bool {
	if Gateway(target) == "" {
		return false
	}
	st, err := statAt(target, target)
	if err != nil {
		return false
	}
	if !st.IsDir() {
		return true
	}
	var pkg struct {
		Main    string
		Exports json.RawMessage
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil || json.Unmarshal(b, &pkg) != nil || hasHostEntry(pkg.Main, pkg.Exports) {
		return false
	}
	if file, _ := Agent(target); file != "" {
		return false
	}
	for _, name := range []string{"index.ts", "index.tsx", "index.js", "index.mjs", "index.cjs"} {
		if _, err := statAt(target, filepath.Join(target, name)); err == nil {
			return false
		}
	}
	return true
}

// GatewayContext contains only the request identity and text, never its
// authorization headers. Empty fields mean the agent supplied no identity.
type GatewayContext struct {
	Origin   string `json:"origin"` // local, remote, magpie-key or gateway-key; empty means unknown
	Protocol string `json:"protocol"`
	Model    string `json:"model"`
	Stream   bool   `json:"stream"`
	Path     string `json:"path"`
	Agent    string `json:"agent"`
	Session  string `json:"session"`
	Cwd      string `json:"cwd"`
	Query    string `json:"query"`
	// Kind is "subagent" for a request an agent's subagent made, as the
	// client says it (Claude Code's x-claude-code-agent-id, Codex's
	// x-openai-subagent), and "" for any other: the main conversation,
	// and a client that doesn't say. Per request, never per session.
	Kind string `json:"kind"`
	// Caller is the agent the request came from, through any magpies that
	// passed it on (gwmw.Caller, chat.headers' input.caller); nil, and
	// absent from ctx, when no agent is known. Agent stays agentOf's.
	Caller *gwmw.Caller `json:"caller,omitempty"`
	// Key is the gateway key the request authenticated with, as Gateway
	// keys lists it: its id and its name, never its secret. nil, and
	// absent from ctx, for a request with no key (plugins#1772: a plugin
	// that leaves one key's requests alone).
	Key *GatewayKey `json:"key,omitempty"`
	// Valid says the caller has checked the body it hands GatewayBegin and
	// found it valid JSON, so it isn't checked again. No hook is told.
	Valid bool `json:"-"`
	// Last, when set, is the body with only the last item of its
	// conversation, or nil when that can't be told: what the hooks are sent
	// when none of them reads more (readsLast).
	Last func() []byte `json:"-"`
}

// GatewayKey names a gateway key to a hook: its id and its name, never its
// secret.
type GatewayKey struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GatewayState is aggregate diagnostics for this host's lifetime. Outcomes
// are fixed codes; no request text, credentials or private context is kept.
type GatewayState struct {
	Calls       uint64  `json:"calls"`
	Failures    uint64  `json:"failures"`
	AvgMillis   float64 `json:"avgMillis"`
	LastOutcome string  `json:"lastOutcome"`
	LastBytes   uint64  `json:"lastBytes"`
}

// GatewayStates asks only an existing host, so opening Settings does not
// start a gateway hook merely to display its diagnostics.
func GatewayStates(ctx context.Context) map[string]GatewayState {
	if !HasGateway() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if !hostMu.TryLock() {
		return nil
	}
	h := current
	hostMu.Unlock()
	if h == nil {
		return nil
	}
	var states map[string]GatewayState
	if h.call(ctx, "gatewayStates", nil, &states) != nil {
		return nil
	}
	return states
}

// HasGateway avoids starting Bun for users who have no asynchronous hooks.
// Every request asks it, so the plugins are looked at once a second, and at
// once after this magpie changed the list or a plugin (lookAgain): reading
// plugins.json and each plugin's package.json took ~1ms a request with 12
// plugins on Windows (#3725).
func HasGateway() bool {
	return gatewayLook().on
}

// gatewayLook is HasGateway's look at the plugins, with the hooks' budget.
//
// One look is made for all the requests of its moment: with 12 plugins it
// is ~25 files, and each request in flight made its own (43 of the stacks
// waiting in front of routing in #11204 were at one). When a look's second
// is up, the request that finds it so looks again and the others go by it
// meanwhile, lookLate past its second at most. With none to go by (the
// first, an old one, one from before a change magpie made) they wait for
// that one look.
func gatewayLook() *gatewaySeen {
	for {
		c, now := hasGateway.Load(), time.Now().UnixNano()
		ask := gatewayAsk{changes.Load(), listPath()}
		usable := c != nil && c.gatewayAsk == ask
		if usable && now < c.until {
			return c
		}
		gatewayLooks.Lock()
		if w := gatewayLooks.way; w != nil && w.gatewayAsk == ask {
			gatewayLooks.Unlock()
			if usable && now < c.until+int64(lookLate) {
				return c
			}
			<-w.done
			if w.seen != nil {
				return w.seen
			}
			continue // that look panicked: its own caller has the panic
		}
		if d := hasGateway.Load(); d != c { // one ended since
			gatewayLooks.Unlock()
			continue
		}
		w := &gatewayWay{gatewayAsk: ask, done: make(chan struct{})}
		gatewayLooks.way = w
		gatewayLooks.Unlock()
		return w.look()
	}
}

// lookFor is how long a look is gone by, and lookLate how long past that
// it still is while the next one is made; a test makes them longer.
var lookFor, lookLate = time.Second, 5 * time.Second

// gatewayAsk is what a look answers for: the plugins.json at list, as
// this magpie's change number change left it and the plugins.
type gatewayAsk struct {
	change uint64
	list   string
}

// gatewaySeen is HasGateway's last look, good until until (UnixNano),
// lookFor after it ended. budget is the hook chain's, as the host reckons
// it.
type gatewaySeen struct {
	gatewayAsk
	on     bool
	last   bool // every one of them reads a conversation's last item only
	budget time.Duration
	until  int64
	// packages are the package.json it went by, by plugin: the next look
	// reads only those that changed since.
	packages map[string]hookPackage
}

// hookPackage is what a look takes from a plugin's package.json: its hook
// entry, and the options it declares when it has one. st is the file as it
// was before it was read.
type hookPackage struct {
	st      fs.FileInfo
	hooks   string
	last    bool // readsLast
	options map[string]any
}

// packageSettled is how old a package.json's time must be when it is read
// for any later write to stamp a later one: one written since is read again.
const packageSettled = 2 * time.Second

// is says st is the package.json p was read from, unchanged. A package
// npm unpacks may have the time of every other, so on a system that tells
// it without opening the file, a replaced one is told by its identity too;
// one this magpie replaced is told by its change number (gatewayAsk).
func (p hookPackage) is(st fs.FileInfo) bool {
	return p.st.Size() == st.Size() && p.st.ModTime().Equal(st.ModTime()) &&
		(runtime.GOOS == "windows" || os.SameFile(p.st, st))
}

// hookPackageOf is the plugin at target, as kept has it while its
// package.json is unchanged, or read now. keep says the next look may go by
// it: a read that failed is no answer to keep, and a file written just now
// may be written again with the same time.
func hookPackageOf(target string, kept map[string]hookPackage) (p hookPackage, keep bool) {
	file := filepath.Join(target, "package.json")
	st, err := statAt(target, file)
	if err != nil { // a hook file added by its path, or nothing there
		p.hooks = Gateway(target)
		return p, false
	}
	if p, ok := kept[target]; ok && p.is(st) {
		return p, true
	}
	now := time.Now()
	b, err := readAt(target, file)
	if err != nil {
		return p, false
	}
	p.st, p.hooks = st, hooksIn(target, b)
	if p.hooks != "" {
		p.options, p.last = optionsIn(b), readsLast(b)
	}
	return p, now.Sub(st.ModTime()) > packageSettled
}

// gatewayWay is a look under way: seen is what it found, once done is
// closed.
type gatewayWay struct {
	gatewayAsk
	done chan struct{}
	seen *gatewaySeen
}

var gatewayLooks struct {
	sync.Mutex
	way *gatewayWay // the last one begun, nil once it ended
}

// look looks at the plugins, and keeps what it found unless magpie has
// changed them since.
func (w *gatewayWay) look() *gatewaySeen {
	defer func() {
		gatewayLooks.Lock()
		if w.seen != nil && w.change == changes.Load() {
			hasGateway.Store(w.seen)
		}
		if gatewayLooks.way == w {
			gatewayLooks.way = nil
		}
		gatewayLooks.Unlock()
		close(w.done)
	}()
	beforeGatewayLook()
	var last map[string]hookPackage
	if c := hasGateway.Load(); c != nil && c.gatewayAsk == w.gatewayAsk {
		last = c.packages
	}
	var each []time.Duration
	lastOnly := true
	read := map[string]hookPackage{}
	for _, e := range list().Plugins {
		if e.Off {
			continue
		}
		t := Target(e.Spec)
		p, keep := hookPackageOf(t, last)
		if keep {
			read[t] = p
		}
		if p.hooks != "" {
			each = append(each, gatewayTimeout(e.Options, p.options))
			lastOnly = lastOnly && p.last
		}
	}
	c := &gatewaySeen{gatewayAsk: w.gatewayAsk, on: len(each) > 0, last: lastOnly, budget: gatewayBudget(each), packages: read}
	c.until = time.Now().Add(lookFor).UnixNano()
	w.seen = c
	return c
}

// beforeGatewayLook runs as a look begins; a test counts the looks and
// holds one there.
var beforeGatewayLook = func() {}

// changes is how many times this magpie changed plugins.json or a plugin:
// a look from before the last one isn't gone by.
var changes atomic.Uint64

// lookAgain has the plugins looked at on the next request: this magpie
// changed plugins.json, or a plugin's files.
func lookAgain() { changes.Add(1) }

// gatewayTimeout is a hook's own timeout, as host.js's gatewayTimeout
// reckons it: the user's gatewayTimeoutMs, a whole number clamped to 100 ms
// to five minutes, or with none the package's own magpie.options one
// (declared), clamped to 100 ms to 30 s, or one second when neither is one.
func gatewayTimeout(opts, declared map[string]any) time.Duration {
	most := 300000.0
	ms, ok := wholeMs(opts["gatewayTimeoutMs"])
	if !ok {
		most = 30000
		ms, ok = wholeMs(declared["gatewayTimeoutMs"])
	}
	if !ok {
		return time.Second
	}
	return time.Duration(min(most, max(100, ms))) * time.Millisecond
}

// wholeMs is v as a whole number, as JavaScript's Number.isInteger takes it.
func wholeMs(v any) (float64, bool) {
	var ms float64
	switch v := v.(type) {
	case float64:
		ms = v
	case int:
		ms = float64(v)
	case int64:
		ms = float64(v)
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return 0, false
		}
		ms = f
	default:
		return 0, false
	}
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms != math.Trunc(ms) {
		return 0, false
	}
	return ms, true
}

// gatewayBudget is the hook chain's budget, as host.js's gatewayBudget
// reckons it: the hooks' timeouts summed within 2–10 seconds, or the
// longest one's when that is longer (#5890).
func gatewayBudget(each []time.Duration) time.Duration {
	var sum, most time.Duration
	for _, d := range each {
		sum += d
		most = max(most, d)
	}
	return max(min(10*time.Second, max(2*time.Second, sum)), most)
}

// gatewayStart bounds starting the host (or waiting for one already
// starting) before a hook RPC, whatever the hooks' budget.
const gatewayStart = 11 * time.Second

// gatewayWait bounds a hook RPC: the chain's budget and a second for the
// host's answer, never less than the eleven seconds it always had.
func gatewayWait() time.Duration {
	return max(gatewayStart, gatewayLook().budget+time.Second)
}

// GatewayMost is the longest GatewayBegin takes with the hooks there are:
// the host's start, then the hooks' RPC.
func GatewayMost() time.Duration { return gatewayStart + gatewayWait() }

var hasGateway atomic.Pointer[gatewaySeen]

// GatewayRun belongs to the host that began it, even if the plugin list changes
// before the response. Close releases its private state and cancels active I/O.
type GatewayRun struct {
	Body json.RawMessage
	// Quiet: no hook of the run has an onResponse, so the reply is never
	// sent to the host and the caller needn't keep it. Finish only closes
	// the run.
	Quiet bool
	// Forgets: no hook of the run reads the request again, so Finish is to
	// be given none and the caller needn't keep it for the reply's end.
	Forgets bool

	// begun is Body as the run began with it, which is valid JSON; nil for
	// a run that forgets it
	begun []byte
	h     *host
	id    string
	token string
	// wait bounds Finish's RPC: the hooks' budget as the request found it,
	// which is the one the host that began the run goes by.
	wait     time.Duration
	mu       sync.Mutex
	closed   bool
	finished bool
}

// GatewayBegin bounds startup and the entire request-hook chain. Failure or an
// absent hook returns nil so the gateway can keep the original request. A long
// body is written to the host from where it is, by then maybe after this has
// given up on the answer: nothing may change its bytes any more. The same holds
// for the request given to Finish.
func GatewayBegin(ctx context.Context, body []byte, info GatewayContext) *GatewayRun {
	seen := gatewayLook()
	if !seen.on {
		return nil
	}
	// Starting the host (or waiting for one starting) is bounded by the
	// eleven seconds it always had, and the hooks' RPC then by their budget
	// and a second. The RPC's wait starts once the host has started: the
	// host's chain counts its budget from when it has the request, so a
	// wait that counted the start too gave up while the chain still had
	// time, and a first request after a slow start lost every hook's
	// change, the ones done in time too (#7379).
	start, cancelStart := context.WithTimeout(ctx, gatewayStart)
	defer cancelStart()
	checkList()
	// Provider discovery may already be starting the shared host. Wait within
	// the same hook budget rather than skipping recall on the first request.
	var out struct {
		ID        string          `json:"id"`
		Token     string          `json:"token"`
		Unchanged bool            `json:"unchanged"`
		Quiet     bool            `json:"quiet"`
		Forgets   bool            `json:"forgets"`
		Whole     bool            `json:"whole"`
		Body      json.RawMessage `json:"body"`
	}
	var h *host
	var wait time.Duration
	// ask is the host's answer to asked, the whole body or, with last, the
	// one that ends its conversation.
	ask := func(asked []byte, last bool) bool {
		small := map[string]any{"operation": "begin", "context": info}
		if last {
			small["last"] = true
		}
		var params *paramsBuf
		if info.Valid && shareable(asked) {
			params = newParams(0)
			params.share("body", asked)
		} else if params = newParams(len(asked)); !params.raw("body", asked) {
			return false
		}
		line, err := params.with(small)
		if err != nil {
			return false
		}
		return onHost(func() (*host, error) { return gatewayHost(start) }, func(got *host) error {
			h, wait = got, gatewayWait()
			total, cancel := context.WithTimeout(ctx, wait)
			defer cancel()
			return h.call(total, "gatewayRequest", line, &out)
		}) == nil
	}
	// An agent's request is its whole conversation, megabytes late in one.
	// Hooks that read no more than its last item were sent all of it, parsed
	// and copied in the host while the request waited, and again with the
	// reply.
	var short []byte
	if seen.last && info.Last != nil {
		short = info.Last()
	}
	ok := short != nil && ask(short, true)
	if short == nil || ok && out.Whole {
		// Whole: the host runs a hook that reads more than the package.json
		// on the disk says, one that was replaced since the host loaded it
		ok = ask(body, false)
	}
	if !ok || out.ID == "" || out.Token == "" {
		return nil
	}
	if out.Unchanged {
		// every hook left the request as it came, so the host sent back the
		// run's identity only (#5699): the body is the caller's own bytes, as
		// with no hook at all, and a request too big for one line of the
		// host's no longer kills the host every plugin shares
		out.Body = body
	} else if len(out.Body) == 0 || out.Body[0] != '{' || !json.Valid(out.Body) {
		return nil
	}
	// the run ends when its owner finishes or closes it, never when the
	// client goes: Codex hangs up on response.completed, and the reply it
	// got is still the exchange to observe
	run := &GatewayRun{Body: out.Body, Quiet: out.Quiet, Forgets: out.Forgets, h: h, id: out.ID, token: out.Token, wait: wait}
	if !run.Forgets {
		run.begun = run.Body
	}
	return run
}

// isOwn reports that body is the very bytes the run began with.
func (r *GatewayRun) isOwn(body []byte) bool {
	return len(body) != 0 && len(body) == len(r.begun) && &body[0] == &r.begun[0]
}

// Finish schedules a bounded completion notification without waiting for it.
// Client cancellation after delivery does not cancel the notification. The
// host retains bounded request state; shutdown may discard pending callbacks.
func (r *GatewayRun) Finish(ctx context.Context, reply json.RawMessage, success bool, request ...json.RawMessage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.closed || r.finished {
		r.mu.Unlock()
		return
	}
	r.finished, r.closed = true, true
	r.mu.Unlock()
	// not looked up again: a reply ends seconds after its request began,
	// and each looked at every plugin once more for this alone
	wait := r.wait
	if r.Quiet {
		// no hook reads the reply: the run is only closed, without the
		// reply and request compacted into a line the host would parse
		// for nothing
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
			defer cancel()
			_ = r.h.call(ctx, "gatewayRequest", map[string]any{"operation": "close", "id": r.id, "token": r.token}, nil)
		}()
		return
	}
	// the reply is compacted into the call's params here, which is the copy
	// the call needs of the caller's bytes, and so is the request, unless it
	// is the run's own and goes as it is
	var asked json.RawMessage
	if len(request) != 0 {
		asked = request[0]
	}
	size := len(reply)
	own := r.isOwn(asked) && shareable(asked)
	if !own {
		size += len(asked)
	}
	b := newParams(size)
	if len(reply) == 0 || !b.raw("reply", reply) {
		b.raw("reply", []byte("null"))
		success = false
	}
	if own {
		b.share("request", asked)
	} else if len(asked) != 0 {
		b.raw("request", asked)
	}
	params, err := b.with(map[string]any{"operation": "finish", "id": r.id, "token": r.token, "success": success})
	if err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
		defer cancel()
		_ = r.h.call(ctx, "gatewayRequest", params, nil)
	}()
}

// Close releases an abandoned request and cancels active plugin I/O.
func (r *GatewayRun) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = r.h.call(ctx, "gatewayRequest", map[string]any{"operation": "close", "id": r.id, "token": r.token}, nil)
}

// SignInEvent is a subscription account that has to be signed in again
// (State "signed-out"), or whose sign-in ends at EndsAt (State "ending",
// Claude's), as magpie's own sign-in alert tells it. Account is the
// account's label as the Providers page shows it; no token, mark or
// vendor text is sent.
type SignInEvent struct {
	Provider     string     `json:"provider"`
	ProviderName string     `json:"providerName"`
	Account      string     `json:"account"`
	State        string     `json:"state"`
	EndsAt       *time.Time `json:"endsAt,omitempty"`
}

// GatewaySignIn hands ev to every request hook's onSignIn, without waiting
// for them: the host is started if it isn't, within the request hooks'
// eleven seconds, and the hooks then have their budget, as in GatewayBegin.
// Nothing is done for a user with no hooks.
func GatewaySignIn(ctx context.Context, ev SignInEvent) {
	if !HasGateway() {
		return
	}
	total := gatewayWait()
	go func() {
		ctx := context.WithoutCancel(ctx)
		start, cancelStart := context.WithTimeout(ctx, gatewayStart)
		defer cancelStart()
		checkList()
		_ = onHost(func() (*host, error) { return gatewayHost(start) }, func(h *host) error {
			// the hooks' budget starts once the host has started (#7379)
			ctx, cancel := context.WithTimeout(ctx, total)
			defer cancel()
			return h.call(ctx, "gatewayRequest", map[string]any{"operation": "signIn", "event": ev}, nil)
		})
	}()
}

// gatewayHost is the host a gateway hook goes to, started (or waited for,
// when provider discovery is starting it) within start.
func gatewayHost(start context.Context) (*host, error) {
	if err := hostMu.LockCtx(start); err != nil {
		return nil, err
	}
	if err := start.Err(); err != nil {
		hostMu.Unlock()
		return nil, err
	}
	h, err := getLocked(start)
	hostMu.Unlock()
	if err == nil {
		err = start.Err()
	}
	return h, err
}
