package gateway

// A translated reply whose stream the upstream cut off mid-way — the
// connection lost, an error out of nowhere — is asked of the same
// conversation again, with what the client already has of the reply sent
// back for the model to go on from: the client reads one reply that
// finished, not one cut short, and the turn doesn't fail the way it used
// to. Only where the upstream goes on from a reply's part sent back (an
// Anthropic Messages upstream natively, a Chat one in its vendor's own
// prefill mode — prefillHow): one that answers the message again from
// the start instead, as most Chat APIs do, would splice a reworded
// re-answer onto the part the client has, with no error to tell anything
// went wrong, so there the reply ends with the error, as it used to.
// Only a reply no tool call of has begun goes on: a call's arguments
// can't be prefilled, so one begun ends the reply as it used to. A
// refusal isn't asked again, and a model that turned the prefill away
// isn't asked to go on (prefill.go).

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/provider"
)

// streamRetries is how many times a cut reply is asked to go on before it
// ends with the error, as it used to at once.
const streamRetries = 2

// emptyRetries is how many times a reply that said nothing (#667) is asked
// again on the same account before it fails: once while its stream is
// held, which the request then asks again, or of another account — or the
// group of its next member — and as often as a cut reply once the client
// has the stream, when nobody asks again after it. A held try whose
// reasoning went through as it came (Gemini's on the last candidate,
// LuckymanJC on Discord) is past the request's asking again, so it is
// asked once more here in its place.
func emptyRetries(w http.ResponseWriter, ctx context.Context) int {
	h, ok := w.(*holdWriter)
	if ok && h.mayAskAgain() || inGroupTry(ctx) {
		return 1
	}
	if ok && h.thoughtOnly() {
		return streamRetries + 1
	}
	return streamRetries
}

// emptyAccounts is how many accounts of one model may answer a request
// with a reply that said nothing before the rest of its accounts aren't
// asked: the same conversation ends empty on whichever account it is sent
// to, and each ask took minutes on a long one (vhjjkkhg on X: 8 to 9 tries
// over 10+ minutes). The others of its group, and other providers, are.
const emptyAccounts = 2

// emptyMembers counts distinct providers in an uninterrupted run of
// empty replies to one request. Accounts of one provider share a slot.
type emptyMembers struct {
	limit int
	seen  map[string]bool
}

func emptyMembersFor(g provider.Group, ms []provider.Member, limit int) emptyMembers {
	if limit <= 0 || len(ms) < 2 {
		return emptyMembers{}
	}
	// Found groups already account for alternate spellings of a model.
	if !g.Auto && slices.ContainsFunc(ms, func(m provider.Member) bool { return m.Model != ms[0].Model }) {
		return emptyMembers{}
	}
	return emptyMembers{limit: limit}
}

// last must be known before the writer discards an empty reply. Cutting
// the candidate list afterwards could ask this provider twice (#11019).
func (e emptyMembers) last(id string) bool {
	return e.limit > 0 && !e.seen[id] && len(e.seen)+1 >= e.limit
}

func (e *emptyMembers) note(id string, empty bool) {
	if !empty {
		e.seen = nil
		return
	}
	if e.seen == nil {
		e.seen = make(map[string]bool)
	}
	e.seen[id] = true
}

// loopReasks is how many times a reply whose reasoning was stuck in a
// loop (loopGuard) before it said anything is asked again in place, rather
// than ended with the loop's error.
const loopReasks = 1

// cutReasks is how many times a try a plugin ended on its upstream's
// stream dying mid-call (plugins#38) is asked again where it stood, before
// the next member is (#2873): the parser reads the same, the cut doesn't
// come again.
const cutReasks = 1

// errStreamCut ends a reply's read once its error event is in hand,
// without waiting on a vendor that keeps the connection open after it.
var errStreamCut = errors.New("stream cut mid-reply")

// errEndedShort is a stream that ended, its connection closed cleanly,
// before it said its reply had — an Anthropic one with no stop_reason and
// no message_stop, a Responses one with no response.completed: the same
// two the passthrough tells apart. A Chat stream may end without [DONE]
// and be whole, so Chat is not one.
var errEndedShort = errors.New("the reply ended before it was complete")

// errDoneSaid ends a reply's read at the [DONE] a Chat upstream says its
// reply over with: the reply is whole by its protocol, its usage in the
// chunks before it, and a vendor that holds the connection after it — a
// relay slow to hang up (#5936) — kept the client waiting on the
// translated reply's end, said only when the reading gave up, until the
// client gave up first.
var errDoneSaid = errors.New("the stream said its reply over")

// endsAtProbeCap says whether a reply that stopped short of its end, its
// connection closed cleanly, is taken as one that ended at its length:
// the request capped it at a short probe's worth (cutVoidTokens) and the
// reply spent some of it, thinking or saying something. A vendor that
// ends a reply at max_tokens with no closing event looks the same as one
// that cut it, and a reply asked for 16 tokens that thought them all is
// what such an ending most likely is: Open Design's glm-5.3-flash always
// thinks, spent a model test's 16 tokens on it and ended after
// content_block_stop, with no message_delta or message_stop, so every
// plain test of it through a remote magpie was a 502 waited out through
// the patience (plugins#827). A larger reply that ends so is still a cut,
// and so is a Gemini or Code Assist one of any size: Gemini ends every
// reply with its finishReason, MAX_TOKENS included, so one without it was
// cut (vertexCut, asked for 256, TestGeminiUpstreamEndedShort).
func endsAtProbeCap(proto provider.Protocol, capped int, spent bool) bool {
	return (proto == provider.Anthropic || proto == provider.Responses) &&
		spent && capped > 0 && capped <= cutVoidTokens
}

