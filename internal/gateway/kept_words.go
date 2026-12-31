package gateway

// A vendor's words for refusing a request can quote the request: "input
// contains …", an unknown tool named, a schema printed back. With Show
// request content off (HidesRequestText) magpie told the Routing and
// Gateway pages it keeps none of what requests said, and yet those words
// went to the disk with the call: the usage ledger, the route history, the
// rests and notices kept for the next start, app.log (#12086). They are
// left out there now. What says how a call went without quoting it stays:
// the status, magpie's own kind of failure (Try.Fail, Rest.Why), the
// vendor's error type when it has the shape of a name, the times and the
// usage.
//
// No text is judged by what it looks like: a vendor's words are any, and
// can hold the request in another encoding or cut short. So one of
// magpie's own fixed sentences (ownWords) stays, and anything else is
// notKept. It is never empty: a call that failed inside a 200 is told
// from one that went well by its Error alone (usage.Record.Failed).
//
// The memory keeps the words, so the Routing page's calls since magpie
// started still say what the vendor said, and the agent's reply is as it
// was. The request archive and the user's own OTLP export are switches of
// their own.

import (
	"slices"
	"strconv"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// notKept stands on the disk for an error's words while Show request
// content is off.
const notKept = "the error's own words aren't kept: Show request content is off"

// ownWords are magpie's own fixed sentences for a call's error: none holds
// a word of the request, the reply or the vendor. One missing here is only
// left out like a vendor's.
var ownWords = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, s := range []string{
		"", notKept, usage.AgentCanceled, panicEnded, heldOnlyRefused, finishFailed, emptyReply, emptyEnded,
		errNoAnswer.Error(), errMCPTooLong.Error(),
		// a request turned away before anybody was asked
		"model on several providers", "model disabled", "model unticked", "unknown model",
		"provider switched off", "group switched off", "a decision group", "a decision model",
		"a group with no chat model", "model not allowed for the gateway key", "sealed subagent task",
		"image not described", "model does not support image input", "model does not support video input",
		"every way goes back to a magpie it came through", "native compaction sealed elsewhere",
		"native compaction not carried", "unary compaction not served", "strict conversation's account gone",
		"every account outside the key's accounts", "every account outside the agent's accounts",
		"every account outside the group's accounts", "every account barred",
		"every account passed over by a middleware", "no member ready",
		// answered by magpie itself
		"Codex titles are off in Codex's settings on magpie's Agents page: answered with no title, sent nowhere",
		"Codex descriptions are off in Codex's settings on magpie's Agents page: answered with no description, sent nowhere",
		"Codex composer predictions are off in Codex's settings on magpie's Agents page: answered with no prediction, sent nowhere",
		// a search, a classifier, speech
		"found nothing", "the answer was empty", "the message has no words to classify",
		"nothing to ask the classifier with: this is a classifier's own call, or Claude Desktop's connection check",
		"the group has no classifier", "classifier did not finish",
		"Text to speech is off", "Speech to text is off", "No model draws images",
		"No provider lists a text-to-speech model", "No provider lists a speech-to-text model",
	} {
		m[s] = true
	}
	return m
})

func init() {
	f := func(s string) string {
		if HidesRequestText() {
			return wordsUnkept(s)
		}
		return s
	}
	provider.KeptWords.Store(&f)
}

// logWords is what a log line says of err, a vendor's words or an error
// that can hold them: app.log is on the disk too.
func logWords(err string) string { return provider.WordsToKeep(err) }

// wordsUnkept is what the disk has for an error's words s while Show
// request content is off.
func wordsUnkept(s string) string {
	if ownWords()[s] {
		return s
	}
	return notKept
}

// errTypeRE is the shape of an error type: a vendor's body can have any
// text for one.
var errTypeRE = lazyre.New(`^[A-Za-z][A-Za-z0-9_.:-]{0,63}$`)

// keptRow is a usage row as the ledger keeps it.
func keptRow(rec usage.Record) usage.Record {
	if rec.Error == "" && rec.ErrType == "" || !HidesRequestText() {
		return rec
	}
	rec.Error = wordsUnkept(rec.Error)
	if !errTypeRE.MatchString(rec.ErrType) {
		rec.ErrType = ""
	}
	return rec
}

// keptRoute is a done route as the history keeps it. r is the Routing
// page's too, which goes on showing the words, so what changes is copied
// before.
func keptRoute(r Route) Route {
	if !HidesRequestText() {
		return r
	}
	r.Error = wordsUnkept(r.Error)
	r.Rule = keptRule(r.Rule)
	if r.Dynamic != nil {
		d := *r.Dynamic
		d.ClassifierError = wordsUnkept(d.ClassifierError)
		r.Dynamic = &d
	}
	r.Nested = slices.Clone(r.Nested)
	for i := range r.Nested {
		r.Nested[i].Rule = keptRule(r.Nested[i].Rule)
	}
	r.Order, r.Left = keptWeighed(r.Order), keptWeighed(r.Left)
	if r.CapHeld != nil {
		r.CapHeld = &keptWeighed([]Weighed{*r.CapHeld})[0]
	}
	r.Tries = slices.Clone(r.Tries)
	for i := range r.Tries {
		t := &r.Tries[i]
		t.Error, t.Rest = wordsUnkept(t.Error), restUnkept(t.Rest)
		t.Auto = slices.Clone(t.Auto)
		for j := range t.Auto {
			t.Auto[j].Skipped, t.Auto[j].Refused = wordsUnkept(t.Auto[j].Skipped), wordsUnkept(t.Auto[j].Refused)
		}
	}
	return r
}

func keptWeighed(ws []Weighed) []Weighed {
	ws = slices.Clone(ws)
	for i := range ws {
		ws[i].Rest = restUnkept(ws[i].Rest)
	}
	return ws
}

func restUnkept(r *Rest) *Rest {
	if r == nil {
		return nil
	}
	c := *r
	c.Error = restWords(c.By, c.Error)
	return &c
}

// restWords is wordsUnkept for what a rest by by says. The hint magpie puts
// after OpenAI's words for an account that can't share its plan stays: the
// agent is told it after the next start, and what works instead.
func restWords(by, s string) string {
	s = wordsUnkept(s)
	if by == "ineligible" && s == notKept {
		s += " — " + provider.SIWCNotEligibleHint
	}
	return s
}

// keptRule is h with what a classifier said, or failed with, left out: it
// was asked with the request's words.
func keptRule(h *RuleHit) *RuleHit {
	if h == nil || h.Classified == nil {
		return h
	}
	c := *h.Classified
	c.Error, c.EffortError = wordsUnkept(c.Error), wordsUnkept(c.EffortError)
	c.Tried = slices.Clone(c.Tried)
	for i := range c.Tried {
		c.Tried[i].Error = wordsUnkept(c.Tried[i].Error)
	}
	// a number, or one of the intents the user named, is no request's words
	if _, err := strconv.ParseFloat(c.Said, 64); err != nil && c.Said != noIntent && !slices.Contains(c.Intents, c.Said) {
		c.Said = wordsUnkept(c.Said)
	}
	out := *h
	out.Classified = &c
	return &out
}
