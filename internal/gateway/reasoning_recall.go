package gateway

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// A Chat client that doesn't keep a reply's reasoning_content sends its
// tool calls back without it. Grok Build 2.0 is one (uk.jent on Discord):
// its turns run in Cursor's local agent runtime, whose Chat conversion
// (the AI SDK's OpenAI chat provider) keeps an assistant message's text
// and tool calls and nothing else; "reasoning_content" is in none of its
// code. DeepSeek's thinking mode turns such a request away, so magpie
// gives each such call a space (noReasoning), which DeepSeek takes; but
// the model is then continued without the thinking that led to its own
// calls, and on a tool loop it reasons from nothing at every step.
//
// So the reasoning a DeepSeek-like Chat upstream (chatReplaysReasoning)
// gave with a reply that made calls is remembered, keyed by the calls'
// ids, and a later request whose assistant message carries those calls
// and no reasoning of its own is given it back, before it goes to such
// an upstream again. It is kept in memory only, for recallTTL and within
// recallEntries and recallBytes, and is read back only in the
// conversation that was given it: the same key, the same agent and the
// same conversation (withRecallConversation).
// It goes nowhere but the upstream route the next request takes, which
// is where the client's own copy would have gone. A Messages upstream's
// thinking is remembered and given back the same way
// (reasoning_recall_messages.go).

const (
	recallTTL     = 6 * time.Hour
	recallEntries = 4096
	recallBytes   = 32 << 20
	// recallOne is the most reasoning one reply is remembered with: a
	// reply that thought more goes back with a space, as before. Its
	// calls are held to as much again.
	recallOne = 1 << 20
	// recallCallCost is what a remembered call takes beside its words:
	// its places in the maps
	recallCallCost = 128
	// recallWhole is the most of a reply asked whole that is read for it
	recallWhole = 8 << 20
)

type recallCall struct{ id, name string }

type recallEntry struct {
	scope string
	think string
	// a Messages reply's: its thinking's signature, the provider that
	// gave it, and what callInput made of each call's input
	sig, from string
	ins       []string
	calls     []recallCall
	at        time.Time
	el        *list.Element
	// of more than a few calls (scanCalls): each, and where each id is
	// first
	named map[recallCall]bool
	first map[string]int
}

// scanCalls is how many calls of a reply are looked through one by one.
const scanCalls = 16

// index has e's calls found without looking through them all.
func (e *recallEntry) index() {
	if len(e.calls) <= scanCalls {
		return
	}
	e.named, e.first = make(map[recallCall]bool, len(e.calls)), make(map[string]int, len(e.calls))
	for i, c := range e.calls {
		e.named[c] = true
		if _, ok := e.first[c.id]; !ok {
			e.first[c.id] = i
		}
	}
}

// has is whether c is one of e's calls.
func (e *recallEntry) has(c recallCall) bool {
	if e.named != nil {
		return e.named[c]
	}
	return slices.Contains(e.calls, c)
}

// firstOf is where e's first call of the id is, -1 for none.
func (e *recallEntry) firstOf(id string) int {
	if e.first == nil {
		return slices.IndexFunc(e.calls, func(c recallCall) bool { return c.id == id })
	}
	if i, ok := e.first[id]; ok {
		return i
	}
	return -1
}

// reasoningRecall is the remembered reasoning of the gateway's replies
// with calls (above). Its zero value is ready.
type reasoningRecall struct {
	mu     sync.Mutex
	byCall map[string]*recallEntry // scope + "\x00" + call id
	scopes map[string]int          // entries per scope
	order  list.List               // oldest first
	size   int
	now    func() time.Time // a test's clock
}

func (rr *reasoningRecall) clock() time.Time {
	if rr.now != nil {
		return rr.now()
	}
	return time.Now()
}

// has is whether anything is remembered for scope: the one check a
// request pays when nothing is.
func (rr *reasoningRecall) has(scope string) bool {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.expireLocked()
	return rr.scopes[scope] > 0
}

func (rr *reasoningRecall) remember(scope, think string, calls []recallCall) {
	rr.keep(scope, recallEntry{think: think, calls: calls})
}

