package plugin

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/gwmw"

	"github.com/yetone/magpie/internal/filememo"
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
	var pkg struct {
		Magpie struct {
			Hooks string `json:"hooks"`
		} `json:"magpie"`
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil || json.Unmarshal(b, &pkg) != nil || strings.TrimSpace(pkg.Magpie.Hooks) == "" {
		return ""
	}
	return filepath.Join(target, filepath.FromSlash(strings.TrimSpace(pkg.Magpie.Hooks)))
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
// once after magpie wrote a file of its own (filememo.Gen): reading
// plugins.json and each plugin's package.json took ~1ms a request with 12
// plugins on Windows (#3725).
func HasGateway() bool {
	return gatewayLook().on
}

// gatewayLook is HasGateway's look at the plugins, with the hooks' budget.
func gatewayLook() *gatewaySeen {
	now, g, list := time.Now().UnixNano(), filememo.Gen(), listPath()
	if c := hasGateway.Load(); c != nil && c.gen == g && c.list == list && now < c.until {
		return c
	}
	var each []time.Duration
	for _, e := range Load().Plugins {
		if t := Target(e.Spec); !e.Off && Gateway(t) != "" {
			each = append(each, gatewayTimeout(e.Options, OptionsExample(t)))
		}
	}
	c := &gatewaySeen{on: len(each) > 0, budget: gatewayBudget(each), gen: g, list: list, until: now + int64(time.Second)}
	hasGateway.Store(c)
	return c
}

// gatewaySeen is HasGateway's last look: for the plugins.json at list,
// while filememo's generation is gen, until until (UnixNano). budget is
// the hook chain's, as the host reckons it.
type gatewaySeen struct {
	on     bool
	budget time.Duration
	gen    uint64
	list   string
	until  int64
}

// gatewayTimeout is a hook's own timeout, as host.js's gatewayTimeout
// reckons it: the user's gatewayTimeoutMs, or with none the package's own
// magpie.options one (declared), a whole number clamped to 100–30000 ms, or
// one second when neither is one.
func gatewayTimeout(opts, declared map[string]any) time.Duration {
	ms, ok := wholeMs(opts["gatewayTimeoutMs"])
	if !ok {
		ms, ok = wholeMs(declared["gatewayTimeoutMs"])
	}
	if !ok {
		return time.Second
	}
	return time.Duration(min(30000, max(100, ms))) * time.Millisecond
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

var hasGateway atomic.Pointer[gatewaySeen]

// GatewayRun belongs to the host that began it, even if the plugin list changes
// before the response. Close releases its private state and cancels active I/O.
type GatewayRun struct {
	Body json.RawMessage
	// Quiet: no hook of the run has an onResponse, so the reply is never
	// sent to the host and the caller needn't keep it. Finish only closes
	// the run.
	Quiet bool

	h        *host
	id       string
	token    string
	mu       sync.Mutex
	closed   bool
	finished bool
}

// GatewayBegin bounds startup and the entire request-hook chain. Failure or an
// absent hook returns nil so the gateway can keep the original request.
func GatewayBegin(ctx context.Context, body []byte, info GatewayContext) *GatewayRun {
	if !HasGateway() {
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
		Body      json.RawMessage `json:"body"`
	}
	params := newParams(len(body))
	if !params.raw("body", body) {
		return nil
	}
	line, err := params.with(map[string]any{"operation": "begin", "context": info})
	if err != nil {
		return nil
	}
	var h *host
	err = onHost(func() (*host, error) { return gatewayHost(start) }, func(got *host) error {
		h = got
		total, cancel := context.WithTimeout(ctx, gatewayWait())
		defer cancel()
		return h.call(total, "gatewayRequest", line, &out)
	})
	if err != nil || out.ID == "" || out.Token == "" {
		return nil
	}
	if out.Unchanged {
		// every hook left the request as it came, so the host sent back the
		// run's identity only (#5699): the body is the caller's own bytes, as
		// with no hook at all, and a request too big for one line of the
		// host's no longer kills the host every plugin shares
		return &GatewayRun{Body: body, Quiet: out.Quiet, h: h, id: out.ID, token: out.Token}
	}
	if len(out.Body) == 0 || out.Body[0] != '{' || !json.Valid(out.Body) {
		return nil
	}
	// the run ends when its owner finishes or closes it, never when the
	// client goes: Codex hangs up on response.completed, and the reply it
	// got is still the exchange to observe
	return &GatewayRun{Body: out.Body, Quiet: out.Quiet, h: h, id: out.ID, token: out.Token}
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
	wait := gatewayWait()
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
	// the reply and request are compacted into the call's params here,
	// which is the copy the call needs of the caller's bytes
	size := len(reply)
	if len(request) != 0 {
		size += len(request[0])
	}
	b := newParams(size)
	if len(reply) == 0 || !b.raw("reply", reply) {
		b.raw("reply", []byte("null"))
		success = false
	}
	if len(request) != 0 && len(request[0]) != 0 {
		b.raw("request", request[0])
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
