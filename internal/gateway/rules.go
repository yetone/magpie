package gateway

// A group's rules (provider.Rule) put one member first for the requests
// they match. A rule is looked at when a user's turn begins, and what it
// decided holds for the rest of the turn: the agent's tool results go back
// to the model that asked for them, however long the conversation grows
// meanwhile.

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// ruleClock is the time a turn's rules look at (a rule's hours), and its
// decision is kept from; tests set it.
var ruleClock = time.Now

// RuleHit is what the trace tells of a group's rules for a request.
type RuleHit struct {
	N   int    `json:"n"`             // the rule, from 1; 0 when none matched
	Use string `json:"use,omitempty"` // the member it puts first
	// More: the members the rule names after Use (provider.Rule.More), in
	// order: they go next, before Then
	More []string `json:"more,omitempty"`
	When []string `json:"when,omitempty"`
	Held bool     `json:"held,omitempty"` // decided when the turn began
	// Waits: the turn began before magpie saw it, in a conversation one of
	// its models has been answering (or its rule was changed since), so no
	// rule moves it off that model's cache; the next turn is looked at
	// afresh
	Waits bool `json:"waits,omitempty"`
	// Grown: within the turn the conversation grew past what the model it
	// was on can take, so the rules were looked at again. Only this, Turned
	// and Step move a turn
	Grown bool `json:"grown,omitempty"`
	// Turned: within the turn a member turned the conversation away, so the
	// rules that ask about it were looked at again (refusedWithin)
	Turned bool   `json:"turned,omitempty"`
	Turn   int    `json:"turn"`             // the user's turns so far
	Tokens int    `json:"tokens"`           // how long the request was taken to be
	Images bool   `json:"images,omitempty"` // it carries an image
	Effort string `json:"effort,omitempty"` // the reasoning asked for: a level, or "on"
	// Folder: the working folder the agent said, looked at when a rule
	// is by folder; "" when it said none
	Folder string `json:"folder,omitempty"`
	// Unready: the member the rule names has nobody to take it now, and
	// the group routes the request as it would without the rule.
	Unready bool `json:"unready,omitempty"`
	// Then: the members the rules after it that match too send to, which
	// the request fails over to, in turn, before the group's others (#112)
	Then []string `json:"then,omitempty"`
	// Instead: the one of Then that went first, Use having nobody ready
	Instead string `json:"instead,omitempty"`
	// Classified: the group's classifier was asked which intent the
	// turn's first message is
	Classified *Classified `json:"classified,omitempty"`
	// Pick: the reasoning the group's decision model picked for the turn,
	// which its requests ask their model for (provider.EffortAuto)
	Pick string `json:"pick,omitempty"`
	// Wanted: the reasoning the decision model picked for the turn when
	// the conversation kept a higher one (Pick) for the vendor's cache of
	// it (#617) — sent instead where the change goes as an effort update
	// that keeps the cache (takesEffortUpdates)
	Wanted string `json:"wanted,omitempty"`
	// Compact: the request is the agent compacting its conversation, looked
	// at on its own; Small, the members of rules it matched that take less
	// than it is long, passed over
	Compact bool     `json:"compact,omitempty"`
	Small   []string `json:"small,omitempty"`
	// Bare: the group has no rules, only its effort picked
	Bare bool `json:"bare,omitempty"`
	// Ended: the rule (from 1) that sent the conversation's last turn to
	// its member held by hours that are over now (MinglunZhu on X: a
	// cheaper provider at night, the usual one by day). No rule puts a
	// member first this turn, and the vendor's cache of the night's member
	// doesn't keep the conversation there (affine's "hours"): it goes
	// where the group routes it, as a new conversation would
	Ended int `json:"ended,omitempty"`
	// Stay: the rule the turn's own intent matched, and the member it
	// names, which the conversation didn't move to (keepsMember): the
	// vendor's cache of it on Use was warm and that member is no step up
	// from Use, so the turn stays where a turn before's rule sent it
	// rather than send the whole conversation to the other uncached
	Stay *RuleStay `json:"stay,omitempty"`
	// Step: within the turn, what the agent's tools said showed the model
	// the turn's easy rule sent it to stuck (stepsOf), and the turn moved
	// up to the rule a hard task matches; set on the turn's requests after
	// the move too, as they are held there, until a move down (Down)
	// takes the turn back to its easy rule
	Step *RuleStep `json:"step,omitempty"`
	// Down: within the turn, the agent's tools showed the model the
	// turn's hard rule sent it to changing files with nothing failing
	// (turnSteps.settled), and the rest of the turn was estimated to cost
	// less on the member the rule an easy task matches names, its cache
	// written afresh there (Down.Cost), so the turn moved down to it; set
	// on the turn's requests after the move too, as they are held there
	Down *RuleStep `json:"down,omitempty"`
	// Left: the conversation's cache was warm on the member the turn
	// before's rule sent it to, and would have kept it there (Stay), but
	// the turn was estimated to cost less on the member its own rule
	// names, so it moved
	Left *RuleCost `json:"left,omitempty"`
	// Switch: the conversation's cache was warm on the member the turn
	// before's rule sent it to (Switch.From), and the turn's own rule
	// moved it for what the turn asks, not for what it costs: what the
	// move was reckoned to cost against staying (switchCost)
	Switch *RuleCost `json:"switch,omitempty"`
	// UseEffort: the reasoning the rule asks the member it names for
	// (provider.Rule.UseEffort, #2633), in place of the agent's
	UseEffort string `json:"useEffort,omitempty"`
	// members are the models of the member the rule names, as the group
	// whose rule it is has them (ruleOver): who UseEffort is for
	members []provider.Member
}

// RuleStay is the rule a turn's intent matched that the conversation
// stayed off for its cache (RuleHit.Stay).
type RuleStay struct {
	N      int    `json:"n"`      // the rule, from 1
	Use    string `json:"use"`    // the member it names
	Tokens int    `json:"tokens"` // how long the conversation cached where it stays is
	// Cost: what the turn was estimated to cost staying and moving
	// (stayCost); nil where a member has no price
	Cost *RuleCost `json:"cost,omitempty"`
}

// RuleStep is a turn moved up within it, as its tools' results said the
// model it was on was stuck (RuleHit.Step), or down, as they said the
// work went as planned (RuleHit.Down).
type RuleStep struct {
	N    int    `json:"n"`    // the rule, from 1, the turn was on
	From string `json:"from"` // the member that rule names
	// Why: "repeated", one failure twice in the latest results;
	// "critical", one no retry gets past there (out of memory); "stalled",
	// a failure deep in a turn that changed no file (turnSteps.stuck);
	// "settled", for a move down, files changed and nothing failing
	// (turnSteps.settled)
	Why string `json:"why"`
	// Patterns: what the failure was, its pattern names (errorPatterns);
	// never the tool's output itself
	Patterns []string `json:"patterns,omitempty"`
	Depth    int      `json:"depth"` // messages into the turn
	// Cost: for a move down (RuleHit.Down), what the rest of the turn was
	// estimated to cost staying and moving (stepDownCost)
	Cost *RuleCost `json:"cost,omitempty"`
}

// Classified is what the classifier was asked as a turn began, and said.
type Classified struct {
	By string `json:"by"` // the classifier model: the one that answered, or the last asked
	// Via: how By was asked, "systemone" (a decision model, at its
	// provider's decision API) or "chat" (a chat model asked in words):
	// the Routing page's picker sets the two apart, and the trace says
	// which one decided the turn (#10832)
	Via string `json:"via,omitempty"`
	// Tried: the group's classifiers asked before By that couldn't say,
	// in order, each with why (Group.Classifiers): the next is asked when
	// one fails (qinzhidaoa on X)
	Tried   []ClassifierTry `json:"tried,omitempty"`
	Intents []string        `json:"intents"`          // what it chose among
	Intent  string          `json:"intent,omitempty"` // what it said the message is; "" for none
	// Said: the answer as it said it — the number a chat model answered
	// with (0 for none), or the choice a decision model named, its own
	// "none of these" included — kept when no intent came of it, so
	// "none" is told from an answer no rule could take (#4598)
	Said   string  `json:"said,omitempty"`
	After  string  `json:"after,omitempty"`  // what it said the turn before was, which it was told
	Effort string  `json:"effort,omitempty"` // the reasoning it said the turn wants
	Score  float64 `json:"score,omitempty"`  // how hard it took the turn to be, 0 (low) to 3 (xhigh)
	Sure   float64 `json:"sure,omitempty"`   // how confident it was of the intent, 0 to 1
	Cached bool    `json:"cached,omitempty"` // said before, for the same message
	Ms     int     `json:"ms,omitempty"`     // how long asking it took
	Error  string  `json:"error,omitempty"`  // why it couldn't say: no intent matches then, unless Fallback
	// EffortError: why it couldn't say how hard the turn is, asked apart
	// from its intent, which still holds: the turn reasons as the agent
	// asked
	EffortError string `json:"effortError,omitempty"`
	// Above: the reasoning a group above this one picked for the turn, so
	// this one's classifier wasn't asked for it (#4358): the turn reasons
	// at that, not as the agent asked
	Above string `json:"above,omitempty"`
	// Fallback: "previous" when it couldn't say and the turn keeps the
	// intent the turn before had (After), rather than none
	Fallback string `json:"fallback,omitempty"`

	// AfterEffort: the reasoning picked for the turn before, which it was told
	AfterEffort string `json:"afterEffort,omitempty"`
	// Tools: how many of the agent's latest tool calls, each with its
	// result, it was told of (priorTools)
	Tools int `json:"tools,omitempty"`
}

// ClassifierTry is a classifier asked that couldn't say, and why.
type ClassifierTry struct {
	By    string `json:"by"`
	Error string `json:"error"`
}

// failsOver reports whether err, a classifier's, has the group ask its
// next one: it is down, refused, rested or out of time. Not an answer
// that wasn't a number (answerError): it is up, and its next answer is
// as likely to be one, so a second paid ask buys nothing; and not an
// intent said with its effort lost (effortFailed), which holds, nor an
// effort rated with the intent declined (intentFailed), which holds too.
func failsOver(err error) bool {
	return err != nil && !errors.As(err, new(answerError)) && !errors.As(err, new(effortFailed)) && !errors.As(err, new(intentFailed))
}

type turnRule struct {
	turn int
	// said and nth are what the turn began with (turnSaid): the turn is
	// known by them once the agent rewrote the conversation in the middle
	// of it, and the user's turns count another number (carryRewritten)
	said  string
	nth   int
	use   string // "" when no rule matched
	n     int
	at    time.Time
	input int // the tokens the vendor counted the conversation's last request as
	// intent is what the classifier said the turn's first message is
	intent string
	// ruleIntent is the intent the turn's rule matched by, where the turn
	// kept an earlier turn's rule for the cache (keepsMember); "" is intent
	ruleIntent string
	// by is the model that answered the conversation last, whose vendor
	// holds its cache (ruleAnswered)
	by     answeredBy
	effort string // the reasoning it picked for the turn
	wanted string // what it would have picked, kept from (RuleHit.Wanted)
	// answered is when the vendor last answered the conversation: its
	// cache of it is read from then (ruleAnswered)
	answered time.Time
	size     int // how long magpie took the conversation's last request to be (estimate)
	// hour is what the vendor said it keeps of the conversation for an
	// hour (Anthropic's 1-hour cache writes), warm past cacheCold (#2302)
	hour hourCache
	// cold is how long the vendor that answered last keeps the
	// conversation cached unread (coldAfter); 0 is cacheCold
	cold time.Duration
	// step is the turn's latest move up within it (stepUp)
	step *RuleStep
	// down is the turn's move down within it (stepDown): once a turn, so
	// a turn can't swing between its members; up, down and up again is
	// as far as it goes. Which of the two came last is the rule the turn
	// is on (ruleIntent)
	down *RuleStep
	// reqs is how many requests the turn has made so far, and upAt and
	// downAt which of them (1 its first) moved it up first and down: what
	// the Routing card says of the group's moves (noteMoves)
	reqs, upAt, downAt int
}