// keep remembers e in scope: its thinking, for its calls.
func (rr *reasoningRecall) keep(scope string, e recallEntry) {
	if scope == "" || strings.TrimSpace(e.think) == "" || len(e.calls) == 0 ||
		len(e.think)+len(e.sig) > recallOne || e.callBytes() > recallOne {
		return
	}
	e.index()
	rr.mu.Lock()
	defer rr.mu.Unlock()
	if rr.byCall == nil {
		rr.byCall, rr.scopes = map[string]*recallEntry{}, map[string]int{}
	}
	calls := e.calls
	e.scope, e.at, e.el = scope, rr.clock(), nil
	ep := &e
	for _, c := range calls {
		k := scope + "\x00" + c.id
		if old := rr.byCall[k]; old != nil {
			rr.dropLocked(old)
		}
		rr.byCall[k] = ep
	}
	ep.el = rr.order.PushBack(ep)
	rr.scopes[scope]++
	rr.size += ep.bytes()
	for rr.order.Len() > recallEntries || rr.size > recallBytes {
		rr.dropLocked(rr.order.Front().Value.(*recallEntry))
	}
	rr.expireLocked()
}

// recall is the reasoning remembered in scope for the call id named
// name, or "".
func (rr *reasoningRecall) recall(scope, id, name string) (*recallEntry, bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.expireLocked()
	e := rr.byCall[scope+"\x00"+id]
	if e == nil {
		// an id the upstream had given before (distinct_call_ids.go)
		id = firstCallID(id)
		e = rr.byCall[scope+"\x00"+id]
	}
	if e == nil {
		return nil, false
	}
	if e.has(recallCall{id, name}) {
		return e, true
	}
	return nil, false
}

func (rr *reasoningRecall) expireLocked() {
	for f := rr.order.Front(); f != nil; f = rr.order.Front() {
		e := f.Value.(*recallEntry)
		if rr.clock().Sub(e.at) < recallTTL {
			return
		}
		rr.dropLocked(e)
	}
}

func (rr *reasoningRecall) dropLocked(e *recallEntry) {
	if e.el == nil {
		return
	}
	rr.order.Remove(e.el)
	e.el = nil
	for _, c := range e.calls {
		k := e.scope + "\x00" + c.id
		if rr.byCall[k] == e {
			delete(rr.byCall, k)
		}
	}
	if rr.scopes[e.scope]--; rr.scopes[e.scope] <= 0 {
		delete(rr.scopes, e.scope)
	}
	rr.size -= e.bytes()
}

// bytes is what e holds, as recallBytes counts it.
func (e *recallEntry) bytes() int { return len(e.think) + len(e.sig) + e.callBytes() }

// callBytes is what e's calls take of it.
func (e *recallEntry) callBytes() int {
	n := 0
	for _, c := range e.calls {
		n += c.bytes()
	}
	for _, in := range e.ins {
		n += len(in)
	}
	return n
}

func (c recallCall) bytes() int { return len(c.id) + len(c.name) + recallCallCost }

type recallScopeKey struct{}

// recallCaller is a request's recall scope before its conversation is
// known (withRecallScope): nothing is remembered or given back under it
// until withRecallConversation makes it the scope.
type recallCaller string

// withRecallScope puts the request's caller in its context, for its
// recall scope: a hash of the key it carries (none kept as it is) and
// the agent it is from. A request magpie makes on its own has none, and
// nothing is remembered or given back for it.
func withRecallScope(r *http.Request) *http.Request {
	switch r.Context().Value(recallScopeKey{}).(type) {
	case string, recallCaller:
		return r
	}
	// identifyCaller puts Token in place of every accepted gateway key before
	// this runs, so the key's own KeyID keeps callers apart (#10126).
	sum := sha256.Sum256([]byte(access.Caller(r.Context()).KeyID + "\x00" + callerKey(r)))
	caller := hex.EncodeToString(sum[:16]) + "/" + agentOf(r)
	return r.WithContext(context.WithValue(r.Context(), recallScopeKey{}, recallCaller(caller)))
}

