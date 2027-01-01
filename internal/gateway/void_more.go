package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// A reply cut at the limit its request named, all of it spent on reasoning
// (cutVoid), is asked for again once with more room, of the same provider's
// model. An agent's max_tokens is what it guessed an answer takes, 8192
// often, and a model that reasons counts its reasoning in it: the request
// failed the same way every time it came, a conversation held to one
// provider for its cache with it (gaubeebangeel on X, Open Design's group;
// #7098, juliasadler; #10538). The agent has no answer either way, and
// asking the same limit again buys the same void (#2972), so what is asked
// for is another limit: the model's own.
//
// A small limit is no different: an agent's step that wants a few words back
// names 600 or 800 tokens, and a model that thinks first spends them all on
// that (mymissbook on X, Freefall's). Only, where a void at one isn't asked
// again it goes as it came, a reply cut at its length, not as an error
// (smallVoid).
//
// Not for a request whose own limit is a probe's (probeTokens): Pi's cache
// keep-alive asks for 1 token, a health check for 16, and a void is what
// they came for. Nor for a title (replyCheck, #1466) or a provider whose
// errors go to the client as they are. Nor for a request of magpie's own
// (ownCall): memory's tidying and image recognition read the void
// themselves, ask that model with less thinking or none, and remember it
// (SideOffFailed, #8874, #8878), which costs less than more room does.
// Answered here at the larger limit, they never learned it.

const (
	// voidMoreMost is the most a model whose own limit isn't known is asked
	// for after a void: twice what the request named, up to this.
	voidMoreMost = 131072

	// voidMoreKept is how long requests naming a limit a model voided at
	// ask for more from the start, so a conversation doesn't pay for the
	// same void every turn; and how long, once the vendor turned the larger
	// limit away, none asks for it.
	voidMoreKept = time.Hour

	// voidMorePaused is how long a conversation whose larger ask came back
	// void too is asked at its own limit alone: its agent sends the same
	// turn again on the error, several times over, and each would spend the
	// larger limit on the same nothing.
	voidMorePaused = 10 * time.Minute

	// voidMoresMost bounds voidMores: a figure per provider, model and
	// limit named, and one per conversation paused.
	voidMoresMost = 512
)

// moreWorthAsking is the least larger limit worth a second ask of a model
// that spent named on reasoning alone: a quarter more. Less, and it would
// mostly spend that too.
func moreWorthAsking(named int) int { return named + named/4 }

// voidMores are the limits models voided at that requests naming them ask
// more than from the start, and those that don't (voidMoreKept,
// voidMorePaused), each until a time.
type voidMores struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func (v *voidMores) set(k string, d time.Duration) {
	now := time.Now()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.until == nil {
		v.until = map[string]time.Time{}
	}
	if len(v.until) >= voidMoresMost {
		first := ""
		for o, t := range v.until {
			if !t.After(now) {
				delete(v.until, o)
			} else if first == "" || t.Before(v.until[first]) {
				first = o
			}
		}
		if len(v.until) >= voidMoresMost {
			delete(v.until, first)
		}
	}
	v.until[k] = now.Add(d)
}

func (v *voidMores) has(k string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	t, ok := v.until[k]
	return ok && t.After(time.Now())
}

// voidTurn is what one request knows of its own voids, over all its tries;
// nil when the rule isn't for it.
type voidTurn struct {
	s *Server
	// conv is the conversation, for voidMorePaused
	conv string
	// most is the reply limit the user typed for the group, 0 for none
	most int
	// own is the limit the client's own request named
	own int
	// models are the request's models that voided, by id without the
	// provider: at the limit named (voidedOnce), whose next ask, here or at
	// another provider, is for more; at the larger one too (voidedTwice),
	// asked at the limit named from then on
	models map[string]int
	// more is the larger limit each candidate is asked for after its void,
	// and voids those that had one
	more  map[string]int
	voids map[string]bool
	// refused are the candidates whose vendor turned the larger limit away
	refused map[string]bool
}

const (
	voidedOnce = iota + 1
	voidedTwice
)

// voidTurnOf is the voidTurn of the request body, in from's words, as the
// client sent it: the limit it named itself is what says it is no probe,
// before magpie raises or lowers it (withThinkingRoom gives a request for 1
// token room to think in).
func (s *Server) voidTurnOf(r *http.Request, from provider.Protocol, body []byte, conv string, most int) *voidTurn {
	own := bodyOutput(from, body)
	if own <= probeTokens || replyCheck(r.Context()) != nil || ownCall(r) {
		return nil
	}
	return &voidTurn{s: s, conv: conv, most: most, own: own}
}