var turnRules = struct {
	sync.Mutex
	m map[string]turnRule // group|conversation → what its turn's rule was
	// compacted is each conversation (ruleConv) magpie saw compact, until
	// its next request: the key its turn was decided under then
	compacted map[string]compaction
	// when m and compacted are trimmed (trimMap)
	bound, compactedBound mapBound
}{m: map[string]turnRule{}, compacted: map[string]compaction{}}

// compaction is a conversation's compaction as ruleFor saw it: the rule
// key of the conversation it summarized, and when.
type compaction struct {
	from string
	at   time.Time
}

// ruleConv is the conversation a rule key is of, without its first
// words (firstWords): what an agent's compaction changes, when the
// summary it puts in place of the conversation opens it (Claude Code's).
// A group in the group keeps its own (nestedRules' ">id").
func ruleConv(key string) string {
	i := strings.LastIndexByte(key, '|')
	if i < 0 {
		return key
	}
	if j := strings.IndexByte(key[i:], '>'); j >= 0 {
		return key[:i] + key[i+j:]
	}
	return key[:i]
}

// compactedLeads open the user message an agent puts in place of the
// conversation it compacted, read from each one's release: Claude Code's
// (2.1.316) and Grok Build's (1.0.112), Grok Build's other, and Codex's
// (and magpie's, for a compaction it made for Codex: codexsummary).
var compactedLeads = []string{
	"This session is being continued from a previous conversation that ran out of context.",
	"Your conversation was summarized due to context constraints.",
	codexsummary.Prefix,
}

// compactedAt is whether req holds a compaction's summary
// (compactedLeads), and whether the user said nothing after the last
// one: no words or images of theirs, the summary the last thing in place
// of them (a tool's results may follow). The user's words are read only
// after a summary found.
func compactedAt(req *Request) (found, alone bool) {
	text, alone := summaryAt(req)
	return text != "", alone
}

// summaryAt is the text of the last compaction's summary req holds, ""
// for none, and whether the user said nothing after it (compactedAt).
func summaryAt(req *Request) (text string, alone bool) {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role != "user" {
			continue
		}
		for j := len(m.Parts) - 1; j >= 0; j-- {
			if p := m.Parts[j]; p.Kind == Text && slices.ContainsFunc(compactedLeads, func(lead string) bool { return strings.HasPrefix(strings.TrimSpace(p.Text), lead) }) {
				return p.Text, !saidAfter(req, i, j)
			}
		}
	}
	return "", false
}

// summedOf is which compaction req goes on from: a digest of the opening
// of its last summary, never 0 or notSummed, and 0 for none.
func summedOf(req *Request) uint64 {
	text, _ := summaryAt(req)
	if text == "" {
		return 0
	}
	h := fnv.New64a()
	text = strings.TrimSpace(text)
	io.WriteString(h, text[:min(len(text), summedMost)])
	return max(h.Sum64(), notSummed+1)
}

const (
	// notSummed is summedOf of a conversation answered with no summary in
	// it, where 0 is one not known (a stick kept before this was).
	notSummed = 1
	// summedMost is how much of a summary summedOf reads: an agent may put
	// more after it in the same text later on.
	summedMost = 8 << 10
)

// saidAfter is whether the user said anything, or sent an image or a
// file, after part j of message i.
func saidAfter(req *Request, i, j int) bool {
	for ; i < len(req.Messages); i, j = i+1, -1 {
		m := req.Messages[i]
		if m.Role != "user" {
			continue
		}
		for _, p := range m.Parts[j+1:] {
			if p.Kind == Image || p.Kind == File || p.Kind == Text && userSays(p.Text) {
				return true
			}
		}
	}
	return false
}

// latestRule is the key of conv's turn (ruleConv) asked last that went
// on past its first request, under turnRules' lock: "" for none. A turn
// compacted in its middle had its tool rounds; a request beside the
// conversation in its session (a title, a side question) is a turn of
// one request, and is passed over.
func latestRule(conv string) string {
	key, at := "", time.Time{}
	for k, tr := range turnRules.m {
		if tr.reqs > 1 && tr.at.After(at) && ruleConv(k) == conv {
			key, at = k, tr.at
		}
	}
	return key
}

// carryCompacted is the decision of the turn an agent compacted its
// conversation in, for the requests after the compaction that carry that
// turn on, under turnRules' lock. Compacted, the conversation is a
// summary and what the agent kept of it: Claude Code's summary opens it
// (another first message, another rule key), Codex's and Grok Build's
// follow the user's messages kept (as many turns as those are), so the
// turn's tool rounds after it found no decision, or another turn's, and
// went to the group's first member until the user spoke again
// (Winnie7572 on X: 539 requests after 12 compactions). A request
// carries the turn on when it hands tool results back, or when the
// summary is all that came since the user spoke; one with the user's own
// words after the summary is a turn of its own, decided as one. The
// decision is the one the compaction was made under, when this group saw
// it (compacted), else, for a summary magpie knows (compactedAt) with
// nothing the user said after it, the one the same key already has, or
// the conversation's latest (latestRule). Only for an agent that names its session
// (sessioned), as no other conversation shares it, and never for a
// subagent, which shares its agent's.
func carryCompacted(key string, req *Request, tr turnRule, had bool, turn int, within bool, now time.Time) (turnRule, bool) {
	if !req.sessioned || req.subagent {
		return turnRule{}, false
	}
	conv := ruleConv(key)
	if compacting(req) {
		if had {
			keepCompaction(conv, compaction{from: key, at: now}, now)
		}
		return turnRule{}, false
	}
	c, marked := turnRules.compacted[conv]
	lost := !had || tr.turn != turn
	if !marked && !lost {
		return turnRule{}, false
	}
	summary, alone := compactedAt(req)
	if marked && (within || summary) {
		// the conversation after it, whose first request says whether
		// the turn goes on; one beside it (Claude Code's title, a side
		// question in the same session) leaves the mark
		delete(turnRules.compacted, conv)
	}
	if !lost {
		return turnRule{}, false // nothing lost
	}
	if !within && !alone {
		return turnRule{}, false
	}
	from := ""
	switch {
	case marked && now.Sub(c.at) <= stickKeep:
		from = c.from
	case summary && alone && had:
		from = key // the summary the last of the user's: the turn compacted in goes on
	case summary && alone:
		// a compaction this group didn't see (Codex's for a magpie model
		// is made before the rules are read), whose summary joined the
		// user's first message, or opens the conversation: the
		// conversation's latest turn
		from = latestRule(conv)
	default:
		return turnRule{}, false
	}
	if from == "" {
		return turnRule{}, false
	}
	was, ok := ruleOf(from)
	if !ok || now.Sub(was.at) > stickKeep {
		return turnRule{}, false
	}
	was.turn = turn
	keepRule(key, was, now)
	return was, true
}

// carryRewritten is the decision of the turn under way for a request whose
// conversation the agent rewrote in the middle of it: older messages
// dropped or summed up to fit the model leave fewer of the user's turns
// than the decision was kept with, or another first message (another rule
// key), and the turn's tool rounds after it waited for the next one. The
// turn is the one decided when it began with the same words (turnSaid),
// and no more turns begun with them are in the request than were then: one
// more is another turn, whose start magpie didn't see. Another key's turn
// is taken only for an agent that names its session, as no other
// conversation shares it, and never for a subagent, which shares its
// agent's.
func carryRewritten(key string, req *Request, had bool, turn int, said string, nth int, now time.Time) (turnRule, bool) {
	if said == "" {
		return turnRule{}, false
	}
	turnRules.Lock()
	defer turnRules.Unlock()
	same := func(o turnRule) bool { return o.said == said && nth <= o.nth && now.Sub(o.at) <= stickKeep }
	was, ok := turnRules.m[key]
	ok = ok && same(was)
	if !had && req.sessioned && !req.subagent {
		conv := ruleConv(key)
		for k, o := range turnRules.m {
			if same(o) && (!ok || o.at.After(was.at)) && ruleConv(k) == conv {
				was, ok = o, true
			}
		}
	}
	if !ok {
		return turnRule{}, false
	}
	was.turn = turn
	keepRule(key, was, now)
	return was, true
}

// ruleKey is the conversation a group's rules keep a turn's decision for:
// the agent's session and the conversation's first words (firstWords).
func ruleKey(g provider.Group, in http.Header, req *Request) string {
	return provider.GroupPrefix + g.ID + "|" + affinityID(in, nil) + "|" + firstWords(req)
}

