package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// A server behind the router may ask its client something while it runs
// a call: elicitation/create, a question for the user (a confirmation, a
// form), as Claude Code shows in a dialog of its own (#6137, bolin12). The
// router asks the agent of the call the same, on that call's own event
// stream (askClient), and hands the server the agent's answer: when the
// agent declared elicitation at initialize, and takes an event stream
// back for its POST. Any other agent's server is answered as before, that
// the method isn't offered. The question's message starts with the
// server's name, as the agent sees the router's, magpie, asking. The
// call's wait (hubWait) stops while the user is asked, and starts again
// once they answer.
//
// sampling/createMessage and roots/list aren't asked on: a server the
// router runs once for every agent is told of one set of capabilities at
// its initialize, so a server that samples, or reads its roots, whenever
// its client offers it would do so for every agent, most of which can't
// answer, and one agent's roots would stand for every agent's. A server
// that needs them is kept direct (HubDirect).

// HubAsk asks the agent of a hub call what the server running it asked
// during the call, ctx (the call's), and is the agent's result or JSON-RPC
// error. It blocks until the agent answers, ctx ends or hubAskWait passes.
type HubAsk func(ctx context.Context, method string, params json.RawMessage) (result, rpcErr json.RawMessage, err error)

type hubAskKey struct{}

// WithHubAsk is ctx carrying a, for the call ctx is of.
func WithHubAsk(ctx context.Context, a HubAsk) context.Context {
	return context.WithValue(ctx, hubAskKey{}, a)
}

// HubAskOf is how the agent of the call ctx is of is asked; nil when it
// can't be.
func HubAskOf(ctx context.Context) HubAsk {
	a, _ := ctx.Value(hubAskKey{}).(HubAsk)
	return a
}

// HubAsked are the methods a server's request is asked on to the agent.
var HubAsked = []string{"elicitation/create"}

// hubAskWait is how long a user is given to answer a server's question.
var hubAskWait = 10 * time.Minute

// hubAsks are the capabilities clients of the router declared at
// initialize, of those it asks on (HubAsked), by their path's agent and
// session, as hubLevels keeps their log levels.
var hubAsks = struct {
	sync.Mutex
	m map[string]map[string]bool
}{m: map[string]map[string]bool{}}

// hubSessionKey is hubLevelKey with the session initialize was just
// given, which the client sends from its next request on.
func hubSessionKey(r *http.Request, agent string) string {
	if k := hubLevelKey(r, agent); k != "" {
		return k
	}
	if x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange); x != nil {
		if sid := boundedSession(x.w.Header().Get("Mcp-Session-Id")); sid != "" {
			return agent + "\x00" + sid
		}
	}
	return ""
}

// hubMet keeps what the client initializing in r declares it answers.
func hubMet(r *http.Request, agent string, params json.RawMessage) {
	var p struct {
		Capabilities map[string]json.RawMessage `json:"capabilities"`
	}
	json.Unmarshal(params, &p)
	k := hubSessionKey(r, agent)
	if k == "" {
		return
	}
	caps := map[string]bool{}
	if v, ok := p.Capabilities["elicitation"]; ok && string(v) != "null" {
		caps["elicitation/create"] = true
	}
	hubAsks.Lock()
	defer hubAsks.Unlock()
	if _, had := hubAsks.m[k]; !had && len(hubAsks.m) >= hubLevelsMost {
		for old := range hubAsks.m {
			delete(hubAsks.m, old)
			break
		}
	}
	hubAsks.m[k] = caps
}

// hubDeclared is whether the session r is of declared it answers method.
func hubDeclared(r *http.Request, agent, method string) bool {
	k := hubLevelKey(r, agent)
	if k == "" {
		return false
	}
	hubAsks.Lock()
	defer hubAsks.Unlock()
	return hubAsks.m[k][method]
}

// hubAsker is the HubAsk of the call r is, run by server, whose wait is
// held while the agent is asked; nil when the agent can't be asked.
// hubAnswers is whether the call's client takes an event stream back and
// said at initialize that it answers some question a server may ask.
func hubAnswers(r *http.Request, agent string) bool {
	x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange)
	return x != nil && x.canStream && slices.ContainsFunc(HubAsked, func(m string) bool { return hubDeclared(r, agent, m) })
}

func hubAsker(r *http.Request, agent, server string, w *hubWaitTimer) HubAsk {
	x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange)
	if x == nil || !x.canStream {
		return nil
	}
	return func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, json.RawMessage, error) {
		if w == nil || !hubDeclared(r, agent, method) {
			return nil, nil, errors.New("the agent didn't say at initialize that it answers it")
		}
		p := map[string]json.RawMessage{}
		if json.Unmarshal(params, &p) != nil {
			p = map[string]json.RawMessage{}
		}
		var msg string
		if json.Unmarshal(p["message"], &msg) == nil && server != "" && !strings.HasPrefix(msg, server+": ") {
			p["message"], _ = json.Marshal(server + ": " + msg)
		}
		w.hold()
		defer w.again()
		m, err := askClient(ctx, method, p, hubAskWait)
		if err != nil {
			return nil, nil, err
		}
		return m.Result, m.Error, nil
	}
}

// hubProgressCap is the longest a hub call may stay open on
// notifications/progress heartbeats alone when the server has no longer
// call timeout in the Library (zhDoveLie on X).
var hubProgressCap = 10 * time.Minute

// hubWaitTimer ends a call's context once its wait passes, is held while
// the agent's user is asked something (again restarts it), and is reset
// by pulse on notifications/progress up to limit.
type hubWaitTimer struct {
	mu      sync.Mutex
	wait    time.Duration
	limit   time.Time
	t       *time.Timer
	asking  int
	stopped bool
}

func newHubWaitTimer(wait, capWait time.Duration, cancel func()) *hubWaitTimer {
	var limit time.Time
	if capWait > 0 {
		limit = time.Now().Add(capWait)
	}
	return &hubWaitTimer{wait: wait, limit: limit, t: time.AfterFunc(wait, cancel)}
}

func (w *hubWaitTimer) hold() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	w.asking++
	w.t.Stop()
}

func (w *hubWaitTimer) again() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	if w.asking--; w.asking == 0 {
		w.t.Reset(w.wait)
	}
}

func (w *hubWaitTimer) pulse() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || w.asking > 0 || w.limit.IsZero() {
		return
	}
	rem := time.Until(w.limit)
	if rem <= 0 {
		return
	}
	w.t.Reset(min(w.wait, rem))
}

func (w *hubWaitTimer) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	w.t.Stop()
}