// voidAsk is one try of a voidTurn.
type voidAsk struct {
	t           *voidTurn
	p           provider.Provider
	model       string
	who         string // the candidate, over the request's tries
	named       int    // the limit the request comes to without a raise
	raised      int    // the larger limit asked for in its place, 0 for none
	promptGuess int    // the prompt's tokens, reckoned from its bytes
	// again is told when the try is asked again in place (streamTranslated),
	// with what its void failed with
	again func(msg string)
}

type voidAskKey struct{}

func withVoidAsk(ctx context.Context, a *voidAsk) context.Context {
	if a == nil && voidAskOf(ctx) == nil {
		return ctx
	}
	// nil too, in the place of the ask this one is made on the way to
	return context.WithValue(ctx, voidAskKey{}, a)
}

func voidAskOf(ctx context.Context) *voidAsk {
	a, _ := ctx.Value(voidAskKey{}).(*voidAsk)
	return a
}

// ask is the turn's next try, of p's model as the candidate who, and body
// for it, in from's words: asking for more than it names after a void of
// this request's, or when requests naming its limit voided there lately
// (voidMoreKept).
func (t *voidTurn) ask(p provider.Provider, model, who string, from provider.Protocol, body []byte) (*voidAsk, []byte) {
	if t == nil || p.PassesErrors() {
		return nil, body
	}
	named := bodyOutput(from, body)
	if named <= 0 || t.own <= cutVoidTokens && named > t.own {
		// a small limit magpie gave room to think in already
		// (withThinkingRoom) isn't given more
		return nil, body
	}
	a := &voidAsk{t: t, p: p, model: model, who: who, named: named, promptGuess: len(body) / 4 * 5 / 4}
	n := t.more[who]
	if n == 0 && !t.refused[who] {
		switch t.models[bareModel(model)] {
		case voidedOnce:
			n = a.room(0)
		case 0:
			if m := &t.s.voidMores; m.has(a.key("more")) && !m.has(a.key("none")) && !m.has(a.key("paused", t.conv)) {
				n = a.room(0)
			}
		}
	}
	if n > named {
		if b, ok := withMoreOutput(from, body, n); ok {
			a.raised = n
			return a, b
		}
	}
	return a, body
}

// asksMore is whether a asks for more than its request named; a may be nil.
func (a *voidAsk) asksMore() bool { return a != nil && a.raised > 0 }

// within lowers what a asks for to n, the reply the window has room for
// (replyLeft).
func (a *voidAsk) within(n int) {
	if a.asksMore() {
		if a.raised = min(a.raised, n); a.raised <= a.named {
			a.raised = 0
		}
	}
}

// isFor is whether a is an ask of p's model, not of another asked on the
// way to it; a may be nil.
func (a *voidAsk) isFor(p provider.Provider, model string) bool {
	return a != nil && a.p.ID == p.ID && a.model == model
}

// askedAgain takes that a was cut void, with msg, and is asked again in
// place for more.
func (a *voidAsk) askedAgain(more int, msg string) {
	a.raised = more
	if a.again != nil {
		a.again(msg)
	}
}