// firstWords tells an agent's subagents from it: they share its session
// but not what they were asked. Only what the user said is taken (userSaid,
// the first user message that has any) — not how the agent marked it for
// caching, nor what it put in beside it (instruction files, reminders,
// Codex's context), which an agent such as ZCode changes as the
// conversation goes on — so it stays the same for the conversation's
// whole life. A conversation the user said nothing in yet goes by its
// first user message's text.
func firstWords(req *Request) string {
	h := sha256.New()
	for _, m := range req.Messages {
		if m.Role != "user" {
			continue
		}
		if said := userSaid(m); said != "" {
			h.Write([]byte(said))
			return hex.EncodeToString(h.Sum(nil)[:12])
		}
	}
	for _, m := range req.Messages {
		if m.Role != "user" {
			continue
		}
		for _, p := range m.Parts {
			if p.Kind == Text {
				h.Write([]byte(p.Text))
			}
		}
		break
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// ruleFor is the rule a group request goes by: at a turn's start, the
// first of the group's rules it matches — asking the group's classifier
// first when a rule that may match has an intent; within the turn — the
// agent handing tool results back — what was decided when it began, unless
// the conversation has grown past what that model can take and a rule
// sends it to one with more room. A group whose decision model picks the
// effort (provider.EffortAuto) has it pick as the turn begins, when the
// agent asked for reasoning, and the turn keeps it. pick is the reasoning
// a group above this one already picked for the turn, when there is one:
// its answer is the one sent (#4358), so this group's classifier is not
// asked for the effort again — the intents, when its rules have them, are
// still this group's own routing. It returns nil for a group that decides
// nothing.
func ruleFor(key string, g provider.Group, ms []provider.Member, req *Request, agent string, ask classifier, pick string) *RuleHit {
	return ruleIn(key, g, ms, req, agent, ask, pick, false)
}

// holdsImage is whether a part is an image to a rule for images, or holds
// one: the user's own, one attached as a file (a Chat file part or an
// input_file with an image's data), and one a tool gave back (a screenshot,
// a picture an agent read from the disk): the model is asked to look at each
// alike (#10133).
func holdsImage(p Part) bool {
	return p.Kind == Image || p.Kind == File && strings.HasPrefix(strings.ToLower(p.MediaType), "image/") ||
		slices.ContainsFunc(p.Images, holdsImage)
}

// answeredBefore is whether one of the models the request may go to is
// known to have answered its conversation (answered): that model's vendor
// has it cached.
func (req *Request) answeredBefore() bool { return req.answered != nil && req.answered() }

// ruleIn is ruleFor for a group in a group. movedIn says the group above
// saw the turn begin: a turn it moves into this group part way through
// (a step up from auto-flash into pro, Pluviophile on Discord) is one this
// group has decided nothing of yet, and it decides now, by its own rules,
// classifier and effort, as at a turn's start; the turn's later requests
// keep that. Without it, a group with nothing decided for the turn, which
// magpie didn't see begin, decides now too when no model it knows has been
// answering the conversation (Request.answeredBefore), and waits for the
// next turn when one has: the turn goes on where the conversation is cached.
func ruleIn(key string, g provider.Group, ms []provider.Member, req *Request, agent string, ask classifier, pick string, movedIn bool) *RuleHit {
	if !g.Ruled() || req == nil {
		return nil
	}
	turn, within, began := turnBegun(req)
	now := ruleClock()
	size := estimate(req)
	q := provider.RuleRequest{Tokens: size, Thinking: req.Thinking, Effort: req.Effort, Off: req.ThinkOff, Agent: agent, At: now, Subagent: req.subagent, Refused: req.refused}
	if provider.RulesRead(g.Rules, "message") {
		_, q.Message = lastSaid(req, len(req.Messages)) // the user's own words, as the turn began
	}
	if provider.RulesRead(g.Rules, "system") {
		q.System = req.systemTexts()
	}
	if provider.RulesRead(g.Rules, "last") {
		q.Last = lastUserTexts(req)
	}
	q.Images = slices.ContainsFunc(req.Messages, func(m Message) bool { return slices.ContainsFunc(m.Parts, holdsImage) })
	turnRules.Lock()
	tr, had := ruleOf(key) // the file's, after a restart
	if had && now.Sub(tr.at) > stickKeep {
		had = false
	}
	if was, ok := carryCompacted(key, req, tr, had, turn, within, now); ok {
		// the turn a compaction came in the middle of goes on as it
		// was decided
		tr, had, within = was, true, true
	}
	turnRules.Unlock()
	said, nth := "", 0
	if !within || !had || tr.turn != turn {
		// what the turn began with: kept with its decision, and what
		// finds the decision again. A turn held on one reads neither
		said, nth = turnSaid(req)
	}
	if within && (!had || tr.turn != turn) {
		// the turn went on under another count of the user's turns, or
		// other first words: the agent rewrote the conversation in it
		if was, ok := carryRewritten(key, req, had, turn, said, nth, now); ok {
			tr, had = was, true
		}
	}
	if within && (!had || tr.turn != turn && turn > 0) && (movedIn || !(had && tr.by.model != "") && !req.answeredBefore()) {
		// moved in part way through, or a turn magpie first sees in its
		// middle, of a conversation none of its models has answered: no
		// cache of it to keep, so it is decided now, as at its start
		within = false
	}
	if had && tr.input > q.Tokens {
		q.Tokens = tr.input // what the vendor counted last, a floor: the conversation only grew since
	}
	if slices.ContainsFunc(g.Rules, provider.Rule.ByFolder) {
		q.Folder = workDir(req)
	}
	hit := &RuleHit{Turn: turn, Tokens: q.Tokens, Images: q.Images, Effort: q.Effort, Folder: q.Folder, Bare: len(g.Rules) == 0}
	defer func() {
		// whatever put a member first, the rules after it that match too
		// say who comes next
		if hit != nil && hit.Use != "" && hit.N >= 1 {
			hit.Then = provider.ThenUses(g.Rules, q, hit.N, hit.uses())
			if hit.N <= len(g.Rules) {
				hit.UseEffort = g.Rules[hit.N-1].UseEffort // and how hard it asks it to think
			}
		}
	}()
	if hit.Effort == "" && q.Thinking {
		hit.Effort = "on"
	}
	if slices.ContainsFunc(g.Rules, func(r provider.Rule) bool { return r.Compact }) && compacting(req) {
		// the agent summarizing its conversation: the first rule it matches,
		// on its own — not the turn's decision, so the requests after it go
		// on as the turn would. The request is as long as the conversation:
		// a model known to take less would only refuse it, and is passed over.
		q.Compact, hit.Compact = true, true
		ctx := memberContexts(ms)
		compactFit(g.Rules, ctx, q, hit)
		if had {
			// the summary is written by the member the conversation is
			// on when its cache makes that no dearer than the rule's
			// (compactStays): read from that cache, the whole history
			// costs a tenth of its input price, while the rule's member
			// writes all of it afresh. A summary every later turn
			// reads is then the stronger model's for nothing more.
			// The smart template's rule only: one of the user's own
			// is followed
			if keep, cost := compactStays(g, ms, ctx, tr, hit, q.Tokens, now); keep {
				hit.Stay = &RuleStay{N: hit.N, Use: hit.Use, Tokens: max(tr.input, tr.size), Cost: cost}
				r := g.Rules[tr.n-1]
				hit.N, hit.Use, hit.More, hit.When = tr.n, r.Use, r.More, r.Conditions()
			} else if cost != nil {
				hit.Left = cost // the cache would have kept it, but moving costs less
			}
		}
		return hit
	}
	if within {
		// the same turn: what was decided as it began, while the group
		// still has that rule; else nothing moves it
		ctx := memberContexts(ms) // before the lock: it reads the catalog
		if had {
			q.Intent = tr.intent // as the classifier said when the turn began
		}
		// what the turn's tools said, read before the lock, and only for a
		// turn on its easy rule that could move up, or on its hard rule
		// that could move down; what moving down would cost is reckoned
		// here too, as it reads the catalog and the settings. A turn moves
		// down once at most: up, down and up again is as far as it goes
		var steps *turnSteps
		down, downCost := -1, (*RuleCost)(nil)
		if had && tr.turn == turn {
			if tr.down == nil {
				down = downRule(g, tr, q)
			}
			if down >= 0 || stepRule(g, tr, q) >= 0 {
				s := stepsOf(req, began)
				steps = &s
			}
			if down >= 0 && steps.settled() {
				downCost = stepDownCost(membersNamed(tr.use, ms), membersNamed(g.Rules[down].Use, ms), tr, restOfTurn(req, turn, began), now)
			}
		}
		defer noteRules() // once turnRules is let go
		turnRules.Lock()
		defer turnRules.Unlock()
		switch {
		case !had || tr.turn != turn && turn > 0:
			hit.Waits = true
		case tr.use == "":
			hit.Held = true
		case tr.n >= 1 && tr.n <= len(g.Rules) && g.Rules[tr.n-1].Use == tr.use:
			hit.Held, hit.N, hit.Use, hit.More, hit.When = true, tr.n, tr.use, g.Rules[tr.n-1].More, g.Rules[tr.n-1].Conditions()
		default:
			hit.Waits = true
		}
		if !hit.Waits && hit.Effort != "" && !req.ThinkOff {
			hit.Pick, hit.Wanted = tr.effort, tr.wanted
		}
		if grown, ok := outgrown(g, ctx, hit, q); ok {
			hit = grown
			keepRule(key, turnRule{turn: turn, said: tr.said, nth: tr.nth, use: hit.Use, n: hit.N, at: now, input: tr.input, intent: q.Intent, by: tr.by, effort: tr.effort, wanted: tr.wanted, answered: tr.answered, size: size, hour: tr.hour, cold: tr.cold, down: tr.down, reqs: tr.reqs + 1, upAt: tr.upAt, downAt: tr.downAt}, now)
			return hit
		}
		if turned, ok := refusedWithin(g, hit, q); ok {
			hit = turned
			keepRule(key, turnRule{turn: turn, said: tr.said, nth: tr.nth, use: hit.Use, n: hit.N, at: now, input: tr.input, intent: q.Intent, by: tr.by, effort: tr.effort, wanted: tr.wanted, answered: tr.answered, size: size, hour: tr.hour, cold: tr.cold, down: tr.down, reqs: tr.reqs + 1, upAt: tr.upAt, downAt: tr.downAt}, now)
			return hit
		}
		if up, ok := stepUp(g, ctx, tr, hit, q, steps); ok {
			// held on the hard rule from here: the next turn reads it as
			// on that rule (keepsMember's ruleIntent). A turn moved down
			// before keeps that it was, and moves down no more
			hit = up
			hit.Down = tr.down
			keepRule(key, turnRule{turn: turn, said: tr.said, nth: tr.nth, use: hit.Use, n: hit.N, at: now, input: tr.input, intent: q.Intent, ruleIntent: provider.IntentHard, by: tr.by, effort: tr.effort, wanted: tr.wanted, answered: tr.answered, size: size, hour: tr.hour, cold: tr.cold, step: hit.Step, down: tr.down, reqs: tr.reqs + 1, upAt: cmp.Or(tr.upAt, tr.reqs+1), downAt: tr.downAt}, now)
			return hit
		} else if dn, ok := stepDown(g, ctx, tr, hit, q, steps, down, downCost); ok {
			// held on the easy rule from here, which a stuck round can
			// still move up again (stepUp); the next turn reads it as on
			// that rule. A turn moved up before comes back down once its
			// tools settle, as Shift-1 hands a turn back after a few
			// requests, instead of spending the strong model's price on
			// the rest of it; the trace names the latest move, this one
			hit = dn
			keepRule(key, turnRule{turn: turn, said: tr.said, nth: tr.nth, use: hit.Use, n: hit.N, at: now, input: tr.input, intent: q.Intent, ruleIntent: provider.IntentEasy, by: tr.by, effort: tr.effort, wanted: tr.wanted, answered: tr.answered, size: size, hour: tr.hour, cold: tr.cold, step: tr.step, down: hit.Down, reqs: tr.reqs + 1, upAt: tr.upAt, downAt: tr.reqs + 1}, now)
			return hit
		} else if hit.Held && tr.step != nil && (tr.down == nil || tr.ruleIntent == provider.IntentHard) {
			hit.Step, hit.Down = tr.step, tr.down // moved up earlier in the turn, and held there
		} else if hit.Held && tr.down != nil {
			hit.Down = tr.down // moved down earlier in the turn, and held there
		}
		if had {
			if cur, ok := turnRules.m[key]; ok {
				cur.at, cur.size = now, size
				if cur.reqs > 0 {
					cur.reqs++
				}
				keepRule(key, cur, now)
			}
		}
		return hit
	}
	if had && tr.turn < turn && !req.subagent {
		// the turn before was answered, and this message says how that
		// went: counted once, for the member that answered it (a retry of
		// this request is the same turn, tr.turn already turn)
		noteCorrected(g.ID, ms, tr.by, req, now)
	}
	if had && tr.turn < turn {
		// and how it moved between the members within it, a subagent's
		// turn too: its moves are routing's, not the user's say
		noteMoves(g.ID, tr, now)
	}
	// a new turn: the classifier is asked only when a rule that could be
	// the first to match waits on its intent, or it picks the effort of a
	// turn the agent asked to reason in. Reasoning turned off ("none",
	// which Effort reads as low) is not asked to reason: the pick would
	// never be sent (withEffort leaves "none" as it is), only shown (#2247)
	intents := provider.Intents(g.Rules, q)
	effort := g.Effort == provider.EffortAuto && hit.Effort != "" && !req.ThinkOff
	above := ""
	if effort && pick != "" {
		// the group above picked this turn's reasoning (#4358): its answer
		// is the one sent, so asking here again is paid for and thrown
		// away (a group in it answered 27 of 28 turns on one reporter's
		// day, several seconds each, and the turn sent the group above's)
		effort, above = false, pick
		if len(intents) == 0 {
			hit.Classified = &Classified{By: g.Classifier, Above: pick}
		}
	}
	if len(intents) > 0 || effort {
		c := &Classified{By: g.Classifier, Intents: intents, Above: above}
		if had && slices.Contains(intents, tr.intent) {
			c.After = tr.intent // a message that only carries on is of its kind
		}
		prev := before{Intent: c.After, Prompt: g.ClassifyPrompt} // the group's own instructions, when it has them
		if had && effort {
			prev.Effort = tr.effort // and needs the reasoning it had
			c.AfterEffort = tr.effort
		}
		text := userText(req)
		// what was said before it, for a follow-up that says little of
		// its own (@HirotaNagai on X): from the same parsed, masked request
		prev.User, prev.Reply = turnBefore(req)
		// and the task the conversation began with, which the two
		// latest messages of a long session seldom say
		prev.Task = openingTask(req)
		// and how many images the message comes with, which its words
		// alone don't say
		prev.Images = saidImages(req)
		if g.ClassifyImage && prev.Images > 0 {
			// and the first of them, made small, when the group shows
			// its classifier the image (a classifier that takes none is
			// told the count alone: askClassifierIn)
			prev.Thumb = saidThumb(req)
		}
		// and how the agent's latest tool calls went: "fix it" after a
		// failed build is more work than its words say (Switchyard's
		// judge sees them too)
		prev.Tools, c.Tools = priorTools(req)
		switch {
		case len(g.Classifiers()) == 0:
			c.Error = "the group has no classifier"
		case ask == nil:
			c.Error = "nothing to ask the classifier with: this is a classifier's own call, or Claude Desktop's connection check"
		case text == "":
			c.Error = "the message has no words to classify"
		default:
			t0 := time.Now()
			// each in turn until one says (failsOver)
			list := g.Classifiers()
			var v verdict
			var cached bool
			var err error
			for i, cl := range list {
				if i > 0 {
					c.Tried = append(c.Tried, ClassifierTry{By: c.By, Error: err.Error()})
				}
				prev.Then = len(list) - 1 - i
				c.By = cl
				if v, cached, err = classify(ask, classifierHeld(g, ms, cl), cl, intents, prev, effort, text); !failsOver(err) {
					break
				}
			}
			prev.Then = 0
			c.Via = classifierVia(c.By)
			classifiedFor(g.ID, list, err)
			v.Intent = intentOf(v, g) // the group's own sure of an intent (#5101)
			c.Intent, c.Said, c.Cached, c.Ms = v.Intent, v.Said, cached, int(time.Since(t0).Milliseconds())
			if !cached {
				// what the turn waited on it, for the group's card; an
				// answer it gave before took no asking
				noteDeciding(g.ID, int64(c.Ms), now)
			}
			if effort {
				c.Effort, c.Score = v.Effort, v.Score
			}
			if len(intents) > 0 {
				c.Sure = v.Sure
			}
			if errors.As(err, new(effortFailed)) {
				c.EffortError = err.Error()
			} else if err != nil {
				c.Error = err.Error()
				if c.After != "" {
					// timed out, failed or resting: the intent the turn
					// before had, still one of this turn's, is a better
					// guess than none, which sends the turn to the
					// group's first member whatever it is (#1826)
					c.Intent, c.Fallback = c.After, "previous"
				}
			}
		}
		q.Intent = c.Intent
		hit.Classified, hit.Pick = c, c.Effort
		if effort && had && keepsEffort(tr, c.Effort, size, now) {
			hit.Pick, hit.Wanted = tr.effort, c.Effort
		}
	}
	if i := provider.MatchRule(g.Rules, q); i >= 0 {
		hit.N, hit.Use, hit.More, hit.When = i+1, g.Rules[i].Use, g.Rules[i].More, g.Rules[i].Conditions()
	}
	ruleIntent := ""
	keep, cost := false, (*RuleCost)(nil)
	if had {
		shape := shapeOf(req, turn)
		keep, cost = keepsMember(g, ms, tr, q, hit, now, size, shape)
		if !keep && cost == nil {
			hit.Switch = switchCost(ms, tr, hit, now, size, shape)
		}
	}
	if !keep && cost != nil {
		hit.Left = cost // the cache would have kept it, but moving costs less
	}
	if keep {
		// the classifier's answer alone would move a conversation whose
		// cache is warm where it is, to a member no step up: it stays
		hit.Stay = &RuleStay{N: hit.N, Use: hit.Use, Tokens: max(tr.input, tr.size), Cost: cost}
		r := g.Rules[tr.n-1]
		hit.N, hit.Use, hit.More, hit.When = tr.n, r.Use, r.More, r.Conditions()
		ruleIntent = cmp.Or(tr.ruleIntent, tr.intent)
	}
	if had && hit.Use == "" && tr.use != "" && tr.n >= 1 && tr.n <= len(g.Rules) {
		if r := g.Rules[tr.n-1]; r.Use == tr.use && r.Time != nil && !r.Time.Holds(now) {
			hit.Ended = tr.n
		}
	}
	defer noteRules() // once turnRules is let go
	turnRules.Lock()
	defer turnRules.Unlock()
	input, answered, hour, cold, by := tr.input, tr.answered, tr.hour, tr.cold, tr.by
	if cur, ok := turnRules.m[key]; ok {
		// answered while the classifier was asked
		input, answered, hour, cold, by = cur.input, cur.answered, cur.hour, cur.cold, cur.by
	}
	keepRule(key, turnRule{turn: turn, said: said, nth: nth, use: hit.Use, n: hit.N, at: now, input: input, intent: q.Intent, ruleIntent: ruleIntent, by: by, effort: hit.Pick, wanted: hit.Wanted, answered: answered, size: size, hour: hour, cold: cold, reqs: 1}, now)
	return hit
}

// compactFit is the rule a request compacting its conversation goes by:
// the first of rules it matches with a member that takes it, of the
// members the rule names in order, those that take it; a member known to
// take less than the request is long would only refuse it, and is passed
// over (hit.Small). It sets hit's N, Use, More and When, and leaves them
// when no rule fits. The routing groups page's replay (Replay) decides
// a past compaction with it too.
func compactFit(rules []provider.Rule, ctx map[string]int, q provider.RuleRequest, hit *RuleHit) {
	for i, r := range rules {
		if !r.Matches(q) {
			continue
		}
		// of the models the rule names, those that take it, in order
		var fit []string
		for _, u := range r.Uses() {
			if c := ctx[u]; c > 0 && c < q.Tokens {
				hit.Small = append(hit.Small, u)
				continue
			}
			fit = append(fit, u)
		}
		if len(fit) == 0 {
			continue
		}
		hit.N, hit.Use, hit.When = i+1, fit[0], r.Conditions()
		if len(fit) > 1 {
			hit.More = fit[1:]
		}
		return
	}
}

// outgrown is the rule a request within a turn moves by when it no longer
// fits the model the turn is on: what its rule sent it to, or, when no
// rule did, the least any member takes. It moves only to a model known to
// take more.
func outgrown(g provider.Group, ctx map[string]int, held *RuleHit, q provider.RuleRequest) (*RuleHit, bool) {
	limit := 0
	if held.Use != "" {
		limit = ctx[held.Use]
	} else {
		for _, c := range ctx {
			if c > 0 && (limit == 0 || c < limit) {
				limit = c
			}
		}
	}
	if limit == 0 || q.Tokens < limit*95/100 {
		return nil, false
	}
	i := provider.MatchRule(g.Rules, q)
	if i < 0 || g.Rules[i].Use == held.Use || ctx[g.Rules[i].Use] <= limit {
		return nil, false
	}
	out := *held
	out.Held, out.Waits, out.Grown = false, false, true
	out.N, out.Use, out.More, out.When = i+1, g.Rules[i].Use, g.Rules[i].More, g.Rules[i].Conditions()
	return &out, true
}

// refusedWithin is the rule a request within a turn moves by once a member
// has turned its conversation away (RuleRequest.Refused): the one matched
// now, where it or the rule the turn is on asks about that. A subagent's
// whole run is one turn, so waiting for the next would be never (#9705).
func refusedWithin(g provider.Group, held *RuleHit, q provider.RuleRequest) (*RuleHit, bool) {
	if !q.Refused {
		return nil, false
	}
	i := provider.MatchRule(g.Rules, q)
	if i < 0 || g.Rules[i].Use == held.Use {
		return nil, false
	}
	asks := provider.RulesRead(g.Rules[i:i+1], "refused")
	if n := held.N; !asks && n >= 1 && n <= len(g.Rules) {
		asks = provider.RulesRead(g.Rules[n-1:n], "refused")
	}
	if !asks {
		return nil, false
	}
	out := *held
	out.Held, out.Waits, out.Turned = false, false, true
	out.N, out.Use, out.More, out.When = i+1, g.Rules[i].Use, g.Rules[i].More, g.Rules[i].Conditions()
	return &out, true
}

// stepRule is the rule, from 0, a turn moves up to when its tools say the
// model it is on is stuck (turnSteps.stuck): only from the rule an easy
// task matches to the one a hard task does (the smart group's ladder,
// provider.IntentEasy and IntentHard), to another member; -1 for none.
func stepRule(g provider.Group, tr turnRule, q provider.RuleRequest) int {
	if tr.use == "" || tr.n < 1 || tr.n > len(g.Rules) || g.Rules[tr.n-1].Use != tr.use || g.Affinity == provider.AffinityStrict {
		return -1
	}
	was := q
	was.Intent = cmp.Or(tr.ruleIntent, tr.intent)
	if was.Intent != provider.IntentEasy || provider.MatchRule(g.Rules, was) != tr.n-1 {
		return -1
	}
	up := q
	up.Intent = provider.IntentHard
	i := provider.MatchRule(g.Rules, up)
	if i < 0 || i == tr.n-1 || g.Rules[i].Use == tr.use || g.IsRuleOnly(g.Rules[i].Use) {
		return -1
	}
	return i
}

// stepUp is the held turn moved up its rules (stepRule) on what its tools
// said, to a member that takes the conversation. The vendor's cache of the
// turn is left behind once, as when a turn grows past its model
// (outgrown): a stuck model would spend more on its retries. A strict
// group keeps the conversation where it is.
func stepUp(g provider.Group, ctx map[string]int, tr turnRule, held *RuleHit, q provider.RuleRequest, steps *turnSteps) (*RuleHit, bool) {
	if steps == nil || !held.Held || held.N != tr.n || held.Use != tr.use {
		return nil, false
	}
	i := stepRule(g, tr, q)
	if i < 0 {
		return nil, false
	}
	if c := ctx[g.Rules[i].Use]; c > 0 && c < q.Tokens {
		return nil, false
	}
	why := steps.stuck()
	if why == "" {
		return nil, false
	}
	out := *held
	out.Held, out.Waits = false, false
	out.N, out.Use, out.More, out.When = i+1, g.Rules[i].Use, g.Rules[i].More, g.Rules[i].Conditions()
	out.Step = &RuleStep{N: held.N, From: held.Use, Why: why, Patterns: steps.Patterns, Depth: steps.Depth}
	return &out, true
}

// downRule is the rule, from 0, a turn moves down to when its tools say
// the work goes as planned (turnSteps.settled): only from the rule a hard
// task matches to the one an easy task does (the smart group's ladder),
// to another member; -1 for none. A strict group keeps the conversation
// where it is.
func downRule(g provider.Group, tr turnRule, q provider.RuleRequest) int {
	if tr.use == "" || tr.n < 1 || tr.n > len(g.Rules) || g.Rules[tr.n-1].Use != tr.use || g.Affinity == provider.AffinityStrict {
		return -1
	}
	was := q
	was.Intent = cmp.Or(tr.ruleIntent, tr.intent)
	if was.Intent != provider.IntentHard || provider.MatchRule(g.Rules, was) != tr.n-1 {
		return -1
	}
	dn := q
	dn.Intent = provider.IntentEasy
	i := provider.MatchRule(g.Rules, dn)
	if i < 0 || i == tr.n-1 || g.Rules[i].Use == tr.use || g.IsRuleOnly(g.Rules[i].Use) {
		return -1
	}
	return i
}

// stepDown is the held turn moved down its rules (downRule, rule i) when
// its tools say the strong model's plan is being carried out — files
// changed and nothing failing among the latest results — and the rest of
// the turn costs less on the easy rule's member with the conversation
// written to its cache afresh, and to the strong one's again when a
// harder turn comes back (cost, stepDownCost). Applied Compute's Shift-1 found
// 91% of its hand-backs to the cheaper model after such routine steps,
// and Switchyard's stage router leans down on files changed cleanly. With
// no price for either member nothing is known to be saved, and it stays.
func stepDown(g provider.Group, ctx map[string]int, tr turnRule, held *RuleHit, q provider.RuleRequest, steps *turnSteps, i int, cost *RuleCost) (*RuleHit, bool) {
	if steps == nil || cost == nil || i < 0 || i >= len(g.Rules) || !held.Held || held.N != tr.n || held.Use != tr.use {
		return nil, false
	}
	if c := ctx[g.Rules[i].Use]; c > 0 && c < q.Tokens {
		return nil, false
	}
	if !steps.settled() || cost.Move >= cost.Stay {
		return nil, false
	}
	out := *held
	out.Held, out.Waits = false, false
	out.N, out.Use, out.More, out.When = i+1, g.Rules[i].Use, g.Rules[i].More, g.Rules[i].Conditions()
	out.Down = &RuleStep{N: held.N, From: held.Use, Why: "settled", Depth: steps.Depth, Cost: cost}
	return &out, true
}

// restOfTurn is the shape of the turn a request is within (shapeOf), with
// the requests still to come taken to be as many as it made so far, its
// own answers since it began: a turn that has taken a few steps is
// likeliest to take a few more.
func restOfTurn(req *Request, turn int, began turnAt) turnShape {
	s := shapeOf(req, turn)
	n := 0
	for i := min(began.msg, len(req.Messages)); i < len(req.Messages); i++ {
		if req.Messages[i].Role == "assistant" {
			n++
		}
	}
	s.steps = float64(max(1, n))
	return s
}

// stepDownCost is what the rest of a turn costs staying on the member
// answering it and moving down to the first of to, for shape.steps more
// requests (restOfTurn), as moveCost reckons it: the strong member's
// cache is taken to keep the conversation for a harder turn coming back
// while the turn so far is within how long the vendor keeps it
// (cacheCold, tr.cold, or the hour it said, tr.hour): the rest of the
// turn is taken to last as long.
func stepDownCost(held, to []provider.Member, tr turnRule, shape turnShape, now time.Time) *RuleCost {
	kept := cmp.Or(tr.cold, cacheCold)
	if tr.hour.warm(now) {
		kept = cacheHour
	}
	return moveCost(held, to, tr, shape, now, now.Sub(tr.at) <= kept)
}

// moveCost is what shape.steps requests cost staying on the member that
// answered the conversation (of held, by tr.by) and moving to the first
// of to. Staying, each reads the conversation (tr's size) from the cache
// and writes what it grew by and its answer. Moving, the first writes it
// to the new member's cache — less what that member still has cached
// from answering it before (tr.by.before), read instead — and a turn
// coming back to the member it left pays there for what the move cost
// its cache: only what the conversation grew by meanwhile when that is
// still kept (kept), and all of it when not, written instead of read.
// Writes the vendor keeps for an hour (tr.hour) are at the 1-hour price.
// A conversation under cacheWorth is cached by neither and is read at
// the input price. nil when either member has no price.
func moveCost(held, to []provider.Member, tr turnRule, shape turnShape, now time.Time, kept bool) *RuleCost {
	i := slices.IndexFunc(held, tr.by.of)
	if i < 0 || len(to) == 0 || shape.answers == 0 {
		return nil
	}
	size := float64(max(tr.input, tr.size))
	h, ok1 := cachePrices(held[i], size, now)
	n, ok2 := cachePrices(to[0], size, now)
	if !ok1 || !ok2 {
		return nil
	}
	k := max(1, shape.steps)
	grow := size / float64(shape.answers)
	// the part of the conversation the vendor keeps for an hour, its
	// first: written at the 1-hour price; what it grows by too, when all
	// of it but a tail too short to cache was kept that long
	hour := 0.0
	if tr.hour.warm(now) {
		hour = min(float64(tr.hour.tokens), size)
	}
	tail := func(p cachePrice) float64 {
		if hour > 0 && hour+cacheWorth > float64(tr.input) {
			return p.hour
		}
		return p.write
	}
	step := func(p cachePrice) float64 { return grow*tail(p) + shape.out*p.out }
	cached := tr.by.before.cached(to[0], size, now)
	first := cached*n.read + n.writes(size-cached, max(0, hour-cached))
	back := k * grow * (tail(h) - h.read) // written there again: what it grew by meanwhile
	if !kept {
		// gone from its cache by then: all of it
		back = h.writes(size+k*grow, hour) - (size+k*grow)*h.read
	}
	return &RuleCost{Steps: k, Stay: k * (size*h.read + step(h)) / 1e6,
		Move: (first + (k-1)*size*n.read + k*step(n) + max(0, back)) / 1e6}
}

// cachePrice is a member's prices per million tokens as a conversation
// size tokens long pays them: read from its cache and written to it, for
// five minutes or for an hour, or all at the input price under
// cacheWorth, which vendors don't cache.
type cachePrice struct{ read, write, hour, out float64 }

// writes is what writing tokens of a conversation costs, the first hour
// of them kept for an hour.
func (p cachePrice) writes(tokens, hour float64) float64 {
	h := min(tokens, hour)
	return h*p.hour + (tokens-h)*p.write
}

func cachePrices(m provider.Member, size float64, now time.Time) (cachePrice, bool) {
	pr, ok := m.Provider.PriceAt(settings.Ref(), m.Model, now)
	if !ok {
		return cachePrice{}, false
	}
	p := pr.In(now).At(int(size))
	if size < cacheWorth {
		return cachePrice{p.Input, p.Input, p.Input, p.Output}, true
	}
	return cachePrice{cmp.Or(p.CacheRead, p.Input), cmp.Or(p.CacheWrite, p.Input), cmp.Or(p.OneHour(), p.Input), p.Output}, true
}

// memberContexts is the tokens each member takes, where known: a group in
// the group, the least any of its models takes.
func memberContexts(ms []provider.Member) map[string]int {
	out := map[string]int{}
	cat := provider.Served() // unlisted models still serve routing groups
	for _, m := range ms {
		for _, e := range cat {
			if e.Group == "" && e.Provider.ID == m.Provider.ID && e.Model == m.Model {
				// a later group in the group that has it too (#2361)
				for _, id := range append([]string{m.ID}, alsoIDs(m)...) {
					if c, ok := out[id]; !ok || e.Context > 0 && (c == 0 || e.Context < c) {
						out[id] = e.Context
					}
				}
				// a model the group names that a group in it has too (named)
				if n := len(m.Path); n > 1 {
					if _, ok := out[m.Path[n-1]]; !ok {
						out[m.Path[n-1]] = e.Context
					}
				}
				break
			}
		}
	}
	return out
}

// alsoIDs are the group's member ids of m's other places (Also).
func alsoIDs(m provider.Member) []string {
	var out []string
	for _, o := range m.Also {
		out = append(out, o.ID)
	}
	return out
}

// answeredBy is the model a conversation was last answered by: a
// candidate's model, effort, levels and what rests of it (ofMember).
type answeredBy struct {
	model, effort, rest string
	levels              []string
	// before: who answered it before, while that was another model or
	// reasoning, and what its cache had of the conversation then
	before *priorAnswer
}

// priorAnswer is a member that answered a conversation before the one
// that answers it now: what the vendor counted its last request as, when
// it came, and how long it keeps it (as turnRule's input, answered, cold
// and hour).
type priorAnswer struct {
	by    answeredBy
	at    time.Time
	input int
	cold  time.Duration
	hour  hourCache
}

// same is whether b is the same model at the same reasoning as a, whose
// cache has the conversation.
func (a answeredBy) same(b answeredBy) bool {
	return a.model == b.model && a.effort == b.effort && a.rest == b.rest && slices.Equal(a.levels, b.levels)
}

// cached is how much of a conversation size tokens long m still has
// cached at now from answering it before: all it was last counted as,
// while its vendor keeps that; nothing otherwise.
func (p *priorAnswer) cached(m provider.Member, size float64, now time.Time) float64 {
	if p == nil || p.input < cacheWorth || !p.by.of(m) {
		return 0
	}
	if now.Sub(p.at) > cmp.Or(p.cold, cacheCold) && !p.hour.warm(now) {
		return 0
	}
	return min(float64(p.input), size)
}

// of reports whether the answer came from m.
func (a answeredBy) of(m provider.Member) bool {
	return a.model != "" && ofMember(&candidate{model: a.model, effort: a.effort, levels: a.levels, rest: a.rest}, m)
}

// ruleAnswered keeps what the vendor counted a conversation's request as,
// and who answered it (c), for its next turn's rules to go by.
func ruleAnswered(key string, u Usage, cold time.Duration, c *candidate) {
	n := u.Input + u.CacheRead + u.CacheWrite
	if n <= 0 {
		return
	}
	defer noteRules() // once turnRules is let go
	turnRules.Lock()
	defer turnRules.Unlock()
	if tr, ok := ruleOf(key); ok {
		now := ruleClock()
		by := answeredBy{model: c.model, effort: c.effort, rest: c.rest, levels: c.levels}
		switch {
		case tr.by.same(by):
			by.before = tr.by.before
		case tr.by.model != "" && !tr.answered.IsZero():
			was := tr.by
			was.before = nil
			by.before = &priorAnswer{by: was, at: tr.answered, input: tr.input, cold: tr.cold, hour: tr.hour}
		}
		tr.input, tr.answered, tr.hour, tr.cold, tr.by = n, now, tr.hour.after(u, now), cold, by
		keepRule(key, tr, now)
	}
}

// cacheWarm is whether the vendor that answered a conversation last still
// has it cached as a new turn of it begins, tokens long: answered (or
// asked) within cacheCold, or tr.cold where the vendor keeps it longer,
// or within the hour it said it keeps it for (tr.hour, #2302); and not
// compacted since, which leaves it under half as long as its last request.
func cacheWarm(tr turnRule, tokens int, now time.Time) bool {
	last := tr.at
	if tr.answered.After(last) {
		last = tr.answered
	}
	cold := tr.cold
	if cold <= 0 {
		cold = cacheCold
	}
	if now.Sub(last) > cold && !tr.hour.warm(now) {
		return false
	}
	return tr.size <= 0 || tokens >= tr.size/2
}

// keepsMember is whether a new turn of a conversation stays on the
// member its turn before's rule sent it to, rather than the one the rule
// its own intent matches names (hit). Like the reasoning (keepsEffort),
// the model is what the vendor caches a conversation under: a turn that
// moves to another reads the whole history uncached, and a long agent
// conversation in a smart group moved between its two models each time
// the classifier said "hard" or "easy" paid for all of it at most turns
// (chet030714 on X). So while the cache is warm (cacheWarm), the vendor
// counted it long enough to cache (cacheWorth) and it was that member
// that answered, a turn the classifier alone takes to be easy, after a
// hard one, stays (the smart template's intents, IntentHard and
// IntentEasy): an easy turn is one the strong model does as well, and
// what it saves on the cheap one is lost reading the history uncached.
// A hard turn still moves up at once, and an easy one moves down once
// the cache is lost anyway. Intents a user wrote name kinds of work, not
// a ladder (coding, a question): each goes where its rule says, as
// zyh6036 on X asked. Whatever else a rule goes by (images, tokens, the
// hour, the agent) still moves it, and so does a member too small for the
// conversation now. Stays "within a turn" or "never" is the user saying a
// turn starts afresh: it moves then, as before.
func keepsMember(g provider.Group, ms []provider.Member, tr turnRule, q provider.RuleRequest, hit *RuleHit, now time.Time, tokens int, shape turnShape) (bool, *RuleCost) {
	if hit.Use == "" || tr.use == "" || hit.Use == tr.use || tr.n < 1 || tr.n > len(g.Rules) || g.Rules[tr.n-1].Use != tr.use {
		return false, nil
	}
	if g.IsRuleOnly(tr.use) && !slices.Contains(hit.uses(), tr.use) {
		return false, nil // kept for the rules that name it, and this one doesn't
	}
	if g.Affinity == provider.AffinityTurn || g.Affinity == provider.AffinityOff {
		return false, nil
	}
	if tr.input < cacheWorth || !cacheWarm(tr, tokens, now) {
		return false, nil
	}
	held := membersNamed(tr.use, ms)
	if !slices.ContainsFunc(held, tr.by.of) {
		return false, nil // it was answered elsewhere: no cache of it there to keep
	}
	// the classifier's answer alone moves it: as the turn before's rule
	// was matched, it still is
	was := q
	was.Intent = cmp.Or(tr.ruleIntent, tr.intent)
	if was.Intent != provider.IntentHard || q.Intent != provider.IntentEasy || provider.MatchRule(g.Rules, was) != tr.n-1 {
		return false, nil // not down the smart template's ladder
	}
	if c := memberContexts(ms)[tr.use]; c > 0 && c < q.Tokens {
		return false, nil
	}
	cost := stayCost(held, membersNamed(hit.Use, ms), tr, shape, now)
	return cost == nil || cost.Stay <= cost.Move, cost
}

// compactOut is the tokens a compaction's summary is taken to be: Claude
// Code's and Codex's run to a few thousand.
const compactOut = 4000

// compactStays is whether an agent's compaction stays on the member the
// conversation is on (the turn's rule, tr) rather than go to the member
// its compaction rule names (hit), and what each was reckoned to cost
// (compactCost). Like a new turn's (keepsMember), only while that member
// answered it, its cache is warm and long enough to keep (cacheWorth),
// the group keeps conversations where they are, and it takes the
// request. A compaction has no turn after it on this history: what it
// costs is the one request, and staying wins whenever reading the
// history from the cache and writing the summary at the member's price
// costs no more than the rule's member writing all of it to its own.
// Unpriced, the rule decides, as it did before prices were looked at.
//
// Only for the smart template's own pair (smartPair): there the rule names
// the cheap member to save money, and staying saves more. A compaction rule
// that names a model of the user's choosing is followed whatever the cache
// (cx2333 on Discord: a group's compactions, meant for a model of their
// own, stayed in the group its turns went to).
func compactStays(g provider.Group, ms []provider.Member, ctx map[string]int, tr turnRule, hit *RuleHit, tokens int, now time.Time) (bool, *RuleCost) {
	if hit.Use == "" || tr.use == "" || hit.Use == tr.use || tr.n < 1 || tr.n > len(g.Rules) || g.Rules[tr.n-1].Use != tr.use {
		return false, nil
	}
	if g.IsRuleOnly(tr.use) && !slices.Contains(hit.uses(), tr.use) {
		return false, nil // kept for the rules that name it, and this one doesn't
	}
	if !smartPair(g.Rules, tr.use, hit.Use) {
		return false, nil
	}
	if g.Affinity == provider.AffinityTurn || g.Affinity == provider.AffinityOff {
		return false, nil
	}
	if tr.input < cacheWorth || !cacheWarm(tr, tokens, now) {
		return false, nil
	}
	if c := ctx[tr.use]; c > 0 && c < tokens {
		return false, nil
	}
	cost := compactCost(membersNamed(tr.use, ms), membersNamed(hit.Use, ms), tr, tokens, now)
	return cost != nil && cost.Stay <= cost.Move, cost
}

// smartPair is whether a group's rules send its hard turns to strong and
// its easy ones to cheap, as the smart template writes them.
func smartPair(rules []provider.Rule, strong, cheap string) bool {
	sends := func(intent, use string) bool {
		return slices.ContainsFunc(rules, func(r provider.Rule) bool { return r.Intent == intent && r.Use == use })
	}
	return sends(provider.IntentHard, strong) && sends(provider.IntentEasy, cheap)
}

// compactCost is what a compaction tokens long costs staying on the member
// of held that answered the conversation (tr.by) and moving to the first
// of to. Staying reads what the vendor last counted (tr.input) from its
// cache and writes what came since; moving reads what to still has
// cached from answering it before (tr.by.before) and writes the rest.
// Each writes compactOut at its own output price. No request comes back
// to the history after it, so unlike moveCost nothing is paid twice.
// nil when either member has no price.
func compactCost(held, to []provider.Member, tr turnRule, tokens int, now time.Time) *RuleCost {
	i := slices.IndexFunc(held, tr.by.of)
	if i < 0 || len(to) == 0 {
		return nil
	}
	size := float64(max(tokens, tr.input))
	h, ok1 := cachePrices(held[i], size, now)
	n, ok2 := cachePrices(to[0], size, now)
	if !ok1 || !ok2 {
		return nil
	}
	hour := 0.0
	if tr.hour.warm(now) {
		hour = min(float64(tr.hour.tokens), size)
	}
	read := min(float64(tr.input), size)
	cached := tr.by.before.cached(to[0], size, now)
	return &RuleCost{Steps: 1,
		Stay: (read*h.read + h.writes(size-read, max(0, hour-read)) + compactOut*h.out) / 1e6,
		Move: (cached*n.read + n.writes(size-cached, max(0, hour-cached)) + compactOut*n.out) / 1e6}
}

// switchCost is what a new turn that its rule moves off the member the
// conversation's cache is warm on, for what it asks rather than what it
// costs (a harder task, an image, its length, the hour), was reckoned to
// pay for the move (stayCost): the trace says what leaving the cache cost,
// as it does for a move the cost decided (Left). nil when the cache was
// cold, too short to keep, on another member, or a price is unknown.
func switchCost(ms []provider.Member, tr turnRule, hit *RuleHit, now time.Time, tokens int, shape turnShape) *RuleCost {
	if hit.Use == "" || tr.use == "" || hit.Use == tr.use || tr.input < cacheWorth || !cacheWarm(tr, tokens, now) {
		return nil
	}
	c := stayCost(membersNamed(tr.use, ms), membersNamed(hit.Use, ms), tr, shape, now)
	if c != nil {
		c.From = tr.use
	}
	return c
}

// turnShape is how a conversation's turns have gone so far: what staying
// on a model or leaving it costs over the turn to come is estimated from
// it (stayCost).
type turnShape struct {
	answers int     // the model's messages in it
	steps   float64 // requests a turn takes: its answers by the turns before this one
	out     float64 // tokens an answer writes, its text and calls at four characters a token
}

// shapeOf is the shape of the conversation a new turn's request carries.
func shapeOf(req *Request, turn int) turnShape {
	var s turnShape
	chars := 0
	for _, m := range req.Messages {
		if m.Role != "assistant" {
			continue
		}
		s.answers++
		for _, p := range m.Parts {
			chars += len(p.Text) + len(p.Args)
		}
	}
	if s.answers > 0 {
		s.steps = float64(s.answers) / float64(max(1, turn-1))
		s.out = float64(chars) / 4 / float64(s.answers)
	}
	return s
}

// RuleCost is what the turn to come is estimated to cost, in USD, on the
// member a conversation's cache is warm on and on the one its rule names
// (stayCost).
type RuleCost struct {
	Steps float64 `json:"steps"` // the requests the turn is taken to make
	Stay  float64 `json:"stay"`  // on the cached member, each request reading its cache
	// Move: on the rule's member, the conversation written to its cache
	// first, and once more to the cached member's when a turn after
	// comes back to it
	Move float64 `json:"move"`
	// From: the member the cache was warm on (RuleHit.Switch only)
	From string `json:"from,omitempty"`
}

// stayCost is what the turn to come costs staying on the member that
// answered the conversation and moving to the first of to (moveCost): a
// turn moved between two models at every change of the classifier's mind
// paid for the whole history at most turns (chet030714 on X). A turn
// coming back is taken to find the member it left cold, unless that
// member's vendor keeps the conversation for an hour: written with
// Anthropic's 1-hour ttl (tr.hour), or at a vendor whose cache lasts an
// hour unread (tr.cold, coldAfter: a ChatGPT account, DeepSeek), as a
// turn's own way down (stepDownCost) already took it to. nil when either
// member has no price: the conversation then stays, as it did before
// prices were looked at.
func stayCost(held, to []provider.Member, tr turnRule, shape turnShape, now time.Time) *RuleCost {
	return moveCost(held, to, tr, shape, now, tr.hour.warm(now) || tr.cold >= cacheHour)
}

// keepsEffort is whether a new turn of a conversation keeps the reasoning
// its turn before was asked for, rather than the lower one the decision
// model picked now (#617). The reasoning is part of what the vendor caches
// a conversation under: a turn asking for another reads none of it back —
// with group effort "auto", 40 of 42 changes between a Pi session's turns
// on gpt-6.1-sol read 0 cached tokens, against 4 of 834 without one. So
// while the cache is warm the effort only goes up — a hard turn still gets
// the reasoning it needs, and a conversation pays for at most one miss per
// level — and a lower pick waits for a turn the cache is lost to anyway:
// one after cacheCold without an answer (tr.cold at the ChatGPT backend,
// which keeps it longer; an hour, where the vendor said it
// keeps the conversation that long: tr.hour, #2302), or after the agent
// compacted the conversation (it is now under half as long as its last
// request).
func keepsEffort(tr turnRule, pick string, tokens int, now time.Time) bool {
	if tr.effort == "" || pick == "" || pick == tr.effort {
		return false
	}
	if slices.Index(effortRank, pick) > slices.Index(effortRank, tr.effort) {
		return false // up: the turn wants more than the conversation had
	}
	return cacheWarm(tr, tokens, now)
}

// nestedRules looks at the rules of each group in the group that the one
// going first is of, outermost first: a group's rules pick among its own
// members as the group's do, keeping what they decided for the turn by
// their own key (nestedLook.key), asking the message's classifier as the
// group's own rules do. It gives what each decided and their keys. A
// group's Stays goes before its rules, as the group's own does (stays).
// Members the rules of such a group keep and didn't name leave all, and the
// way down begins again without them: who goes first may be of another
// group now.
func (l *nestedLook) nestedRules(stays *nestedStays, all []provider.Member, cands []candidate, pl planned, aff *Affinity) ([]NestedRule, []string, []candidate, planned) {
	begun := *aff
again:
	*aff = begun
	stays.forget()
	var out []NestedRule
	var keys []string
	ms, cs, csPl := all, cands, pl
	for depth := 0; ; depth++ { // as deep as the one going first is
		i := slices.IndexFunc(ms, func(m provider.Member) bool { return len(cs) > 0 && ofMember(&cs[0], m) })
		if i < 0 || len(ms[i].Via) <= depth {
			return out, keys, cs, csPl
		}
		lead := ms[i]
		sub := lead.Via[depth]
		ruled := l.req != nil && sub.Ruled()
		var h *RuleHit
		if ruled {
			h = l.decide(ms, lead, depth)
			if stay, kept, left := l.sends.left(all); len(kept) > 0 {
				all = stay
				cands, pl = candsWithout(cands, pl, left)
				goto again
			}
		}
		cs, csPl = stays.keep(sub, reached(ms, lead.Path[:depth+1]), cs, csPl, aff)
		if !ruled {
			continue
		}
		keys = append(keys, l.key(lead, depth))
		out = append(out, NestedRule{Group: sub.ID, Name: sub.Name, Rule: h})
		if h == nil || h.Use == "" {
			continue
		}
		subMs := below(ms, lead, depth)
		if rehomed, moved := homedForRule(h, subMs); moved {
			cs, csPl = replanMovedGroups(h, subMs, rehomed, cs, csPl, l.from)
			subMs = rehomed
		}
		cs, csPl = ruleOver(h, subMs, cs, csPl, aff, lead.Via[:depth+1])
		if led := ruleLed(h, subMs, cs); strings.HasPrefix(led, provider.GroupPrefix) {
			// further down, the way the group it chose has its models
			ms = homed(ms, append(slices.Clone(lead.Path[:depth+1]), led))
		}
	}
}

// named reports whether m is the group's member id: the model, or one of
// the models of the group in the group it is. A model the group names
// itself that a group in it, ahead of it, names too is kept where it was
// met first (provider's membersIn), in that group, and a rule naming it
// is still its (#625); so is a model two groups in the group share, for a
// rule naming the later one (#2361).
func named(m provider.Member, id string) bool {
	_, ok := m.In(id)
	return ok
}

// membersNamed are the models of the group's member id among ms, each as
// that member has it and in its own order: a group in the group that
// shares models with one ahead of it has them in its order, not the
// other's (#2361).
func membersNamed(id string, ms []provider.Member) []provider.Member {
	var out []provider.Member
	for _, m := range ms {
		if o, ok := m.In(id); ok {
			out = append(out, o)
		}
	}
	slices.SortStableFunc(out, func(a, b provider.Member) int { return a.At - b.At })
	return out
}

// uses are the members the rule names, in order: Use, then More.
func (h *RuleHit) uses() []string {
	if h == nil || h.Use == "" {
		return nil
	}
	return append([]string{h.Use}, h.More...)
}

// ruleMembers are the models of the members a rule names, among those
// ready now, in the rule's order: each a model, or a group in the group's.
// A model two of them have is the first's.
func ruleMembers(hit *RuleHit, ms []provider.Member) []provider.Member {
	var out []provider.Member
	for _, id := range hit.uses() {
		for _, m := range membersNamed(id, ms) {
			if !slices.ContainsFunc(out, func(o provider.Member) bool { return o.At == m.At }) {
				out = append(out, m)
			}
		}
	}
	return out
}

// ruleLed is the member of the rule's (Use or one of More) the one going
// first is of: Use when it is none of them.
func ruleLed(hit *RuleHit, ms []provider.Member, cs []candidate) string {
	if hit == nil || len(cs) == 0 {
		return ""
	}
	for _, id := range hit.uses() {
		if slices.ContainsFunc(membersNamed(id, ms), func(m provider.Member) bool { return ofMember(&cs[0], m) }) {
			return id
		}
	}
	return hit.Use
}

// homeAt are the places (At) of the rule's models met first in the
// members it names, not shared with a group ahead of them: only those
// were planned in that member's own routing (#2407, #2361, #12115).
func homeAt(hit *RuleHit, ms []provider.Member) map[int]bool {
	out := map[int]bool{}
	if hit == nil {
		return out
	}
	uses := append(hit.uses(), hit.Then...)
	for _, m := range ms {
		if slices.Contains(uses, m.ID) {
			out[m.At] = true
		}
	}
	return out
}

// ruleGroups are the unique group member ids named by hit, in priority order
// (Use, More, Then).
func ruleGroups(hit *RuleHit) []string {
	if hit == nil || hit.Use == "" {
		return nil
	}
	var groups []string
	for _, id := range append(hit.uses(), hit.Then...) {
		if strings.HasPrefix(id, provider.GroupPrefix) && !slices.Contains(groups, id) {
			groups = append(groups, id)
		}
	}
	return groups
}

// homedForRule is ms with each model shared with an earlier group homed in
// the first group that hit names (Use, More, Then) that has it (#12115):
// planning then weighs that group's members together by its own routing
// (pace, rotate, weighted, ordered, sink, peak), instead of planning the
// shared member in the earlier group and leaving the named group short of it.
// Sorting by At keeps each group's slice contiguous in its listed order.
func homedForRule(hit *RuleHit, ms []provider.Member) ([]provider.Member, bool) {
	groups := ruleGroups(hit)
	if len(groups) == 0 {
		return ms, false
	}
	out := make([]provider.Member, len(ms))
	moved := false
	for i, m := range ms {
		out[i] = m
		for _, id := range groups {
			if o, ok := m.Homed([]string{id}); ok {
				if !slices.Equal(o.Path, m.Path) {
					moved = true
				}
				out[i] = o
				break
			}
		}
	}
	if !moved {
		return ms, false
	}
	slices.SortStableFunc(out, func(a, b provider.Member) int { return a.At - b.At })
	return out, true
}

// replanMovedGroups reorders candidates in cs (and pl.order) for any group
// named by a nested rule that gained a shared member via homedForRule, so
// that group's own routing (pace, rotate, weighted, ordered…) orders all of
// its members together without resurrecting candidates already filtered out.
// The group was ordered once already, without the shared member: a pool
// routed in turn or by weight takes that turn back and takes it anew over all
// of its members (planned.turned, routes.Again), so the request moves it on
// once and the shared member gets its share.
func replanMovedGroups(hit *RuleHit, before, after []provider.Member, cs []candidate, pl planned, from provider.Protocol) ([]candidate, planned) {
	if len(cs) < 2 {
		return cs, pl
	}
	wasHome := homeAt(hit, before)
	for _, id := range ruleGroups(hit) {
		gms := membersNamed(id, after)
		if len(gms) < 2 || len(gms[0].Via) == 0 {
			continue
		}
		if !slices.ContainsFunc(gms, func(m provider.Member) bool { return !wasHome[m.At] }) {
			continue
		}
		var pos []int
		for i := range cs {
			if i < len(pl.order) && (!pl.order[i].fresh() || pl.order[i].SignedOut) {
				continue
			}
			if slices.ContainsFunc(gms, func(m provider.Member) bool { return ofMember(&cs[i], m) }) {
				pos = append(pos, i)
			}
		}
		if len(pos) < 2 {
			continue
		}
		innerMs := make([]provider.Member, len(gms))
		for i, m := range gms {
			innerMs[i] = m.Below(1)
		}
		subCands, subPl := planGroupFor(gms[0].Via[0], innerMs, from, planned{size: pl.size, turned: pl.turned})
		pl.turned = subPl.turned
		if len(subCands) == 0 {
			continue
		}
		rankBySeat := make(map[string]int, len(subCands))
		for i := range subCands {
			seat := subCands[i].seat()
			if _, seen := rankBySeat[seat]; !seen {
				rankBySeat[seat] = i
			}
		}
		sorted := slices.Clone(pos)
		slices.SortStableFunc(sorted, func(a, b int) int {
			ra, oka := rankBySeat[cs[a].seat()]
			rb, okb := rankBySeat[cs[b].seat()]
			switch {
			case oka && okb:
				return ra - rb
			case oka:
				return -1
			case okb:
				return 1
			default:
				return 0
			}
		})
		nextCS := make([]candidate, len(pos))
		nextOrder := make([]Weighed, len(pos))
		for k, src := range sorted {
			c := cs[src]
			var w Weighed
			if src < len(pl.order) {
				w = pl.order[src]
			}
			if r, ok := rankBySeat[c.seat()]; ok {
				if len(subCands[r].seats) > 0 {
					c.seats = append(slices.Clip(c.seats), subCands[r].seats...)
				}
				if len(subCands[r].probes) > 0 {
					c.probes = append(slices.Clip(c.probes), subCands[r].probes...)
				}
				if r < len(subPl.order) {
					w.Turn = subPl.order[r].Turn
				}
			}
			nextCS[k], nextOrder[k] = c, w
		}
		cs = slices.Clone(cs)
		pl.order = slices.Clone(pl.order)
		for k, dst := range pos {
			cs[dst] = nextCS[k]
			if dst < len(pl.order) {
				pl.order[dst] = nextOrder[k]
			}
		}
	}
	return cs, pl
}

// homed is ms with each model that has a place under path (the group's
// member ids from the top) as that place has it, in the walk's order:
// the groups in a group a rule chose decide among its models with their
// own rules, its own order and the way down it has them (#2361).
func homed(ms []provider.Member, path []string) []provider.Member {
	out := make([]provider.Member, len(ms))
	for i, m := range ms {
		out[i] = m
		if o, ok := m.Homed(path); ok {
			out[i] = o
		}
	}
	slices.SortStableFunc(out, func(a, b provider.Member) int { return a.At - b.At })
	return out
}

// modelRuled reports whether the one going first is a model the group's
// rule names itself: one a group in the group has too goes there, and that
// group's rules don't pick another over it (#625).
func modelRuled(hit *RuleHit, ms []provider.Member, cs []candidate) bool {
	if hit == nil || len(cs) == 0 {
		return false
	}
	led := ruleLed(hit, ms, cs)
	if led == "" || strings.HasPrefix(led, provider.GroupPrefix) {
		return false
	}
	return slices.ContainsFunc(membersNamed(led, ms), func(m provider.Member) bool { return ofMember(&cs[0], m) })
}

// ruleOrder is who a rule's request goes to before the group's others:
// the members it names, in order, then those the rules after it that
// match too name.
func ruleOrder(hit *RuleHit, ms []provider.Member) []provider.Member {
	out := ruleMembers(hit, ms)
	if hit == nil || hit.Use == "" {
		return out
	}
	for _, id := range hit.Then {
		out = append(out, membersNamed(id, ms)...)
	}
	return out
}

// ruleFirst puts first the keys or accounts of the members in ms that
// aren't resting nor signed out (signed_out.go), a member's before the
// next's and each's in the order they had; everyone else follows as they
// were, to fail over to. own is how many of ms are the rule's own members,
// ahead of the rules after it's. lead is the one in ms whose goes first, -1
// when none is ready.
func ruleFirst(ms []provider.Member, cs []candidate, pl planned, own int, home map[int]bool) (out []candidate, _ planned, lead int) {
	rank := func(i int) int {
		if !pl.order[i].fresh() || pl.order[i].SignedOut {
			return -1
		}
		at := slices.IndexFunc(ms, func(m provider.Member) bool { return ofMember(&cs[i], m) })
		if at < 0 {
			return -1
		}
		lo, hi := 0, own
		if at >= own {
			lo, hi = own, len(ms)
		}
		// the group in the group the rule names is one member here: its
		// models rank as the group's block, in the order the group's own
		// routing planned them, not the group's listed order — ranked
		// apart, a rotate group in the group was pinned to its first
		// member on every request the rule put it first (#2407). A model
		// it shares with a group ahead of it is homed into the named group
		// before planning (#12115), so it is in home too; one that wasn't
		// keeps its rank in the named group's (#2361).
		if len(ms[at].Path) > 1 && home[ms[at].At] {
			if first := slices.IndexFunc(ms[lo:hi], func(m provider.Member) bool { return m.ID == ms[at].ID && home[m.At] }); first >= 0 {
				return lo + first
			}
		}
		return at
	}
	idx := make([]int, len(cs))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		ra, rb := rank(a), rank(b)
		switch {
		case ra == rb:
			return 0
		case ra < 0:
			return 1
		case rb < 0:
			return -1
		}
		return ra - rb
	})
	lead = rank(idx[0])
	if lead < 0 {
		return cs, pl, -1
	}
	order := make([]Weighed, len(cs))
	out = make([]candidate, len(cs))
	for j, i := range idx {
		out[j], order[j] = cs[i], pl.order[i]
	}
	pl.order = order
	return out, pl, lead
}