// withRecallConversation makes the recall scope of r, whose caller
// withRecallScope put in, its caller's and the conversation's: conv is
// the conversation as its account is kept for it (stickKeyOf with no
// scope: the agent's session, else the opening's hash, a subagent apart
// from its lead). Two conversations of one agent at once (two OpenCode
// sessions, a lead and its subagent) are given back only their own
// reasoning: a vendor whose call ids repeat across conversations, as
// Kimi's functions.Read:0 do, had one given the other's thinking on a
// call of the same id and name (hnss on X). A request that already has
// its scope (one serve asks again for the same request) keeps it.
func withRecallConversation(r *http.Request, conv string) *http.Request {
	caller, ok := r.Context().Value(recallScopeKey{}).(recallCaller)
	if !ok {
		return r
	}
	sum := sha256.Sum256([]byte(conv))
	scope := string(caller) + "/" + hex.EncodeToString(sum[:12])
	return r.WithContext(context.WithValue(r.Context(), recallScopeKey{}, scope))
}

func recallScopeOf(ctx context.Context) string {
	s, _ := ctx.Value(recallScopeKey{}).(string)
	return s
}

// recallsReasoning is whether p's Chat upstream, for model (magpie's
// name) and the body's own, is one whose reasoning is remembered and
// given back: one that wants it back or replays it
// (chatReplaysReasoning), or one that asked for it before
// (thinkingBackNeeded), or Mistral's, whose reasoning models think
// again on a tool turn only when the turn before has its thinking: a
// request from the time of uk.jent's report (Discord) was answered with 0
// reasoning tokens 3 times of 3 without it, and with reasoning 3 of 3
// with it put back. Mistral turns reasoning_content away (#494), so its
// thinking goes back as the typed thinking part it returns it in
// (recalledReasoning, mistralThinking). A provider the user set
// ReplayReasoning on (provider.ReplayReasoning) is covered too, its host
// and model known or not: only thinking its reply came with is
// remembered, and chatWantsReasoning still decides the space a tool turn
// without thinking is sent.
func (s *Server) recallsReasoning(p provider.Provider, to provider.Protocol, model string, body []byte) bool {
	if to == provider.Anthropic {
		return s.recallsThinking(p, model, body)
	}
	if to != provider.Chat {
		return false
	}
	if p.ReplayReasoning {
		return true
	}
	if recallMistral(p) {
		return true
	}
	host := buildHost(p)
	if chatReplaysReasoning(host, model) {
		return true
	}
	wire := topGet(body, "model").String()
	return chatReplaysReasoning(host, wire) || !s.fits(p.ID, thinkingBackNeeded(wire), to)
}

// recalledReasoning is body with the reasoning remembered for its tool
// calls (reasoningRecall) put back on each assistant message that has
// none of its own: none at all, or the space noReasoning filled in.
// Reasoning a client sent, in any field, is left as it is; and a body
// nothing is remembered for comes back byte for byte.
func (s *Server) recalledReasoning(ctx context.Context, p provider.Provider, to provider.Protocol, model string, body []byte) []byte {
	if to != provider.Chat && to != provider.Anthropic {
		return body
	}
	scope := recallScopeOf(ctx)
	if scope == "" || !s.recall.has(scope) || !s.recallsReasoning(p, to, model, body) {
		return body
	}
	if to == provider.Anthropic {
		return recallThinkingInto(&s.recall, scope, p.ID, body)
	}
	if recallMistral(p) {
		// the body has been through mistralThinking already, on the
		// relayed route and the translated one: what is put back goes
		// the same way, as the thinking part Mistral takes
		out := recallInto(&s.recall, scope, body)
		if sameBytes(out, body) {
			return body
		}
		return mistralThinking(out)
	}
	return recallInto(&s.recall, scope, body)
}

// recallMistral is whether p is Mistral's API, which takes an earlier
// turn's thinking only as a typed part of its content.
func recallMistral(p provider.Provider) bool {
	return p.VendorPreset() == "mistral" || p.VendorHost() == "api.mistral.ai"
}