// spends says whether an event spent some of a reply's tokens: text,
// a call, reasoning, a search or an image.
func spends(ev Event) bool {
	switch ev.Kind {
	case KThink, KSealed:
		return true
	}
	return saysSomething(ev)
}

// geminiEnds says whether a Gemini chunk ends the reply, as replyEnds
// does for events that name their type. Gemini's and Code Assist's chunks
// name none and there is no [DONE]: the last one is the one whose
// candidate carries a finishReason (Code Assist's wrap theirs in a
// response). usageMetadata is no end: Vertex AI sends it on every chunk
// ({"trafficType":"ON_DEMAND"} until the last, vertexThought), so a
// stream cut after any of them would read as whole. A chunk with no
// candidate at all — usage alone, or a prompt blocked — ends it too: such
// a reply said nothing, and is the empty reply's to answer (#667), not a
// cut one's.
func geminiEnds(data []byte) bool {
	if !bodyHas(data, `"finishReason"`) && bodyHas(data, `"candidates"`) {
		return false
	}
	type chunk struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	var ch struct {
		chunk
		Response *chunk `json:"response"`
	}
	if json.Unmarshal(data, &ch) != nil {
		return false
	}
	c := ch.chunk
	if ch.Response != nil {
		c = *ch.Response
	}
	if len(c.Candidates) == 0 {
		return true
	}
	for _, cand := range c.Candidates {
		if cand.FinishReason != "" {
			return true
		}
	}
	return false
}

// geminiKin is an upstream whose chunks the Gemini decoder reads: Gemini
// (a custom provider's Gemini URL, Vertex AI, Factory's generate route)
// and Code Assist.
func geminiKin(actual provider.Protocol) bool {
	return actual == provider.Gemini || actual == provider.CodeAssist
}

// commandCodeHost is Command Code's API, whose every whole reply carries
// a finish_reason: 665 requests in a reporter's day, 624 ended with one,
// and the 20 that didn't were turns its slow starts lost to a killed
// worker, each a 200 with no stop its client read as "Stream ended
// without finish_reason" (esp32gallery on #2471).
const commandCodeHost = "api.commandcode.ai"

// saysItsEnd tells whether every whole reply of p in proto, serving model,
// says it ended, so a stream that stops short of that is a reply cut
// short: Anthropic's message_stop, Responses' response.completed, a
// Gemini candidate's finishReason (#1643, #1644), and a finish_reason from
// Gemini's OpenAI-compatible API (geminiCompat). That one sends a whole
// function call in one chunk and its finish_reason in the next; an
// upstream that hung up between the two ended the reply with no end, and
// a strict client (Pi: "Stream ended without finish_reason") threw the
// call away, while a lenient one took the turn as over (Linka on
// Discord). When the last chunk counted the reply's usage, which that API
// sends only once its generation is done, only the finish_reason was lost
// and it is filled in (chatTail); without it the cut is said as one.
// Command Code's is the same kind, its killed workers leaving the turn
// with no closing chunk at all (esp32gallery on #2471). Other Chat APIs
// may end a whole reply with neither a finish_reason nor [DONE], so only
// a failed read is a cut there.
func saysItsEnd(p provider.Provider, proto provider.Protocol, model string) bool {
	switch {
	case proto == provider.Anthropic, proto == provider.Responses, geminiKin(proto):
		return true
	case proto == provider.Chat:
		return geminiCompat(p.VendorHost(), model) || p.VendorHost() == commandCodeHost
	}
	return false
}

// chatTail follows a Chat stream's chunks for a Gemini OpenAI-compatible
// reply that ended without its finish_reason (saysItsEnd): whether its
// last chunk counted the usage and whether it made calls. A reply asked
// whole is read through it too, for whether it said anything (said), and
// a stream for whether it carried anything at all (void).
type chatTail struct {
	usage, hasUsage, calls, text, thought bool
	// chunk and choice are where see decodes each chunk and each of its
	// choices: one of each for the stream, not one on the heap a chunk
	chunk  chatTailChunk
	choice chatTailChoice
}

// chatTailChunk is a Chat chunk as see reads it. Its choices are read one
// at a time into chatTail.choice: decoded as a slice, each chunk's
// choices took an array of their own, one allocation for every chunk of
// every Chat reply.
type chatTailChunk struct {
	Choices json.RawMessage `json:"choices"`
	Usage   *cUsage         `json:"usage"`
}

type chatTailChoice struct {
	Delta struct {
		Content          string            `json:"content"`
		Refusal          string            `json:"refusal"`
		ToolCalls        []json.RawMessage `json:"tool_calls"`
		FunctionCall     json.RawMessage   `json:"function_call"`
		ReasoningContent json.RawMessage   `json:"reasoning_content"`
		Reasoning        json.RawMessage   `json:"reasoning"`
		ReasoningText    json.RawMessage   `json:"reasoning_text"`
		ReasoningDetails []json.RawMessage `json:"reasoning_details"`
	} `json:"delta"`
	Message struct {
		Content          string            `json:"content"`
		Refusal          string            `json:"refusal"`
		ToolCalls        []json.RawMessage `json:"tool_calls"`
		FunctionCall     json.RawMessage   `json:"function_call"`
		ReasoningContent json.RawMessage   `json:"reasoning_content"`
		Reasoning        json.RawMessage   `json:"reasoning"`
		ReasoningText    json.RawMessage   `json:"reasoning_text"`
		ReasoningDetails []json.RawMessage `json:"reasoning_details"`
	} `json:"message"`
}