// ruleOver puts a rule's members first, over whoever answered the
// conversation last as a turn begins. Within the turn the rule held (#1946),
// the one the turn stays on stays first while it is of the rule's member
// that goes first — the one it names or, that resting, the one a rule after
// it does — and the rule's other members follow it, ahead of the group's
// others, so a failure fails over within the member the rule chose before
// going outside it. One kept outside it, which took over when it failed,
// isn't held there: the turn goes back to the rule's member once one of it
// is ready again, its rest over.
func ruleOver(hit *RuleHit, ms []provider.Member, cs []candidate, pl planned, aff *Affinity, above []provider.Group) (out []candidate, plan planned) {
	defer func() { homeCands(out, ruleMembers(hit, ms), plan.order, above) }()
	if hit.UseEffort != "" {
		hit.members = ruleMembers(hit, ms)
	}
	kept := aff != nil && aff.Kept
	if hit.Held && kept && len(cs) > 1 {
		ordered := ruleOrder(hit, ms)
		ids := append(hit.uses(), hit.Then...)
		place := func(i int) int { // which of the rule's members cs[i] is of: Use 0, then More's, then the Then's
			for _, m := range ordered {
				if !ofMember(&cs[i], m) {
					continue
				}
				for j, id := range ids {
					if named(m, id) {
						return j
					}
				}
			}
			return -1
		}
		best := -1
		for i := range cs {
			if p := place(i); p >= 0 && pl.order[i].fresh() && !pl.order[i].SignedOut && (best < 0 || p < best) {
				best = p
			}
		}
		if p := place(0); best < 0 || p == best {
			// it stays: the rule's members after it, then the group's
			sub := pl
			sub.order = pl.order[1:]
			rest, sub, _ := ruleFirst(ordered, cs[1:], sub, len(ruleMembers(hit, ms)), homeAt(hit, ms))
			cs = append([]candidate{cs[0]}, rest...)
			pl.order = append([]Weighed{pl.order[0]}, sub.order...)
			if p >= 0 {
				// one of More is the rule's own: ready, though not Use
				hit.Unready = p > len(hit.More)
				if p > 0 {
					hit.Instead = ids[p]
				}
			} else {
				// one outside the rule has the turn, and none of the
				// rule's could take it back: as the turn's first said
				hit.Unready = true
			}
			return cs, pl
		}
	}
	was := cs[0]
	cs, pl, ok := applyRule(hit, ms, cs, pl)
	if ok && kept && cs[0].rest != was.rest {
		aff.Kept, aff.Why = false, "rule"
	}
	return cs, pl
}