// failedAgain is whether the ask made in place after a void failed before
// its reply began, and what the void fails with then, "" for its own words.
func (a *voidAsk) failedAgain(res *http.Response, err error) (said string, failed bool) {
	if err != nil {
		return "", true
	}
	if res.StatusCode < 400 {
		return "", false
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	if a.refuses(res.StatusCode, b, true) {
		said = a.turnedAway()
	}
	return said, true
}

// key is a's key in voidMores: its provider, model and the limit named.
func (a *voidAsk) key(what ...string) string {
	return strings.Join(append([]string{a.p.ID, a.model, strconv.Itoa(a.named)}, what...), "\x00")
}

// room is the larger limit to ask a's model for: its own limit where known,
// the user's Max output for it first (askedOutput), else twice the one
// named and voidRoomUnknown at least, up to voidMoreMost; never over the
// group's Max output, the most the vendor said it takes, or what the window
// leaves after prompt tokens (0: not counted). 0 when that isn't worth
// asking.
func (a *voidAsk) room(prompt int) int {
	n := askedOutput(a.p, a.model)
	if n <= 0 {
		n = min(max(voidRoomUnknown, 2*a.named), voidMoreMost)
	}
	for _, most := range []int{a.t.most, a.t.s.outputCaps.of(a.p.ID, a.model)} {
		if most > 0 {
			n = min(n, most)
		}
	}
	if prompt <= 0 {
		prompt = a.promptGuess
	}
	if window := contextOf(a.p, a.model); window > 0 {
		n = min(n, window-prompt-1024)
	}
	if n < moreWorthAsking(a.named) {
		return 0
	}
	return n
}

// voidCut is whether a reply of p's model that ended with stop is a void to
// act on, with what it fails with and the limit to ask it again for (voided):
// one that isn't asked again and was asked for little goes as it came.
func (s *Server) voidCut(ctx context.Context, p provider.Provider, model, stop string, saidNothing bool, capped int, u Usage) (msg string, more int, void bool) {
	if replyCheck(ctx) != nil || !cutVoid(stop, saidNothing, u.Output, capped) {
		return "", 0, false
	}
	msg, more = s.voided(ctx, p, model, capped, u)
	return msg, more, more > 0 || !smallVoid(u.Output, capped)
}

// voided is what a reply of p's model cut void fails with, and the limit to
// ask it again for, 0 when it isn't to be: capped is the limit it was asked
// at, 0 for none, u what it counted. Every place that finds a void asks it.
func (s *Server) voided(ctx context.Context, p provider.Provider, model string, capped int, u Usage) (msg string, more int) {
	if capped <= 0 {
		// the API's own default cut it (noteVoid)
		s.noteVoid(p, model, u.Output)
		return cutVoidFailed(p.Name, 0, 0), 0
	}
	a := voidAskOf(ctx)
	if !a.isFor(p, model) {
		return cutVoidFailed(p.Name, capped, 0), 0
	}
	t, mk := a.t, bareModel(a.model)
	if a.raised > 0 {
		setIn(&t.models, mk, voidedTwice)
		delete(t.more, a.who)
		s.voidMores.set(a.key("paused", t.conv), voidMorePaused)
		raised := a.raised
		if most := s.outputCaps.of(p.ID, a.model); most > 0 {
			raised = min(raised, most) // refused, and asked within it (refitOverOutput)
		}
		return cutVoidFailed(p.Name, a.named, raised), 0
	}
	msg = cutVoidFailed(p.Name, capped, 0)
	if spent := max(u.Output, u.Reasoning); spent > 0 && spent < a.named-a.named/4 {
		// cut well short of the limit it named: by the vendor's own, which
		// a larger one asked for doesn't move
		return msg, 0
	}
	if t.refused[a.who] || s.voidMores.has(a.key("none")) {
		return voidMoreRefused(p.Name, a.named), 0
	}
	if t.models[mk] != 0 || s.voidMores.has(a.key("paused", t.conv)) {
		return msg, 0
	}
	if more = a.room(u.prompt()); more > 0 {
		setIn(&t.models, mk, voidedOnce)
		setIn(&t.more, a.who, more)
		setIn(&t.voids, a.who, true)
		s.voidMores.set(a.key("more"), voidMoreKept)
	}
	return msg, more
}

// turnedAway takes the vendor's refusal of the larger limit a was asked
// at: nobody asks it for more than the limit named for a while. It is what
// the void it was asked again for fails with then, "" when a was asked for
// more from the start and hasn't voided.
func (a *voidAsk) turnedAway() (void string) {
	setIn(&a.t.refused, a.who, true)
	delete(a.t.more, a.who)
	a.t.s.voidMores.set(a.key("none"), voidMoreKept)
	if !a.t.voids[a.who] {
		return ""
	}
	return voidMoreRefused(a.p.Name, a.named)
}

// refuses tells whether a failure of a, asked at a larger limit than its
// request named, is a refusal of that limit: the field named, the balance
// or the minute's tokens it is held against, the window it doesn't fit
// beside the prompt. A window with room for more than was named is left to
// the ask within it (replyLeft in serve), once (within). After a void, any
// refusal of the request as malformed is one: the same request with the
// smaller limit was taken a moment ago.
func (a *voidAsk) refuses(status int, body []byte, within bool) bool {
	if a == nil || a.raised <= 0 || status < 400 || CutVoid(body) {
		return false
	}
	w := wordsOf(body)
	if left := replyLeft(w); left > 0 && badRequest(status) {
		return within || left < max(leastReplyLeft, moreWorthAsking(a.named))
	}
	return a.t.voids[a.who] && badRequest(status) || overflowed(status, body) || moreRefused.Match(w)
}

// voidMoreRefused is what a void fails with whose ask for more room the
// vendor turned away.
func voidMoreRefused(name string, named int) string {
	return fmt.Sprintf("%s: %s — %s (the request's limit was %d tokens, and the provider turned a larger one away: ask for less reasoning)", name, emptyReply, cutVoidWords, named)
}

// moreRefused are the words of a refusal over a request's reply limit:
// its field; OpenRouter's "requires more credits, or fewer max_tokens. You
// requested up to 65536 tokens, but can only afford 12000"; OpenAI's and
// Groq's minute, which counts it: "Request too large for model … Limit
// 8000, Requested 40000", where "Rate limit reached" passes in a while.
var moreRefused = lazyre.New(`(?i)max_tokens|max_output_tokens|max_completion_tokens|maxoutputtokens|can only afford|request too large for`)

// withMoreOutput is body, in proto's words, with the reply limit it names
// raised to n, under every name it gives it; false when it names none
// smaller. A thinking budget stays as the client set it: the room is for
// what comes after.
func withMoreOutput(proto provider.Protocol, body []byte, n int) ([]byte, bool) {
	fields := map[string]any{}
	raise := func(keys ...string) {
		for _, k := range keys {
			if v := topGet(body, k); v.Exists() && v.Int() > 0 && int(v.Int()) < n {
				fields[k] = n
			}
		}
	}
	switch proto {
	case provider.Chat:
		raise("max_tokens", "max_completion_tokens")
	case provider.Responses:
		raise("max_output_tokens")
	case provider.Anthropic:
		raise("max_tokens")
	case provider.Gemini:
		gc := topGet(body, "generationConfig")
		if v := gc.Get("maxOutputTokens"); !v.Exists() || v.Int() <= 0 || int(v.Int()) >= n {
			return body, false
		}
		m := map[string]any{}
		dec := json.NewDecoder(strings.NewReader(gc.Raw))
		dec.UseNumber()
		if dec.Decode(&m) != nil {
			return body, false
		}
		m["maxOutputTokens"] = n
		fields["generationConfig"] = m
	}
	if len(fields) == 0 {
		return body, false
	}
	return withFields(body, fields), true
}

func setIn[V any](m *map[string]V, k string, v V) {
	if *m == nil {
		*m = map[string]V{}
	}
	(*m)[k] = v
}

// letGoVoid lets a reply go that was cut void, for the request to ask it
// again with more room (voidMore): the try's writes after it fail. Held, or
// yet to write a word, none of it reaches the agent; passing, only a Chat
// client's stream can go on with the next try's, as a loop's does
// (letGoLoop), sep ending the line it was at. false when it can't, and the
// void is told as the failure it is.
func (h *holdWriter) letGoVoid(sep []byte, msg string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended || h.failure != 0 || h.ctx != nil && h.ctx.Err() != nil {
		return false
	}
	if h.passing {
		if h.asked || h.alive == nil || h.alive.proto != provider.Chat {
			return false
		}
		h.sent(sep)
		h.w.Write(sep)
		h.flush()
		h.alive.sent = true
	} else {
		h.held.Reset()
		h.echoFrom = nil
	}
	h.voided, h.failure, h.failMsg = true, http.StatusBadGateway, msg
	return true
}

// startOver times the reply from now on: what came of it was a void's, asked
// again in place, and the next is a try of its own.
func (h *holdWriter) startOver(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	was := h.first
	h.first = firstToken{start: now, onFirst: was.onFirst, off: was.off, translated: was.translated, read: was.read, pend: was.pend}
}

// failAs makes a held try's failure another: status and msg, in proto's
// words, in place of what its vendor said.
func (h *holdWriter) failAs(proto provider.Protocol, status int, msg string) {
	h.mu.Lock()
	h.held.Reset()
	h.echoFrom, h.arrivalError = nil, nil
	h.status, h.failure, h.failMsg = 0, 0, ""
	h.stream, h.whole, h.wholeUnsure = false, false, false
	h.noRetry, h.refused, h.modelState, h.sessionRequired, h.sharedPool = false, false, false, false, false
	h.xai = xaiSaid{}
	h.header = http.Header{}
	h.mu.Unlock()
	writeError(h, proto, status, msg)
}

// failWhole is failAs for a reply given up on before its end
// (errWholeTooLong). It says no when what came has gone to the client.
func (h *holdWriter) failWhole(proto provider.Protocol, msg string) bool {
	h.mu.Lock()
	passing := h.passing
	h.mu.Unlock()
	if passing {
		return false
	}
	h.failAs(proto, http.StatusBadGateway, msg)
	return true
}