func (t *chatTail) see(data []byte) {
	v, c := &t.chunk, &t.choice
	*v = chatTailChunk{}
	// every chunk of every Chat reply is read here, and only whether each
	// value is there is kept: its text is not copied (decodeJSONFacts)
	// and nothing of it is kept past the chunk: its values are views of
	// the stream's buffer
	defer func() { *v, *c = chatTailChunk{}, chatTailChoice{} }()
	if decodeJSONFacts(data, v) != nil {
		return // [DONE], or nothing to read
	}
	// a chunk whose choices aren't a list, or one of whose choices isn't
	// one, tells nothing, as when the chunk was decoded whole
	calls, text, thought := t.calls, t.text, t.thought
	if ch := v.Choices; len(ch) > 0 && string(ch) != "null" {
		if ch[0] != '[' {
			return
		}
		ok := true
		eachElement(ch, func(el []byte) bool {
			*c = chatTailChoice{}
			if decodePart(el, c, shareText) != nil {
				ok = false
				return false
			}
			d, m := &c.Delta, &c.Message
			calls = calls || len(d.ToolCalls) > 0 || rawSays(d.FunctionCall) || len(m.ToolCalls) > 0 || rawSays(m.FunctionCall)
			text = text || d.Content != "" || d.Refusal != "" || m.Content != "" || m.Refusal != ""
			thought = thought ||
				rawSays(d.ReasoningContent) || rawSays(d.Reasoning) || rawSays(d.ReasoningText) || len(d.ReasoningDetails) > 0 ||
				rawSays(m.ReasoningContent) || rawSays(m.Reasoning) || rawSays(m.ReasoningText) || len(m.ReasoningDetails) > 0
			return true
		})
		if !ok {
			return
		}
	}
	t.usage = v.Usage != nil && (v.Usage.PromptTokens > 0 || v.Usage.CompletionTokens > 0)
	t.hasUsage = t.hasUsage || t.usage
	t.calls, t.text, t.thought = calls, text, thought
}

// rawSays tells whether a JSON value carries something: not left out,
// null or an empty string.
func rawSays(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	return s != "" && s != "null" && s != `""`
}

// void tells whether a stream carried nothing at all: no text, no call,
// no reasoning. One that also never gave a finish_reason is no reply,
// only its usage frame and [DONE] (Copilot's gemini-4-hydrogen,
// @yuushabu_buyinn on X: dsh said "Stream ended without finish_reason"),
// and fails as an empty reply (emptyReply), relayed as translated.
func (t chatTail) void() bool {
	return !t.text && !t.calls && !t.thought
}

// said tells whether the reply said anything an agent shows or acts on:
// text or a call. Thinking is not said (#2972): a reply that spent its
// whole budget on it said nothing.
func (t chatTail) said() bool {
	return t.text || t.calls
}

// finish is the finish_reason a reply that ended without one is given:
// Gemini's OpenAI-compatible API counts the usage only on the
// generation's last chunks, so a last chunk with it says the generation
// was done and only the chunk with its finish_reason was lost (Linka on
// Discord). Without it, "": the reply was cut.
func (t chatTail) finish() string {
	switch {
	case !t.usage:
		return ""
	case t.calls:
		return "tool_calls"
	}
	return "stop"
}

// finishChunk is the Chat chunk that ends a reply with finish_reason fin.
func finishChunk(fin string) []byte {
	return []byte(`{"choices":[{"delta":{},"finish_reason":"` + fin + `","index":0}],"object":"chat.completion.chunk"}`)
}

// groupTryKey marks a try of a routing group's member. A member whose
// stream breaks with an error mid-reply is failed as it used to be — the
// group answers the agent's retry with another of its members (#733) —
// while one whose connection only cut, saying nothing, is still asked to
// go on.
type groupTryKey struct{}

func groupTry(ctx context.Context) context.Context {
	return context.WithValue(ctx, groupTryKey{}, true)
}

func inGroupTry(ctx context.Context) bool {
	v, _ := ctx.Value(groupTryKey{}).(bool)
	return v
}

// fallbackKey marks a try with another candidate after it: a model's next
// account, provider or group member.
type fallbackKey struct{}

func withFallback(ctx context.Context) context.Context {
	return context.WithValue(ctx, fallbackKey{}, true)
}

func hasFallback(ctx context.Context) bool {
	v, _ := ctx.Value(fallbackKey{}).(bool)
	return v
}

// prefillHow is how the upstream a reply is translated to goes on from
// the part of it the client has, sent back as the conversation's last
// assistant message: an Anthropic Messages upstream natively, a Chat one
// only in its vendor's own mode for it (chatPrefill). "" where the
// upstream answers the message again from the start instead — most Chat
// APIs — and a cut reply ends with the error there, as it used to: the
// client can't tell a reworded re-answer from the reply's own rest.
func prefillHow(p provider.Provider, to provider.Protocol, model string) string {
	switch to {
	case provider.Anthropic:
		return "anthropic"
	case provider.Chat:
		return chatPrefill(p.VendorHost(), model)
	}
	return ""
}