// ruleEffort is the reasoning a rule asks its request for (#2633), fitted
// to the levels c's model has: that of the outermost group's rule naming
// one of c's members, as the turn's pick is the outermost group's. A
// member the group fails over to is asked it too (#3664): the effort is
// the turn's decision, so a provider that turns the request away doesn't
// leave the member it went to instead at the agent's own level — and a
// rule that names c wins over one it only fails over from. A nested
// group's rule decides for that group's members only, so a member of the
// outer group outside it isn't asked its effort (ms are the outer
// group's, each with the groups it is reached through). A model whose
// levels aren't known is asked as it would be without the rule: magpie
// can't tell it thinks. "" for none.
// A rule after it that only fails over (Then) asks nothing of its own:
// its member is asked the first rule's, as every other member is.
func ruleEffort(c *candidate, hit *RuleHit, nested []NestedRule, ms []provider.Member) string {
	hits := []*RuleHit{hit}
	for _, n := range nested {
		hits = append(hits, n.Rule)
	}
	within := func(group string) bool {
		return slices.ContainsFunc(ms, func(m provider.Member) bool { return ofMember(c, m) && slices.Contains(m.Groups(), group) })
	}
	asked := "" // the effort of the first rule with one, unless one names c
	for i, h := range hits {
		if h == nil || h.UseEffort == "" || i > 0 && !within(nested[i-1].Group) {
			continue
		}
		if asked == "" {
			asked = h.UseEffort
		}
		if slices.ContainsFunc(h.members, func(m provider.Member) bool { return ofMember(c, m) }) {
			asked = h.UseEffort
			break
		}
	}
	if asked == "" {
		return ""
	}
	levels := c.p.Efforts(c.model)
	if len(levels) == 0 {
		return ""
	}
	return fitLevel(asked, levels)
}