// sameBytes is whether a and b are the one slice: editMessages gives the
// body back as it came when it changed nothing.
func sameBytes(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func recallInto(rr *reasoningRecall, scope string, body []byte) []byte {
	var said copies
	return editMessages(body, []string{"tool_calls"}, func(m map[string]json.RawMessage) bool {
		var role string
		decodeJSON(m["role"], &role)
		if role != "assistant" {
			return false
		}
		var calls []struct {
			ID       string `json:"id"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if decodeJSON(m["tool_calls"], &calls) != nil || len(calls) == 0 {
			return false
		}
		if t := reasoningText(m); t != "" && t != noReasoning {
			return false
		}
		// thinking the client kept, as a typed part (Mistral's own, or
		// what mistralThinking made of its reasoning_content)
		if _, think, ok := partsText(m["content"]); ok && strings.TrimSpace(think) != "" {
			return false
		}
		var got []*recallEntry
		for _, c := range calls {
			e, ok := rr.recall(scope, c.ID, c.Function.Name)
			if ok && !containsEntry(got, e) && said.take(e, len(e.think)+len(e.sig)) {
				got = append(got, e)
			}
		}
		if len(got) == 0 {
			return false
		}
		var b strings.Builder
		for i, e := range got {
			if i > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(e.think)
		}
		asReasoningContent(m, b.String())
		return true
	})
}

func containsEntry(es []*recallEntry, e *recallEntry) bool {
	for _, x := range es {
		if x == e {
			return true
		}
	}
	return false
}

// recallTap reads a Chat reply as it goes by, streamed or whole, and
// remembers its reasoning for its calls once it has been read to the end
// (or closed). It changes nothing that is read through it.
type recallTap struct {
	io.ReadCloser
	rr    *reasoningRecall
	scope string
	// a Messages reply (reasoning_recall_messages.go), from provider from
	msgs bool
	from string

	// mu holds what is read against a Close from another goroutine (a
	// watchdog that ends a stalled stream)
	mu     sync.Mutex
	line   []byte
	sse    bool
	whole  []byte
	over   bool // more than is remembered: nothing is
	think  strings.Builder
	calls  []recallCall
	callsN int // their bytes
	byIdx  map[int]int
	closed bool
	// a Messages reply's: its thinking's signature, how many thinking
	// blocks it had, and each call's input as it came (and whether that
	// came in deltas)
	sig     strings.Builder
	thinks  int
	ins     [][]byte
	inDelta []bool
	inLen   int
}

// tapReasoning has res's body remembered (recallTap) when it is a Chat
// reply of an upstream whose reasoning is (recallsReasoning) to a
// request with a recall scope.
func (s *Server) tapReasoning(ctx context.Context, p provider.Provider, to provider.Protocol, model string, body []byte, res *http.Response) {
	if res == nil || res.Body == nil || res.StatusCode/100 != 2 || to != provider.Chat && to != provider.Anthropic {
		return
	}
	if enc := res.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		return
	}
	scope := recallScopeOf(ctx)
	if scope == "" || !s.recallsReasoning(p, to, model, body) {
		return
	}
	res.Body = &recallTap{ReadCloser: res.Body, rr: &s.recall, scope: scope, msgs: to == provider.Anthropic, from: p.ID}
}

func (t *recallTap) Read(b []byte) (int, error) {
	n, err := t.ReadCloser.Read(b)
	t.mu.Lock()
	if n > 0 && !t.over && !t.closed {
		t.feed(b[:n])
	}
	if err == io.EOF {
		t.done()
	}
	t.mu.Unlock()
	return n, err
}

func (t *recallTap) Close() error {
	t.mu.Lock()
	t.done()
	t.mu.Unlock()
	return t.ReadCloser.Close()
}

func (t *recallTap) feed(b []byte) {
	if !t.sse {
		if len(t.whole)+len(b) > recallWhole {
			t.whole, t.over = nil, true
			return
		}
		t.whole = append(t.whole, b...)
	}
	t.line = append(t.line, b...)
	for more := lineEnded(t.line, len(b)) >= 0; more; {
		i := bytes.IndexByte(t.line, '\n')
		if i < 0 {
			break
		}
		t.chunk(t.line[:i])
		t.line = t.line[i+1:]
	}
	if len(t.line) > recallWhole {
		t.line = t.line[:0]
	}
}

// chunk reads one line of a stream: a data event's reasoning and calls.
func (t *recallTap) chunk(l []byte) {
	l = bytes.TrimSpace(l)
	d, ok := bytes.CutPrefix(l, []byte("data:"))
	if !ok {
		return
	}
	t.sse, t.whole = true, nil
	d = bytes.TrimSpace(d)
	if t.msgs {
		if bytes.Contains(d, []byte(`"thinking`)) || bytes.Contains(d, []byte(`"signature`)) ||
			bytes.Contains(d, []byte(`"tool_use"`)) || bytes.Contains(d, []byte(`"input_json_delta"`)) {
			t.event(d)
		}
		return
	}
	if !bytes.Contains(d, []byte(`"reasoning`)) && !bytes.Contains(d, []byte(`"tool_calls"`)) && !bytes.Contains(d, []byte(`"thinking"`)) {
		return
	}
	var c struct {
		Choices []struct {
			Index int           `json:"index"`
			Delta recallMessage `json:"delta"`
		} `json:"choices"`
	}
	if json.Unmarshal(d, &c) != nil {
		return
	}
	for _, ch := range c.Choices {
		if ch.Index == 0 {
			t.add(ch.Delta)
		}
	}
}

type recallMessage struct {
	ReasoningContent *string `json:"reasoning_content"`
	Reasoning        *string `json:"reasoning"`
	// Mistral's: typed parts, its thinking among them (#483)
	Content   json.RawMessage `json:"content"`
	ToolCalls []struct {
		Index    *int   `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (t *recallTap) add(m recallMessage) {
	switch {
	case m.ReasoningContent != nil && *m.ReasoningContent != "":
		t.think.WriteString(*m.ReasoningContent)
	case m.Reasoning != nil:
		t.think.WriteString(*m.Reasoning)
	}
	if _, think, ok := partsText(m.Content); ok {
		t.think.WriteString(think)
	}
	if t.think.Len() > recallOne {
		t.over = true
		return
	}
	for i, c := range m.ToolCalls {
		if t.over {
			return
		}
		at := i
		if c.Index != nil {
			at = *c.Index
		}
		if t.byIdx == nil {
			t.byIdx = map[int]int{}
		}
		k, seen := t.byIdx[at]
		if !seen {
			if c.ID == "" {
				continue
			}
			t.byIdx[at], k = len(t.calls), len(t.calls)
			t.calls = append(t.calls, recallCall{})
			t.held(recallCallCost)
		}
		if c.ID != "" && t.calls[k].id == "" {
			t.calls[k].id = c.ID
			t.held(len(c.ID))
		}
		if c.Function.Name != "" && t.calls[k].name == "" {
			t.calls[k].name = c.Function.Name
			t.held(len(c.Function.Name))
		}
	}
}

// held counts n bytes more of the reply's calls: past recallOne no more
// of the reply is read, and nothing of it is remembered.
func (t *recallTap) held(n int) {
	if t.callsN += n; t.callsN > recallOne {
		t.over = true
	}
}

func (t *recallTap) done() {
	if t.closed {
		return
	}
	t.closed = true
	if t.msgs {
		t.msgsDone()
		return
	}
	if !t.sse && len(t.whole) > 0 && !t.over {
		var r struct {
			Choices []struct {
				Index   int           `json:"index"`
				Message recallMessage `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(t.whole, &r) == nil {
			for _, ch := range r.Choices {
				if ch.Index == 0 {
					t.add(ch.Message)
				}
			}
		}
	}
	t.whole, t.line = nil, nil
	if t.over {
		return
	}
	calls := t.calls[:0:0]
	for _, c := range t.calls {
		if c.id != "" {
			calls = append(calls, c)
		}
	}
	t.rr.remember(t.scope, t.think.String(), calls)
}