// chatPrefill is the prefill mode of a Chat upstream at host serving
// model: DeepSeek's prefix (its own API, where the mode is served under
// /beta, with "prefix": true on the message) or Kimi's partial
// ("partial": true). Partial is a field of the message itself and prefix
// a path the relay forwards, so a relay on this machine or the LAN
// serving one of their models is taken to front the vendor, as
// geminiCompat takes one to front Gemini. "" elsewhere.
func chatPrefill(host, model string) string {
	h := strings.ToLower(host)
	switch {
	case h == "api.deepseek.com" || strings.HasSuffix(h, ".deepseek.com"):
		return "prefix"
	case strings.Contains(h, "moonshot") || strings.Contains(h, "kimi"):
		return "partial"
	}
	if s, _, err := net.SplitHostPort(h); err == nil {
		h = s
	}
	h = strings.Trim(h, "[]")
	if h != "localhost" && !strings.HasSuffix(h, ".local") {
		if ip := net.ParseIP(h); ip == nil || !ip.IsLoopback() && !ip.IsPrivate() {
			return ""
		}
	}
	switch m := strings.ToLower(model); {
	case strings.Contains(m, "deepseek"):
		return "prefix"
	case strings.Contains(m, "kimi"):
		return "partial"
	}
	return ""
}

// continuation is what of a translated reply the client already has, so a
// cut reply's next try asks the model to go on from there and only what
// is new goes to the client.
type continuation struct {
	think, text textRope // thinking and text the client has
	tools       bool     // a tool call was begun: the reply can't go on
	mode        string   // how the upstream goes on from a prefill (prefillHow), "" where it can't
	resume      bool     // this try is a continuation
	echo        string   // the text it was prefilled with: a full echo of it is dropped
	seen        string   // what of a possible echo has come
}

// possible says whether the reply can go on: the upstream goes on from a
// prefill at all, the client has something of it, and no tool call of it
// was begun.
func (c *continuation) possible() bool {
	return c.mode != "" && !c.tools && (c.think.Len() > 0 || c.text.Len() > 0)
}

// again says whether the cut reply goes on with another try, and readies
// it: not the vendor's refusal (code), nor the request itself turned away
// (a 400 the same ask gets again, a 404 — the mode's endpoint isn't
// there), the tries not up, the client still there.
func (c *continuation) again(status int, code string, again int, ctx context.Context) bool {
	if code != "" || status == http.StatusBadRequest || status == http.StatusUnprocessableEntity ||
		status == http.StatusNotFound || again >= streamRetries || ctx.Err() != nil || !c.possible() {
		return false
	}
	c.resume, c.echo, c.seen = true, c.prefillText(), ""
	return true
}

// prefillText is the reply's text as the prefill carries it: trailing
// whitespace trimmed, which an Anthropic upstream turns the whole request
// away for (400 "final assistant content cannot end with trailing
// whitespace") — the client has it already, so the reply loses nothing,
// and the model goes on from its last word.
func (c *continuation) prefillText() string {
	return strings.TrimRightFunc(c.text.String(), unicode.IsSpace)
}

// request is orig with what the client has of the reply sent back as the
// last message, for the model to go on from.
func (c *continuation) request(orig *Request) *Request {
	r := *orig
	var parts []Part
	if s := c.think.String(); s != "" {
		parts = append(parts, Part{Kind: Thinking, Text: s})
	}
	if s := c.prefillText(); s != "" {
		parts = append(parts, Part{Kind: Text, Text: s})
	}
	r.Messages = append(slices.Clone(orig.Messages), Message{Role: "assistant", Parts: parts})
	r.Resume = true
	return &r
}

// emit hands an event of the reply to the client, less what a
// continuation says again: its framing is the encoder's already, its
// thinking isn't shown a second time, and a full echo of the text it was
// prefilled with is dropped. What goes to the client is journaled, for a
// next try to go on from.
func (c *continuation) emit(enc streamEncoder, ev Event) {
	if c.resume {
		switch ev.Kind {
		case KThink, KSig, KThinkStart, KSealed:
			return
		case KText:
			if ev.Text = c.unecho(ev.Text); ev.Text == "" {
				return
			}
		}
	}
	c.add(ev)
	enc.event(ev)
}

// add journals an event the client has.
func (c *continuation) add(ev Event) {
	switch ev.Kind {
	case KThink:
		c.think.WriteString(ev.Text)
	case KText:
		c.text.WriteString(ev.Text)
	case KToolStart, KToolArgs:
		c.tools = true
	}
}

// unecho drops a continuation's full echo of the text it was prefilled
// with, holding what could still be one until it reads either way. What
// the model says instead of echoing goes whole.
func (c *continuation) unecho(s string) string {
	if c.echo == "" {
		return s
	}
	// what has come so far is how the echo begins, so only s is compared
	if n := len(c.seen) + len(s); n < len(c.echo) && c.echo[len(c.seen):n] == s {
		c.seen = c.echo[:n]
		return "" // could still be the echo
	}
	c.seen += s
	if strings.HasPrefix(c.seen, c.echo) {
		s = c.seen[len(c.echo):]
	} else {
		s = c.seen
	}
	c.seen, c.echo = "", ""
	return s
}