// homeCands sends the keys or accounts of the rule's members as the
// member the rule names has them: fast, its first token's wait and how long
// it is waited out, where a group ahead of it has the same model too
// (#2361), with the trace following that place. above are the groups the
// rule's own group is reached through, itself last, none for the group
// asked for: a nested group's rule has its members from that group down
// (Member.Below), so what they set of the two waits is above's when no
// group further in sets its own (Pluviophile on Discord).
// A trace row is written only where order has one for the candidate: a
// plan shorter than cs (none made) leaves the candidates homed, untraced.
func homeCands(cs []candidate, ms []provider.Member, order []Weighed, above []provider.Group) {
	for i := range cs {
		if j := slices.IndexFunc(ms, func(m provider.Member) bool { return ofMember(&cs[i], m) }); j >= 0 {
			m := ms[j]
			m.Via = slices.Concat(above, m.Via)
			cs[i].fast, cs[i].ultra = m.Fast, m.Ultra
			cs[i].firstToken, cs[i].patience = innerFirstToken(m), innerPatience(m)
			if i < len(order) {
				order[i].Via = m.Groups()
			}
		}
	}
}

// applyRule puts a rule's members first (ruleOrder) and says in the hit
// whether the one it names first leads, and who does when it doesn't; it
// reports whether any of them was ready.
func applyRule(hit *RuleHit, ms []provider.Member, cs []candidate, pl planned) ([]candidate, planned, bool) {
	ordered := ruleOrder(hit, ms)
	own := len(ruleMembers(hit, ms))
	lead := -1
	if len(ordered) > 0 && len(cs) > 0 {
		cs, pl, lead = ruleFirst(ordered, cs, pl, own, homeAt(hit, ms))
	}
	// ordered has the rule's own first (Use's, then More's), then those
	// of the rules after it
	hit.Unready = lead < 0 || lead >= own
	if lead >= 0 && !named(ordered[lead], hit.Use) {
		next := append(slices.Clone(hit.More), hit.Then...)
		hit.Instead = ordered[lead].ID
		if i := slices.IndexFunc(next, func(id string) bool { return named(ordered[lead], id) }); i >= 0 {
			hit.Instead = next[i]
		}
	}
	return cs, pl, lead >= 0
}

