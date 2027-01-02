package gateway

// The routing trace: what routing did with each request, as it did it, for
// the Gateway view to play back. Every account or key in the order it was
// weighed and what put it there — the share of its allowance used and when
// that renews, the tokens it served lately, whose turn it was, why it
// rests — then each try, what it answered, and how long one that failed
// now sits out. It's recorded where the decisions are made, from the same
// values they are made with; nothing is worked out again afterwards.

import (
	"context"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// traceKeep is how many requests the trace keeps.
const traceKeep = 60

// Route is one request's way through routing.
// ModelMove is a stand-in that put a request on another model than the one
// it named: To, the model it went on (before a routing group's pick), and
// Why, a word the Routing page says it by. A Desktop's own call (desktopMove's
// reasons), Claude Code's tiers (movedClaudeTier, movedClassifier), an
// agent's configured stand-in (movedStandIn), Codex's last turn's model
// (movedCodexTurn), a T3 Code thread's side call on the thread's model
// (movedT3Thread) and Privacy's unmasked route (movedPrivacy). Without it
// a row read "asked for chatflowsai/claude-opus-5-5 → agentrouter" with
// nothing to say a title, not the user's turn, was put on the chat's model
// (Neo on Discord).
type ModelMove struct {
	To  string `json:"to"`
	Why string `json:"why"`
}

type Route struct {
	// CallerKey: the gateway key the request came with, by its id and the
	// name it had then, never its secret: a key held to a budget, models
	// or accounts is told the routes of its own requests alone
	// (sessionLatest, #1981), and the Routing page groups the requests by
	// key (acezan on Discord). None for a request without one.
	CallerKey     string `json:"callerKey,omitempty"`
	CallerKeyName string `json:"callerKeyName,omitempty"`
	// Client: the other computer the request came from (clientOf), by its
	// address and its name when known; none for one made on this
	// computer. The Routing page draws each computer's agent apart. The
	// trace is told to this computer alone (gatewayTrace).
	Client     string `json:"client,omitempty"`
	ClientName string `json:"clientName,omitempty"`
	// ClientFwd: the client the proxy at Client says it passed on (a
	// forwarding header's address, forwardedFor), which the Routing page
	// names the request by, as the proxy's word. Only shown: access and
	// limits are judged by Client.
	ClientFwd     string `json:"clientFwd,omitempty"`
	imageTurn     string
	imageCaller   string
	imageProvider string
	// turn: a request of an agent's turn, for the notification that it is
	// done (turns); dirOf, the folder its body says, read once as a turn
	// starts; tools, whether its reply called a tool; offFeed, it left
	// the trace unfinished (drop, trim) and the route-events feed was
	// told it went, so it hears no more of it
	turn    bool
	offFeed bool
	dirOf   func() string
	tools   *toolScan
	// window: the context window of the model the try under way went to,
	// known as it goes out, so a request still answering shows how full
	// its window is (livePrompt) and not only once it is done
	window        int
	Seq           int64            `json:"seq"` // the trace's count when it last changed
	ID            int64            `json:"id"`
	Time          time.Time        `json:"time"`
	Agent         string           `json:"agent"`
	AgentHost     string           `json:"agentHost,omitempty"`     // the app that ran this Codex turn (codexHostOf): t3code, claude
	ParentSession string           `json:"parentSession,omitempty"` // title helper's explicit originating chat; does not affect routing
	Session       string           `json:"session,omitempty"`       // the client's session id, never inferred from its model or account
	TitleLink     *TitleLink       `json:"titleLink,omitempty"`     // digests only; display evidence, never account affinity
	ParentMatched bool             `json:"parentMatched,omitempty"` // parent inferred for this view, not supplied by Codex
	Usage         []RouteUsage     `json:"usage,omitempty"`         // token tiers of billable tries; priced when read
	Kind          string           `json:"kind,omitempty"`          // what the call is for, as Call's
	For           *CallFor         `json:"for,omitempty"`           // the request it was made for, as Call's
	Model         string           `json:"model"`                   // as the agent asked
	Effort        string           `json:"effort,omitempty"`        // the reasoning the agent asked for; "" for none
	Persistent    bool             `json:"persistent,omitempty"`    // Effort's "disabled" was asked on Responses: Codex's Persistent (NamedLevels)
	Tier          string           `json:"tier,omitempty"`          // the service tier the agent asked for (bodyTier); "" for none
	Provider      string           `json:"provider"`                // the provider the model resolved to
	Group         *GroupRef        `json:"group,omitempty"`         // the routing group the agent asked for
	Rule          *RuleHit         `json:"rule,omitempty"`          // the group's rules for it, when it has any
	Dynamic       *DynamicDecision `json:"dynamic,omitempty"`       // dynamic routing decision, when the group routes dynamically
	SealedTask    bool             `json:"sealedTask,omitempty"`    // only ChatGPT accounts can read this subagent's task
	LeadAccount   string           `json:"leadAccount,omitempty"`   // the parent account put first for a sealed task
	// Compaction: the key or account that sealed the native compaction
	// the request carries (#1099); it goes to that one alone, or with a
	// ChatGPT account's, to the subscription's other ChatGPT accounts too
	// (#7384). Alone, Routing says so, not that it is the only one on for
	// the model (#2639)
	Compaction string `json:"compaction,omitempty"`
	// Subagent is a Codex, Claude Desktop or Antigravity CLI subagent's
	// request put on the model set for its subagents, or kept on the one
	// asked for and why
	Subagent *SubagentPick `json:"subagent,omitempty"`
	// Moved: the request was served on another model than Model names,
	// by one of magpie's stand-ins, and why (ModelMove); nil when it went
	// where it asked, or to a routing group by its name
	Moved *ModelMove `json:"moved,omitempty"`
	// Sub: the Claude Code subagent the request is of (subagentOf), whose
	// session header is its conversation's; "" for the conversation's own
	Sub string `json:"sub,omitempty"`
	// SubagentEffort is Desktop's configured effort. Tries keep the actual
	// level after member overrides and fitting to the model.
	SubagentEffort string `json:"subagentEffort,omitempty"`
	// SubagentID is the Claude Code subagent whose turn this is
	// (subagentTurnOf), the id the ledger's Subagent keeps too. Claude Code
	// names no kind for it, so Kind stays empty and the Routing page tags
	// it as Codex's subagents are.
	SubagentID string `json:"subagentId,omitempty"`
	// Nested: the rules of the groups in the group, down the way to the
	// one that went first, each as it decided
	Nested   []NestedRule `json:"nested,omitempty"`
	Affinity *Affinity    `json:"affinity,omitempty"` // its conversation, and whether it stayed put
	Pinned   string       `json:"pinned,omitempty"`   // the account AccountHeader named: only it was tried
	Order    []Weighed    `json:"order"`              // who was to try it, first first
	// Media: an image, a video, an embedding, a rerank or a recording,
	// weighed as those are (candidate.media): by the requests answered,
	// not the tokens, and by no speed, as nothing times them
	Media bool `json:"media,omitempty"`
	// Skydive: a session's offer, its accounts asked by their plans first
	// (skydiveOrder), whatever routing Order's rows say
	Skydive bool      `json:"skydive,omitempty"`
	Left    []Weighed `json:"left,omitempty"`
	Tries   []Try     `json:"tries"`
	// Masked: what masking swapped in the request before it went, nil
	// for nothing (noteMasked)
	Masked *Masked `json:"masked,omitempty"`
	// Unmasked: the project the user sends unmasked that the request is of,
	// the last two levels of its folder, when it went as written for it
	// (unmaskedProject)
	Unmasked string `json:"unmasked,omitempty"`
	Done     bool   `json:"done"`
	Status   int    `json:"status,omitempty"`
	Error    string `json:"error,omitempty"`
	// CapHeld: the one account magpie's own 429 held at the usage cap
	// set on it (Call.CapHeld), for the page to say in the reader's
	// language which window, its use and the cap, and where to change it
	CapHeld *Weighed `json:"capHeld,omitempty"`
	// Fail: why the failure the agent was told failed (toldFail), set
	// when it was an earlier try's than the last (Try.Earlier, or every
	// account after it passed over by a middleware): the request's row
	// pairs Status with it, not with the last try's own Fail (danzi002 on
	// Discord: an earlier account's 529 server_is_overloaded read
	// "529 · quota used up" beside the last account's usage limit)
	Fail string `json:"fail,omitempty"`
	// Canceled: the agent canceled the request before it was answered
	// (usage.CanceledBy). Its agent saw no error, so it isn't one of
	// the errors the page counts. Set as it is done, and as a day's
	// history is read, for a route kept before it was
	Canceled bool  `json:"canceled,omitempty"`
	Millis   int64 `json:"ms,omitempty"`
	Tokens   int   `json:"tokens,omitempty"`
	Output   int   `json:"out,omitempty"` // of Tokens, the reply's
	// Reasoning: of Output, the reply's reasoning, which its speed leaves
	// out (usage.DecodeOf)
	Reasoning int `json:"reasoning,omitempty"`
	// TTFT: ms from the request to its reply's first content (text,
	// reasoning or a tool call), FirstText to its first text, as Millis
	// counts: streamed replies only (#196)
	TTFT      int64 `json:"ttft,omitempty"`
	FirstText int64 `json:"firstText,omitempty"`
	// FirstReasoning: ms to the reply's first sign of reasoning, streamed or sealed (a reasoning delta, a reasoning item's or thinking block's start, or a sealed one's start once its reasoning streamed), or to its request going out when the stream didn't show the reasoning being written (firstToken.reasonedFrom); 0 for none.
	FirstReasoning  int64 `json:"firstReasoning,omitempty"`
	ReasoningHidden bool  `json:"reasoningHidden,omitempty"`
	// Flow: the ms its content took to come (Call.Flow)
	Flow int64 `json:"flow,omitempty"`
	// Sent: ms from the request to its answering try's request written
	// to the vendor, and of it Own magpie's, Retried the tries that
	// failed first, Queued waiting for a slot, as the usage record has
	// them (Record.Sent); the rest of Sent is connecting and sending
	Sent    int64 `json:"sent,omitempty"`
	Own     int64 `json:"own,omitempty"`
	Retried int64 `json:"retried,omitempty"`
	Queued  int64 `json:"queued,omitempty"`
	// Phase: "redact" while it is being masked and not yet done
	// (noteRedacting), so its row says masking rather than routing;
	// Masking: the ms of Own that went on masking it, all of it when Own
	// is unknown (maskingMs)
	Phase   string `json:"phase,omitempty"`
	Masking int64  `json:"masking,omitempty"`
	// Bytes, ContentAt and EstTok: the reply as it reaches the agent
	// (live.go), the bytes it has had, the epoch ms content last came, and
	// the output tokens estimated from it, 0 while its pair has no rate
	Bytes     int64 `json:"bytes,omitempty"`
	ContentAt int64 `json:"contentAt,omitempty"`
	EstTok    int   `json:"estTok,omitempty"`
	// LiveMs: the ms from the first of its content (text, reasoning or a
	// tool call) reaching the agent to the last, which EstTok came over:
	// the Routing page's live speed while it is out
	LiveMs int64 `json:"liveMs,omitempty"`
	// Held: the file name, in HeldDir, of the report saved of a request
	// magpie held too long before routing it and stopped (giveUp)
	Held string `json:"held,omitempty"`
	// Served: the model the reply says answered, as the last try has it;
	// Swapped: another than the one that try asked for; Routed: that try
	// asked another magpie's routing group, and Served is its member
	Served  string `json:"served,omitempty"`
	Swapped bool   `json:"swapped,omitempty"`
	Routed  bool   `json:"routed,omitempty"`
	// Upstream: the provider an aggregator said answered behind it
	Upstream string `json:"upstream,omitempty"`
	// Counted: the model the reply's usage says the request was counted
	// against, as the last try has it (Usage.Counted)
	Counted string `json:"counted,omitempty"`
	// Prompt: what the prompt held, part by part, and the window it went
	// into (prompt.go)
	Prompt *Prompt `json:"prompt,omitempty"`
	// Conv: the conversation a request without a session id is part of,
	// as a digest of its first user turn (conversationID)
	Conv string `json:"conv,omitempty"`
	// ResponseID: the id of the reply object actually released to the
	// client, as the client read it, set when the route is done. The agent
	// stores that id with the reply (dsh's replay state), so a request
	// whose agent keeps it can be found again after the fact even when its
	// conversation opening is one a fork copied (dshConvs)
	ResponseID string `json:"responseId,omitempty"`
	// LastConvs: the ids of the user messages the request's turn carries,
	// newest first (dshLastConvs): a dsh fork copies its source's opening,
	// so both answer the same Conv, and a request still answering has no
	// reply id yet. The turn's messages are what say which branch it is
	// of, as that branch's own file has them (sessions' TurnConvs, gui's
	// ownerLast). Only a live route needs them: the history keeps none
	// (saveRoute)
	LastConvs []string `json:"lastConvs,omitempty"`
	// Folder: the last two levels of the folder its agent says it works
	// in (shortFolder), never the whole path; a request that says none
	// takes its session's, as said last (#1068)
	Folder string `json:"folder,omitempty"`
	// Archive: "<date>/<id>", where the request archive keeps the call,
	// when it was on (Call.Archive), for the page to read its bodies back
	// once the recent calls have let them go
	Archive string `json:"archive,omitempty"`
}

// RouteUsage is one billable attempt's pricing inputs, kept in routing history.
// Its JSON keys also read the earlier history that stored full usage records.
type RouteUsage struct {
	ProviderKeyID string `json:"providerKeyId,omitempty"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	Input         int    `json:"in"`
	Output        int    `json:"out"`
	CacheRead     int    `json:"cache_read,omitempty"`
	CacheWrite    int    `json:"cache_write,omitempty"`
	Reasoning     int    `json:"reasoning,omitempty"`
	// CacheUnknown: the vendor counted no cache tokens, so the Routing
	// page shows no hit rate rather than 0% (Kiro, zeewell on X)
	CacheUnknown bool `json:"cache_unknown,omitempty"`
	// Credits is what the reply said the request cost in its plan's
	// credits (WorkBuddy's usage.credit, #2512), the Routing page's as
	// the Usage page's; nil when it said none (jiabubu on Discord)
	Credits *float64 `json:"credits,omitempty"`
	// Tier and TierServed: the service tier the try went out at and the
	// one its reply said it ran at, as the ledger's row has them
	// (usage.Record.TierSent, TierServed): a Fast or Ultrafast call costs
	// more on the Routing page too (FunnyPartMent on X)
	Tier       string `json:"tier,omitempty"`
	TierServed string `json:"tierServed,omitempty"`
}

// PricingRecord lets the routing view reuse the ledger's effective prices,
// at at, the request's time: a tier whose rate changes on a date is priced
// at its day's (catalog.TierTimes).
func (u RouteUsage) PricingRecord(at time.Time) usage.Record {
	return usage.Record{Time: at, Provider: u.Provider, ProviderKeyID: u.ProviderKeyID, Model: u.Model, Input: u.Input,
		Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Reasoning: u.Reasoning,
		TierSent: u.Tier, TierServed: u.TierServed}
}

// GroupRef is the routing group a request asked for.
type GroupRef struct {
	ID string `json:"id"`
	// Ref: the id agents pick it by (provider.Group.Ref), auto/<model>
	// for a group magpie found, which the Routing page names it by
	Ref      string   `json:"ref,omitempty"`
	Name     string   `json:"name"`
	Routing  string   `json:"routing"`
	Affinity string   `json:"affinity"`
	Auto     bool     `json:"auto,omitempty"`
	Sink     bool     `json:"sink,omitempty"` // provider.Group.Sink, as it applies
	Members  []string `json:"members"`        // those ready, as provider/model[:effort][#account]
	// Subs: the groups in the group, at any depth, outermost first
	Subs []SubGroup `json:"subs,omitempty"`
	// Via: for each of Members, the groups in the group it is of, as
	// "fast>cheap" ("" for the group's own), when it has groups in it
	Via []string `json:"via,omitempty"`
	// Fast: those of Members sent in their vendor's fast mode
	Fast []string `json:"fast,omitempty"`
	// Paused: the models a pause rule left out of the request, so not in
	// Members (provider.PausedOut)
	Paused []provider.Paused `json:"paused,omitempty"`
	// RuleOnly: the models kept for the group's rules, none of which sent
	// them the request, so not in Members (provider.RuleOnlyOut)
	RuleOnly []provider.RuleOnly `json:"ruleOnly,omitempty"`
}

// SubGroup is a routing group in the group a request asked for.
type SubGroup struct {
	ID      string `json:"id"`
	Ref     string `json:"ref,omitempty"` // as GroupRef's
	Name    string `json:"name"`
	Routing string `json:"routing"`
	In      string `json:"in"`              // the group it is in
	Rules   int    `json:"rules,omitempty"` // how many rules it has
}

// NestedRule is a group in the group's rules, as they decided.
type NestedRule struct {
	Group string   `json:"group"`
	Name  string   `json:"name"`
	Rule  *RuleHit `json:"rule"`
}

// groupRef is the trace's g, with its models ms.
func groupRef(g provider.Group, ms []provider.Member) *GroupRef {
	ref := &GroupRef{ID: g.ID, Ref: g.Ref(), Name: g.Name, Routing: g.Routing, Affinity: g.Affinity, Auto: g.Auto, Sink: sinks(g.Sinks(), g.Routing)}
	// Shared places keep groups with no model unique to them in the trace
	places := slices.Clone(ms)
	for _, m := range ms {
		member := m.Spelled()
		if m.Account != "" {
			_, account, _ := strings.Cut(m.Account, "/")
			member = provider.WithMemberAccount(member, account)
		}
		ref.Members = append(ref.Members, member)
		if m.Fast {
			ref.Fast = append(ref.Fast, ref.Members[len(ref.Members)-1])
		}
		ref.Via = append(ref.Via, strings.Join(m.Groups(), ">"))
		places = append(places, m.Also...)
	}
	slices.SortStableFunc(places, func(a, b provider.Member) int { return a.At - b.At })
	seen := map[string]bool{}
	for _, m := range places {
		in := g.ID
		for _, v := range m.Via {
			if !seen[v.ID] {
				seen[v.ID] = true
				ref.Subs = append(ref.Subs, SubGroup{ID: v.ID, Ref: v.Ref(), Name: v.Name, Routing: v.Routing, In: in, Rules: len(v.Rules)})
			}
			in = v.ID
		}
	}
	if len(ref.Subs) == 0 {
		ref.Via = nil
	}
	return ref
}

// SeatPrice is what a weighed one's model costs on it at the request's
// time, as Cheapest first went by it: a million tokens each, in the
// catalog's dollars, Peak when that is its vendor's peak-hour price.
type SeatPrice struct {
	Input     float64 `json:"input"`
	Output    float64 `json:"output"`
	CacheRead float64 `json:"cacheRead,omitempty"`
	Peak      bool    `json:"peak,omitempty"`
	// a media request's: Each is a Unit's price ("image", "megapixel",
	// "second", "minute", or a million "character"s or "token"s) when it
	// isn't priced by the token of text, Free when its model is said to
	// cost nothing there
	Unit string  `json:"unit,omitempty"`
	Each float64 `json:"each,omitempty"`
	Free bool    `json:"free,omitempty"`
}

// Weighed is one account or key as routing weighed it.
type Weighed struct {
	ID       string  `json:"id"` // what rests after a failure
	Provider string  `json:"provider"`
	Name     string  `json:"name"` // the provider's
	Icon     string  `json:"icon,omitempty"`
	Preset   string  `json:"preset,omitempty"`
	Who      string  `json:"who,omitempty"`  // the account, or the key's name or its masked self
	User     string  `json:"user,omitempty"` // whose a seat Who names by what it is ("Codex's own sign-in"): its Usage card's user
	Kind     string  `json:"kind"`           // "account", "key", or "provider" when it has one
	Agent    string  `json:"agent,omitempty"`
	Plan     string  `json:"plan,omitempty"`
	Model    string  `json:"model"`
	Fixed    string  `json:"fixed,omitempty"` // the effort the group's member it is of is fixed at
	Fast     bool    `json:"fast,omitempty"`  // the group's member it is of is sent fast
	Ultra    bool    `json:"ultra,omitempty"` // and Ultrafast, where the account offers it (Group.Ultra, an Ultrafast pick)
	Routing  string  `json:"routing"`         // its provider's: "", order, rotate, usage
	Fallback bool    `json:"fallback,omitempty"`
	Shared   bool    `json:"shared,omitempty"` // its provider has more than one on
	Known    bool    `json:"known,omitempty"`  // the vendor said what the account has left
	Learns   bool    `json:"learns,omitempty"` // not known, but its answer will tell
	Used     float64 `json:"used"`             // share of the allowance counting the model, used
	// WeekLow: Used is at 90% or more for its week alone, so Smart and Use
	// before expiry keep it with those that have room rather than for
	// last (routes.Seat.WeekLow); false under another routing
	WeekLow bool `json:"weekLow,omitempty"`
	// Amount of Limit in Unit: the count that share is of, when the
	// vendor counts it so (WorkBuddy's credits, #659)
	Amount float64 `json:"amount,omitempty"`
	Limit  float64 `json:"limit,omitempty"`
	Unit   string  `json:"unit,omitempty"`
	// Balance is a prepaid wallet's left in Unit (left.bal, #3950): the
	// Routing page tells the figure, not a share
	Balance *float64    `json:"balance,omitempty"`
	Renews  []time.Time `json:"renews,omitempty"` // when those windows renew, the biggest first
	// Soon is Renews as Smart sorted by them (left.soon,
	// Allowance.Renewal): a credit pack's end where it comes before its
	// window's reset, an auto-used reset, a window not started taken to
	// run its span from now. Lapse is when the soonest credits left are
	// lost (left.lapse), Smart's tie-break: the Routing page tells the
	// order by these, the keys it was sorted by (#5646)
	Soon     []time.Time       `json:"soon,omitempty"`
	Lapse    *time.Time        `json:"lapse,omitempty"`
	Pace     float64           `json:"pace,omitempty"`     // remaining allowance per hour until its window resets
	Due      *time.Time        `json:"due,omitempty"`      // when the allowance window used for pace resets
	Tokens   float64           `json:"tokens,omitempty"`   // least used: tokens it served lately
	Calls    *float64          `json:"calls,omitempty"`    // least used, of a media request: those it answered lately, none being a 0 told
	Free     bool              `json:"free,omitempty"`     // its model costs nothing there (free first)
	Expires  *time.Time        `json:"expires,omitempty"`  // free quota by expiry: when a free one's quota is first lost (free, then cheapest: a paid one's too)
	LateTTFT float64           `json:"lateTtft,omitempty"` // speed first: its ms to the first token lately, 0 if not measured (speed.go)
	LateTPS  float64           `json:"lateTps,omitempty"`  // speed first: its tokens a second lately, 0 if not told
	LateUp   float64           `json:"lateUp,omitempty"`   // speed first: its upload's bytes a second lately, where this request's size counted (uploadOf)
	Price    *SeatPrice        `json:"price,omitempty"`    // cheapest first: what its model costs on it now, nil if not known
	Context  int               `json:"context,omitempty"`  // small context first: its model's context window there, 0 if not known
	Turn     bool              `json:"turn,omitempty"`     // in turn: it was this one's turn
	Fit      int               `json:"fit,omitempty"`      // keyFit
	Speaks   provider.Protocol `json:"speaks,omitempty"`   // a key made for one protocol only
	Rest     *Rest             `json:"rest,omitempty"`     // resting after a failure, when the request came
	Unlisted bool              `json:"unlisted,omitempty"`
	// UseFirst: its provider is set to be used first, which Smart puts
	// ahead of the other providers' (provider.Provider.UseFirst)
	UseFirst bool `json:"useFirst,omitempty"`
	// Window: left out as the request is longer than this, its model's
	// context window (roomy), unless every one with room is out of its
	// allowance (#3749)
	Window int `json:"window,omitempty"`
	// DueBy: "reset" when Due is when an auto-used Codex reset about to
	// run out starts the windows again, sooner than they renew (#717);
	// "expiry" when it is when credits in them expire, sooner than they
	// renew (Allowance.Pace); "short" when it is when a short window
	// beside the week renews, whose share left (DueLeft) caps what of the
	// week can be spent before then (Allowance.PaceShort)
	DueBy   string  `json:"dueBy,omitempty"`
	DueLeft float64 `json:"dueLeft,omitempty"`
	// Unreached: how many of Renews' windows, the biggest first, Smart
	// passes over, as what they have left can't be used up before they
	// renew unless the next one's is used first: the next one ranks it
	// (left.unreached, #5639)
	Unreached int `json:"unreached,omitempty"`
	// Restarts: when that reset starts them again, set when it is sooner
	// than its biggest window renews — Smart goes by it then (#718)
	Restarts *time.Time `json:"restarts,omitempty"`
	// Barred: left out as the user set it not to serve the model, its
	// own list of models leaving it out (#474)
	Barred bool `json:"barred,omitempty"`
	// StandIn: left out as its provider never takes another model's
	// request (provider.NoStandIn), and a provider not so marked was
	// planned before it (standInsOut)
	StandIn bool `json:"standIn,omitempty"`
	// Held: left out as the gateway key asking may not use its account or
	// key (#905), or a routing group it was reached through is held to
	// other accounts (Group.Accounts): HeldBy names that group
	Held   bool   `json:"held,omitempty"`
	HeldBy string `json:"heldBy,omitempty"`
	// HeldOwn: HeldBy's group names this model on another account of
	// its provider (Member.Account, EastonXvii on X), rather than holding
	// the whole group to some
	HeldOwn bool `json:"heldOwn,omitempty"`
	// Capped: left out as held at the usage cap the user set on the
	// account, this cap in percent; Used is then its fullest window's
	// share, CapBack when the last window at or past it renews
	Capped int `json:"capped,omitempty"`
	// CapShare: Capped with its decimal, where the cap has one (99.9,
	// dzxx on Discord); Capped is then its whole percent, rounded down
	// and never below 1, as routing history an older magpie reads keeps
	// it a whole number (traceCap)
	CapShare float64    `json:"capShare,omitempty"`
	CapBack  *time.Time `json:"capBack,omitempty"`
	// CapTurn: held short of Capped, as its next turn is taken to spend
	// this many points (nearCapHeld)
	CapTurn float64 `json:"capTurn,omitempty"`
	// CapAhead: of CapTurn, what its turns no reading has yet are taken
	// to spend (turnSpends.ahead)
	CapAhead float64 `json:"capAhead,omitempty"`
	// CapAmount: held (Capped) at a window's fixed amount of its own unit
	// rather than a share: CapCount of it used, in CapUnit
	CapAmount float64 `json:"capAmount,omitempty"`
	CapCount  float64 `json:"capCount,omitempty"`
	CapUnit   string  `json:"capUnit,omitempty"`
	// CapWindow: the window that holds it (Capped), as its vendor names
	// it; CapOwn when the cap there is that window's own, set on its
	// meter, not the account's Usage cap. CapSpends: what the account
	// is set to spend past its vendor's 100% ("credits", "extra usage"),
	// which a cap below 100 holds it before (zwm_vincent on X)
	CapWindow string `json:"capWindow,omitempty"`
	CapOwn    bool   `json:"capOwn,omitempty"`
	CapSpends string `json:"capSpends,omitempty"`
	// CapPace: held as CapWindow is kept to its pace and more of it is
	// used than is free so far (provider/cap_pace.go): Capped is then the
	// share of it that is, CapBack when more is
	CapPace bool `json:"capPace,omitempty"`
	// CapSome: the cap that holds it stops the models the user chose, this
	// one among them, and the account goes on for its others
	// (provider/cap_models.go)
	CapSome bool `json:"capSome,omitempty"`
	// PastCap: at or past the usage cap set on it, and not held there as
	// the request is one the caps don't hold, Claude Code's auto mode
	// check (capsPass, maoye_eth on X)
	PastCap bool `json:"pastCap,omitempty"`
	// NoCredits: held at 100% (Capped), a Codex account the user set not
	// to spend its credits once its allowance is used up
	NoCredits bool `json:"noCredits,omitempty"`
	// CreditsLeft: beside NoCredits, its last reading says it still holds
	// credits, which only that setting keeps from being spent. For the
	// answer on this computer only: the record isn't written it, as a
	// gateway key's holder can read that
	CreditsLeft bool `json:"-"`
	// ExtraUsage: beside NoCredits, a Claude account held so as it is set
	// not to spend extra usage, or its extra usage is at the cap set on
	// its Usage credits (provider.ClaudeExtraUsage)
	ExtraUsage bool `json:"extraUsage,omitempty"`
	// Wallet: beside NoCredits, a plugin's account held so as it isn't let
	// spend its vendor's wallet balance past the plan, Open Design's
	// (provider.HoldsWallet)
	Wallet bool `json:"wallet,omitempty"`
	// Unread: held (Capped) by a careful provider as its usage can't be
	// told, why: not read yet, the read failed, or too old near its cap
	// (provider.Provider.CapCareful)
	Unread string `json:"unread,omitempty"`
	// SpendCap: held (Capped, at 100) as the key has spent the spend cap
	// set on it, in USD: Spent of it over SpendPeriod (day, month or
	// total, counted from SpendSince). SpendAmount and SpendCur are the
	// cap as the user typed it and its currency, a cap set in yuan told in
	// yuan; SpendRate is the yuan a dollar counted at.
	SpendCap    float64    `json:"spendCap,omitempty"`
	Spent       float64    `json:"spent,omitempty"`
	SpendPeriod string     `json:"spendPeriod,omitempty"`
	SpendSince  *time.Time `json:"spendSince,omitempty"`
	SpendAmount float64    `json:"spendAmount,omitempty"`
	SpendCur    string     `json:"spendCur,omitempty"`
	SpendRate   float64    `json:"spendRate,omitempty"`
	// Budget: the SpendCap is the provider's budget for SpendPeriod (day,
	// week or month, #1410), not a key's; SpendFlight is what its
	// requests under way are held at besides Spent
	Budget      bool    `json:"budget,omitempty"`
	SpendFlight float64 `json:"spendFlight,omitempty"`
	// SpendUnread: why what the key or the provider spent can't be told,
	// so it is held rather than guessed: which file of the usage log can't
	// be read
	SpendUnread string `json:"spendUnread,omitempty"`
	// BudgetTokens: the Budget is one of tokens (SpendCap 0): TokensUsed
	// of BudgetTokens over SpendPeriod, TokensFlight held by requests
	// under way, BudgetCacheReads that cache reads count
	BudgetTokens     int64 `json:"budgetTokens,omitempty"`
	TokensUsed       int64 `json:"tokensUsed,omitempty"`
	TokensFlight     int64 `json:"tokensFlight,omitempty"`
	BudgetCacheReads bool  `json:"budgetCacheReads,omitempty"`
	// Credits: an account that goes on past its allowance on its credits
	// (spendsCredits: a Codex account let spend them, a plugin's holding a
	// trial's): all but used up, it still answers, and goes before those
	// used up with nothing to go on with
	Credits bool `json:"credits,omitempty"`
	// CreditsLast: such an account, on its credits now, tried after every
	// candidate not on its credits: a Codex account the user set to spend
	// them only after everything else (restLast), or a plugin's, after its
	// provider's other accounts (creditsBehind)
	CreditsLast bool `json:"creditsLast,omitempty"`
	// SignedOut: an account its own code marks signed out
	// (provider.SignedOut), tried after every other candidate (restLast)
	SignedOut bool `json:"signedOut,omitempty"`
	// SessionsFull: its provider's Sessions at once, when this request, new
	// to it, was passed over as it served that many already; SessionsFree is
	// when the first of them will have been idle long enough to give its
	// place up, nil while each has a request out (saidSessionsFull)
	SessionsFull int        `json:"sessionsFull,omitempty"`
	SessionsFree *time.Time `json:"sessionsFree,omitempty"`
	// WindowFull: its provider's requests in WindowMinutes, when it has been
	// sent that many: tried after every ready candidate until WindowFree,
	// when a quarter of them are free again (restLast, request_window.go)
	WindowFull    int        `json:"windowFull,omitempty"`
	WindowMinutes int        `json:"windowMinutes,omitempty"`
	WindowFree    *time.Time `json:"windowFree,omitempty"`
	// Busy: the load its plugin reported for the model, a percent over
	// the user's settings.BusyLoad, so it was tried after every ready
	// candidate that isn't (restLast)
	Busy float64 `json:"busy,omitempty"`
	// CreditsFirst: such an account (Credits) the user set to spend its
	// credits before another account: all but used up, it keeps its
	// place, new conversations and kept ones included
	CreditsFirst bool `json:"creditsFirst,omitempty"`
	// Rank: its place in its provider's own list of accounts or keys, the
	// order the provider's page shows and a drag sets (#217); routing may
	// weigh them in another
	Rank int `json:"rank,omitempty"`
	// Aside: a key made for another protocol than the keys routed over,
	// tried only after them
	Aside bool `json:"aside,omitempty"`
	// Refused: it turned this conversation away earlier (refusedConvs),
	// so it is tried only after the others
	Refused bool `json:"refused,omitempty"`
	// Reserve: an account or key held back, its provider's accounts at
	// once (provider.AtOnce, this many) taken by those before it in the
	// user's order: tried, aside, only after they all failed
	Reserve int `json:"reserve,omitempty"`
	// NoURL: its keys are all set to this protocol, which its provider has
	// no URL for, so it was tried on the URLs it has (#1702)
	NoURL provider.Protocol `json:"noURL,omitempty"`
	// Via: the groups in the group it is of, outermost first, when it is
	// of a group in the group asked for
	Via []string `json:"via,omitempty"`
	// UsedRenews: when the window Used is the share of renews, apart
	// from Renews' biggest first: a row says the two together, so of one
	// window, a Factory account's week and not its month (#1778)
	UsedRenews *time.Time `json:"usedRenews,omitempty"`
	// UsedWindow: the name of the window Used is the share of, when more
	// than one counts the model: the row says it with the share, so a
	// week's 41% isn't read as the five hours' (Wing8Aqua on X)
	UsedWindow string `json:"usedWindow,omitempty"`
	// Sunk: when it was rate limited with quota left, sending it to the
	// back of an order that sinks (sink.go); nil when it didn't, or the
	// order doesn't sink
	Sunk *time.Time `json:"sunk,omitempty"`
	// PlanPeak: when the peak hours of its plan end, in which a call
	// counts against its allowance at a higher rate, sending it behind the
	// group's members of the same model on another plan (peak.go); nil when
	// it isn't in them or wasn't moved
	PlanPeak *time.Time `json:"planPeak,omitempty"`
	// AccountID is the stable account or key id a group member can pin,
	// kept apart from Who's current name so same-model members stay distinct.
	AccountID string `json:"accountId,omitempty"`
	// barredAccount: a Barred row's provider and account or key id
	// (barredOf), for a group's 403 to tell those it may use
	// (groupBarredError, #8603); not in the trace
	barredAccount [2]string
	// groupMay: a Barred row that passed a routing group's hold
	// (planLevel), so one the group may use (groupsHeldError, #8603)
	groupMay bool
}

// Try is one candidate trying the request.
type Try struct {
	ID     string `json:"id"`
	Model  string `json:"model,omitempty"`  // the model it was asked for: a group's members may share a provider's keys
	Effort string `json:"effort,omitempty"` // the reasoning it was sent at, fitted to its model's levels; "" for none
	Picked bool   `json:"picked,omitempty"` // Effort is the turn's pick, in place of the agent's
	// Fixed: the effort the group's member it went to is fixed at, which
	// Effort is (fitted to the model's levels) whatever was asked
	Fixed string `json:"fixed,omitempty"`
	// RuleEffort: the reasoning the group's rule asks the member for
	// (Rule.UseEffort, #2633), which Effort is whatever was asked
	RuleEffort string `json:"ruleEffort,omitempty"`
	// MappedFrom: the level asked for, which the group's member it went
	// to sends Effort in place of (Group.EffortMaps)
	MappedFrom string    `json:"mappedFrom,omitempty"`
	Fast       bool      `json:"fast,omitempty"` // sent in its vendor's fast mode, as the group's member it went to is
	Start      time.Time `json:"start"`
	Done       bool      `json:"done"`
	Status     int       `json:"status,omitempty"`
	Millis     int64     `json:"ms,omitempty"`
	// TTFT: ms from Start to its reply's first content, FirstText to its
	// first text, when it streamed any (#196)
	TTFT      int64 `json:"ttft,omitempty"`
	FirstText int64 `json:"firstText,omitempty"`
	// firstMs: ms from Start to the first content, as it came, while the
	// try still streams (firstContent); the route-events feed's alone,
	// TTFT being told once the try is done
	firstMs int64
	// SentBy: what sent its request to the vendor when magpie's own
	// client didn't, so it has no Net and the Routing page says why
	// (sentBy)
	SentBy string `json:"sentBy,omitempty"`
	// Entry: how Claude Code ran a Claude subscription's request, "tui" for
	// its interactive mode or "print" for claude -p, whose cost to the
	// plan differs; EntryWhy is claudePrint's code for why it was -p
	// (claude_entry.go). "" for a try that ran no Claude Code.
	Entry    string `json:"entry,omitempty"`
	EntryWhy string `json:"entryWhy,omitempty"`
	// FirstReasoning: ms to the reply's first sign of reasoning, streamed or sealed (a reasoning delta, a reasoning item's or thinking block's start, or a sealed one's start once its reasoning streamed), or to its request going out when the stream didn't show the reasoning being written (firstToken.reasonedFrom); 0 for none.
	FirstReasoning  int64 `json:"firstReasoning,omitempty"`
	ReasoningHidden bool  `json:"reasoningHidden,omitempty"`
	// Flow: the ms its content took to come (Call.Flow)
	Flow int64 `json:"flow,omitempty"`
	// Served: the model its reply said answered, when it named one;
	// Swapped: another model than Model, not just its dated name; Routed:
	// Model is another magpie's routing group, and Served the member it
	// routed to (usage.GroupRouted)
	Served  string `json:"served,omitempty"`
	Swapped bool   `json:"swapped,omitempty"`
	Routed  bool   `json:"routed,omitempty"`
	// Wire: the model id it went out to the vendor under, when that is
	// another than Model (usage.Record.Wire): a name the user gave the
	// model upstream, or the variant a plugin picked
	Wire string `json:"wire,omitempty"`
	// Upstream: the provider an aggregator said answered behind it
	// (OpenRouter's DeepInfra, Novita …)
	Upstream string `json:"upstream,omitempty"`
	// Remote: what a Remote magpie that answered it said of its own
	// routing: the member there, and its route's id (remote_route.go)
	Remote *RemoteRoute `json:"remote,omitempty"`
	// Counted: the model its reply's usage says the request was counted
	// against, when that names one (Usage.Counted)
	Counted string `json:"counted,omitempty"`
	// Pin: the upstream the try asked the Cline API to serve it from
	// (provider.ClinePassAsked), "" when it asked for none
	Pin string `json:"pin,omitempty"`
	// Tier: the service tier it went out at, once a fast pick or an
	// account without Ultrafast had changed it; TierServed: the one its
	// reply said it ran at, when it said one (#1784)
	Tier       string `json:"tier,omitempty"`
	TierServed string `json:"tierServed,omitempty"`
	Fail       string `json:"fail,omitempty"` // why it failed, as rest tells it
	Error      string `json:"error,omitempty"`
	// Reviewed: what the group's reviewer made of the answer
	// (provider.Group.Review): "approved", "redo" (sent back, Error says
	// why) or "unreviewed" (the reviewer couldn't be asked, and it went
	// as it was); "" when it wasn't read
	Reviewed string `json:"reviewed,omitempty"`
	Rest     *Rest  `json:"rest,omitempty"`  // how long it now sits out; none when it was the last to try
	Again    int64  `json:"again,omitempty"` // ms waited before it was tried again, the last one left
	// Passed: it failed with others left, and its provider passes errors
	// to the agent as they come (provider.Provider.PassErrors): nobody
	// else was asked and nobody rests for that setting, whatever the
	// error was
	Passed bool `json:"passed,omitempty"`
	// Kept: Again was waited though others were left, because the
	// conversation is kept on this one for what its vendor cached of it,
	// so it is asked once more before it moves (keptAgain, jiabubu)
	Kept bool `json:"kept,omitempty"`
	// Replan: every member had failed in a way that passes, so after
	// Again the Replan of them that may answer by then were asked again,
	// in turn, within the group's Patience (seconds) for the request
	// (#1418)
	Replan   int `json:"replan,omitempty"`
	Patience int `json:"patience,omitempty"`
	// Gone: the agent canceled the request in the pause Again was to be
	// waited, so nobody was asked again (#1894: the Routing page's story
	// otherwise ended on "tried again in 1s", a retry that never came)
	Gone bool `json:"gone,omitempty"`
	// Earlier: the last try, its allowance run out, whose error the agent
	// wasn't told: it got the first failure before it that wasn't an
	// allowance's (Discord, waroy). Or a member left out as too small,
	// asked as the last resort, that failed otherwise than as too small:
	// the agent got the failure that had it asked (#7367). Whether a try
	// went on is the next try in Tries, which is appended only as it is
	// asked (#2281)
	Earlier bool `json:"earlier,omitempty"`
	// errType: the kind of error the failure's body named (Usage.ErrType),
	// kept for the one told in place of a later try's (Earlier), so the
	// row's kind is that failure's and not the later try's
	errType string
	// Queued: ms it waited for one of its key's or account's slots, the
	// provider's MaxConcurrency out already (concurrency.go), or for the
	// account's one turn near its usage cap (cap_near.go, #10763)
	Queued int64 `json:"queued,omitempty"`
	// Net: where its time went up to its reply's first byte (TryNet)
	Net *TryNet `json:"net,omitempty"`
	// Reset: its week used up and nobody else left, one of the account's
	// Codex resets was spent by itself (the user's setting) — on Who, and
	// what spending it did — and the request asked again
	Reset *AutoReset `json:"reset,omitempty"`
	// Credits: a Codex account that holds credits, refused as out of its
	// allowance, was asked again at once, for the vendor to spend its
	// credits on the turn (creditsAgain)
	Credits bool `json:"credits,omitempty"`
	// Auto: the models Copilot's Auto picked for it, in turn — where each
	// pick came from and Copilot's refusal of it — Model being "auto"
	Auto []provider.AutoPick `json:"auto,omitempty"`
}

// AutoReset is a Codex reset spent by itself, on Who's account. (Claude's
// resets were taken out in 9bf6d4352 and aren't coming back: reading or
// spending one means magpie calling Anthropic with the account's token,
// #1972.)
type AutoReset struct {
	Who   string `json:"who"`
	Text  string `json:"text"`
	Agent string `json:"agent,omitempty"` // the account's agent, as Account.Agent has it
}

type planned struct {
	order, left []Weighed
	// held: the accounts left out (in left) as they won't spend their
	// credits, for one that spends its resets by itself to spend one
	held []candidate
	// capped: the accounts left out (in left) as they are past the usage
	// cap set on them, for a conversation that stays strictly on one to
	// go on there (provider.AffinityStrict, #1797)
	capped []candidate
	// unlisted: the accounts left out (in left) as their own list lacks
	// the model, their rows beside them in unlistedW, kept for the
	// checkpoint narrowing: the one that sealed a conversation's compaction
	// is tried for it as the last resort an account whose list lacks the
	// model is, though no other can read it
	unlisted  []candidate
	unlistedW []Weighed
	// routing, when grouped, is the routing a group was planned by: its
	// own, or the calling key's (keyRouted)
	routing string
	grouped bool
	// dry: planned for a preview (PlanGroup), every pool's state left as
	// it was
	dry bool
	// turned: the pools routed in turn or by weight that the request took
	// its turn in already, for a group planned a second time in it
	// (replanMovedGroups) to take it anew (turnOf)
	turned []string
	// media, decides, size: what the request is, as each candidate has it
	media, decides bool
	size           int
}

// shown is the account or key w is of as a message names it: an account
// by the name the user gave it (AccountShownOf), a key as Who has it
// (KeyShown). Who stays the account's own: it is matched.
func (w Weighed) shown() string {
	if w.Kind == "account" && w.Who != "" {
		return provider.AccountShownOf(w.Provider, w.Who)
	}
	return w.Who
}

func weighed(c candidate, p provider.Provider, wg weighing, fallback bool, from provider.Protocol) Weighed {
	return weighedAt(&c, &p, &wg, fallback, from)
}

// weighedAt is weighed without a copy of each: 4.5 KB on the stack of
// every caller.
func weighedAt(c *candidate, p *provider.Provider, wg *weighing, fallback bool, from provider.Protocol) Weighed {
	w := Weighed{ID: c.rest, Provider: p.ID, Name: p.Name, Icon: p.Icon, Preset: p.Preset, Model: c.model, Fixed: c.effort, Fast: c.fast, Ultra: c.fast && c.ultra,
		Routing: p.Routing, Fallback: fallback, Shared: c.rest != p.ID, Rank: c.rank, NoURL: c.noURL, Reserve: c.reserve, UseFirst: c.p.UseFirst, PastCap: c.pastCap}
	switch {
	case c.p.Account != nil:
		w.Kind, w.Who, w.Agent, w.Plan = "account", c.p.Account.User, c.p.Account.Agent, c.p.Account.Plan
		if w.Agent == "plugin" {
			// a plugin's account is told as its provider's: a moved Grok's
			// plan reads as the built-in's did
			w.Agent = c.p.ID
		}
	case c.rest != p.ID:
		w.Kind, w.Who = "key", provider.KeyShown(c.p.KeyName, c.p.Key)
		w.Fit, w.Speaks = keyFit(&c.p, c.model, from), c.p.KeyProtocol
	default:
		w.Kind = "provider"
	}
	if c.p.Account != nil || c.p.Key != "" {
		w.AccountID = c.p.AccountID()
	}
	if l, ok := wg.lefts[c.allowanceKey()]; ok {
		w.Known, w.Used, w.Renews, w.Pace, w.Credits, w.CreditsFirst = true, l.used, l.renews, l.pace, l.credits, l.first
		w.CreditsLast = wg.behind[c.rest]
		w.Unreached, w.Soon = l.unreached, l.soon
		if !l.lapse.IsZero() {
			lp := l.lapse
			w.Lapse = &lp
		}
		w.WeekLow = l.weekLow && keepsWeek(p.Routing)
		if !l.fullest.IsZero() {
			ur := l.fullest
			w.UsedRenews = &ur
		}
		w.UsedWindow = l.fullestName
		if l.of > 0 {
			w.Amount, w.Limit, w.Unit = l.amount, l.of, l.unit
		}
		if l.balIn != "" {
			b := l.bal
			w.Balance, w.Unit = &b, l.balUnit
		}
		if !l.due.IsZero() {
			due := l.due
			w.Due = &due
			switch {
			case l.dueRestart:
				w.DueBy = "reset"
			case l.dueExpiry:
				w.DueBy = "expiry"
			case l.dueShort:
				w.DueBy, w.DueLeft = "short", l.dueLeft
			}
		}
		if rs := l.restarts; !rs.IsZero() && len(l.soon) > 0 && rs.Equal(l.soon[0]) {
			w.Restarts = &rs
		}
	} else if wg.lefts != nil {
		w.Learns = learns(c, wg.lefts)
	}
	if wg.tokens != nil {
		w.Tokens = wg.tokens[c.rest]
	}
	if wg.calls != nil {
		n := wg.calls[c.rest]
		w.Calls = &n
	}
	if wg.free != nil {
		w.Free = wg.free[c.rest]
	}
	if t, ok := wg.expires[c.rest]; ok {
		w.Expires = &t
	}
	if sp, ok := wg.speed[c.restID()]; ok {
		w.LateTTFT, w.LateTPS, w.LateUp = math.Round(sp[0]), math.Round(sp[1]*10)/10, math.Round(sp[2])
	}
	if pr, ok := wg.price[c.restID()]; ok {
		w.Price = pr.tell()
	}
	if n, ok := wg.window[c.restID()]; ok {
		w.Context = n
	}
	if sinks(p.Sink, p.Routing) {
		markSunk(&w, c)
	}
	return w
}

// trace keeps the last requests' routes, and wakes those waiting for more.
type trace struct {
	mu     sync.Mutex
	seq    int64
	ids    int64
	routes []*Route
	wake   chan struct{}
	totals Totals
	// activity is the route-events feed's last changes (route_events.go)
	activity routeActivityLog
	// bodies are the last requests' masked bodies, for their prompts'
	// text (PromptText): in memory only, never in the history
	bodies []keptBody
	// turns follows agents' turns, to say when one is done (TurnDone)
	turns turns
	// toolRuns are the turns running a tool, for Keep awake (busy.go)
	toolRuns toolRuns
	// folders: each session's folder, as its requests said it last, for
	// the requests that don't say it (a title, a topic check)
	folders map[string]sessionFolder
	// liftSeq is the seq a rest was last lifted by hand at (lifted): a
	// page waiting hears of it, though no route changed
	liftSeq int64
	// told is when the last pages that wait were answered, by the seq
	// each answer said (Trace's pace): a page's next ask names it
	told [traceTold]toldAt
	// toldN is how many answers were noted in told, the next one's place
	toldN int
}

// traceTold is how many answers the trace remembers the time of: a few
// for each page open at once.
const traceTold = 16

// toldAt is when a page was answered with the trace at seq.
type toldAt struct {
	seq int64
	at  time.Time
}

// toldWhen is when a page was first answered with the trace at seq, if
// one was among the last answers. Called with mu held.
func (t *trace) toldWhen(seq int64) (time.Time, bool) {
	var first time.Time
	for _, a := range t.told {
		if a.seq == seq && !a.at.IsZero() && (first.IsZero() || a.at.Before(first)) {
			first = a.at
		}
	}
	return first, !first.IsZero()
}

// noteTold notes that a page was answered with the trace at seq now,
// unless another page already was. Called with mu held.
func (t *trace) noteTold(seq int64, now time.Time) {
	if _, ok := t.toldWhen(seq); ok {
		return
	}
	t.told[t.toldN%traceTold] = toldAt{seq, now}
	t.toldN++
}

// lifted tells the pages waiting that a rest was lifted (Unrest).
func (t *trace) lifted() {
	t.mu.Lock()
	t.changed()
	t.liftSeq = t.seq
	t.mu.Unlock()
}

type sessionFolder struct {
	folder string
	at     time.Time
}

// Totals count the requests routed since the gateway started.
type Totals struct {
	Requests int `json:"requests"` // answered, one way or the other
	Rerouted int `json:"rerouted"` // tries that failed and handed the request on
	Errors   int `json:"errors"`   // requests whose agent got an error
}

// TraceState is the routes changed since a seq, and the totals.
type TraceState struct {
	Seq    int64   `json:"seq"`
	Routes []Route `json:"routes"`
	Totals Totals  `json:"totals"`
	// IDs are every route the trace keeps now, changed or not: a page that
	// stopped reading while out of sight drops a request it last heard of
	// under way that has since ended and gone from the trace
	IDs []int64 `json:"ids,omitempty"`
	// By is the magpie whose routing this is, when it is another magpie's
	// (OwnerTrace): the console names it from here, so the name follows the
	// trace when another magpie takes the gateway over (#2606)
	By *TraceBy `json:"by,omitempty"`
	// Lifted is when each rest lifted before its time was lifted, by the
	// key it rested by (Rest.Key): the routes kept from before still say
	// it rested, and the page shows it resting no more
	Lifted map[string]time.Time `json:"lifted,omitempty"`
}

// TraceBy names the magpie a trace was read from.
type TraceBy struct {
	Pid    int    `json:"pid"`
	Serves string `json:"serves"`
}

func (t *trace) changed() {
	t.seq++
	if t.wake != nil {
		close(t.wake)
		t.wake = nil
	}
}

// beginFor begins req's route, marked with the gateway key req came with.
// Every route of a request begins here, so a held key's own routes are
// told it: one begun without (begin alone) is told to no held key.
func (t *trace) beginFor(req *http.Request, r Route) *Route {
	r.CallerKey, r.CallerKeyName = callerKeyOf(req.Context())
	r.Client, r.ClientName, r.ClientFwd = clientOf(req)
	if r.Session == "" {
		// an advisor call magpie made, beside the request it was made for
		r.Session, _ = advisedFor(req)
	}
	// a Codex turn another app ran (codexForHost) is Codex's, and the
	// Routing page names the app beside it: "T3 Code · Codex" apart from
	// a Codex run on its own (#8590)
	if r.Agent == "codex" {
		r.AgentHost = codexHostOf(req.Header)
	}
	r.Persistent = strings.EqualFold(r.Effort, "disabled") && strings.HasSuffix(req.URL.Path, "/responses")
	rt := t.begin(r)
	noteRoute(req.Context(), rt)
	return rt
}

// callerKeyOf is the gateway key ctx's request came with: its id and name.
func callerKeyOf(ctx context.Context) (id, name string) {
	who := access.Caller(ctx)
	if who.KeyID == "" {
		return "", ""
	}
	return who.KeyID, who.KeyName
}

func (t *trace) begin(r Route) *Route {
	keepNames(&r)
	// the body is read for its folder before the lock: a long one takes
	// a while, and every route waits on the lock
	if r.dirOf != nil {
		dir := r.dirOf()
		r.dirOf = func() string { return dir }
		r.Folder = shortFolder(dir)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sessionFolder(&r, time.Now())
	if t.ids == 0 {
		// ids go on from one run to the next, the history keeping them
		// all: counted on from the time the gateway began
		t.ids = time.Now().UnixMilli()
	}
	t.ids++
	r.ID = t.ids
	if r.Tries == nil {
		r.Tries = []Try{}
	}
	rp := &r
	t.turns.begin(rp, time.Now())
	t.routes = append(t.routes, rp)
	t.trim()
	t.changed()
	rp.Seq = t.seq
	t.noteActivity(rp, "request_started")
	return rp
}

// foldersKeep is how many sessions' folders are kept, the oldest said
// going first when there are more.
const foldersKeep = 512

// sessionFolder gives r its session's folder when it says none, and keeps
// the one it says for those that come after: an agent's requests on the
// side, a title or a topic check, have no full system prompt to say it.
// A request with no session id has only its own (#1068).
func (t *trace) sessionFolder(r *Route, now time.Time) {
	key := func(s string) string {
		if s == "" {
			return ""
		}
		return r.Agent + "\x00" + s
	}
	own, parent := key(r.Session), key(r.ParentSession)
	if r.Folder == "" {
		for _, k := range []string{own, parent} {
			if f, ok := t.folders[k]; ok && k != "" {
				r.Folder = f.folder
				return
			}
		}
		return
	}
	if own == "" {
		return
	}
	if t.folders == nil {
		t.folders = map[string]sessionFolder{}
	}
	t.folders[own] = sessionFolder{r.Folder, now}
	for len(t.folders) > foldersKeep {
		oldest := ""
		for k, f := range t.folders {
			if oldest == "" || f.at.Before(t.folders[oldest].at) {
				oldest = k
			}
		}
		delete(t.folders, oldest)
	}
}

// shortFolder is the last two levels of dir, "/"-joined: enough to tell
// one project from another, without the rest of the path (#1068). A
// Windows drive is no level; "" for none.
func shortFolder(dir string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(dir), func(c rune) bool { return c == '/' || c == '\\' })
	if len(parts) > 0 && len(parts[0]) == 2 && parts[0][1] == ':' {
		parts = parts[1:]
	}
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	return strings.Join(parts, "/")
}

// trim keeps traceKeep routes, the oldest finished ones going first: a
// request still going isn't dropped for those that came after it (#436),
// as the history has only finished ones, unless more than twice traceKeep
// are going at once.
func (t *trace) trim() {
	for len(t.routes) > traceKeep {
		i := slices.IndexFunc(t.routes, func(r *Route) bool { return r.Done })
		if i < 0 {
			if len(t.routes) <= 2*traceKeep {
				return
			}
			i = 0
		}
		gone := t.routes[i]
		t.routes = slices.Delete(t.routes, i, i+1)
		if !gone.Done {
			// a request still going is dropped only past twice traceKeep:
			// the route-events feed is told it went, as it hears of no end
			t.noteDropped(gone)
		}
	}
}

// drop takes rt off the trace, a route that only stood for a request
// until its own began (unrouted.go).
func (t *trace) drop(rt *Route) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := slices.Index(t.routes, rt); i >= 0 {
		t.routes = slices.Delete(t.routes, i, i+1)
		t.changed()
		if !rt.Done {
			t.noteDropped(rt)
		}
	}
}

// update changes a route under the lock.
// maskedOf is r's Masked, read under the lock.
func (t *trace) maskedOf(r *Route) *Masked {
	if r == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return r.Masked
}

func (t *trace) update(r *Route, f func(r *Route)) {
	if r == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	done := r.Done
	before := activityOf(r)
	f(r)
	keepNames(r)
	if r.Done && !done {
		t.totals.Requests++
		for i, try := range r.Tries {
			if try.Rest != nil && i < len(r.Tries)-1 { // the last rests with nobody after it (failVerify)
				t.totals.Rerouted++
			}
		}
		r.Canceled = usage.CanceledBy(r.Status, r.Error)
		if (r.Status >= 400 || r.Error != "") && !r.Canceled {
			t.totals.Errors++
		}
		t.turns.end(r, turnFinal(r), time.Now())
		t.toolRuns.end(r, time.Now())
		// read: the scan's context is its request's, which keeps the
		// request on it (inflight's unrouted watch) and so its body; a
		// socket turn's is the whole conversation, in memory, and 60
		// routes are kept
		r.tools = nil
		if keepsRoutes() {
			c := *r
			c.Order = append([]Weighed{}, r.Order...) // [] for none: the GUI reads it as a list
			c.Left = append([]Weighed(nil), r.Left...)
			c.Tries = append([]Try{}, r.Tries...)
			c.Usage = append([]RouteUsage(nil), r.Usage...)
			go func() {
				defer contained("the saving of a request's route")
				saveRoute(c)
			}()
		}
	}
	t.changed()
	r.Seq = t.seq
	if after := activityOf(r); before != after {
		t.noteActivity(r, activityChange(before, after))
	}
}

// liveBytes writes a reply's running totals on its route (live.go): the
// bytes the agent has had, when content last came, its estimated output
// tokens and the ms its content came over. Each write wakes the pages waiting, which gather a
// moment before they read (traceGather), so a stream's many writes reach
// a page a few times a second, and the last before a pause is not lost.
func (t *trace) liveBytes(rt *Route, bytes, contentAt int64, est int, span int64) {
	if rt == nil {
		return
	}
	t.mu.Lock()
	rt.Bytes, rt.ContentAt, rt.EstTok, rt.LiveMs = bytes, contentAt, est, span
	t.changed()
	rt.Seq = t.seq
	t.mu.Unlock()
}

// gatewayTrace tells this gateway's routing to another magpie on the same
// computer, which does not serve the gateway and so has no trace of its own
// (#2606, fatcutegg: the trace is the serving process's, and a second magpie
// showed none of it). Its console reads this to show the same Routing page.
// This computer alone, and never to a held key: the trace names accounts,
// what they served, folders and why accounts rest. A request through a proxy
// or tunnel on this computer isn't local, nor is a LAN one while shared.
func (s *Server) gatewayTrace(w http.ResponseWriter, r *http.Request) {
	if !local(r) {
		writeError(w, provider.Chat, http.StatusForbidden, "magpie's routing is told to this computer alone")
		return
	}
	if refuseHeld(w, r, heldRefused) {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	var wait time.Duration
	if r.URL.Query().Get("wait") != "" {
		wait = 25 * time.Second
	}
	st := s.Trace(r.Context(), after, wait)
	writeJSON(w, 200, map[string]any{"object": "trace", "now": time.Now(), "seq": st.Seq, "routes": st.Routes, "totals": st.Totals, "ids": st.IDs, "lifted": st.Lifted, "pid": os.Getpid(), "serves": Serves})
}

// ownerURL is the gateway's address on loopback, where the magpie serving
// it is read by another magpie on this computer (OwnerTrace, OwnerLanes).
// An address on another interface, or another host, gives "": the trace is
// read from this computer alone, never from wherever MAGPIE_ADDR points.
func ownerURL() string {
	h, p, err := net.SplitHostPort(Addr())
	if err != nil {
		return ""
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	switch {
	case h == "", strings.EqualFold(h, "localhost"), ip != nil && ip.IsUnspecified():
		return "http://" + net.JoinHostPort("127.0.0.1", p)
	case ip != nil && ip.IsLoopback():
		return "http://" + net.JoinHostPort(ip.String(), p)
	}
	return ""
}

// OwnerTrace reads the routing the magpie serving the gateway's address has
// decided, for a magpie on this computer that doesn't serve it: its console
// reads this and shows the same Routing page (#2606: the trace is the
// serving process's alone, so a second magpie showed none of it). ok is
// false when nothing answers there, or a magpie too old to tell its trace,
// or one that refuses: unknown, never an empty trace.
func OwnerTrace(ctx context.Context, after int64, wait time.Duration) (TraceState, bool) {
	base := ownerURL()
	if base == "" {
		return TraceState{}, false
	}
	q := url.Values{}
	if after > 0 {
		q.Set("after", strconv.FormatInt(after, 10))
	}
	if wait > 0 {
		q.Set("wait", "1")
	}
	// the serving magpie holds a long poll up to 25s; a hung one is let go
	// a few seconds past that, and at once when the page stops asking
	c := SelfClient(wait + 5*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/magpie/trace?"+q.Encode(), nil)
	if err != nil {
		return TraceState{}, false
	}
	res, err := c.Do(req)
	if err != nil {
		return TraceState{}, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return TraceState{}, false
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return TraceState{}, false
	}
	var out struct {
		Object string               `json:"object"`
		Seq    int64                `json:"seq"`
		Routes []Route              `json:"routes"`
		Totals Totals               `json:"totals"`
		IDs    []int64              `json:"ids"`
		Lifted map[string]time.Time `json:"lifted"`
		Pid    int                  `json:"pid"`
		Serves string               `json:"serves"`
	}
	if decodeJSON(b, &out) != nil || out.Object != "trace" || out.Routes == nil {
		return TraceState{}, false
	}
	return TraceState{Seq: out.Seq, Routes: out.Routes, Totals: out.Totals, IDs: out.IDs, Lifted: out.Lifted, By: &TraceBy{Pid: out.Pid, Serves: out.Serves}}, true
}

// OwnerLanes reads the lanes of the magpie serving the gateway's address, for
// a console that doesn't serve it (the providers' rows show the same pills
// wherever the gateway runs). ok is false when nothing answers there. It is
// asked on every state read, so it waits no longer than ServedBy does.
func OwnerLanes() (map[string]Lane, bool) {
	base := ownerURL()
	if base == "" {
		return nil, false
	}
	c := SelfClient(700 * time.Millisecond)
	res, err := c.Get(base + "/v1/magpie/concurrency")
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, false
	}
	var out struct {
		Data map[string]Lane `json:"data"`
	}
	if decodeJSON(b, &out) != nil || out.Data == nil {
		return nil, false
	}
	return out.Data, true
}

// Trace is the routes changed after seq, oldest first. With none, it waits
// up to wait for one.
//
// A page that waits (wait > 0) is answered at most once a traceGather:
// asked again after an answer it was given less than that ago, it hears
// of the changes once that much time has passed since. A streamed reply
// changes its route with every chunk (liveBytes), so there was always a
// change by the time the page asked again, and the Routing page was
// answered 35 to 50 times a second for each stream, each answer priced
// and compressed anew (3-4% of a core a tab). Asked again later than
// that, after a quiet while, it is answered as before.
func (s *Server) Trace(ctx context.Context, after int64, wait time.Duration) TraceState {
	t := &s.trace
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	if wait > 0 && after > 0 {
		t.mu.Lock()
		at, ok := t.toldWhen(after)
		t.mu.Unlock()
		if left := traceGather - time.Since(at); ok && left > 0 {
			pace := time.NewTimer(left)
			select {
			case <-pace.C:
			case <-ctx.Done():
				pace.Stop()
			}
		}
	}
	for {
		t.mu.Lock()
		if t.seq < after {
			after = 0 // the gateway started over since
		}
		st := TraceState{Seq: t.seq, Routes: []Route{}, Totals: t.totals, IDs: make([]int64, 0, len(t.routes))}
		for _, r := range t.routes {
			st.IDs = append(st.IDs, r.ID)
			if r.Seq > after {
				c := *r
				c.Order = append([]Weighed{}, r.Order...) // [] for none: the GUI reads it as a list
				c.Left = append([]Weighed(nil), r.Left...)
				c.Tries = append([]Try{}, r.Tries...)
				c.Usage = append([]RouteUsage(nil), r.Usage...)
				st.Routes = append(st.Routes, c)
			}
		}
		if len(st.Routes) > 0 || wait <= 0 || t.liftSeq > after {
			if wait > 0 {
				t.noteTold(st.Seq, time.Now())
			}
			t.mu.Unlock()
			st.Lifted = liftedRests()
			return st
		}
		if t.wake == nil {
			t.wake = make(chan struct{})
		}
		wake := t.wake
		t.mu.Unlock()
		select {
		case <-wake:
			// a request's way is told in a burst (begun, its prompt read,
			// a try sent, answered, its usage), each change waking every
			// page waiting: gathered a moment, a page hears of the burst
			// once, not 4-8 times a second while agents are busy
			gather := time.NewTimer(traceGather)
			select {
			case <-gather.C:
			case <-ctx.Done():
				gather.Stop()
			}
		case <-deadline.C:
			st.Lifted = liftedRests()
			return st
		case <-ctx.Done():
			return st
		}
	}
}

// traceGather is how long a waiting Trace gathers changes after the first
// one wakes it.
var traceGather = 250 * time.Millisecond

// swapped reports whether served is another model than sent: not the same
// name, however dated, pinned or prefixed (usage.Swapped).
func swapped(sent, served string) bool { return usage.Swapped(sent, served) }

// routeUsage retains only what pricing needs, without another copy of the
// request's metadata. Unknown token counts have no price, including failures.
// What the reply counted of earlier requests (Deferred) is priced as a tier
// of its own before the request's, which stays last: the prompt is read
// from the last (promptCounted), and is the request's own. So are the
// calls its advisor made at the vendor, under the advisor's model
// (advisorRouteUsage, #6977).
// routeUsage is a try's billable usage, the try having gone out at tier
// and its reply having said it ran at served (Try.Tier, TierServed). An
// advisor's calls are rows of their own, at no tier, as in the ledger.
func routeUsage(id, model, keyID string, u Usage, tier, served string) []RouteUsage {
	// a plugin's estimate is told, never priced (Usage.real)
	u = u.real()
	out := advisorRouteUsage(id, keyID, u)
	if d := u.Deferred; d != nil && d.Input+d.Output+d.CacheRead+d.CacheWrite > 0 {
		out = append(out, RouteUsage{Provider: id, ProviderKeyID: keyID, Model: model, Input: d.Input, Output: d.Output,
			CacheRead: d.CacheRead, CacheWrite: d.CacheWrite, Reasoning: d.Reasoning, Tier: tier, TierServed: served})
	}
	if u.Input+u.Output == 0 {
		return out
	}
	return append(out, RouteUsage{Provider: id, ProviderKeyID: keyID, Model: model, Input: u.Input, Output: u.Output,
		CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Reasoning: u.Reasoning,
		CacheUnknown: u.cacheNotCounted(), Credits: u.Credits, Tier: tier, TierServed: served})
}

// traceCap is a cap as Weighed keeps it: its whole percent (Capped), and
// itself where it has a decimal (CapShare).
func traceCap(share float64) (int, float64) {
	if share <= 0 {
		return 0, 0
	}
	whole := max(int(share), 1)
	if float64(whole) == share {
		return whole, 0
	}
	return whole, share
}

// capShare is the cap w was held at, in percent, with its decimal.
func (w Weighed) capShare() float64 {
	if w.CapShare > 0 {
		return w.CapShare
	}
	return float64(w.Capped)
}

// capUsedText is a share used as said beside a cap: whole, unless the cap
// has a decimal, when it is cut to a tenth, never rounded past what was
// used (99.95 of a 99.9 cap is "99.9", not "100").
func capUsedText(used, cap float64) string {
	if cap == math.Trunc(cap) {
		return strconv.FormatFloat(used, 'f', 0, 64)
	}
	return strconv.FormatFloat(math.Floor(used*10)/10, 'f', -1, 64)
}