// streamTranslated relays a translated reply's events to the client as
// they come. A reply the upstream's stream cut off mid-way is asked of
// the same conversation again, going on from what the client has, up to
// streamRetries times; one that can't go on ends with the error in the
// client's own protocol, as it used to. size is how many bytes request was
// read from.
func (s *Server) streamTranslated(w http.ResponseWriter, r *http.Request, p provider.Provider, from, to provider.Protocol, request *Request, size int, model string, zen *zenReply, u *Usage) (int, string) {
	sw := newSSEWriter(w)
	sw.member = memberWriterOf(r)
	request.toldTo(r, p)
	enc, letTurns := encoderLetting(from, sw, request, u)
	began, let := monoNow(), false
	free := request.Free
	cont := &continuation{mode: prefillHow(p, to, model)}
	if !s.fits(p.ID, prefillRefused(model), to) {
		// the model turned a prefill away before (prefill.go, #1447)
		cont.mode = ""
	}
	var failed, failedCode string
	var failedStatus int
	// failedVendor: the vendor's own code for the error held (VendorCode)
	var failedVendor string
	// failedType: what the vendor called it (ErrType), for the usage row
	var failedType string
	// failedWait, failedResets: the wait the error held named (Wait,
	// Resets), for the client's error to say too
	var failedWait time.Duration
	var failedResets time.Time
	// errNamed: the status the last try's error event named for itself,
	// 0 when it named none or the try failed otherwise
	var errNamed int
	var cut, errSent bool
	var empty bool // a reply in this protocol that says nothing fails (#667)
	// counts: a reply in this protocol counts its tokens, and one that
	// said nothing and counted none fails too (repliesCounted, #2086)
	var counts bool
	// voids: a reply in this protocol cut at its length that says nothing
	// fails at once, asked again nowhere (cutVoid, #2972); one that said
	// nothing and never gave a finish_reason fails as an empty reply
	// (Copilot's gemini-4-carbon, now and then, answered 200 with only a
	// usage frame, which went to Codex as a response.completed with
	// nothing in it: codealc on X)
	var voids bool
	// named: the reply limit the client named, which a void's error
	// names (a limit asked for in its place, voidRoom, isn't the agent's)
	named := request.MaxTokens
	// voided: what the reply's void failed with, once it is asked again
	// for more than it named (Server.voided)
	voided := ""
	empties := 0      // the times such a reply was asked again here
	var has replyKept // what is kept of the reply, over all its tries
	said, stop := false, ""
	var kept []Event       // the reply's end and counts, while nothing is said in it (keepEnd)
	var before, this Usage // what the tries before this one billed, and this try
	tried := false         // a try began: the next one's prompt is the reply's (restart)
	// spoke: the reply has said something, a text or a call; relooped: this
	// try's reasoning was found stuck in a loop before it had, and it is
	// let go to ask again (loopReasks)
	var spoke, relooped bool
	// spent: this try spent some of the reply's tokens (endsAtProbeCap)
	var spent bool
	var summaryUpstream bool
	reasks := 0
	if h, ok := w.(*holdWriter); ok {
		h.onLoop(func(t loopTrip) bool {
			// only reasoning nobody acts on: a text or a call the agent
			// has would be said twice, and a continuation's prefill would
			// be asked to go on with the loop
			if !t.reasoning || spoke || cont.resume || reasks >= loopReasks || r.Context().Err() != nil || p.PassesErrors() {
				return false
			}
			reasks++
			relooped = true
			return true
		})
		defer h.onLoop(nil)
	}
	emit := func(ev Event) {
		if relooped {
			return // the rest of a try let go for its loop
		}
		spoke = spoke || saysSomething(ev)
		spent = spent || spends(ev)
		switch ev.Kind {
		case KThink, KSealed:
			if h, ok := w.(*holdWriter); ok {
				h.mu.Lock()
				// the client's thinking block or reasoning item is the
				// translator's, opened at the upstream's first reasoning
				// event, not as the model began to think: whether the
				// stream showed the reasoning being written is told by
				// what the upstream sent (unseenReasoning)
				h.first.translated = true
				h.first.sealed = h.first.sealed || ev.Kind == KSealed && !h.first.upThought
				h.first.upThought = true
				if ev.Kind == KSealed || summaryUpstream {
					h.first.hidden = true
					h.first.summarized = h.first.summarized || ev.Kind == KThink
				}
				h.mu.Unlock()
			}
		case KError:
			var final bool
			ev.Text, final = noteStreamRefusal(w, p, cmp.Or(ev.Code, ev.VendorCode), ev.Text)
			if ev.Code == "" && !final && cont.possible() && !inGroupTry(r.Context()) {
				// held while the reply may yet go on; sent when it can't
				failed, failedCode, failedStatus, cut = ev.Text, ev.Code, ev.Status, true
				errNamed, failedVendor, failedType = ev.Status, ev.VendorCode, ev.ErrType
				failedWait, failedResets = ev.Wait, ev.Resets
				return
			}
			failed, failedCode, failedStatus, failedType = ev.Text, ev.Code, ev.Status, ev.ErrType
			if ev.Code == "" {
				// a refusal's status is magpie's, told by its code
				errNamed = ev.Status
			}
			errSent = true
		case KStart:
			// the tries are each billed: the earlier ones' prompts as the
			// reply's Deferred, their output with this one's (after); the
			// client is told this try's prompt (a cut try's counts are
			// only what it said before the cut)
			this = ev.Usage
			ev.Usage = ev.Usage.after(before, false)
			ev.Usage.restart = tried
			tried = true
			u.add(ev.Usage)
			u.add(Usage{Served: ev.Model}) // the model the vendor says answered
		case KUsage:
			this.add(ev.Usage)
			ev.Usage = ev.Usage.carryUpdate(this, before)
			u.add(ev.Usage)
		case KStop:
			stop = ev.Stop
		}
		if (empty || counts || voids) && !said {
			switch {
			case saysSomething(ev):
				said = true
				// the counts kept came before this: sent after it, those of
				// a reply's thinking stood for the whole reply's
				kept = slices.DeleteFunc(kept, func(ev Event) bool {
					if ev.Kind == KUsage {
						enc.event(ev)
					}
					return ev.Kind == KUsage
				})
			case ev.Kind == KStop, ev.Kind == KUsage:
				kept = keepEnd(kept, ev)
				return
			}
		}
		cont.emit(enc, ev)
		if spoke && !let && zen == nil && (cont.mode == "" || cont.tools) {
			// a reply that has spoken is the agent's: nothing asks with
			// its conversation again, which would be held parsed for as
			// long as the reply streams, beside the body it was read from
			let = true
			letTurns()
			request.Messages = nil // a copy, when asked for more room
			s.longLet(size, began)
		}
	}
	see := zenSee(zen, emit)
	alive := func() {
		// the provider's keepalives aren't events to translate: while it
		// is heard from, the client hears from magpie (#436)
		if failed == "" && sw.quiet() >= keepaliveGap {
			enc.keepalive()
		}
	}
	var serr error
	for again := 0; ; again++ {
		// what cut the reply, which it ends with if the model turns the
		// continuation's prefill away
		cutBy, cutCode, cutErr := failed, failedCode, serr
		failed, failedCode, failedStatus, cut, serr = "", "", 0, false, nil
		errNamed, failedVendor, failedType, spent = 0, "", "", false
		failedWait, failedResets = 0, time.Time{}
		var held func() // what a textCallSee of this try holds back
		var tail chatTail
		req := request
		if cont.resume {
			req = cont.request(request)
		}
		res, actual, err := s.forwardTranslated(r.Context(), p, to, req, model, r.Header)
		if voided != "" && !cont.resume && r.Context().Err() == nil {
			if said, ok := voidAskOf(r.Context()).failedAgain(res, err); ok {
				// the ask with more room failed before a word of it: the
				// reply ends as the void it was, in the stream it began
				failed = cmp.Or(said, voided)
				break
			}
		}
		if err != nil {
			if !cont.resume {
				return writeForwardError(w, from, p, err)
			}
			serr = err
		}
		if err == nil {
			request.Free = free
			if actual == provider.Gemini || actual == provider.CodeAssist {
				request.Free = nil
			}
			u.RequestID = requestID(res.Header)
			summaryUpstream = actual == provider.Responses || actual == provider.Gemini || actual == provider.CodeAssist
			empty, counts = emptyFails(actual), repliesCounted(actual)
			voids = cutVoidAt(actual)
		}
		if err == nil && res.StatusCode >= 400 && !cont.resume && p.PassesErrors() {
			// the user leaves its errors to the client (errors=pass)
			defer res.Body.Close()
			return passError(w, p, from, actual, res, u)
		}
		if err == nil && res.StatusCode >= 400 {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
			res.Body.Close()
			failed, failedStatus = explained(p, model, res, b), res.StatusCode
			if cont.resume && refusesPrefill(res.StatusCode, b) {
				// a model that takes no prefill (forwardTranslated
				// remembers it): the reply ends with what cut it, as a
				// reply that can't go on does, not with the refusal of
				// an ask the client never made (#1447)
				failed, failedCode, serr = cutBy, cutCode, cutErr
			}
			if wrongEndpoint(res.StatusCode, b) {
				failed += wrongAPINote(p, model, res, b)
			}
			turnedAway := res.StatusCode == http.StatusTooManyRequests && antigravityTurnedAway(p, request.System, string(b))
			if turnedAway {
				failed += " — " + antigravityHint(request.System)
			}
			if !cont.resume {
				if turnedAway {
					markAntigravityTurnsAway(w, request.System)
				}
				if p.VendorPreset() == "openrouter" && openRouterSharedPool(b) {
					markOpenRouterSharedPool(w)
				}
				keepRetry(w.Header(), res.Header, b)
				u.ErrType = provider.ErrorType(b)
				if turnedAway {
					u.ErrType = turnedAwayErrType
				}
				return writeVendorErrorFrom(w, from, actual, p, res, failed, b), failed
			}
		}
		if err == nil && res.StatusCode < 400 {
			rd, sse := eventStream(res)
			if !sse {
				// the provider ignored stream:true; read the whole reply as
				// one event stream would be wrong, so give up cleanly
				b, _ := io.ReadAll(io.LimitReader(rd, 1<<20))
				res.Body.Close()
				failed = p.Name + " " + didNotStream + ": " + provider.APIError(b, "unexpected reply")
				if voided != "" && !cont.resume {
					failed = voided
					break
				}
				if !cont.resume {
					return writeError(w, from, 502, failed), failed
				}
			} else {
				dec := has.of(carryReasoning(decoderFor(p, actual, request.Tools), from, actual, sealerIn(r.Context(), p)))
				attemptSee := see
				if names := textCallNames(request.Tools); names != nil {
					t := &textCallSee{names: names, aliases: zen.textCallAliases(names), see: see}
					attemptSee, held = t.event, t.release
				}
				ended := false        // the upstream said its reply ended
				var found searchTally // the searches it ran by itself
				// the client is kept alive while the upstream says
				// nothing at all, its first event yet to come too: the
				// upstream's 200 is in, and a holdWriter holds what is
				// written for another candidate to answer still
				var wmu sync.Mutex
				heard, stopKeep := keepThroughSilence(keepaliveEvery, &wmu, func() {
					if failed == "" && !cut && !relooped && sw.quiet() >= keepaliveEvery/2 {
						enc.keepalive()
						sw.settle() // the reader is waiting already
					}
				})
				apart := sw.settled(rd, &wmu)
				serr = readSSEAlive(rd, func(_, data string) error {
					wmu.Lock()
					defer wmu.Unlock()
					heard()
					b := eventBytes(data)
					if actual == provider.Chat {
						tail.see(b) // nothing of another API's is asked of it
					}
					found.see(actual, b)
					st := upstreamStop(b)
					u.add(Usage{Upstream: upstreamOf(b), Stop: st, Tier: upstreamTier(b), searches: found.count()})
					t := typeIn(actual, data)
					ended = ended || typeEnds(actual, t, data, st)
					if err := dec(data, attemptSee); err != nil {
						return err
					}
					if cut || relooped {
						return errStreamCut
					}
					if saidOver(actual, t, data) {
						// the upstream's own end: what the reply has is
						// whole, hold or not (#5936)
						return errDoneSaid
					}
					return nil
				}, func() {
					wmu.Lock()
					defer wmu.Unlock()
					heard()
					alive()
				})
				stopKeep()
				apart()
				res.Body.Close()
				if errors.Is(serr, errStreamCut) || errors.Is(serr, errDoneSaid) {
					// a cut's error event is in hand; a [DONE] said
					// the reply over: neither is the read's to fail on
					serr = nil
				}
				// a Chat reply that carried nothing at all but counted
				// its usage is an empty one (chatTail.void), told below,
				// not a cut nor one whose finish_reason alone was lost
				if serr == nil && failed == "" && !ended && !relooped &&
					!(actual == provider.Chat && tail.void() && tail.usage) &&
					saysItsEnd(p, actual, model) && r.Context().Err() == nil {
					// an Anthropic stream that just stopped — no
					// stop_reason, no message_stop — or a Responses one
					// with no response.completed is a reply cut short,
					// not a finished one: a relay's (蓝猫 on Discord)
					// read as whole ended the agent's turn a few words
					// in, with nothing to say why, and a Responses reply
					// whole would say completed it never said. A Gemini
					// one is told by its finishReason (geminiEnds, #1643)
					serr = errEndedShort
					if fin := tail.finish(); actual == provider.Chat && fin != "" {
						// Gemini's OpenAI-compatible API lost only the
						// finish_reason after its generation was done
						u.add(Usage{Stop: fin})
						serr = dec(string(finishChunk(fin)), attemptSee)
					} else if endsAtProbeCap(actual, req.MaxTokens, spent) {
						// a short probe's reply that stopped at its own
						// small limit with no end said (plugins#827):
						// ended at its length, as the vendor should have
						// said
						u.add(Usage{Stop: "length"})
						serr = nil
						attemptSee(Event{Kind: KStop, Stop: "length"})
					}
				}
			}
		}
		if relooped {
			// the model's reasoning ran into a loop before it said a word
			// (#1359), which DeepSeek v4 flash on WorkBuddy did now and
			// then in a long turn; asked again, it mostly doesn't. The
			// agent keeps the reasoning it has and the next try's follows
			// it, as an empty reply's does (#667); a loop on that try too
			// ends the reply with the loop's error.
			relooped = false
			before, this = before.plus(this, false), Usage{}
			kept, stop = nil, ""
			enc.keepalive()
			select {
			case <-time.After(retryPause):
			case <-r.Context().Done():
			}
			continue
		}
		if serr == nil && failed == "" {
			if held != nil {
				held()
			}
			if zen != nil && zen.retry && r.Context().Err() == nil {
				zen.answer(r.Context(), req, s.askTranslated(p, actual, model, r.Header, http.Header{}), func(ev Event) {
					if ev.Kind == KAlive {
						alive()
					} else {
						emit(ev)
					}
				})
				if failed != "" {
					break
				}
			}
			if (empty || counts && uncounted(this) || voids && stop == "" || chatThoughtEmpty(actual, tail.thought, tail.hasUsage, stop)) && !said && answersNothing(stop) {
				if empties < emptyRetries(w, r.Context()) && r.Context().Err() == nil && !p.PassesErrors() {
					// asked again here first, for the agent to have the
					// answer rather than the error: Gemini on a long
					// conversation now and then ends with only its
					// reasoning several times running, and an agent told
					// the error stops its run (#667, Pi). What reasoning
					// the client has stays, the next try's follows it.
					empties++
					before, this = before.plus(this, false), Usage{}
					kept, stop = nil, ""
					enc.keepalive()
					select {
					case <-time.After(retryPause << (empties - 1)):
					case <-r.Context().Done():
					}
					continue
				}
				// as an error it is asked again, or of another account,
				// and an agent told it tries again rather than end its
				// turn (#667); a reply that said nothing has nothing to
				// go on from, so it isn't continued
				failed = emptyReplyFailed(p.Name, this)
				break
			}
			if voids && replyCheck(r.Context()) == nil && cutVoid(stop, !said, this.Output, request.MaxTokens) {
				// a void cut at its length fails at once, never asked again
				// at the same limit: its budget is spent, and a second ask
				// at the same max_tokens would mostly spend it twice over
				// before the error (#2972, its review)
				fails := cutVoidFailed(p.Name, 0, 0)
				if named > 0 {
					// asked again here, once, for more than the request
					// named (voided), the reasoning the client has staying
					// and the next try's following it
					msg, more := s.voided(r.Context(), p, model, request.MaxTokens, this)
					if more > 0 && r.Context().Err() == nil {
						roomed := *request
						roomed.MaxTokens, request = more, &roomed
						voided = msg
						before, this = before.plus(this, false), Usage{}
						kept, stop = nil, ""
						voidAskOf(r.Context()).askedAgain(more, msg)
						enc.keepalive()
						continue
					}
					if fails = msg; smallVoid(this.Output, request.MaxTokens) {
						fails = "" // goes as it came
					}
				} else if request.MaxTokens <= 0 && s.noteVoid(p, model, this.Output) && r.Context().Err() == nil {
					// the request named no limit, and the API's own
					// default cut it: asked again here, once, for the
					// room the model has (voidRoom), the reasoning the
					// client has staying and the next try's following it
					if n := roomedOutput(s.voidRoomOf(p.ID, model), contextOf(p, model), estimate(request)); n > 0 {
						roomed := *request
						roomed.MaxTokens, request = n, &roomed
						before, this = before.plus(this, false), Usage{}
						kept, stop = nil, ""
						enc.keepalive()
						continue
					}
				}
				if fails != "" {
					failed = fails
					break
				}
			}
			for _, ev := range kept {
				enc.event(ev)
			}
			if zen != nil {
				zen.end(enc.event)
			}
			if u.searches > 0 {
				enc.event(Event{Kind: KUsage, Usage: Usage{searches: u.searches}})
			}
			enc.finish()
			return 200, ""
		}
		// an error the client already has ends the reply: nothing of it
		// goes on after it (a group member's mid-reply error fails the
		// try at once, for the group's next member, #733)
		if errSent || p.PassesErrors() || pastHolding(serr) || !cont.again(failedStatus, failedCode, again, r.Context()) {
			if errSent || cut {
				noteRemoteStreamError(w, p, res.Header, failedCode+" "+failed)
			}
			if held != nil {
				// what was held goes as the text it is, as it used to;
				// a reply that goes on reads it again instead
				held()
			}
			break
		}
		before, this = before.plus(this, false), Usage{}
		enc.keepalive() // the client waits while the same conversation is asked again
		select {
		case <-time.After(retryPause << again):
		case <-r.Context().Done():
		}
	}
	if serr != nil && failed == "" {
		// the upstream died mid-reply: say so in the client's own
		// protocol instead of finishing as if all went well
		failed = cutMidReply(p.Name, serr)
		if errors.Is(serr, errEndedShort) {
			failed = p.Name + ": " + errEndedShort.Error()
		}
	}
	if failed != "" && failedType != "" {
		u.ErrType = failedType
	}
	if failed != "" && markAntigravityRefused(w, p, request.System, failed) {
		// the same refusal as the 429's, said inside the reply
		if hint := antigravityHint(request.System); !strings.HasSuffix(failed, hint) {
			failed += " — " + hint
		}
		u.ErrType = turnedAwayErrType
	} else if errNamed >= 400 && errNamed < 600 && (serr == nil || errSent) {
		// the upstream's error event named its own status (Google's 400
		// INVALID_ARGUMENT in a 200 stream): the failure is booked and
		// rested as it, a request's fault as one, as a relayed stream's
		// is (namedStatusHeader, #4855). Antigravity's turning a prompt
		// away is its own, above. An error the agent was sent is the
		// try's last word: the holdWriter that read it stops the
		// upstream, and the read's "context canceled" after it is not
		// how the try failed (plugins#1563: agy-cli's 403 for an account
		// Google suspended was booked as a 502, so the account was asked
		// again and again)
		noteSaidStatus(w, errNamed)
	}
	if !errSent {
		enc.event(Event{Kind: KError, Text: failed, Code: failedCode, Status: errNamed, VendorCode: failedVendor, Wait: failedWait, Resets: failedResets})
	}
	if sw.answered != 0 {
		// a Gemini client answered the error's status, nothing of the
		// stream begun (geminiEncoder): booked by the error object it
		// was told, as the same error said in the stream was (the
		// holdWriter's frame, call.Error), so an insufficient_quota
		// still fails as out of credit, not as a rate limit by its
		// message alone
		return sw.answered, nameOnce(p, cmp.Or(sw.answeredSaid, failed))
	}
	return 200, failed
}