// ofMember reports whether a candidate is one of the member's keys or
// accounts: its rest is the provider's id, or that with the key ("#") or
// the account ("@") after it, for the member's model at the member's
// effort.
func ofMember(c *candidate, m provider.Member) bool {
	id := m.Provider.ID
	return c.model == m.Model && c.effort == m.Effort && slices.Equal(c.levels, m.Levels) && (c.rest == id || strings.HasPrefix(c.rest, id+"#") || strings.HasPrefix(c.rest, id+"@"))
}

// membersImageInput is whether a group request may carry images: when a
// member takes them it may (as the group's catalog entry says), and a
// request with an image goes to the members that see it, the others
// given it described or left out (#756). A rule's member first changes
// none of that: one that can't see is passed over for an image.
func membersImageInput(ms []provider.Member) *bool {
	var out *bool
	cat := provider.Served() // an unlisted member counts as much as the others
	for i, m := range ms {
		var in *bool
		for _, e := range cat {
			if e.Group == "" && e.Provider.ID == m.Provider.ID && e.Model == m.Model {
				in = e.ImageInput
				break
			}
		}
		if i == 0 {
			out = in
			continue
		}
		out = anyImageInput(out, in)
	}
	return out
}

// anyImageInput is provider's: one member that takes images is enough,
// both text-only is text-only, and otherwise it is unknown.
func anyImageInput(a, b *bool) *bool {
	if a != nil && *a {
		return a
	}
	if b != nil && *b {
		return b
	}
	if a != nil && b != nil {
		return a
	}
	return nil
}

// classifierHeld is the accounts g holds its classifier's calls to: its
// own (Group.Accounts), and, when the classifier is one of its members
// that names its account (Member.Account), that account — every one of
// them, when the model is a member once for each of several. The
// classifier's questions are the group's spend as much as its turns are
// (AWilsonPeng on X: GPT-6 Luna held to one of two ChatGPT accounts, its
// classifier its own member GPT-6-Luna · Codex, which asked on both). A
// group, as the classifier, holds itself to its own when it is asked.
//
// cl is the classifier asked, one of the group's (Group.Classifiers).
func classifierHeld(g provider.Group, ms []provider.Member, cl string) access.Identity {
	name := cmp.Or(g.Name, g.ID)
	who := access.Identity{}.HeldToGroup(name, g.Accounts)
	if provider.IsGroupRef(cl) {
		return who
	}
	p, model, ok := provider.Resolve(cl)
	if !ok {
		return who
	}
	var pinned []string
	for _, m := range ms {
		if m.Provider.ID != p.ID || m.Model != model {
			continue
		}
		if m.Account == "" {
			return who // on any account the group allows
		}
		pinned = append(pinned, m.Account)
	}
	return who.HeldToGroup(name, pinned)
}
