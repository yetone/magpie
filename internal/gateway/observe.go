package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// observed is a request the registered observers watch (usage.Observer,
// the gateway's observer point): what each one's Begin answered.
type observed struct {
	watches []usage.Watch
	routeID int64
	// keyName is the gateway key the request came with, by the name the
	// user gave it (access.Identity.KeyName), never its secret; "" without
	// one. Each span carries it as the ledger's row does (CallerKeyName).
	keyName string
}

type observedKey struct{}

// observeRequest asks each observer whether it watches the request. With
// none watching it is nil, and its calls do nothing.
func observeRequest(r *http.Request, kind string, body []byte) (*http.Request, *observed) {
	observers := usage.Observers()
	if len(observers) == 0 {
		return r, nil
	}
	// the agent it is recorded as, another magpie's own (callerFrom)
	agent := callerOf(r).agent
	who := access.Caller(r.Context())
	q := usage.Request{Header: r.Header, Agent: agent, Session: observedSession(r.Header), Kind: observedKind(claudeCodeAs(r, agent), kind, body),
		Conversation: func() string { return observedConversation(r.Header, agent, kind, body) },
		Plain:        local(r) && who.KeyID == "" && callerOf(r).via == ""}
	o := &observed{keyName: who.KeyName}
	for _, ob := range observers {
		if w := ob.Begin(q); w != nil {
			o.watches = append(o.watches, w)
		}
	}
	if len(o.watches) == 0 {
		return r, nil
	}
	return r.WithContext(context.WithValue(r.Context(), observedKey{}, o)), o
}

// Prefer the native client session: routing overrides need not name its store.
func observedSession(h http.Header) string {
	if id := nativeSessionOf(h); id != "" {
		return id
	}
	return sessionOf(h)
}

// observedConversation is the id a request's trace is grouped into a session
// by: the session it names, else, for an agent's own turn, how its
// conversation opens (conversationID), which each later turn repeats: agy
// sends no session, so its traces stood alone (LingJingMaster on X). A
// helper's call of a kind of its own and an SDK's or an app's one-off call
// open a new conversation each time, so without a session they have none.
func observedConversation(h http.Header, agent, kind string, body []byte) string {
	if id := observedSession(h); id != "" {
		return id
	}
	if kind != "" || agent == "magpie" || usage.IsLibrary(agent) || !usage.IsAgent(agent) || !conversationOpens(body) {
		return ""
	}
	return conversationID(h, body)
}

// conversationOpens says body holds turns a conversation can be told by. A
// body without any (an image's, an embedding's) is hashed whole by
// conversationID, a new id for each call.
func conversationOpens(body []byte) bool {
	var m struct {
		Messages json.RawMessage `json:"messages"`
		Input    json.RawMessage `json:"input"`
		Contents json.RawMessage `json:"contents"`
	}
	return decodeJSONView(body, &m) == nil && (hasElements(m.Messages) || hasElements(m.Input) || hasElements(m.Contents))
}

// claudeCodeAs is agent, or "claude" for Claude Code an app runs under its
// own key (claudeCodeInside).
func claudeCodeAs(r *http.Request, agent string) string {
	if claudeCodeInside(r, agent) {
		return "claude"
	}
	return agent
}

// Claude's tool-less small tasks (titles, suggestions, haiku helpers) may
// reuse the parent session but aren't recorded in its transcript. Keep their
// gateway spans; a model name alone doesn't identify a helper or a subagent.
func observedKind(agent, kind string, body []byte) string {
	if kind == "" && (agent == "claude" || agent == "claude-desktop") && small(body) && !hasTools(body) {
		return "auxiliary"
	}
	return kind
}

// inferredKind is the kind of Claude Code's helper requests it names
// nowhere in the request: its auto mode classifier and its AgentSummary,
// told by their content. They are recorded as inferred
// (usage.InferredSuffix), never as the client's word; "" for any other.
// Claude Code's is told as claudeCodeAsks tells it, so one another magpie
// passed on is told too: a Remote magpie recorded its helpers unmarked
// (recih, #7852).
func inferredKind(r *http.Request, from provider.Protocol, body []byte) string {
	if from != provider.Anthropic || !claudeCodeAsks(r) {
		return ""
	}
	switch {
	case autoModeClassifierAsk(body):
		return usage.KindAutoMode + usage.InferredSuffix
	case agentSummaryAsk(body):
		return usage.KindAgentSummary + usage.InferredSuffix
	}
	return ""
}

// agentSummaryAsk reports whether body, a Messages API request, is Claude
// Code's AgentSummary: the sub-agent's conversation with a last user
// message that ends in the ask for a few words of progress ("Describe
// your most recent action in 3-5 words."). The bytes are looked at first:
// every request passes here.
func agentSummaryAsk(body []byte) bool {
	if !bodyHas(body, "3-5 words") {
		return false
	}
	req, err := parseAnthropic(body)
	return err == nil && agentSummaryReq(req)
}

func (o *observed) end(call Call, millis int64) {
	if o == nil {
		return
	}
	rec := usage.Record{RouteID: o.routeID, Time: call.Time, Agent: call.Agent, Model: call.Model, Status: call.Status, Millis: millis, CallerKeyName: o.keyName}
	canceledAs(&rec, call.Status, call.Error)
	for _, w := range o.watches {
		w.End(rec)
	}
}

// Called for every routing attempt, including unbilled failures and retries.
// Its timing is the attempt's, not the whole request's ledger duration.
func (o *observed) attempt(call Call, attempt Try, providerID, effort string, held *holdWriter, capture *captureResponseWriter) {
	if o == nil {
		return
	}
	u := call.Usage.billed()
	rec := usage.Record{RouteID: o.routeID, Time: attempt.Start, Agent: call.Agent,
		Provider: providerID, Model: attempt.Model, Requested: call.Model, Served: u.Served, Effort: effort,
		Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, CacheUnknown: u.cacheNotCounted(), Reasoning: u.Reasoning,
		Millis: time.Since(attempt.Start).Milliseconds(), Status: attempt.Status, TTFT: attempt.TTFT, FirstText: attempt.FirstText, FirstReasoning: attempt.FirstReasoning, ReasoningHidden: attempt.ReasoningHidden, CallerKeyName: o.keyName}
	canceledAs(&rec, attempt.Status, attempt.Error)
	if wanted := usage.ObservedBodies(); wanted != usage.NoBodies {
		bodies := call
		if wanted == usage.WholeBodies {
			if !held.passing {
				bodies.wholeOut = held.held.Bytes()
				bodies.wholeOutCut = false
			} else if capture.whole != nil {
				bodies.wholeOutCut = capture.whole.cut()
				if data, err := capture.whole.read(); err == nil {
					bodies.wholeOut = data
				}
			}
		}
		// The reply's first callBodyLimit bytes, copied once, unless the
		// whole reply goes instead: the capture is held to that limit
		// already, and a held reply is cut to it here. Each went through a
		// capturedBody again too, three more copies of up to 256 KiB an
		// attempt, made for a whole body as well and then not sent.
		if bodies.wholeOut == nil {
			if held.passing {
				bodies.ResponseBody, bodies.ResponseTruncated = capture.body.text(), capture.body.truncated
			} else {
				bodies.ResponseBody, bodies.ResponseTruncated = captureRequestBody(held.held.Bytes())
			}
		}
		withBodies(&rec, &bodies)
	}
	for _, w := range o.watches {
		w.Attempt(rec)
	}
}