// keepEnd is kept with ev, a KStop or a KUsage of a reply that has said
// nothing yet. Each kind is kept once, a later one put onto the one there as
// a collector puts it: a vendor that says its counts with every event of a
// long think, or without end, takes no more room for it.
func keepEnd(kept []Event, ev Event) []Event {
	for i, was := range kept {
		if was.Kind != ev.Kind {
			continue
		}
		use := was.Usage
		use.add(ev.Usage)
		use.restart = was.Usage.restart || ev.Usage.restart
		ev.Usage = use
		ev.Model = cmp.Or(ev.Model, was.Model)
		ev.RequestID = cmp.Or(ev.RequestID, was.RequestID)
		if len(ev.SafeguardResults) == 0 {
			ev.SafeguardResults = was.SafeguardResults
		}
		if len(ev.StopDetails) == 0 {
			ev.StopDetails = was.StopDetails
		}
		kept[i] = ev
		return kept
	}
	return append(kept, ev)
}

// saidOver reports whether an upstream event, of type t (typeIn), is its
// protocol's own last word on a reply that went well: Chat's [DONE],
// Anthropic's message_stop, Responses' completed, incomplete or failed. A
// relay that holds the connection after it must not hold the translated
// reply's end (#5936).
func saidOver(proto provider.Protocol, t, data string) bool {
	switch proto {
	case provider.Chat:
		return strings.TrimSpace(data) == "[DONE]"
	case provider.Anthropic:
		return t == "message_stop"
	case provider.Responses:
		switch t {
		case "response.completed", "response.incomplete", "response.failed":
			return true
		}
	}
	return false
}
