// Package provider holds the model vendors magpie can reach: where each one
// lives, which protocols it speaks, the API key the user typed in, and which
// of its models should show up in the agents' pickers.
//
// Provider keys are never read from environment variables. A provider is
// exactly what the user entered, kept in ~/.config/magpie/providers.json
// (mode 0600).
package provider

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/internal/termsafe"
)

// Protocol is a wire API magpie can speak to an upstream.
type Protocol string

const (
	Chat      Protocol = "chat"      // OpenAI Chat Completions
	Responses Protocol = "responses" // OpenAI Responses
	Anthropic Protocol = "anthropic" // Anthropic Messages
	Gemini    Protocol = "gemini"    // Google Gemini's generateContent: served to clients; spoken upstream at a custom provider's Gemini URL, Vertex AI and Factory's generate route
)

// Protocols in the order magpie prefers them when it has to translate.
var Protocols = []Protocol{Chat, Responses, Anthropic}

// Provider is one configured vendor.
type Provider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// DisplayName is the user's own name for a subscription in the lists,
	// where its vendor's Name would be (display_name.go); empty is the
	// vendor's. ShownAs is it while it is shown, set in All: see Shown.
	DisplayName string `json:"displayName,omitempty"`
	ShownAs     string `json:"-"`
	// Was are ids the provider had before it was renamed (see Rename):
	// a model still picked by one of them reaches it.
	Was []string `json:"was,omitempty"`
	// Gave are ids it had that another provider took after it (a rename
	// onto one, a provider added under one), each with when: the calls
	// recorded under such an id before then were this one's (Renames).
	Gave []Gave `json:"gave,omitempty"`
	Icon string `json:"icon,omitempty"`
	// IconFrom is the picture's address a custom provider's Icon was
	// fetched from in its editor, shown there again (hoobnn): only a
	// record, never fetched again
	IconFrom string `json:"iconFrom,omitempty"`
	Preset   string `json:"preset,omitempty"` // preset this was created from, if any
	Key      string `json:"key"`              // API key, as typed by the user

	// AccessKeyID and SecretAccessKey are a Volcengine account's access
	// key (TakesVolcAccessKey), what Ark tells its Coding or Agent Plan's
	// windows to (volcengine_usage.go), or a Tencent Cloud account's API
	// key, its SecretId and SecretKey (TakesTencentAccessKey), what TokenHub
	// tells Token Plan 企业版's usage to (tencent_usage.go), or an Alibaba
	// Cloud account's AccessKey ID and Secret (TakesAlibabaAccessKey), what
	// its console tells a Token Plan's usage to (alibaba_usage.go); not the plan's
	// inference key in Key. On Amazon Bedrock they are an AWS access key,
	// which signs its requests (SigV4) in place of a Bedrock API key
	// (SignsWithAccessKey, #7687), with SessionToken a temporary one's.
	// They are kept, backed up and synced as the keys are: the Secret and
	// the token are never sent to the GUI, and a backup without keys has none.
	AccessKeyID     string `json:"accessKeyID,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	SessionToken    string `json:"sessionToken,omitempty"`
	// KeyAccessKeys is, by KeyID, the Volcengine access key of the account
	// a key belongs to, where it isn't AccessKeyID's (keys of several
	// accounts in one provider): that key's plan is read with it, on a
	// card of its own (see key_access_key.go). A key not in it is read
	// with the provider's. Kept, backed up and synced as AccessKeyID is.
	KeyAccessKeys map[string]KeyAccessKey `json:"keyAccessKeys,omitempty"`

	// KeyName names the key in use, and Keys are the provider's other
	// accounts: keys saved to switch to (see keys.go).
	KeyName string       `json:"keyName,omitempty"`
	Keys    []KeyAccount `json:"keys,omitempty"`
	// KeyProtocol, when set, is the one protocol the first key is good
	// for: a relay that hands out one key for Anthropic and another for
	// OpenAI (see KeyAccount.Protocol).
	KeyProtocol Protocol `json:"keyProtocol,omitempty"`
	// KeyWeight is the first key's weight, KeyWeightTenths one with a
	// decimal (see KeyAccount.Weight).
	KeyWeight       int `json:"keyWeight,omitempty"`
	KeyWeightTenths int `json:"keyWeightTenths,omitempty"`
	// KeyPlan is the first key's plan (see KeyAccount.Plan).
	KeyPlan string `json:"keyPlan,omitempty"`

	// Base URLs, one per protocol the vendor serves natively. magpie appends
	// the usual paths: chat/responses bases end in /v1 (OpenAI style),
	// the Anthropic base is the root (what ANTHROPIC_BASE_URL takes).
	Chat      string `json:"chat,omitempty"`
	Responses string `json:"responses,omitempty"`
	// Decisions is where an API key's OpenAI Decisions API is asked
	// (POST {Decisions}/decisions), set by the user apart from Chat's
	// (shin4, IceCodeNew, #5749). Empty, the default and every provider
	// saved before it, it is asked under OpenAIBase as it always was
	// (DecisionsBase): no preset fills it, so a Chat URL moved to a relay
	// never leaves the key's decisions at the vendor's own host.
	Decisions string `json:"decisions,omitempty"`
	Anthropic string `json:"anthropic,omitempty"`
	// Gemini is the base of Google's Gemini API, or of one that answers as
	// it does (…/v1beta): models/{model}:streamGenerateContent is asked
	// under it, with the key in x-goog-api-key, and models under it lists
	// them (#1346). A relay's, at a host that isn't Google's, is given the
	// model in the body too and the key as a Bearer token when it refuses
	// x-goog-api-key (GeminiRelay, gemini_relay.go, #9764).
	Gemini string `json:"gemini,omitempty"`
	// GeminiFilled is that magpie filled Gemini in once, for a provider
	// at AI Studio's OpenAI-compatible URL (aiStudioNative): a Gemini URL
	// the user cleared after that stays empty.
	GeminiFilled bool `json:"geminiFilled,omitempty"`
	// Decide is the base of a decision API (TypeSafe's System One, which
	// Jev answers), for routing groups' choices of model and effort. The
	// provider may also serve conversations on the other endpoints.
	Decide string `json:"decide,omitempty"`
	// BaseAPI is the API the user gave a custom provider's Base URL as,
	// in its editor: "chat", "responses", "anthropic", "gemini" or "decide". The
	// editor shows that pick again, where it would otherwise show the
	// first API with a URL (01huadalang: Responses picked and saved came
	// back as OpenAI compatible). Requests go by which URLs are set.
	BaseAPI string `json:"baseAPI,omitempty"`

	// Fallback is where a request goes when this provider can't take it —
	// out of quota, rate limited, overloaded or down — before any of the
	// reply has been sent: models as agents pick them (provider/model),
	// tried in order.
	Fallback []string `json:"fallback,omitempty"`
	// alone is set on the copy the gateway routes a request that must stay
	// on this provider (Alone): no fallback, its own or settings', is
	// tried for it
	alone bool

	// Routing is how requests spread over the keys or accounts it has on:
	// "" smart, the first while it has quota to spare, then whichever has
	// the most; "order" in order, the next one only when the one before
	// can't take it; "rotate" each in turn; "usage" the least used first;
	// "pace" the one with the most remaining allowance per hour until
	// its window resets first, so less allowance is lost at reset.
	// The window can be shorter than a week. "weight" by each key's
	// weight, a key with 3 taking three requests to one with 1's.
	// "drain" one until it is used up, then the next, which keeps them
	// when an earlier one renews (routes.Drain). "pace-drain" picks as
	// "pace" does and then stays on it as "drain" does until it is used
	// up (routes.PaceDrain). Whichever it is, one out
	// of credit, out of quota, rate limited or failing is passed over for
	// as long as that lasts.
	Routing string `json:"routing,omitempty"`

	// Sink sends a key or account that a 429 rate limited while it still
	// had quota to the back of the order Routing gives (01huadalang): it
	// is tried again only after every one not rate limited since — so the
	// load goes round, rather than back to the first each time its rest
	// ends. Off, the default, it keeps its place. Not for "rotate", which
	// goes round already. See gateway.sink.
	Sink bool `json:"sink,omitempty"`

	// UseFirst puts its keys or accounts ahead of the other providers'
	// where Smart weighs them together: a group of several providers'
	// models (hzh_1119 on Discord: an OpenAI API key's monthly credit
	// spent before the ChatGPT subscription serving the same models). One
	// resting after a failure, out of credit or out of quota (a 429
	// insufficient_quota) is passed over as ever, and one all but used up
	// goes with the others that are. Off, the default, Smart goes as it
	// always has (routes.Seat.Lead).
	UseFirst bool `json:"useFirst,omitempty"`

	// NoStandIn keeps another model's request off it (sonnnnnnnnnnnna on
	// X): a request that went first to a provider not so marked, such as
	// a local uncensored model that is down or out of room, is never sent
	// on to it as a fallback or a routing group's next member, so text
	// written for that model can't get a vendor's account banned. One
	// that goes first to it, or to another provider so marked, still
	// moves on as ever. Off, the default, it stands in for any. See
	// gateway.standInsOut.
	NoStandIn bool `json:"noStandIn,omitempty"`

	// Affinity is how long a conversation stays with the key or account
	// that answered it, so the vendor's prompt cache it filled is read
	// again rather than lost (see Affinities): "" auto, "session",
	// "turn", "off", "strict".
	Affinity string `json:"affinity,omitempty"`

	// KeepLogin, on Codex's or Claude Code's subscription, keeps the agent
	// signed in to the account the user made first: magpie doesn't sign it
	// in to another when that one runs low or out (#524). The gateway still
	// spreads its requests over the accounts that are on, as Routing says.
	KeepLogin bool `json:"keepLogin,omitempty"`
	// KeepLoginAs, with KeepLogin, is the account the agent is kept signed
	// in to whichever is first in the order the gateway tries them: the one
	// the user uses the agent as, while the first is only the one whose
	// allowance is spent first (#524). Empty, it is the first.
	KeepLoginAs string `json:"keepLoginAs,omitempty"`
	// SwitchOnly, on Codex's subscription, has magpie only move Codex's
	// own sign-in (auth.json) to the next account with room and back:
	// Codex's requests then go straight to OpenAI, never through the
	// gateway for account failover, however many of its accounts are on
	// (#1907). On Claude's subscription it keeps the accounts to Claude
	// Code's own sign-in, which magpie still moves: the gateway serves no
	// request on them (KeptToAgent; myduso on Discord).
	SwitchOnly bool `json:"switchOnly,omitempty"`
	// Isolated, on Claude's subscription, keeps every account in magpie's
	// own config directories and Claude Code's own sign-in out of magpie's
	// reach: never read, written or switched (claude_isolated.go, #9811).
	// It is this computer's own, as SwitchOnly is.
	Isolated bool `json:"isolated,omitempty"`
	// RestartApp, on Codex's subscription, has magpie restart the Codex
	// app's own app-server for a change it makes by itself that the app
	// works without: the switch back once the account it moved off has
	// room (SwitchWhenSpent), and giving Codex its account back at the
	// reset. The ChatGPT app shows an ended app-server as an error and
	// relaunches (#4550), so it is off unless the user turns it on
	// (atom0964 on Discord); the app then stays on its account until it
	// is restarted, from the switch notice or by hand. A switch the user
	// makes, a Connect or Disconnect, and whatever leaves the app on a
	// used-up account (a switch off it, becoming its provider for it)
	// restart it either way: the app greys Send there (8b0132b3d).
	RestartApp bool `json:"restartApp,omitempty"`
	// AutoSwitch, under SwitchOnly, has magpie move Codex's own sign-in to
	// the next account with room (NextLogin), or sign agy in with
	// SwitchAgyWhenSpent. Codex defaults on for a configuration saved
	// before the choice existed; agy defaults off (#1908, #8542).
	AutoSwitch bool `json:"autoSwitch,omitempty"`
	// AutoSwitchSet distinguishes an explicit AutoSwitch choice from the
	// old Codex configuration that had no such choice. It is kept on this
	// computer with SwitchOnly, and lets false stay off after a restart.
	AutoSwitchSet bool `json:"autoSwitchSet,omitempty"`
	// SwitchNext, under SwitchOnly, is which account magpie moves Codex's
	// or Claude Code's sign-in to: "" the next in the list's order, or
	// SwitchSoonest, the one whose longest allowance (the week's) resets
	// soonest (nidhogg1024 on X). Kept on this computer.
	SwitchNext string `json:"switchNext,omitempty"`
	// PiAutoSwitch, on Codex's subscription, has magpie rotate Pi's own
	// ChatGPT login (~/.pi/agent/auth.json, pi_switch.go) to the next
	// eligible account with room when the one Pi uses is spent (ErEbus on
	// Discord). Off by default, kept on this computer.
	PiAutoSwitch bool `json:"piAutoSwitch,omitempty"`
	// PiPool optionally restricts PiAutoSwitch to these ChatGPT accounts
	// (case-insensitive). Empty means every eligible enabled ChatGPT account
	// not held by Codex is a candidate. Kept on this computer.
	PiPool []string `json:"piPool,omitempty"`
	// CodexContinue, on Codex's subscription, is the word magpie sends
	// in a Codex session whose task stopped because its account was used
	// up, once magpie has switched Codex to another (codex_continue.go,
	// AAAblwzw on X); "" sends none. Off by default, kept on this
	// computer.
	CodexContinue string `json:"codexContinue,omitempty"`
	// KeepSelf, on a Remote magpie that turned out to be this magpie
	// (SelfAnswered), keeps it in routing anyway: left alone, such a
	// provider is left out (SelfLeftOut). It is this computer's own, as
	// sync's copy of the provider on the other computer points at a
	// magpie that is not that one (hanslin1666 on Discord).
	KeepSelf bool `json:"keepSelf,omitempty"`
	// ThisDevice keeps the provider on this computer: sync never sends it
	// out, and what another computer's sync brings neither replaces nor
	// removes it. For a local model that exists only here (treydtw on X).
	// A provider served on this computer's loopback is kept here without
	// it, unless SyncLocal (OnThisDevice).
	ThisDevice bool `json:"thisDevice,omitempty"`
	// SyncLocal syncs a provider served on loopback all the same: the user
	// turned Only on this device off for it (OnThisDevice).
	SyncLocal bool `json:"syncLocal,omitempty"`

	// MaxConcurrency is how many requests may be out at the vendor at once
	// on each of its keys or accounts (Discord, Lemon: a Codex account is
	// risk-controlled past five or six at once); the rest wait their turn,
	// in the order they came (see Concurrency). nil follows what a
	// plugin's provider says it takes, else none; 0 is no limit.
	MaxConcurrency *int `json:"maxConcurrency,omitempty"`
	// MaxAccounts is how many of its accounts or keys take requests at
	// the same time (01huadalang on Discord: ZCode's firewall blocks the
	// address that three of its accounts ask from at once, and two are
	// fine). Routing goes over the first that many it would ask, in its
	// order and not resting; the others wait as reserves until one of
	// those rests (out of quota, rate limited, failing). nil follows what
	// a plugin's provider says, else none; 0 is no limit (see AtOnce).
	MaxAccounts *int `json:"maxAccounts,omitempty"`
	// AccountConcurrency is, for one account or key, its own limit over
	// MaxConcurrency (#892): an account by its name in lower case, a key
	// by its KeyID; 0 there is no limit for it. One not in it takes the
	// provider's (see LaneLimit).
	AccountConcurrency map[string]int `json:"accountConcurrency,omitempty"`
	// AccountWeights is, for a subscription, each account's weight under
	// Weighted routing, by its name in lower case (rubbzha on X: a Max
	// account and a Pro one shared by how much more one allows); one not
	// in it weighs 1. A key's weight is its own (KeyAccount.Weight).
	// AccountWeightTenths holds, in tenths, those with a decimal
	// (weight.go).
	AccountWeights      map[string]int `json:"accountWeights,omitempty"`
	AccountWeightTenths map[string]int `json:"accountWeightTenths,omitempty"`
	// QueueLimit is how many requests may wait for a slot of each key or
	// account at once (#892); one more is turned away as the queue being
	// full. 0 is no bound.
	QueueLimit int `json:"queueLimit,omitempty"`
	// QueueWait is how long, in seconds, a request waits for a slot before
	// it is turned away as having waited too long (#892). 0 waits as long
	// as it takes.
	QueueWait int `json:"queueWait,omitempty"`
	// NoQueue turns away at once a request that finds every slot of its
	// key or account taken, instead of having it wait (hxy920830 on X):
	// it goes to the next key, account or member, else the agent gets a
	// 429. QueueLimit and QueueWait are kept for when it is turned off.
	NoQueue bool `json:"noQueue,omitempty"`
	// MaxRPM is how many requests a minute each of its keys or accounts
	// sends the vendor, over a rolling 60 seconds (coeo91 on Discord:
	// OpenRouter's free models take 20 a minute, which a limit at once
	// can't keep to); one more waits for room (see RPMLimit). 0 is no
	// limit.
	MaxRPM int `json:"maxRPM,omitempty"`
	// WindowRequests is how many requests each of its keys or accounts
	// sends the vendor in any WindowMinutes minutes (CryptoSarom on X: a
	// number of requests an account may take in minutes or hours, the
	// next account serving after it). One that has sent them is passed
	// over at once for the next key, account or group member until its
	// oldest is that old (see WindowLimit). Both 0 is no limit; one alone
	// is none.
	WindowRequests int `json:"windowRequests,omitempty"`
	WindowMinutes  int `json:"windowMinutes,omitempty"`
	// MaxSessions is how many conversations each of its keys or accounts
	// serves at once (gakiclin1 on X): one active there (a request in the
	// last 30 minutes) goes on, and a new one past it goes to another of
	// its accounts, or the model's fallbacks, refused when none can take
	// it (see SessionLimit). 0 is no limit.
	MaxSessions int `json:"maxSessions,omitempty"`
	// MaxImages is the most images one request to it may carry, by the
	// user's word: by model id, "*" for all its models (100milionseek's
	// and Coarena's APIs take 8 a request and refuse the ninth with 400,
	// #6849). The count is over the whole conversation, tool results
	// included. Past it the oldest images are left out, each replaced by
	// a line of text saying so, the latest user message's kept whole
	// (gateway.withinImageCap). None set leaves it to what a refusal that
	// names its cap teaches (gateway.imageCaps). See ImageCapOf.
	MaxImages map[string]int `json:"maxImages,omitempty"`
	// ImageSide is the long edge, in pixels, every inline image of a
	// request to it is fitted to before it is sent, the whole
	// conversation's, and each written again as small as it goes
	// (loved0ln on X: a relay strict about a request's bytes, and a
	// conversation of screenshots that leaving the oldest out doesn't
	// bring under). 0, the default, sends them as they came. See
	// gateway.imagesShrunk.
	ImageSide int `json:"imageSide,omitempty"`
	// QuotaRest is how many minutes one of its keys sits out once the
	// vendor says it is out of its allowance without saying when it is
	// back (#1772: Ollama Cloud's weekly limit); 0 is the gateway's own
	// quarter of an hour. A time the vendor names stands over it.
	QuotaRest int `json:"quotaRest,omitempty"`
	// QuotaResetAt is the time of day a key of it out of its allowance is
	// back, when its vendor refuses for a day's allowance without saying
	// when (#2008: a free tier's "today's free-model token quota"): "08:00"
	// on this computer's clock, or "00:00+08:00" on the vendor's. Set, it
	// stands over QuotaRest; a time the vendor names stands over both.
	QuotaResetAt string `json:"quotaResetAt,omitempty"`
	// RestCap is the most, in minutes, one of its keys or accounts sits
	// out while it keeps failing or keeps being rate limited as soon as
	// its rest is over (#2008); 0 is the gateway's own, 10 minutes for a
	// failure and 30 for a rate limit. The vendor's own "try again in"
	// still stands over it. RestCapOff (-1): no rest at all after a
	// failure that says nothing of why, a rate limit's as the gateway's own.
	RestCap int `json:"restCap,omitempty"`
	// LimitRestOff keeps its keys and accounts asked when the vendor says
	// they are out of quota or answers 429 (zoecats on Discord: a local
	// aggregator says "quota exhausted" for a moment while it switches
	// upstreams, and a rest of half an hour held every request back until
	// magpie restarted). Off by default: such a refusal rests it as ever.
	LimitRestOff bool `json:"limitRestOff,omitempty"`
	// RateRestOff rests them for a limit only once a quota is used up, as
	// the vendor says it or a window read at 100% does: a 429 with quota
	// left sets nothing aside (asterwyx on X: LimitRestOff, turned on for a
	// vendor's passing 429s, left an account whose week was used up asked
	// too). LimitRestOff stands over it. A magpie that doesn't know the
	// field rests for both, as with neither set (RestsOnlySpent).
	RateRestOff bool `json:"rateRestOff,omitempty"`
	// LimitRestCap is the most, in minutes, one of its keys or accounts
	// sits out once the vendor says it is out of quota or credit or rate
	// limited, a time the vendor names included: a relay's "resets in 7
	// days" on a key it serves again within the hour (#1421,
	// LoneFireBlossom). 0, the default, leaves it to what the vendor says
	// and magpie's own guesses (quotaRest, creditRest, longestQuota,
	// longestRateRest), as before. RestCap is the most for a key that
	// keeps failing; LimitRestOff no rest for a limit at all.
	LimitRestCap int `json:"limitRestCap,omitempty"`
	// RetryInPlaceOff: a key or account of it that fails in a way that
	// may pass a moment later (a 429, a busy vendor, a dropped
	// connection) while nothing else is left to ask isn't asked again in
	// place after a pause (passing), nor in the rounds of a patience
	// (noteBusy): the agent is told, or the group's other members are
	// asked (#1421). Off, the default, it is asked again as before.
	RetryInPlaceOff bool `json:"retryInPlaceOff,omitempty"`
	// RetryCount, RetryCodes and PassCodes are its own of Settings' (how
	// many more times a failed request is asked again in place, the
	// statuses asked again and those that go straight to the agent,
	// #10287), each over the one in Settings when set. RetryInPlaceOff
	// asks it again in place no matter the count.
	RetryCount *int   `json:"retryCount,omitempty"`
	RetryCodes string `json:"retryCodes,omitempty"`
	PassCodes  string `json:"passCodes,omitempty"`

	// PriceRate is what the provider charges against the official price
	// (ITea312, #819): a relay that bills 0.8× or 1.5× of it. It scales the
	// provider's list price, else its maker's, wherever a cost is counted;
	// a price the user set for one of its models stands as set. 0 is the
	// price as listed; at most three decimals (PriceRateOK).
	PriceRate float64 `json:"priceRate,omitempty"`
	// CountFree is the user's word that the provider costs them nothing
	// (jiabubu on Discord: ModelScope's free daily quota): every model of
	// it counts as free where routing weighs that, as a model its vendor
	// lists free does (FreeModel: Free first spends it first, Cheapest
	// weighs it at nothing). Prices and the costs Usage counts stay as
	// listed: it says what to spend first, not what a call cost.
	CountFree bool `json:"countFree,omitempty"`
	// Billing is the user's word on how the provider bills: BillingPlan
	// or BillingPAYG (EV_John_Liu on X); "" has magpie read it
	// (BillingKind). It only marks the provider on Providers and Routing.
	Billing string `json:"billing,omitempty"`
	// RateWindows are the time-of-day windows it bills at its own rate
	// (#2463): a peak at 2× or 3×, a discount off peak. The first window
	// that holds a call's time multiplies the price again, on top of
	// PriceRate; outside every window the price rate alone counts. At
	// most RateWindowsMax of them (CheckRateWindows).
	RateWindows []RateWindow `json:"rateWindows,omitempty"`

	// Headers are extra HTTP request headers sent to the vendor, as the user
	// typed them but for ${sessionId} and ${threadId} in a value, the
	// request's conversation ids (SentHeaders, conversation.go). They ride on every request magpie makes to a plain
	// key+URL provider — forwarded calls, connectivity tests, and model-list
	// fetches — applied after the auth headers, so the user can override those
	// when a gateway insists on a private scheme. Signed-in agent accounts
	// ignore them: their auth is the agent's own.
	Headers map[string]string `json:"headers,omitempty"`

	// ExtraBody are JSON fields added to the body of every request to the
	// vendor (#1604), filling in what the body lacks, or replacing it for a
	// name written "!name"; ${sessionId} and ${threadId} in a value are the
	// conversation's ids (extrabody.go, conversation.go). Signed-in agent accounts ignore it, as Headers.
	ExtraBody ExtraBody `json:"extraBody,omitempty"`

	// ReplyHeaders are headers of the vendor's reply passed on to the
	// agent, beside DefaultReplyHeaders, whatever their case (#4145): a
	// relay's own request id (X-Oneapi-Request-Id), for the agent's side
	// to match with the relay's logs. Streamed or whole, an error too, on
	// every API, translated or not; only the reply the agent is given
	// has its headers passed on. One magpie writes itself, or that would
	// act on magpie's address, never is (ReplyHeaderPassable).
	ReplyHeaders []string `json:"replyHeaders,omitempty"`

	// PassHeaders are headers of the agent's request passed on to the
	// vendor as it sent them, whatever their case (3jRzfF52Qx on X): a
	// value that changes per request or per client, which a fixed Header
	// can't give. The client's stands over a Header of the same name;
	// with none sent the Header goes. Every API, count_tokens, a group's
	// member, a plugin's fetch; a signed-in account's signing has the
	// last word. One that carries magpie's key or the connection's own
	// never is (RequestHeaderPassable).
	PassHeaders []string `json:"passHeaders,omitempty"`

	// Searches says the vendor answers a web search tool offered on its
	// Anthropic or Responses API by itself (web_search_20250305,
	// web_search): a relay in front of Anthropic's or OpenAI's API, which
	// magpie can't tell from its host. A request offering one then goes to
	// it as the client sent it, rather than given magpie's search (#359).
	Searches bool `json:"searches,omitempty"`

	// CodexAsSent has a request Codex sends on the Responses API go to it
	// as Codex sent it, its model name alone swapped: a relay that checks
	// it is Codex's own (#1758: "Codex 客户端请求特征无效", 10014), which
	// the shape magpie fits it to for another backend (Responses Lite's
	// additional_tools lifted into tools, the tool search as a function,
	// OpenAI-only fields left out) fails. Off, the default, keeps that
	// fitting, which a backend that isn't OpenAI's needs (#350).
	CodexAsSent bool `json:"codexAsSent,omitempty"`

	// ImageFilesOff, `image-files=off`, has DeepSeek's own API sent an
	// agent's inline images inline on every turn. By default each goes up
	// once through DeepSeek's Files API, for a day, and the turns name it
	// by its file id (gateway's deepseek_files.go, #5407).
	ImageFilesOff bool `json:"imageFilesOff,omitempty"`

	// NativeFetch, `native-fetch=on`, lets DeepSeek's own Anthropic API
	// read pages in search turns: client-tool-free thinking turns swap
	// web_search* for DeepSeek's native web tools, and turns with client
	// tools or thinking off offer web_fetch backed solely by DeepSeek's
	// Fetch API. Off by default.
	NativeFetch bool `json:"nativeFetch,omitempty"`

	// Flex, `flex=on`, asks Volcengine Ark's pay as you go at its Flex
	// tier (在线推理（低优）, ArkFlexTier): service_tier "flex" goes in
	// every Chat, Responses and Messages request a key of it sends to
	// /api/v3, unless the request names a tier of its own. Its Coding and
	// Agent Plan keys go as before; they don't serve it (ark_flex.go,
	// gateway's ark_flex.go).
	Flex bool `json:"flex,omitempty"`

	// UpstreamProviders, on a Remote magpie, `upstream-providers=on`, names each
	// of its models in the agents' lists by the provider serving it on
	// the other magpie, the first in a chain of them: "Claude Sonnet 5 ·
	// Office › RelayA", whatever that magpie's own Provider in model names
	// is, so one model from two of its providers is told apart here
	// (lcc580 on X). Off, the default, names each as that magpie's list
	// does. The ids stay as they are: office/relaya/claude-sonnet-5.
	UpstreamProviders bool `json:"upstreamProviders,omitempty"`

	// PromptAsWritten, on Antigravity's subscription, has the system prompt
	// go to Google exactly as the agent wrote it. By default the few lines
	// Google answers with a 429 "Resource has been exhausted" whatever
	// quota is left (Claude Code's billing line, the Claude Agent SDK's
	// identity line, Codex's GPT-5 identity lines, Hermes Agent's earlier
	// default persona, oh-my-pi's RFC 2119 line) go reworded with the same
	// meaning, the billing line left out, which Google lets through and the
	// model reads the same (gateway's antigravityCloak). Set with `magpie provider set antigravity
	// prompt=as-written`; prompt=default turns it back.
	PromptAsWritten bool `json:"promptAsWritten,omitempty"`

	// AdditionalTools says the provider's Responses API takes an
	// additional_tools input item, as OpenAI's does: a deferred tool an
	// Anthropic client's tool search loaded goes to it in such an item
	// where the search loaded it, not in the top-level tools, which keeps
	// the prompt's cached prefix (#2660). OpenAI's own API and a ChatGPT
	// (Codex) account are sent one without it (#4738: the ChatGPT backend
	// takes the item where it was loaded, and its cache is kept); another
	// vendor isn't unless this is set, since xAI's turns the item away
	// (#350).
	AdditionalTools bool `json:"additionalTools,omitempty"`
	// AdditionalToolsOff, `additional-tools=off`, sends a loaded tool in
	// the top-level tools even where magpie's default would send the item.
	AdditionalToolsOff bool `json:"additionalToolsOff,omitempty"`

	// PassErrors, `errors=pass`, is the user's word that the client, not
	// magpie, deals with what the provider's errors say (ne9ko9 on
	// Discord): a request to it is asked once, its error goes to the
	// agent as it came (its status, and its body as written where the
	// agent's API is the provider's own, else in the agent's shape with
	// the vendor's type, code and words), nothing about it is inferred
	// (a prompt too long, a busy relay), it is not asked again in place
	// or of a fallback or a group's next member, and none of its keys
	// rests for it. Off, the default, magpie handles them. Only a provider
	// of a key takes it (TakesPassErrors).
	PassErrors bool `json:"passErrors,omitempty"`

	// StreamOff, `stream=off`, has magpie ask the provider for every reply
	// whole (Gemini's generateContent, `"stream": false` on the other
	// APIs), never streamed, and stream it to an agent that asked for a
	// stream itself (Jacknam23118929 on X: a relay's Gemini API answered
	// generateContent in 8.7s and left streamGenerateContent hanging with
	// nothing). Off, the default, a reply is asked streamed. Only a
	// provider of a key takes it (TakesStreamOff, AsksWhole). It is not
	// detected yet (#8226).
	StreamOff bool `json:"streamOff,omitempty"`

	// StreamOnly, `stream=only`, declares that the provider only accepts
	// streaming requests (#10980, okerivy): non-streaming requests are sent
	// streamed and gathered back into a complete JSON response for the
	// client, while streaming requests pass straight through. Mutually
	// exclusive with StreamOff; only a provider of a key takes it
	// (TakesStreamOff, AsksStreamOnly).
	StreamOnly bool `json:"streamOnly,omitempty"`

	// Patience is how many seconds more a request to this provider alone,
	// not through a group, may be kept once it has failed in a way that
	// passes (overloaded, unavailable, rate limited for a moment) and the
	// same-one retries are spent, as a group's Patience is (zoecats on
	// Discord): 0 keeps it PatienceDefault, PatienceOff hands the agent
	// the error at once, and it is at most PatienceLongest. Set with
	// `magpie provider set <id> patience=`; a group it is in keeps the
	// group's own.
	Patience int `json:"patience,omitempty"`

	// FirstToken is how many seconds a streamed reply of this provider
	// may take to its first content (text, reasoning or a tool call)
	// before its next key or account, or a routing group's next member,
	// is asked instead, nothing of it having reached the agent (GoForceX
	// on X), as a group's FirstToken does: from 1 to FirstTokenLongest, 0
	// for none of its own, which leaves its tries timed as before, by the
	// group they go through or not at all. Set, it is what its tries are
	// timed by in any group. The last one left is let go once and asked
	// again on a new connection, then waited for.
	FirstToken int `json:"firstToken,omitempty"`

	// Socket has a Responses API provider's turns go over the Responses
	// WebSocket magpie speaks to chatgpt.com (#5781, matrix0487 on
	// Discord): SocketAuto tries it and falls back to HTTP, and leaves the
	// host to HTTP for a while once it refuses the handshake, as
	// chatgpt.com is; SocketOn tries it every time and falls back without
	// that; SocketOff is HTTP alone. "", the default, is auto for ChatGPT
	// and a key's provider at OpenAI's own https Responses URL, HTTP alone
	// elsewhere, a relay included (SocketMode, #10309). ChatGPT and a provider of a key with a Responses URL
	// take it (TakesSocket), and a Copilot account takes off (#9074). Set
	// with `magpie provider set <id> socket=`.
	Socket string `json:"socket,omitempty"`

	// NativeCompaction has Codex's compaction_trigger go to the provider
	// as Codex sent it, and the compaction the provider writes back go to
	// Codex as it came (#1099), where magpie otherwise asks the model for
	// a summary and hands Codex that (its "magpie1:" compaction). Only a
	// provider whose wire carries it takes it (CarriesCompaction): a
	// Responses API (Sub2API, a remote magpie), a ChatGPT account, GitHub
	// Copilot's GPT models. Such a compaction is sealed by the key or
	// account that wrote it, so its conversation stays there, or is
	// refused, never sent elsewhere to be dropped. Off, the default,
	// keeps magpie's summary.
	NativeCompaction bool `json:"nativeCompaction,omitempty"`

	// MagpieUserAgent has every request go to the vendor with magpie's own
	// User-Agent (magpie/<version>). Off, the default, a key+URL provider is
	// sent the User-Agent the agent gave (pi, opencode, Claude Code…) as it
	// gave it (#1851, nb5p on Discord): a coding plan that serves only
	// agents it names, or the user's own gateway behind magpie, knows them
	// by it. One the agent didn't give, and magpie's own requests, go as
	// magpie either way. A signed-in account, a plugin's and one that goes
	// as a client of its vendor's own keep the identity their signing
	// gives (see PassesUserAgent). The opt-in "passUserAgent" it replaces
	// is the default now, so a file that still says it reads the same.
	MagpieUserAgent bool `json:"magpieUserAgent,omitempty"`

	// PinUpstream, on the Cline API, has its DeepSeek models answered only
	// by DeepSeek's own API (White Immortal on Discord) and its GLM models
	// only by Z.ai's (sdytman on Discord): Cline routes a model through an
	// AI gateway that may serve it from any host, and the maker's own
	// keeps its prompt cache. Since 2026-11-06 Cline refuses the
	// providerOptions field that pinned all but glm-5.3-flash, so only
	// that model is pinned now (#5442); the saved value is kept as set.
	// See ClinePin.
	PinUpstream bool `json:"pinUpstream,omitempty"`

	// AuthHeader is which header the key goes in on a third-party
	// Anthropic API, which is sent both x-api-key and Authorization:
	// Bearer by default (AuthBoth). A vendor that refuses the two together
	// (Aloha on Discord: "x-api-key 和 Authorization 不可以同时存在") is
	// sent one, AuthXAPIKey or AuthBearer: picked in the editor, or
	// learned from that refusal (RetryOneAuth). Anthropic's, Bedrock's and
	// Azure's own APIs, which take x-api-key alone, ignore it.
	AuthHeader string `json:"authHeader,omitempty"`

	// Unredacted has requests to a provider go as the agent wrote them,
	// unmasked by Settings' redaction, which keeps secrets from vendors:
	// for a model on this machine or the local network (Ollama, LM Studio,
	// a vLLM box; lc on Discord). It is the user's word, not the
	// address's (AcMilan on Discord), on a subscription or a plugin's
	// provider too (isee1_1 on Discord): the editor cautions while it is
	// on for one not local, and a relay run locally, or Ollama's cloud
	// models, pass a request on to a vendor whatever the address. A
	// signed-in account keeps it with its model picks (withPicks). See
	// SkipsRedaction.
	Unredacted bool `json:"unredacted,omitempty"`

	// ReplayReasoning has a Chat upstream given the reasoning_content a
	// conversation already carries, even when its host and model aren't
	// known to want it. A Responses history translated to Chat otherwise
	// loses the thinking on a tool loop of a local or relayed model. Only
	// reasoning the history has is sent: a tool turn without any is not
	// filled with a space (chatWantsReasoning stays the upstream's own
	// rule). Set with `magpie provider set <id> replay-reasoning=on|off`.
	ReplayReasoning bool `json:"replayReasoning,omitempty"`

	// InsecureTLS has magpie take the certificate of the provider's own
	// HTTPS host as it is, unchecked (#2383, fangzhengjin: a vLLM on the
	// LAN, Ollama behind a self-signed cert). Only a provider the user
	// added takes it (TakesInsecureTLS), and only for the hosts of its own
	// base URLs (UncheckedHosts); see Via.
	InsecureTLS bool `json:"insecureTLS,omitempty"`

	// HTTP1 has magpie speak HTTP/1.1 to the provider's own hosts, never
	// HTTP/2 (kepner_53726 on Discord: a company gateway whose HTTP/2
	// connections broke mid-reply with "tls: bad record MAC" while
	// HTTP/1.1 to it held). A provider the user added, a preset vendor's
	// and Remote magpie take it (TakesHTTP1), for the hosts of their own
	// base URLs (UncheckedHosts); see Via.
	HTTP1 bool `json:"http1,omitempty"`

	// ClientCert and ClientKey are the PEM files of a client certificate
	// magpie shows the provider's own HTTPS hosts when they ask for one,
	// and ServerCA a PEM CA their certificate may be signed by beside the
	// system's roots (#5596, clxsh, and hhdaxia on X: Remote magpie to a
	// magpie at home behind an Nginx that requires a client certificate,
	// or one with `magpie mtls` on). Only a provider the user added, and
	// Remote magpie, takes them (TakesClientCert), for the hosts of its
	// own base URLs (UncheckedHosts), on every request made for it:
	// models, the connection test, requests, quotas; see Via.
	ClientCert string `json:"clientCert,omitempty"`
	ClientKey  string `json:"clientKey,omitempty"`
	ServerCA   string `json:"serverCA,omitempty"`

	// ServerPin is the SHA-256 (lower-case hex) of the one server
	// certificate its own HTTPS hosts are taken with, trusted as it is
	// (Zhangzhangi on X: a magpie at home on a domain of its own with a
	// self-signed certificate, which macOS calls not standards
	// compliant): the certificate's chain, name and dates aren't checked
	// there, and any other certificate is refused. "" checks them as
	// usual. Taken where TakesClientCert is; see Via and PeekServerCert.
	ServerPin string `json:"serverPin,omitempty"`

	// Resolve connects a host name of the provider's own base URLs to
	// the places listed, as curl's --resolve does (quantum_lsfc on X: a
	// managed network sends some domains to an internal L4 SNI gateway,
	// an IP in the base URL fails, and /etc/hosts can't be edited): only
	// the TCP connection moves, the URL's name stays for TLS and Host. A
	// place is an IP address (with a port if it has its own) or
	// "dns:<name>", looked up at each connection; they are tried in
	// order, and when none connects the name is dialled as usual. Not
	// used through a proxy, which connects to the name itself. Taken where
	// TakesResolve is; a plugin's requests are made by its host, which has
	// no way to be told. See netproxy.WithResolve and CheckResolve.
	Resolve map[string][]string `json:"resolve,omitempty"`
	// Addresses are the provider's other addresses: a Remote magpie's,
	// the same computer's magpie reached another way (evjohnicu on X: at
	// home its LAN address, from outside through Tailscale or EasyTier),
	// and those of one the user added with a base URL of their own, its
	// backup base URLs (acezan on Discord). A request goes to the one that
	// last answered first, and to the next when it takes no connection; an
	// answer, a refusal or a 5xx too, is the provider's own. A Remote
	// magpie's are each a root as the base URL is (remoteMagpieEndpoints);
	// a custom provider's are kept as typed and mapped onto its URLs when
	// asked (customRoots). Taken where TakesAddresses is. See
	// netproxy.WithFailover.
	Addresses []string `json:"addresses,omitempty"`

	// Proxy is the proxy magpie's requests to this provider go through
	// (#237: Codex through one, a vendor at home without): "" follows
	// the global one (Settings' Proxy, the environment's, the system's),
	// "direct" none, anything else the proxy's address (http://, https://,
	// socks5://; host:port means http). Signed-in accounts keep it too.
	Proxy string `json:"proxy,omitempty"`
	// AccountProxies is, for a provider holding several accounts or keys
	// (Codex's accounts, a relay's keys…), the proxy of each one that has
	// one of its own, as Proxy takes one: an account by its name in lower
	// case, a key by its KeyID. One not in it follows Proxy (see
	// ProxyChoice).
	AccountProxies map[string]string `json:"accountProxies,omitempty"`
	// AccountModels is, for a provider holding several accounts or keys,
	// the models each one the user narrowed serves, and no others (#474):
	// an account by its name in lower case, a key by its KeyID. One not in
	// it serves every model the provider does (see account_models.go).
	AccountModels map[string][]string `json:"accountModels,omitempty"`
	// AccountModelsAll is the keys, by KeyID, the user set back to every
	// model (All models, or `accountmodels` with none): a Fetch models
	// that ticks a key's own list for it (key_models_refresh.go) leaves
	// these as the user set them.
	AccountModelsAll map[string]bool `json:"accountModelsAll,omitempty"`
	// AccountModelsSeen is, for each account or key in AccountModels, the
	// models the provider listed when the user saved that list: what its
	// picker offered. A model in neither is one the vendor added since,
	// which the list never left out on purpose (see AccountServes). A list
	// saved before it was kept has none, and is read by release date.
	AccountModelsSeen map[string][]string `json:"accountModelsSeen,omitempty"`
	// AccountAdded is, for each account (its name in lower case) or key
	// (its KeyID), the model ids the user added to it beyond the
	// provider's list (account_added.go): a model a Claude account was
	// given that no list names. They are listed with the provider's, and
	// go to the accounts that added them alone.
	AccountAdded map[string][]string `json:"accountAdded,omitempty"`
	// AccountCaps is, for a subscription, the share (1–99) of its usage
	// windows each account the user capped is used to at most, by its name
	// in lower case: past it, routing takes the account for used up until
	// the window renews (see account_caps.go). One not in it has no cap.
	// A share with a decimal keeps its whole percent here, rounded down,
	// and itself in AccountCapsPermille: read them by AccountCap.
	AccountCaps map[string]int `json:"accountCaps,omitempty"`
	// AccountCapsPermille is, by account as AccountCaps, a cap with a
	// decimal (99.9) in tenths of a percent (999), only where it has one
	// (dzxx on Discord). An older magpie leaves it out and reads the whole
	// percent beside it (account_caps.go).
	AccountCapsPermille map[string]int `json:"accountCapsPermille,omitempty"`
	// AccountWindowCaps is, for a subscription, the share of each usage
	// window an account is used to at most where the user set one for that
	// window apart (willz on Discord), by the account's name in lower case
	// and then the window's WindowCapID: 1–99, or 100 for none on it. A
	// window not in it takes the account's AccountCaps. A share with a
	// decimal is kept as AccountCaps keeps one.
	AccountWindowCaps map[string]map[string]int `json:"accountWindowCaps,omitempty"`
	// AccountWindowCapsPermille is AccountCapsPermille of the windows' own
	// shares, by account and window as AccountWindowCaps.
	AccountWindowCapsPermille map[string]map[string]int `json:"accountWindowCapsPermille,omitempty"`
	// AccountWindowAmounts is, for a subscription, the fixed amount of a
	// window's own unit (credits, requests, tokens) an account is used to
	// at most where the user set one in place of a share (9won_25273 on
	// Discord), by account and window as AccountWindowCaps. A window has
	// one or the other.
	AccountWindowAmounts map[string]map[string]float64 `json:"accountWindowAmounts,omitempty"`
	// AccountWindowPaces is, for a subscription, the usage windows an
	// account is held in once it has used more of them than their pace has
	// freed so far (chet030714 on X), by account and window as
	// AccountWindowCaps: true, or not there. A window may have a share or
	// an amount beside it (cap_pace.go). An older magpie doesn't know the
	// field and drops it when it saves the provider.
	AccountWindowPaces map[string]map[string]bool `json:"accountWindowPaces,omitempty"`
	// AccountCapModels is, by account as AccountCaps, the models alone all
	// of an account's caps stop, its windows' included (qzcn2 on X); one
	// not in it has its caps stop every model (cap_models.go). An older
	// magpie doesn't know the field, stops every model, and drops it when
	// it saves the provider.
	AccountCapModels map[string][]string `json:"accountCapModels,omitempty"`
	// CapStop, for a subscription whose accounts are capped, ends there
	// (plugins#349): while every account is held at its cap, a request is
	// answered 429, as the vendor would, rather than sent on to Fallback.
	// Off, the default, a fallback takes it. See gateway.Server.plan.
	CapStop bool `json:"capStop,omitempty"`
	// CapCareful is a capped account's usage read again before a request
	// is sent near its cap, and the account held while its usage can't be
	// told (plugins#349): unknown is not spent. Off, the default, routing
	// goes by the last reading, read again each minute. See
	// gateway.carefulDoubt.
	CapCareful bool `json:"capCareful,omitempty"`
	// CapsPassed: the request being routed isn't held by the usage caps
	// the user set on accounts and keys (CapsOf is none), as Claude Code's
	// auto mode check isn't (gateway.capsPass): set by the gateway on the
	// copy it routes, and on the accounts and keys taken from it, never
	// saved. Credits and extra usage set not to be spent still hold.
	CapsPassed bool `json:"-"`
	// AccountNames is, for a subscription, the name the user gave each
	// account they named (#1515: a team's seats told apart by who holds
	// them, not by a masked email), by the account's name in lower case.
	// It is magpie's own: the vendor's or plugin's sign-in never sees it
	// (see account_names.go).
	AccountNames map[string]string `json:"accountNames,omitempty"`
	// KeySpendCaps is, for a provider of API keys, how much each key the
	// user capped may spend, in USD as the Usage page prices its calls (or
	// typed in yuan, its USD worked out at the rate then), a day, a month
	// or in all, by its KeyID: past it, routing takes the key for used up
	// until the period renews (see key_spend.go).
	KeySpendCaps map[string]SpendCap `json:"keySpendCaps,omitempty"`
	// Budgets is, for a provider of API keys, how much the whole provider
	// may spend a day, a week or a month, as the Usage page prices its
	// calls (#1410), or how many tokens it may use (SpendCap.Tokens), at
	// most one of each a period: past one, routing takes the provider for
	// used up until that period renews (see budget.go).
	Budgets []SpendCap `json:"budgets,omitempty"`
	// KeyOwnBalances is, for a provider of API keys whose vendor tells no
	// balance, what the user typed is left on each key, by its KeyID: the
	// key's card shows it less what magpie priced its calls at since
	// (see key_balance_own.go).
	KeyOwnBalances map[string]OwnBalance `json:"keyOwnBalances,omitempty"`
	// KeyPriceRates is, for a provider of API keys, the price rate of each
	// key that bills at its own (@tnt12231 on X: one relay, keys in groups
	// at 0.5× and 1.2×), by its KeyID. A key not in it bills at PriceRate
	// (see key_rate.go).
	KeyPriceRates map[string]float64 `json:"keyPriceRates,omitempty"`
	// TopUpRate is, for a relay built on sub2api, what one of its dollars
	// cost the user, in US dollars (¥7 for $100 is about 0.01): each key's
	// group rate is read from the relay (key_rate_read.go) and the key
	// bills at that times this, unless it has a rate in KeyPriceRates.
	// 0 is none: no group rate is read.
	TopUpRate float64 `json:"topUpRate,omitempty"`
	// RateReadHours is, for a provider with a TopUpRate, how many hours a
	// key's read group rate stands before it is read again (@YIXIE233 on
	// X asked for 3), 1 to 168; 0 is the default, six.
	RateReadHours int `json:"rateReadHours,omitempty"`
	// KeyRateFactors is, for a provider with a TopUpRate, what each key's
	// read rate is multiplied by, by its KeyID (@YIXIE233 on X: groups of
	// one relay whose upstream caches differ cost 2-3x apart at the same
	// group rate). A key not in it has 1; a rate in KeyPriceRates is
	// never multiplied (see key_rate.go).
	KeyRateFactors map[string]float64 `json:"keyRateFactors,omitempty"`
	// EndpointPriceRates is, for a provider of API keys with two or more
	// APIs, the price rate calls on each API bill at, by the API (chat,
	// responses, anthropic, gemini; @iXerol on X: one router's key, its
	// OpenAI models on one rate and Google's on another). A key's own
	// rate in KeyPriceRates stands over it; an API not in it bills at the
	// key's read rate or PriceRate (see endpoint_rate.go).
	EndpointPriceRates map[string]float64 `json:"endpointPriceRates,omitempty"`
	// AgentAccounts is the account or key, by its id (AccountIDs), each
	// agent set to one uses alone, by the agent's id (nb5p on Discord: one
	// relay key for Claude Code, another for Codex); an agent not in it
	// uses every one (agent_accounts.go)
	AgentAccounts map[string]string `json:"agentAccounts,omitempty"`
	// OnlyAgents is the agents that may use the provider at all, by the
	// ids AgentAccounts has (CyberCaius on Discord: only Claude Code on
	// their own subscription); none for every agent (only_agents.go)
	OnlyAgents []string `json:"onlyAgents,omitempty"`
	// zeroRate marks a PriceRate of 0 that is a rate, a free group's, not
	// the price as listed; set by atKeyRate alone
	zeroRate bool
	// keyPeak is the peak hours read with the key's rate (#7286), set by
	// atKeyRate alone when it prices at that rate
	keyPeak *keyRatePeak
	// relayPriced says the key is priced at its new-api relay's own prices
	// read from the relay, times relayRate (its group's ratio × the top-up
	// rate × the key's factor), for a model the relay prices by the token
	// (relay_price_read.go); set by atKeyRate alone
	relayPriced bool
	relayRate   float64
	// ownKeyRate is the key's own rate (KeyPriceRates) when it prices at
	// one, which a price the user set for a model is billed at too; set by
	// atKeyRate alone
	ownKeyRate float64
	// modelAPIs holds unsaved per-model API overrides for one in-memory
	// operation (such as testing a model in the editor before Save); set by
	// WithModelAPIs alone. An empty protocol clears a saved override to Auto.
	modelAPIs map[string]Protocol
	// declaredResponses says Responses is the Chat URL, asked there for a
	// model the relay's list names on it; set by AskResponsesAtChatBase
	// alone, for the one request
	declaredResponses bool

	// BalanceURL, when set, is where the vendor tells what is left on a
	// key, asked with the key the way a chat request carries it; BalancePath
	// picks the amount out of the JSON reply (see balance.go). The vendors
	// magpie knows need neither.
	BalanceURL  string `json:"balanceURL,omitempty"`
	BalancePath string `json:"balancePath,omitempty"`
	// BalanceMethod is how BalanceURL is asked: "" (or GET), or POST with
	// no body, for an endpoint that answers only a POST (#2368). Any other
	// is refused when the balance is read (balanceMethodOf).
	BalanceMethod string `json:"balanceMethod,omitempty"`
	// BalanceEvery is the least time, in minutes, between two reads of
	// one key's balance, for a relay that limits how often its balance
	// is asked (cxzlw on Discord); 0 is magpie's own pace, a minute.
	// Asking a card again reads it at once.
	BalanceEvery int `json:"balanceEvery,omitempty"`
	// QuotaGroups are the allowances the user named, each read from the
	// Balance URL's reply or a URL of its own and shown on the provider's
	// card as a window of its own (quota_groups.go): a month's total and
	// the overseas models' share of it, apart.
	QuotaGroups []QuotaGroup `json:"quotaGroups,omitempty"`
	// NoBalanceProbe turns off the look for a balance query on a relay
	// added with no Balance URL (balance_probe.go).
	NoBalanceProbe bool `json:"noBalanceProbe,omitempty"`
	// BalanceToken is what a vendor tells the whole account's balance to,
	// where a key is told only what is left on itself: AiHubMix's system
	// access token, or a new-api relay's for its /api/user/self named in
	// BalanceURL (see TakesBalanceToken). It is asked with nothing else but
	// the provider's headers, when the endpoint is one named.
	BalanceToken string `json:"balanceToken,omitempty"`
	// KeyBalanceAuth is, by KeyID, the access token and user id of the
	// account a key belongs to, where it isn't BalanceToken's (keys of two
	// accounts at one relay): that key's balance is asked with them (see
	// key_balance_auth.go). A key not in it is asked as the provider says.
	KeyBalanceAuth map[string]KeyBalanceAuth `json:"keyBalanceAuth,omitempty"`
	// ZhipuTeam, for a Zhipu or Z.ai key on a team's GLM Coding Plan, is
	// the team's organization and project, from the BigModel console: the
	// team's windows are told to the key only with them (see
	// zhipuKeyTeamWindows). nil for a key of the user's own plan.
	ZhipuTeam *ZhipuTeam `json:"zhipuTeam,omitempty"`
	// Vertex, for a Google Vertex AI provider, is the project and location
	// its requests go to and the Google credentials that sign them, in
	// place of a key (see vertex.go).
	Vertex *Vertex `json:"vertex,omitempty"`

	// ModelsURL, when set, is where the vendor lists its models, for one
	// that lists them away from the base URL requests go to (Xiaomi MiMo's
	// plans are served at their own hosts, the list at api.xiaomimimo.com).
	ModelsURL string `json:"modelsURL,omitempty"`
	// MediaURL, when set, is the root the vendor's images and videos APIs
	// are under, for one that serves them away from its chat URL (a relay
	// with chat at /v1 and Volcengine Ark's images and video tasks at /v3;
	// chenxiang on Discord): <MediaURL>/images/generations, and
	// <MediaURL>/contents/generations/tasks or <MediaURL>/videos. Empty,
	// they are under the chat URL, as before (MediaBase).
	MediaURL string `json:"mediaURL,omitempty"`
	// MediaAPI is the format images and videos are asked in: "" for
	// auto (Volcengine Ark's at an ark.*.volces.com host, else OpenAI's),
	// MediaOpenAI or MediaArk as the user picked. A relay's host never
	// makes it Ark.
	MediaAPI string `json:"mediaAPI,omitempty"`
	// ListOff is the editor's Fetch the model list unticked (axelburks on
	// Discord): the vendor's list is never asked for, by a Fetch, a
	// Refresh, a test or a schedule, and the models served are the ids the
	// user added alone, not models.dev's nor a list fetched before. For a
	// vendor whose list names models by ids that can't be asked for
	// (Volcengine Ark's, where each is asked by an endpoint id the user
	// made). A key's provider only (ListsOff).
	ListOff bool `json:"listOff,omitempty"`

	// Models the user chose to expose. Empty means "the preset's picks, or
	// everything the vendor lists when that list is short" — unless NoModels.
	Models []string `json:"models,omitempty"`
	// Match are patterns picking models beside Models, as a routing
	// group's Match does (groupmatch.go: a glob with *, "re:…", "free:…"),
	// over the model's "provider/model" id or its own id (abcd___1 on
	// Discord: every GLM OpenCode lists, today's and those it lists
	// later). What they match is worked out each time the provider is
	// read (MatchedOf), never written into Models. With patterns and no
	// Models, only the models they match are served, none while they
	// match none. A file without it reads as before. See pickmatch.go.
	Match []string `json:"match,omitempty"`
	// NoModels is the user's Select none (#1818): with no Models picked,
	// none of its models are served — not to agents, not to any routing
	// group, not by a "provider/model" id — while its balance and usage
	// are still read and shown. Without it, no picks is the vendor's list
	// as ever, so a file saved before it reads as it did. A pick clears it.
	NoModels bool `json:"noModels,omitempty"`
	// BestInFamily is the editor's Best in family (Steven on Discord): with
	// no Models picked, of the vendor's list only the newest model of each
	// family is served (catalog.BestInFamily), so Opus 5.6, once listed,
	// takes Opus 5.5's place by itself. A request that names another of its
	// models is still served: no box was left unticked (Unticked). A
	// pick or Select none clears it (normalize); a file without it reads as
	// the vendor's list, as before.
	BestInFamily bool `json:"bestInFamily,omitempty"`
	// FreeOnly is the editor's Free only (niuniu_8964 on X): with no
	// Models picked, of the vendor's list only the models it marks free are
	// served (ListsFree: the editor's FREE badge), every one of them, so a
	// model OpenRouter lists as :free later is served, and one it stops
	// giving away leaves, with nothing saved; its list is fetched again
	// every LiveFilterEvery unless the user set a RefreshEvery. A pick,
	// Select none or Best in family clears it (normalize); a file without
	// it reads as the vendor's list, as before.
	FreeOnly bool `json:"freeOnly,omitempty"`
	// PickedFrom are the models the vendor listed when Models were saved: one
	// listed since is served beside picks that held every one listed then
	// (withNewlyListed), and one listed then and left unpicked stays out.
	PickedFrom []string `json:"pickedFrom,omitempty"`
	// Delisted are picks the provider's list stopped listing (dropGonePicks):
	// out of Models, so not served, until a list has them again, when they
	// go back among the picks (relistPicks). A plugin's list shrinks for a
	// while and comes back (多喝热水 on Discord: Our Free Model lists its
	// account channels' models only once its service has read them after a
	// restart, and a free pool it finds down leaves its list until it is
	// up), and the user's picks came back with it no more. Every save keeps
	// it but for what it picks again; Select none clears it.
	Delisted []string `json:"delisted,omitempty"`
	// DelistedAt is when the list left out the last pick still in Models,
	// so that every pick is in Delisted: none is served until then and
	// picksWait after it (waitsForPicks), and the list is served as if none
	// were picked from then on. A vendor takes a model off for good too:
	// WorkBuddy AI's free deepseek-v4.1-flash, a Free plan account's one
	// pick, left its list for hy3, and the account was served none
	// (maxleebeta on Discord). Zero, while some pick is still in Models, or
	// for picks set aside before it was kept.
	DelistedAt time.Time `json:"delistedAt,omitzero"`
	// ByHand are the Models the user typed in while the account's list
	// didn't have them, on an account offered only what its list has
	// (Account.listedOnly, Account.unusable): they are offered all the same,
	// where a pick made from the list that dropped it since isn't (#4772).
	// ChatGPT answers for some models it offers nobody (sleepy_bin_cat
	// on X: gpt-5.6-sol, hidden in its list). Whoever saves the picks says
	// which were typed; byHandWith keeps those the list lacks. See
	// by_hand.go.
	ByHand []string `json:"byHand,omitempty"`
	// RefreshEvery, for a provider of the user's own, is how often the
	// gateway fetches its model list by itself ("6h", "1d"; none, only when
	// asked), as Fetch models does (#2135). See autolist.go.
	RefreshEvery string `json:"refreshEvery,omitempty"`
	// AutoInclude are patterns over a model's id (a glob with *, or a
	// regular expression after "re:"): a model a fetch newly lists that one
	// matches joins Models, beside the picks already there (#2135).
	AutoInclude []string `json:"autoInclude,omitempty"`
	// Unlisted keeps the provider's own models out of the list agents see:
	// it serves only through the routing groups it is in, and by its
	// "provider/model" ids.
	Unlisted bool `json:"unlisted,omitempty"`
	// HideGrouped is the choice between that and every model listed: a model
	// leaves an agent's list only while a routing group in that same list
	// goes to it, and comes back when none does (T_t__biu on X: A and B in
	// groups over several providers, C, which one provider has, still
	// picked by itself). See grouped.go. Unlisted wins over it.
	HideGrouped bool `json:"hideGrouped,omitempty"`
	// HiddenDrawers are the provider's image models the user unticked in
	// its editor (321sssrt on X: an OpenAI key lists a dozen): left out of
	// every list one is picked from (Settings › Models › Images, another magpie's
	// list, Aside's) and of Automatic's choice, as an unticked chat model
	// is left out of the agents' lists. A deny list beside Models, not in
	// it: Models is what agents chat with, empty meaning the vendor's list,
	// so an image model put there would be offered to chat with, and
	// hiding one would mean picking every chat model. A request that names
	// one still draws with it, and so does the one Settings › Models › Images
	// names: a hidden pick is shown as picked, and said to be hidden.
	HiddenDrawers []string `json:"hiddenDrawers,omitempty"`
	// HiddenVideomakers are its video models unticked in its editor, as
	// HiddenDrawers are its image models (axelburks on Discord: a
	// Volcengine Ark key lists a dozen Seedance models): left out of
	// what lists video models to pick from (generate_video's, another
	// magpie's, /v1/models' ?kind=video) and of Automatic's choice. A
	// request that names one still makes its video.
	HiddenVideomakers []string `json:"hiddenVideomakers,omitempty"`
	// HiddenAPIModels are its embedding, rerank, speech-to-text and
	// text-to-speech models (and Decisions models, OpenAIDecisionModels)
	// unticked in its editor, as HiddenDrawers are
	// its image models (南京最清纯 on Discord: Qwen (China)'s embedding
	// models looked unticked and couldn't be ticked): left out of what
	// lists them to pick from (/v1/models' ?kind=embedding, rerank,
	// speech and transcription, another magpie's, Settings › Models ›
	// Speech) and of Speech's Automatic. A request that names one is
	// still served. One list for the four kinds: a model id is of one.
	HiddenAPIModels []string `json:"hiddenApiModels,omitempty"`
	// DecisionIDs are the OpenAI Decisions models the user added to an
	// OpenAI key's Decisions row by hand, beside gpt-6-luna
	// (OpenAIDecisionModels; new_niu_ma on X). Those unticked there are
	// in HiddenAPIModels, as an embedding model's are.
	DecisionIDs []string `json:"decisionIds,omitempty"`
	// Off switches the provider off without removing it: its keys and
	// settings stay, but agents aren't given its models, no request,
	// routing group or fallback goes to it, and its balance isn't asked,
	// until it is switched on again (#163) — for a key out of quota.
	Off bool `json:"off,omitempty"`
	// OffUntil is when a provider switched off for a while is on again by
	// itself (RFC 3339, provider_off_until.go; KaCli Core H on Discord), as
	// a key's or an account's timed stop: "" while it is on, or off until
	// switched on by hand.
	OffUntil string `json:"offUntil,omitempty"`
	// Contexts is how long a request the user says a model takes, in
	// tokens, over what the vendor or models.dev says: by model id, "*"
	// for all the provider's models. Agents are told it.
	Contexts map[string]int `json:"contexts,omitempty"`
	// Family is a tag the provider's models go by in which agents are
	// shown them (settings' Visible), with the provider's id.
	Family string `json:"family,omitempty"`

	Catalog string `json:"catalog,omitempty"` // models.dev id, for names and reasoning levels
	Website string `json:"website,omitempty"`
	KeysURL string `json:"keysUrl,omitempty"`

	// IconURL is a picture the vendor named in an import link, to be fetched
	// once the user confirms. It is only a carrier between parsing and that
	// fetch: Save drops it, so it never reaches providers.json.
	IconURL string `json:"iconUrl,omitempty"`

	// Hidden is set on an account the user removed from magpie; the
	// agent stays signed in, magpie just leaves it alone.
	Hidden bool `json:"hidden,omitempty"`
	// Quiet is set on a removed account whose "Add it back" line the user
	// dismissed: it is offered again only from the Add sheet (#116).
	Quiet bool `json:"quiet,omitempty"`
	// Tucked is set on a quiet one the user hid from the Add sheet too:
	// it is listed there only behind "Show N hidden", or when searched
	// for by name (#116).
	Tucked bool `json:"tucked,omitempty"`
	// Forgot is set on a removed account the user signed out of magpie
	// while its agent stays signed in, which magpie never signs out
	// (Claude Code): it is no longer listed among the removed, and stays
	// hidden until it is added back by a new sign-in (ikunbots on X).
	Forgot bool `json:"forgot,omitempty"`

	// Edited is when the user last changed the provider on any computer:
	// store sets it on a write that changes it, and keeps it on one of
	// magpie's own (a list fetched, a value learned) and on what sync
	// brings in from another computer (edited.go). A sync that finds the
	// provider changed on two computers keeps the one edited last, and
	// takes a change magpie made by itself for no edit (Luxzinw on X).
	Edited time.Time `json:"edited,omitzero"`

	// Account is set when the provider is an agent the user signed in to
	// (see account.go); it is derived, never stored.
	Account *Account `json:"-"`

	// keyView is set on p.WithKey(k): p as that one key is asked with,
	// at its plan, whose keys no longer tell plans apart (plansMixed)
	keyView bool
}

type file struct {
	Providers []Provider `json:"providers"`
	Groups    []Group    `json:"groups,omitempty"`
	// Searches are the web search APIs a model's search goes to when no
	// provider can search (see search_api.go).
	Searches []SearchAPI `json:"searches,omitempty"`
	// SearchesSet: Searches has held a search API, so an empty one is the
	// user's (they removed the last); magpie adds none of its own then
	// (AdoptSignedInSearch). Kept from the read on, whatever is stored.
	SearchesSet bool `json:"searchesSet,omitempty"`
	// SearchesCarried are the withdrawn plugins' search APIs whose
	// successor's API magpie put beside them once (carrySearch), so one
	// the user removes after that stays removed.
	SearchesCarried []string `json:"searchesCarried,omitempty"`
	// QuietSearchesDropped: the search APIs of a provider that acts only
	// when asked that magpie had put on the list itself were taken off,
	// once (dropQuietSearches); one the user adds after stays.
	QuietSearchesDropped bool `json:"quietSearchesDropped,omitempty"`
	// NativeFetchCarried: Settings' search fetch (settings.SearchFetch)
	// was carried onto DeepSeek's NativeFetch, or had nothing to carry
	// (CarryNativeFetch). Every write sets it, so a NativeFetch the user
	// sets, or a provider added, after this magpie is never carried over.
	NativeFetchCarried bool `json:"nativeFetchCarried,omitempty"`
	// NoAutoGroups: the user turned off the groups magpie finds on its
	// own (SetAutoGroups); the groups they made or changed stay.
	NoAutoGroups bool `json:"noAutoGroups,omitempty"`
	// AutoGroupSkip are the providers, by id, the user keeps out of the
	// groups magpie finds (SetAutoGroupSkip; chenxiang0010 on Discord):
	// their models are in none, so a model only one other provider serves
	// is no group. The groups the user made or changed keep them.
	AutoGroupSkip []string `json:"autoGroupSkip,omitempty"`
	// AutoGroupsOfOne: the user asked for a group of a model only one
	// provider serves too (SetAutoGroupsOfOne; realLemonawa on X), so
	// auto/<model> is there before a second provider lists it and stays
	// when one goes. Off, as it is unless set, a found group is a model
	// two or more providers serve.
	AutoGroupsOfOne bool `json:"autoGroupsOfOne,omitempty"`
	// Order is the order the user put the providers in on the Providers
	// tab (#499), by id; one not in it follows those that are, in the
	// order it was added (see SetOrder).
	Order []string `json:"order,omitempty"`
	// GroupOrder is the order the user put the routing groups in on the
	// Routing page (#779), by id, found ones among them; one not in it
	// follows those that are (see SetGroupOrder).
	GroupOrder []string `json:"groupOrder,omitempty"`
	// PluginLeft are the picks of a removed plugin's providers, set aside
	// when it was removed and put back when it is added again (#2057; see
	// plugin_left.go).
	PluginLeft []LeftRecord `json:"pluginLeft,omitempty"`
	// Deleted are the providers the user deleted, so the calls made to
	// one stay its own when another is added under its id (Renames).
	Deleted []Deleted `json:"deleted,omitempty"`
	// stamps is how store sets each provider's Edited (edited.go): the
	// user's change unless the writer says otherwise. Never stored.
	stamps stampMode
	// inPlace are Providers as storedProviders gives them, set where the
	// file is parsed to be shared. Never stored.
	inPlace []*Provider
}

// Path is the file the user's providers live in.
func Path() string { return appdir.Join(appdir.Config(), "providers.json") }

// load is the file for a read that goes on without it: start-up, the
// gateway, the catalog. One that can't be read is taken as empty there;
// what lists the providers to the user says so (FileError), and an edit
// refuses (read).
func load() file {
	f, _ := read()
	return f
}

// storedFile is load for a read that changes nothing, parsed once until the
// file changes: the gateway asked for one provider's proxy (storedPicks)
// and whether it is left alone (leftAlone) for each request and each
// background look, each a parse of the whole file, 3.6 GB of a live
// magpie's 33 GB in 53 minutes. What it returns is shared: the caller
// must not change it, nor a list or map in it.
func storedFile() *file {
	f, err := filememo.Read("providers", Path(), parseStored)
	if err != nil {
		return loadedFile()
	}
	return f
}

// loadedFile is storedFile when the file is missing, or doesn't decode:
// read's own way, its last good generation.
//
//go:noinline
func loadedFile() *file { return ptrTo(load()) }

func parseStored(b []byte) (*file, error) {
	f, err := parseProviders(b)
	return &f, err
}

// storedProviders are storedFile's providers in place: a Provider is 2 KB,
// and a loop by value copies each to look at its id, a few dozen times a
// request. Read only, as storedFile is.
func storedProviders() []*Provider {
	f := storedFile()
	if f.inPlace == nil {
		return inPlace(f.Providers) // load's, which nobody shares
	}
	return f.inPlace
}

// ptrTo is v where a pointer is wanted: a call's result has no address of
// its own.
func ptrTo[T any](v T) *T { return &v }

func inPlace(ps []Provider) []*Provider {
	out := make([]*Provider, len(ps))
	for i := range ps {
		out[i] = &ps[i]
	}
	return out
}

func parseProviders(b []byte) (file, error) {
	var f file
	err := json.Unmarshal(bytes.TrimPrefix(b, utf8BOM), &f)
	f.inPlace = inPlace(f.Providers)
	return f, err
}

// ErrUnreadable is a providers.json that is there but can't be read or
// decoded: never an empty catalog, to list as none, back up or write over.
var ErrUnreadable = errors.New("providers.json can't be read")

type unreadableError struct {
	path string
	err  error
}

func (e *unreadableError) Error() string {
	return fmt.Sprintf("%s can't be read (%v); magpie left it unchanged — fix it or move it aside", e.path, e.err)
}

func (e *unreadableError) Unwrap() []error { return []error{ErrUnreadable, e.err} }

// Reads used for an edit must keep errors: a broken file is not an empty
// catalog to write over. Only a missing file is a first use.
// fileReads counts read, for the test that a page's look at whether the
// file parses doesn't parse it again.
var fileReads atomic.Int64

func read() (file, error) {
	fileReads.Add(1)
	var f file
	b, err := steady.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, &unreadableError{Path(), err}
	}
	// An editor that saves with a byte-order mark leaves JSON that Go's
	// decoder refuses; read as broken, the file fell back to its .bak, an
	// older generation without what was saved since (#1821).
	b = bytes.TrimPrefix(b, utf8BOM)
	if err := json.Unmarshal(b, &f); err != nil {
		// one left all zero by a crash (#1505) is its last good generation
		bak, ferr := lastgood.Fallback(Path(), b, validProviders)
		if ferr != nil {
			return file{}, &unreadableError{Path(), err}
		}
		f = file{}
		if err := json.Unmarshal(bak, &f); err != nil {
			return file{}, &unreadableError{Path(), err}
		}
	}
	f.SearchesSet = f.SearchesSet || len(f.Searches) > 0
	return f, nil
}

// validProviders is providers.json's contents read as the catalog.
func validProviders(b []byte) bool {
	var f file
	return json.Unmarshal(bytes.TrimPrefix(b, utf8BOM), &f) == nil
}

var utf8BOM = []byte("\xef\xbb\xbf")

// FileError is why providers.json can't be read, nil when it can or isn't
// there: for what lists the providers to say so, not "none yet".
func FileError() error {
	// a file that parses, parsed once until it changes (storedFile): each
	// Providers page parsed the whole of it again only to see it does
	if _, err := filememo.Read("providers", Path(), parseStored); err == nil {
		return nil
	}
	_, err := read()
	return err
}

// Routings is the routing of each provider and group providers.json sets
// one for, read from the file alone: for what asks often (the rotation
// plugin's InUse), without building the catalog and reading every sign-in.
func Routings() ([]string, error) {
	f, err := read()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range f.Providers {
		if p.Routing != "" {
			out = append(out, p.Routing)
		}
	}
	for _, g := range f.Groups {
		if g.Routing != "" {
			out = append(out, g.Routing)
		}
	}
	return out, nil
}

// store replaces providers.json whole, through a file renamed over it, so
// that a read at that moment sees the old catalog or the new one, never a
// file cut short.
func store(f file) error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// a group as it was read has the models its patterns matched then
	// among its members: they are found again each time, never written
	f.Groups = slices.Clone(f.Groups)
	for i := range f.Groups {
		f.Groups[i] = f.Groups[i].stored()
	}
	f.SearchesSet = f.SearchesSet || len(f.Searches) > 0
	// whatever this magpie writes is from after the carry (CarryNativeFetch)
	f.NativeFetchCarried = true
	// a file edited by hand that doesn't parse is the user's, left as it
	// is: read gave its last good generation, and writing that with this
	// change over it lost the edit (sarosaka1023 on X)
	if err := lastgood.KeepEdited(p, validProviders, 0o600); err != nil {
		if e := (*lastgood.EditedError)(nil); errors.As(err, &e) {
			return &unreadableError{p, errors.New(e.Why)}
		}
		return err
	}
	// what each group and provider was before this write: for the groups'
	// history, and when each provider was last edited (stampEdited)
	histMu.Lock()
	was, known := storedNow()
	if known {
		f.Providers = stampEdited(f.Providers, was.Providers, f.stamps, time.Now().UTC())
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		histMu.Unlock()
		return err
	}
	if err := writeStored(p, append(b, '\n')); err != nil {
		histMu.Unlock()
		return err
	}
	if known {
		recordGroups(was.Groups, f.Groups)
	}
	histMu.Unlock()
	pruneIcons(f)
	// what agents were handed of the catalog may be out of date now
	catalog.Touched()
	// and a request waiting to ask a provider again asks it as saved now
	editedNow()
	return nil
}

// All lists the configured providers in the order they were added, then
// the signed-in agents. An entry in the file with no URL is only the
// model picks for one of those accounts. A request that holds the catalog
// (Hold) builds it once: each build reads every agent's sign-in, a keychain
// item or a CLI's among them, and Codex's /models asked for it seven times
// over, past the 5 s Codex waits for the list (#746).
func All() []Provider {
	shared := sharedAll()
	out := make([]Provider, len(shared))
	for i := range shared {
		out[i] = shared[i]
		out[i].unshare() // callers change theirs, Keys[i] and Headers included
	}
	return out
}

// sharedAll is All without its copies, only for reading: the providers a
// request holds, less the accounts discovery off leaves out. Find, a
// model's price and a value resolved each copied every provider, every
// account's keys and headers, to read one (~15 MB in 2 minutes of an
// idle magpie with its window open).
func sharedAll() []Provider {
	held := heldOf("all", allProviders)
	// asked once, from the settings a held look has read already: asked for
	// each account, settings.json was parsed for every account of every
	// model's price (agent.magpieModels, the GUI's drift every 15s and dsh's
	// round every 30s), most of an idle magpie's CPU (xsw on Discord)
	off := lazy.Value(func() bool { return settings.AccountDiscoveryOffIn(heldSettings()) })
	for i := range held {
		if p := &held[i]; p.Account != nil && off() && !p.publicAccount() {
			out := held[:i:i] // the first append copies
			for j := i + 1; j < len(held); j++ {
				if p := &held[j]; p.Account == nil || p.publicAccount() {
					out = append(out, held[j:j+1]...)
				}
			}
			return out
		}
	}
	return held
}

// clone is p with its settings unshared (unshare).
func (p Provider) clone() Provider {
	p.unshare()
	return p
}

// unshare gives p settings of its own: slices, maps and pointers copied.
// Account, the sign-in's runtime, stays shared.
func (p *Provider) unshare() {
	p.Was = slices.Clone(p.Was)
	p.Gave = slices.Clone(p.Gave)
	p.Keys = slices.Clone(p.Keys)
	p.Fallback = slices.Clone(p.Fallback)
	p.Models = slices.Clone(p.Models)
	p.Match = slices.Clone(p.Match)
	p.PickedFrom = slices.Clone(p.PickedFrom)
	p.Delisted = slices.Clone(p.Delisted)
	p.ByHand = slices.Clone(p.ByHand)
	p.AutoInclude = slices.Clone(p.AutoInclude)
	p.Headers = maps.Clone(p.Headers)
	p.ExtraBody = maps.Clone(p.ExtraBody)
	p.ReplyHeaders = slices.Clone(p.ReplyHeaders)
	p.PassHeaders = slices.Clone(p.PassHeaders)
	p.AccountProxies = maps.Clone(p.AccountProxies)
	p.AccountCaps = maps.Clone(p.AccountCaps)
	p.AccountCapsPermille = maps.Clone(p.AccountCapsPermille)
	p.AccountNames = maps.Clone(p.AccountNames)
	p.KeySpendCaps = maps.Clone(p.KeySpendCaps)
	p.Budgets = slices.Clone(p.Budgets)
	p.KeyOwnBalances = maps.Clone(p.KeyOwnBalances)
	p.KeyPriceRates = maps.Clone(p.KeyPriceRates)
	p.KeyRateFactors = maps.Clone(p.KeyRateFactors)
	p.EndpointPriceRates = maps.Clone(p.EndpointPriceRates)
	p.KeyBalanceAuth = maps.Clone(p.KeyBalanceAuth)
	p.KeyAccessKeys = maps.Clone(p.KeyAccessKeys)
	p.QuotaGroups = cloneQuotaGroups(p.QuotaGroups)
	p.AgentAccounts = maps.Clone(p.AgentAccounts)
	p.OnlyAgents = slices.Clone(p.OnlyAgents)
	p.PiPool = slices.Clone(p.PiPool)
	if p.AccountWindowCaps != nil {
		p.AccountWindowCaps = cloneNested(p.AccountWindowCaps)
	}
	if p.AccountWindowCapsPermille != nil {
		p.AccountWindowCapsPermille = cloneNested(p.AccountWindowCapsPermille)
	}
	if p.AccountWindowAmounts != nil {
		m := make(map[string]map[string]float64, len(p.AccountWindowAmounts))
		for k, v := range p.AccountWindowAmounts {
			m[k] = maps.Clone(v)
		}
		p.AccountWindowAmounts = m
	}
	if p.AccountWindowPaces != nil {
		m := make(map[string]map[string]bool, len(p.AccountWindowPaces))
		for k, v := range p.AccountWindowPaces {
			m[k] = maps.Clone(v)
		}
		p.AccountWindowPaces = m
	}
	p.AccountConcurrency = maps.Clone(p.AccountConcurrency)
	p.AccountWeights, p.AccountWeightTenths = maps.Clone(p.AccountWeights), maps.Clone(p.AccountWeightTenths)
	p.Contexts = maps.Clone(p.Contexts)
	p.MaxImages = maps.Clone(p.MaxImages)
	p.AccountModelsAll = maps.Clone(p.AccountModelsAll)
	if p.AccountModels != nil {
		m := make(map[string][]string, len(p.AccountModels))
		for k, v := range p.AccountModels {
			m[k] = slices.Clone(v)
		}
		p.AccountModels = m
	}
	if p.AccountModelsSeen != nil {
		m := make(map[string][]string, len(p.AccountModelsSeen))
		for k, v := range p.AccountModelsSeen {
			m[k] = slices.Clone(v)
		}
		p.AccountModelsSeen = m
	}
	if p.AccountAdded != nil {
		m := make(map[string][]string, len(p.AccountAdded))
		for k, v := range p.AccountAdded {
			m[k] = slices.Clone(v)
		}
		p.AccountAdded = m
	}
	if p.AccountCapModels != nil {
		m := make(map[string][]string, len(p.AccountCapModels))
		for k, v := range p.AccountCapModels {
			m[k] = slices.Clone(v)
		}
		p.AccountCapModels = m
	}
	p.RateWindows = slices.Clone(p.RateWindows)
	p.Addresses = slices.Clone(p.Addresses)
	p.HiddenDrawers = slices.Clone(p.HiddenDrawers)
	p.HiddenVideomakers = slices.Clone(p.HiddenVideomakers)
	p.HiddenAPIModels = slices.Clone(p.HiddenAPIModels)
	p.DecisionIDs = slices.Clone(p.DecisionIDs)
	if p.Resolve != nil {
		m := make(map[string][]string, len(p.Resolve))
		for k, v := range p.Resolve {
			m[k] = slices.Clone(v)
		}
		p.Resolve = m
	}
	if p.MaxConcurrency != nil {
		v := *p.MaxConcurrency
		p.MaxConcurrency = &v
	}
	if p.MaxAccounts != nil {
		v := *p.MaxAccounts
		p.MaxAccounts = &v
	}
	if p.RetryCount != nil {
		v := *p.RetryCount
		p.RetryCount = &v
	}
	if p.ZhipuTeam != nil {
		v := *p.ZhipuTeam
		p.ZhipuTeam = &v
	}
	if p.Vertex != nil {
		v := *p.Vertex
		p.Vertex = &v
	}
}

// AllBuilt counts the times All built the list anew, for tests.
var AllBuilt atomic.Int64

// AllBuiltAt is when the build All last counted was asked for (allProviders
// entered, the hold's rule read at once after), for a test to judge a build
// by when it was asked, not by when the request that asked began (#2965).
var AllBuiltAt atomic.Int64

func allProviders() []Provider {
	AllBuilt.Add(1)
	AllBuiltAt.Store(time.Now().UnixNano())
	own := ownStored()
	// the kept list is every build's: a list of this build's own, which
	// the accounts are added to and ordered
	out, picks := slices.Clone(own.own), own.picks
	if own.timed {
		// a key whose timed stop is over is on again for every reader at
		// once, before the next write keeps it so (key_off_until.go)
		wakeKeysDue(out, offClock())
	}
	keyed := len(out)
	for _, a := range Accounts() {
		if _, taken := find(out, a.ID); taken || picks[a.ID].Hidden {
			continue
		}
		a = withPicks(a, picks[a.ID])
		if a.ID == "cursor" { // picked before its efforts were one model
			a.Models = cursorPicks(a.Models)
		}
		if a.ID == "antigravity" { // picked before its levels were one model
			a.Models = antigravityPicks(a.Models)
		}
		// a plugin's, picked before its plugin listed them as one model
		// (plugin_former.go)
		a = withFormerPicks(a)
		out = append(out, a)
	}
	if own.timed {
		// and a provider's, its own or a signed-in account's picks
		// (provider_off_until.go)
		wakeProvidersDue(out, offClock())
	}
	showDisplayNames(out, out[keyed:])
	return ordered(out, own.order)
}

// ownFile is providers.json's own providers, normalized, the picks it
// keeps for signed-in accounts, and its order.
type ownFile struct {
	own   []Provider
	picks map[string]Provider
	order []string
	// timed: a key of own, or a provider, is off for a while (keysTimed,
	// providersTimed), so a build looks for one whose time is up
	timed bool
}

// ownStored is ownOf the file, parsed and normalized once until the file
// changes (filememo), not at each build of the list: a build is asked
// for by every request and every poll, and the whole file's parse and
// normalize were most of what it allocated (~10 MB of the ~110 MB two
// minutes of an open Usage page allocated). What it returns is shared:
// no caller changes it, nor a list or map in it. A file that is missing
// or doesn't decode is read's way, its last good generation.
func ownStored() ownFile {
	f, err := filememo.Read("providers-own", Path(), parseOwn)
	if err != nil {
		f := load()
		own, picks := ownOf(f)
		return ownFile{own, picks, f.Order, keysTimed(own) || providersTimed(own, picks)}
	}
	return f
}

func parseOwn(b []byte) (ownFile, error) {
	f, err := parseProviders(b)
	if err != nil {
		return ownFile{}, err
	}
	own, picks := ownOf(f)
	return ownFile{own, picks, f.Order, keysTimed(own) || providersTimed(own, picks)}, nil
}

// ownOf is f's providers of the user's own, and the model picks it keeps
// for the signed-in accounts by id.
func ownOf(f file) (own []Provider, picks map[string]Provider) {
	picks = map[string]Provider{}
	for _, p := range f.Providers {
		p = normalize(p)
		if !hasEndpoint(p) {
			picks[p.ID] = p
			continue
		}
		own = append(own, p)
	}
	return own, picks
}

// withPicks is the signed-in account a with what the user set on its
// provider (pk, as providers.json keeps it): its models, routing, limits
// and queue. The account the agent is signed in to gets them in All, and
// each other account in use beside it in AlsoOn, so that every account of
// the provider keeps the same settings (#1899: a second WorkBuddy AI
// account queued 62s with the wait set to 1s).
func withPicks(a, pk Provider) Provider {
	a = accountSettings(a, pk)
	a.ShownAs = pk.ShownAs // set when pk is one of All
	return a
}

// accountSettings is a with every setting a signed-in account keeps in
// providers.json taken from pk. It is the one list both ways go through:
// Save writes what it copies, and withPicks reads the same back. Two lists
// drifted apart, and a setting on one alone was lost: #4738's
// additional-tools=on on a Codex account was on neither, PaulT's price
// rate on neither, an account's extraBody and reply headers were read
// back but never written, and its rests out of quota and after failures
// written but never read back.
func accountSettings(a, pk Provider) Provider {
	a.DisplayName = pk.DisplayName
	a.PickedFrom, a.Delisted, a.DelistedAt, a.ByHand = pk.PickedFrom, pk.Delisted, pk.DelistedAt, pk.ByHand
	a.Models, a.Unlisted, a.HideGrouped, a.Off, a.Fallback, a.Routing, a.Affinity, a.KeepLogin, a.KeepLoginAs, a.Contexts, a.Family = pk.Models, pk.Unlisted, pk.HideGrouped, pk.Off, pk.Fallback, pk.Routing, pk.Affinity, pk.KeepLogin, pk.KeepLoginAs, pk.Contexts, pk.Family
	a.OffUntil = pk.OffUntil // a timed stop (provider_off_until.go)
	a.SwitchOnly, a.RestartApp, a.AutoSwitch, a.AutoSwitchSet = pk.SwitchOnly, pk.RestartApp, pk.AutoSwitch, pk.AutoSwitchSet
	a.SwitchNext = pk.SwitchNext
	a.PiAutoSwitch, a.PiPool = pk.PiAutoSwitch, slices.Clone(pk.PiPool)
	a.CodexContinue = pk.CodexContinue

	a.Isolated = pk.Isolated
	a.Sink, a.NoModels, a.BestInFamily, a.FreeOnly = pk.Sink, pk.NoModels, pk.BestInFamily, pk.FreeOnly
	a.NativeCompaction = pk.NativeCompaction
	// ChatGPT's socket=, and a Copilot account's socket=off (#9074)
	a.Socket = pk.Socket
	a.PromptAsWritten = pk.PromptAsWritten
	// a deferred tool a tool search loaded goes where it was loaded, set
	// with `magpie provider set <id> additional-tools=on` (#2660, #4738)
	a.AdditionalTools, a.AdditionalToolsOff = pk.AdditionalTools, pk.AdditionalToolsOff
	// Send requests unmasked, the user's for a subscription and a
	// plugin's provider too (isee1_1 on Discord)
	a.Unredacted = pk.Unredacted
	// Replay a conversation's reasoning_content to a Chat upstream
	a.ReplayReasoning = pk.ReplayReasoning
	a.Proxy, a.AccountProxies, a.AccountModels, a.AccountModelsAll, a.AccountModelsSeen = pk.Proxy, pk.AccountProxies, pk.AccountModels, pk.AccountModelsAll, pk.AccountModelsSeen
	a.AccountAdded = pk.AccountAdded
	a.AccountCaps, a.AccountWindowCaps, a.AccountWindowAmounts = pk.AccountCaps, pk.AccountWindowCaps, pk.AccountWindowAmounts
	a.AccountWindowPaces, a.AccountCapModels = pk.AccountWindowPaces, pk.AccountCapModels
	a.AccountCapsPermille, a.AccountWindowCapsPermille = pk.AccountCapsPermille, pk.AccountWindowCapsPermille
	a.CapStop, a.CapCareful = pk.CapStop, pk.CapCareful
	a.UseFirst = pk.UseFirst
	a.NoStandIn = pk.NoStandIn
	a.AccountNames = pk.AccountNames
	a.AgentAccounts = pk.AgentAccounts // the account each agent uses
	a.OnlyAgents = pk.OnlyAgents       // the agents that may use it at all
	a.MaxConcurrency, a.PinUpstream = pk.MaxConcurrency, pk.PinUpstream
	a.MaxAccounts = pk.MaxAccounts
	a.AccountConcurrency, a.QueueLimit, a.QueueWait, a.NoQueue = pk.AccountConcurrency, pk.QueueLimit, pk.QueueWait, pk.NoQueue
	a.AccountWeights, a.AccountWeightTenths = pk.AccountWeights, pk.AccountWeightTenths
	a.MaxRPM = pk.MaxRPM
	a.WindowRequests, a.WindowMinutes = pk.WindowRequests, pk.WindowMinutes
	a.MaxSessions = pk.MaxSessions
	a.MaxImages = pk.MaxImages
	a.ImageSide = pk.ImageSide
	// how long a request to it alone is kept while it is busy
	a.Patience = pk.Patience
	// and how long its replies may take to begin (FirstToken)
	a.FirstToken = pk.FirstToken
	// how long its accounts rest out of quota, and the most they rest
	// while they keep failing (#2008); or not at all for a limit
	a.QuotaRest, a.QuotaResetAt, a.RestCap, a.LimitRestOff = pk.QuotaRest, pk.QuotaResetAt, pk.RestCap, pk.LimitRestOff
	a.RateRestOff = pk.RateRestOff
	// and the most they rest for a limit, and whether one is asked again
	// in place (#1421)
	a.LimitRestCap, a.RetryInPlaceOff = pk.LimitRestCap, pk.RetryInPlaceOff
	// and how often and on what it is asked again (#10287)
	a.RetryCount, a.RetryCodes, a.PassCodes = pk.RetryCount, pk.RetryCodes, pk.PassCodes
	// what it bills against the official price (#819): an account's editor
	// sets it as a key provider's does (PaulT on Discord, Codex)
	a.PriceRate = pk.PriceRate
	// counted free by the user's word, every account alike
	a.CountFree = pk.CountFree
	// and how it bills, by the user's word (BillingKind)
	a.Billing = pk.Billing
	// the hours the provider bills at its own rate (#2463), as the editor
	// keeps them for the account like the rest of these
	a.RateWindows = pk.RateWindows
	// the extra body fields written for it, which a ChatGPT account's
	// requests take (WithExtraBody, magpie-releases#18)
	a.ExtraBody = pk.ExtraBody
	// the image models unticked in its editor (HiddenDrawers)
	a.HiddenDrawers = pk.HiddenDrawers
	a.HiddenVideomakers = pk.HiddenVideomakers
	a.HiddenAPIModels = pk.HiddenAPIModels
	a.DecisionIDs = pk.DecisionIDs
	// and the headers of its replies passed on (#4145)
	a.ReplyHeaders = pk.ReplyHeaders
	// and the headers of the agent's requests passed on
	a.PassHeaders = pk.PassHeaders
	// and whether sync keeps it on this computer: dropped here, Only on
	// this device did nothing for a subscription and never said so (#7229)
	a.ThisDevice = pk.ThisDevice
	return a
}

// Hidden lists the signed-in accounts the user removed from magpie. The
// file is read once, as parsed until it changes: a parse of it for each
// account was 68 MB of the Providers page's 1.4 GB in twenty loads.
func Hidden() []Provider {
	var out []Provider
	saved := storedFile().Providers
	// most users removed none: then no account is made at all (Accounts
	// reads every sign-in, ~0.6 MB each poll of the Providers page,
	// which asks twice, here and through Excluded)
	if !slices.ContainsFunc(saved, func(p Provider) bool { return p.Hidden }) {
		return nil
	}
	for _, a := range Accounts() {
		for _, p := range saved {
			if p.ID == a.ID && p.Hidden {
				a.Quiet, a.Tucked = p.Quiet, p.Tucked
				out = append(out, a)
			}
		}
	}
	return out
}

func find(ps []Provider, id string) (Provider, bool) {
	for _, p := range ps {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Find looks a provider up by id (or name, case-insensitively).
func Find(id string) (*Provider, error) {
	p, err := findIn(sharedAll(), id)
	if p != nil {
		c := p.clone() // the caller's to change, as All's are
		p = &c
	}
	return p, err
}

func findIn(all []Provider, id string) (*Provider, error) {
	if p := lookIn(all, id); p != nil {
		return p, nil
	}
	return nil, fmt.Errorf("no provider %q — magpie providers lists them%s", id, readElsewhere())
}

// lookIn is findIn without its error, which looks on disk for where else
// this magpie's files may be (readElsewhere): a request's model not found
// among the providers asked it twice, for nothing (#3394).
func lookIn(all []Provider, id string) *Provider {
	q := strings.ToLower(strings.TrimSpace(id))
	// an id before a name: a provider of the user's called WorkBuddy isn't
	// the workbuddy subscription
	if i := slices.IndexFunc(all, func(p Provider) bool { return p.ID == q }); i >= 0 {
		return &all[i]
	}
	// by index, and copied only when found: ranged by value and returned
	// by address, every provider looked at was copied to the heap, some
	// 8 MB of what 16 GUI polls allocated in a sandbox
	for i := range all {
		if lowerIs(all[i].Name, q) {
			p := all[i]
			return &p
		}
	}
	for i := range all {
		if slices.Contains(all[i].Was, q) {
			p := all[i]
			return &p
		}
	}
	return nil
}

// lowerIs is strings.ToLower(s) == lower without making the lowered
// string, which lookIn made for every provider it looked at by name. Each
// of s's runes lowered as ToLower lowers it (an invalid byte read as
// U+FFFD, as ToLower writes it) is the next rune of lower.
func lowerIs(s, lower string) bool {
	for _, r := range s {
		got, n := utf8.DecodeRuneInString(lower)
		if n == 0 || got == utf8.RuneError && n == 1 || got != unicode.ToLower(r) {
			return false
		}
		lower = lower[n:]
	}
	return lower == ""
}

// readElsewhere says, for a provider not found, that this magpie reads its
// files from another folder than the app's when XDG_CONFIG_HOME moves them
// and the app's has some (蒙面人 on Discord: a terminal's magpie had no
// Antigravity, which the window showed signed in).
func readElsewhere() string {
	def := appdir.Redirected()
	if def == "" || !isFile(filepath.Join(def, "providers.json")) && !isFile(filepath.Join(def, "logins.json")) {
		return ""
	}
	return fmt.Sprintf("\n  this magpie reads its files from %s, as XDG_CONFIG_HOME says; the app opened from the Dock or Start menu keeps them in %s. Run it with XDG_CONFIG_HOME unset (env -u XDG_CONFIG_HOME magpie …) to use those", appdir.Config(), def)
}

// Slug derives an id from a name: "My Relay" → "my-relay".
func Slug(name string) string {
	// Fast check: already a canonical lowercase [a-z0-9-] slug with no
	// leading, trailing, or consecutive '-'.
	n := len(name)
	if n == 0 {
		return ""
	}
	nonASCII := false
	clean := name[0] != '-' && name[n-1] != '-'
	prevDash := false
	for i := range n {
		c := name[i]
		if c >= 0x80 {
			nonASCII = true
			clean = false
			break
		}
		if ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') {
			prevDash = false
		} else if c == '-' && !prevDash {
			prevDash = true
		} else {
			clean = false
		}
	}
	if clean {
		return name
	}
	var stack [64]byte
	var b []byte
	if !nonASCII {
		if n <= len(stack) {
			b = stack[:0]
		} else {
			b = make([]byte, 0, n)
		}
		pending := false
		for i := range n {
			c := name[i]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') {
				if pending {
					b = append(b, '-')
					pending = false
				}
				b = append(b, c)
			} else if len(b) > 0 {
				pending = true
			}
		}
		return string(b)
	}
	low := strings.ToLower(name)
	b = make([]byte, 0, len(low))
	pending := false
	for _, r := range low {
		if ('a' <= r && r <= 'z') || ('0' <= r && r <= '9') {
			if pending {
				b = append(b, '-')
				pending = false
			}
			b = append(b, byte(r))
		} else if len(b) > 0 {
			pending = true
		}
	}
	return string(b)
}

// Save adds or replaces a provider.
func Save(p Provider) error { return save(p, false, stampEdits) }

// SavePicks is Save of a provider whose picks (Models) the user has just
// made, looking at its list as it is now: in an editor, the TUI's toggles
// or `models=`. The list is kept with them as the list they were picked
// from (PickedFrom) even when they are the picks saved before. A model
// listed since and served beside those picks (withNewlyListed), which the
// editor shows ticked, is then left out when the user unticks it: kept
// with the old list, it was new again and came back on every Save (Alex
// on Discord: OpenCode Go's free models, Zen's listed beside them since
// 12-02, couldn't be unticked). Save of the same picks for anything else
// (a rename, a proxy) keeps the list they were picked from.
func SavePicks(p Provider) error { return save(p, true, stampEdits) }

// saveKept is Save of a change magpie made by itself, which keeps when
// the user last edited the provider (edited.go).
func saveKept(p Provider) error { return save(p, false, stampKept) }

func save(p Provider, picked bool, stamps stampMode) error {
	// a key given a Vertex AI provider is refused here, before normalize
	// drops it: it would never be sent
	if p.IsVertex() && len(p.Keys) > 0 {
		return errors.New("Google Vertex AI takes one API key")
	}
	// a base URL with no key is refused before normalize drops it
	if p.IsVertex() && p.Vertex != nil && strings.TrimSpace(p.Vertex.BaseURL) != "" && strings.TrimSpace(p.Key) == "" {
		return errors.New("a base URL is for an API key: Google credentials are sent only to Google's own address")
	}
	p = normalize(p)
	p.IconURL = "" // import-only: never stored
	if !p.Off {
		p.OffUntil = "" // a time is only an off provider's
	}
	// where a picture came from goes only with that picture
	if p.IconFrom = strings.TrimSpace(p.IconFrom); !strings.HasPrefix(p.Icon, iconPrefix) {
		p.IconFrom = ""
	}
	if p.ID == "" {
		p.ID = Slug(p.Name)
	}
	// an id stored already is the provider's, whatever it is: one put in
	// providers.json by hand ("b.ai") was refused on every Save, so the
	// editor could neither change it nor rename it to one that is right
	// (01huadalang on Discord: 我不管改成什么都显示不能用 b.ai)
	if p.ID == "" || p.ID != Slug(p.ID) && !stored(p.ID) {
		return fmt.Errorf("provider id must be lowercase letters, digits and dashes, not %q", p.ID)
	}
	if p.ID == "magpie" {
		return errors.New(`"magpie" is what agents call the gateway itself; pick another id`)
	}
	if p.ID == strings.TrimSuffix(GroupPrefix, "/") {
		return errors.New(`"group" starts the ids of routing groups; pick another id`)
	}
	if p.ID == autoID && !stored(p.ID) { // one saved before keeps it (autoRefsOn)
		return errAutoID
	}
	if err := settings.CheckProxy(p.Proxy); err != nil {
		return err
	}
	if err := checkAccountProxies(p.AccountProxies); err != nil {
		return err
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	if _, ok := find(Accounts(), p.ID); ok || p.ID == "kiro" && (p.Key != "" || stored(p.ID)) {
		// an account keeps only the user's model picks; the rest is the
		// agent's own sign-in. One the user removed stays removed: only
		// ShowAccount brings it back. Kiro's alone also keeps a key, which
		// it takes in place of a sign-in — so saving one is how a Kiro
		// that isn't signed in is added.
		key := ""
		if p.ID == "kiro" {
			key = p.Key
		}
		name, err := displayNameFor(p.ID, p.DisplayName)
		if err != nil {
			return err
		}
		p.DisplayName = name
		p = accountSettings(Provider{ID: p.ID, Key: key, Hidden: hiddenAccount(p.ID), Quiet: quietAccount(p.ID), Tucked: tuckedAccount(p.ID)}, p)
	} else {
		p.DisplayName = ""               // its Name is the user's own
		p.AccountProxies = keyProxies(p) // a provider of keys proxies each key apart
		if subscriptionID(p.ID) && !stored(p.ID) {
			// taken, it would hide that subscription once signed in
			return fmt.Errorf("%q is the id of the %s subscription; pick another name", p.ID, p.ID)
		}
		if p.IsVertex() {
			if err := p.Vertex.check(p.Key != ""); err != nil {
				return err
			}
		} else if !hasEndpoint(p) {
			if p.Preset == AzurePreset {
				return errors.New("Azure OpenAI needs your resource's endpoint, e.g. https://<resource>.openai.azure.com")
			}
			return errors.New("a provider needs a base URL")
		}
		if p.InsecureTLS && !p.TakesInsecureTLS() {
			return fmt.Errorf("%s is a preset's: only a provider you added with your own base URL can skip the certificate check", p.Name)
		}
		if len(p.Resolve) > 0 {
			if !p.TakesResolve() {
				return fmt.Errorf("%s: a connect address is only for a provider you added with a base URL of its own, or a preset you pointed at your own server", p.ID)
			}
			r, err := netproxy.CheckResolve(p.Resolve)
			if err != nil {
				return fmt.Errorf("%s: %w", p.ID, err)
			}
			p.Resolve = r
		}
		if err := p.checkAddresses(); err != nil {
			return err
		}
		if p.HTTP1 && !p.TakesHTTP1() {
			return fmt.Errorf("%s: a subscription, a plugin's provider and Vertex AI can't be held to HTTP/1.1", p.Name)
		}
		if v := strings.TrimSpace(p.ServerPin); v != "" {
			if p.ServerPin = netproxy.NormalPin(v); p.ServerPin == "" {
				return fmt.Errorf("%s: %q isn't a certificate's SHA-256 fingerprint (64 hex digits)", p.ID, v)
			}
			if !p.TakesServerPin() {
				return fmt.Errorf("%s: a trusted server certificate is only for an https:// address of your own: a provider you added with a base URL of its own, Remote magpie, or a preset you pointed at your own server", p.ID)
			}
		}
		if p.ClientCert != "" || p.ClientKey != "" || p.ServerCA != "" {
			if !p.TakesClientCert() {
				return fmt.Errorf("%s: a client certificate or server CA is only for a provider you added with a base URL of its own, or Remote magpie", p.ID)
			}
			for _, f := range []*string{&p.ClientCert, &p.ClientKey, &p.ServerCA} {
				v, err := CertPath(*f)
				if err != nil {
					return fmt.Errorf("%s: %w", p.ID, err)
				}
				*f = v
			}
			if err := netproxy.CheckClientCert(p.ClientCert, p.ClientKey, p.ServerCA); err != nil {
				return fmt.Errorf("%s: %w", p.ID, err)
			}
		}
		if strings.Contains(p.Decide, WorkspaceID) {
			return errors.New("Bailian's decision model is asked at your workspace's host: give its workspace ID (workspace=… or the editor's Workspace ID), or pick the Token Plan")
		}
		if p.Key == "" && !keyOptional(p) && !p.IsVertex() {
			return fmt.Errorf("%s needs an API key", p.Name)
		}
	}
	f, err := read()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(f.Providers, func(q Provider) bool { return q.ID == p.ID })
	var was *Provider
	var hadCards []string // its keys' cards, before f.Providers[i] is p
	// its keys or accounts are routed another way now: from none chosen
	// for a subscription not stored until this save
	rerouted := p.Routing != ""
	if i >= 0 {
		was = &f.Providers[i]
		hadCards = keyCardsSaved(*was)
		rerouted = was.Routing != p.Routing
	}
	p.Models, p.Delisted = goneKeptAside(p, was)
	p.PickedFrom = listedWith(p, was, picked)
	p.Delisted = delistedWith(p, was)
	p.DelistedAt = delistedAtWith(p, was)
	p.ByHand = byHandWith(p, was)
	if was != nil {
		if p.Was == nil {
			p.Was = was.Was
		}
		if p.Gave == nil {
			p.Gave = was.Gave
		}
		// store stamps it when this changes it: an editor's copy carries
		// the stamp it read, which a sync may have changed since
		p.Edited = was.Edited
		if sameStored(*was, p) {
			// Save pressed on an editor left as it was: providers.json
			// would be written byte for byte as it is, and its write
			// handed the catalog to every agent again (agent.SyncCatalog),
			// seconds of CPU with many agents set up (#1962, witt-bit)
			return nil
		}
		f.Providers[i] = p
	} else {
		// a new provider under an id another had: what was recorded under
		// it until now stays that one's
		giveID(f.Providers, -1, p.ID, time.Now())
		f.Providers = append(f.Providers, p)
	}
	f.stamps = stamps
	if err := store(f); err != nil {
		return err
	}
	if rerouted {
		// a way the user just chose counts at a conversation's next turn,
		// as an order of the accounts they chose does, instead of leaving
		// it on the account the old way gave it (#6718)
		NoteReordered(p.ID)
	}
	if was != nil && !slices.Equal(hadCards, keyCardsSaved(p)) {
		// its keys' plan and balance cards are read again in full next
		// (an edited provider's balances are), not merged into the ones
		// read before: merged by a card's refresh, a provider's one card
		// stayed beside its keys' once it had a second key, and a key
		// removed, switched off or given a new value kept its card
		// (smartodoapp on X)
		forgetPlanQuotas()
		ForgetBalances()
	}
	if p.ID == "claude" {
		// an account's proxy picked in the editor reaches Claude Code at
		// once, not at the gateway's next look (#1807)
		syncClaudeProxyEnvNow()
	}
	return nil
}

// sameStored is whether a and b are written to providers.json alike.
func sameStored(a, b Provider) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}

// delistedWith is what p.Delisted is saved as: what was set aside before,
// as an editor sends none and couldn't show them to unpick, less what p
// picks again; none after Select none, or the vendor's list picked in
// place of picks (no picks saved over some, or those set aside given up,
// DropAway), Best in family and Free only too.
func delistedWith(p Provider, was *Provider) []string {
	if p.ServesNone() || len(p.Models) == 0 && (p.BestInFamily || p.FreeOnly || was != nil && len(was.Models) > 0) {
		return nil
	}
	d := p.Delisted
	if d == nil && was != nil {
		d = was.Delisted
	}
	d = slices.DeleteFunc(slices.Clone(d), func(id string) bool { return slices.Contains(p.Models, id) })
	if len(d) == 0 {
		return nil
	}
	return d
}

// goneKeptAside are p's Models and Delisted with a remote magpie's pick its
// list set aside kept aside while that list still lacks it. Another
// magpie's list is followed in the background: an editor opened before it
// dropped a routing group still held the group among its picks, and its
// Save picked it again (delistedWith), where no later fetch could tell it
// from one typed by hand, so the group stayed in this magpie's list for
// good (CryptoSarom on X). It comes back with a list that has it
// (relistPicks). A pick typed by hand was never set aside, and stays.
//
// A plugin's list is followed in the background too: the listing after a
// sign-out sets aside the picks of models gone with the account
// (plugin.OnRelisted), and an editor open meanwhile still holds them. So
// is any list fetched on a schedule (KeepListsFresh), a vendor's list of
// a provider of keys by default (KeptListEvery).
func goneKeptAside(p Provider, was *Provider) ([]string, []string) {
	if was == nil || len(was.Delisted) == 0 || len(p.Models) == 0 {
		return p.Models, p.Delisted
	}
	plugged := false
	if !p.IsRemoteMagpie() {
		q, err := Find(p.ID)
		if err != nil || !q.ListFollowed() {
			return p.Models, p.Delisted
		}
		plugged = q.IsPlugin()
	}
	now := liveIDs(p.ID)
	if plugged {
		now = pluginListedIDs(plugin.Cached())[p.ID]
	}
	if len(now) == 0 {
		return p.Models, p.Delisted // no list to tell by
	}
	var kept, aside []string
	for _, m := range p.Models {
		if slices.Contains(was.Delisted, m) && !now[m] {
			aside = append(aside, m)
		} else {
			kept = append(kept, m)
		}
	}
	if len(aside) == 0 {
		return p.Models, p.Delisted
	}
	d := p.Delisted
	if d == nil {
		d = slices.Clone(was.Delisted)
	}
	for _, m := range aside {
		if !slices.Contains(d, m) {
			d = append(d, m)
		}
	}
	return kept, d
}

// delistedAtWith is what p.DelistedAt is saved as: zero while some pick is
// in Models or none is set aside; else p's, or what was kept before when p
// has none, as a save of another setting keeps the wait going.
func delistedAtWith(p Provider, was *Provider) time.Time {
	if len(p.Models) > 0 || len(p.Delisted) == 0 {
		return time.Time{}
	}
	if p.DelistedAt.IsZero() && was != nil {
		return was.DelistedAt
	}
	return p.DelistedAt
}

// listedWith is what p.PickedFrom is saved as: none without picks; what was
// kept with the picks when they are the same picks; and the models listed
// now when the picks are new, or made again from the list as it is
// (picked, SavePicks), as the user picked them from that list. While
// some picks are set aside, the list is known to be short, so those listed
// when the picks were saved before are kept too: a model the user saw and
// left unpicked isn't new when the list that left it out for a while has it
// again (an Our Free Model channel not read yet when the picks were saved).
// So is one left unpicked before when the same picks are saved again: an
// editor's Save of a new name, made while a relay lists less, says nothing
// of it (33333 on Discord).
// A list short of no pick is taken as it is: what it left out and lists
// again later is new (TestClaudePicksOfEveryModelTakeOnesListedSince). A
// provider of keys saved before PickedFrom was kept is given it at its next
// Save, the same picks too, as withNewlyListed serves those picks as they
// are until it has one (TestLegacyPicksOfEveryModelGetPickedFromAtSave).
func listedWith(p Provider, was *Provider, picked bool) []string {
	if len(p.Models) == 0 {
		return nil
	}
	// the same picks, saved for something else: the list they were
	// picked from stays (picked: made just now, from the list as it is,
	// SavePicks)
	same := was != nil && slices.Equal(normalModels(was.Models), normalModels(p.Models))
	if same && !picked && was.PickedFrom != nil {
		return was.PickedFrom
	}
	from := p
	if q, err := Find(p.ID); err == nil {
		from = *q // with its account, whose list it is
	}
	if same && !picked && (from.Account != nil || p.Account != nil) {
		return was.PickedFrom // a subscription keeps the date rule
	}
	var ids []string
	for _, m := range from.Available() {
		ids = append(ids, m.ID)
	}
	if same && len(ids) == 0 {
		// no list read now says nothing of what the user saw
		return was.PickedFrom
	}
	if was != nil && len(ids) > 0 {
		short := len(delistedWith(p, was)) > 0
		for _, id := range was.PickedFrom {
			left := same && !slices.Contains(was.Models, id) && !slices.Contains(was.Delisted, id)
			if (short || left) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// Add saves a provider the user just added, beside those already here: an
// id in use — the preset's, or the one its name slugs to — moves on to the
// next free one (anthropic-2), and a name in use gets the same number, so a
// second key of a vendor, or one key for another workspace, is a provider of
// its own rather than one replacing the first. It answers the id saved.
func Add(p Provider) (string, error) {
	return add(p, true)
}

func add(p Provider, once bool) (string, error) {
	p.ID = strings.ToLower(strings.TrimSpace(p.ID))
	if p.ID == "" {
		p.ID = Slug(p.Name)
	}
	if p.ID == "" {
		// a name with no Latin letters or digits in it (中转站) slugs to
		// nothing: the id is the site's instead
		p.ID = hostID(p)
	}
	// the same key on the same host with the same headers, at the same
	// addresses, is the one already here, not another: adding it twice
	// would only split its usage. One key a relay takes in both formats,
	// added once for its OpenAI API and once for its Anthropic API, is two
	// providers the user asked for (energetic_wolf_99424 on Discord: the
	// second was refused as the key already used). A copy the user asked
	// for is taken (AddCopy).
	for _, h := range All() {
		if once && h.Account == nil && sameProvider(h, normalize(p)) && servesAll(h, normalize(p)) {
			return "", fmt.Errorf("%s is already added with that key (%s); magpie provider key %s <key> changes its key", h.Name, h.ID, h.ID)
		}
	}
	p.ID, p.Name = freeID(p.ID), freeName(p.Name)
	if err := Save(p); err != nil {
		return p.ID, err
	}
	if p.Preset != "" {
		// a provider added from a partner counts for it (partner_events.go)
		CountPartner(PartnerAdded, p.Preset)
	}
	return p.ID, nil
}

// servesAll says h is asked at every address p is added with, each for the
// same API: p brings no API, and no address of one, that h lacks.
func servesAll(h, p Provider) bool {
	for _, u := range [][2]string{{h.Chat, p.Chat}, {h.Responses, p.Responses}, {h.Anthropic, p.Anthropic}, {h.Gemini, p.Gemini}} {
		if u[1] != "" && u[0] != u[1] {
			return false
		}
	}
	return true
}

// AddCopy adds p, a copy the user made of the provider from (#268), beside
// it: what the form doesn't carry — the keys, the balance token, how
// requests spread over the keys, where they fall back to — is from's where
// p leaves it out. The same key on the same host is taken, the copy being
// asked for (another model list, another endpoint). A signed-in account is
// never copied: its sign-in is the agent's.
func AddCopy(p Provider, from string) (string, error) {
	src, err := Find(from)
	if err != nil {
		return "", err
	}
	if src.Account != nil {
		return "", fmt.Errorf("%s is a signed-in account, which can't be copied", src.Name)
	}
	if p.Key == "" {
		p.setFirst(src.first())
		p.Keys = slices.Clone(src.Keys)
		p.Routing, p.Sink, p.Affinity = src.Routing, src.Sink, src.Affinity
		// the balance token belongs to the account the keys sign in to, so it
		// comes with them. A copy pasted its own key is another account
		// (zhonglin on X): inheriting from's token would ask from's account
		// and show its balance twice, the copy's own account never asked.
		if p.BalanceToken == "" {
			p.BalanceToken = src.BalanceToken
		}
		// each key's own, likewise
		if p.KeyBalanceAuth == nil {
			p.KeyBalanceAuth = maps.Clone(src.KeyBalanceAuth)
		}
		if p.KeyAccessKeys == nil {
			p.KeyAccessKeys = maps.Clone(src.KeyAccessKeys)
		}
	}
	// the access key as the copy's editor showed it: the form sends its ID
	// but never the saved Secret, which went missing from the copy (#1821)
	if p.SecretAccessKey == "" && (p.AccessKeyID == "" || p.AccessKeyID == src.AccessKeyID) {
		p.AccessKeyID, p.SecretAccessKey = src.AccessKeyID, src.SecretAccessKey
		if p.SessionToken == "" {
			p.SessionToken = src.SessionToken
		}
	}
	if p.ZhipuTeam == nil {
		p.ZhipuTeam = src.ZhipuTeam
	}
	if p.Vertex == nil && src.Vertex != nil {
		v := *src.Vertex
		p.Vertex = &v
	}
	if p.Fallback == nil {
		p.Fallback = slices.Clone(src.Fallback)
	}
	// "Only through routing groups" (Unlisted) is not from's: the copy is
	// in none of the user's routing groups, so kept for them no agent's
	// list had it (Sec_211 on X: "0-onaiproxy 副本" was missing
	// from Codex's list with its original). Nor is HideGrouped, so a copy
	// starts with every model listed. Its own editor sets it again.
	if p.HiddenDrawers == nil {
		p.HiddenDrawers = slices.Clone(src.HiddenDrawers)
	}
	if p.HiddenVideomakers == nil {
		p.HiddenVideomakers = slices.Clone(src.HiddenVideomakers)
	}
	if p.HiddenAPIModels == nil {
		p.HiddenAPIModels = slices.Clone(src.HiddenAPIModels)
	}
	if p.DecisionIDs == nil {
		p.DecisionIDs = slices.Clone(src.DecisionIDs)
	}
	p.Searches = p.Searches || src.Searches
	p.NativeFetch = p.NativeFetch || src.NativeFetch
	p.Unredacted = p.Unredacted || src.Unredacted
	p.ReplayReasoning = p.ReplayReasoning || src.ReplayReasoning
	p.NoStandIn = p.NoStandIn || src.NoStandIn
	p.CountFree = p.CountFree || src.CountFree
	if p.Billing == "" {
		p.Billing = src.Billing
	}
	p.NativeCompaction = p.NativeCompaction || src.NativeCompaction
	if p.Socket == "" {
		p.Socket = src.Socket
	}
	p.MagpieUserAgent = p.MagpieUserAgent || src.MagpieUserAgent
	if p.Website == "" {
		p.Website = src.Website
	}
	if p.KeysURL == "" {
		p.KeysURL = src.KeysURL
	}
	return add(p, false)
}

// hostID is an id for a provider from the host it is on: api.relay.com is
// relay, and one on an IP address, or with no address, is custom.
func hostID(p Provider) string {
	for _, u := range []string{p.Chat, p.Responses, p.Anthropic, p.Gemini} {
		h := hostOf(u)
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		if h = strings.Trim(h, "[]"); h == "" || net.ParseIP(h) != nil {
			continue
		}
		labels := strings.Split(h, ".")
		if len(labels) > 1 {
			labels = labels[:len(labels)-1] // the .com
		}
		for len(labels) > 1 && (labels[0] == "api" || labels[0] == "www") {
			labels = labels[1:]
		}
		if id := Slug(strings.Join(labels, "-")); id != "" {
			return id
		}
	}
	return "custom"
}

// freeName is name, or "name 2", "name 3"… whichever no provider is called,
// since providers are found by name as well as id.
func freeName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	taken := map[string]bool{}
	for _, p := range All() {
		taken[strings.ToLower(p.Name)] = true
	}
	for n, try := 2, name; ; n++ {
		if !taken[strings.ToLower(try)] {
			return try
		}
		try = name + " " + itoa(n)
	}
}

// accountIDs are the ids of the subscriptions magpie can list (account.go).
var accountIDs = []string{"antigravity", "claude", "codex", CommandCodePlanID, "copilot", "cursor", "devin", "factory", "gemini", "grok", "kiro", MiMoID, ChatGPTAPIID, "qoder", QoderCNID, "workbuddy", WorkBuddyAIID, "zcode", "zed"}

func stored(id string) bool {
	for _, p := range storedProviders() {
		if p.ID == id {
			return true
		}
	}
	return false
}

func hiddenAccount(id string) bool {
	for _, p := range storedProviders() {
		if p.ID == id {
			return p.Hidden
		}
	}
	return false
}

func quietAccount(id string) bool {
	for _, p := range storedProviders() {
		if p.ID == id {
			return p.Quiet
		}
	}
	return false
}

func tuckedAccount(id string) bool {
	for _, p := range storedProviders() {
		if p.ID == id {
			return p.Tucked
		}
	}
	return false
}

// TuckAccount hides a removed account from the Add sheet's "Removed from
// magpie" too (on), or lists it there again (off). Tucked, it is quiet as
// well: no reminder line either (#116).
func TuckAccount(id string, on bool) error {
	f, err := read()
	if err != nil {
		return err
	}
	for i := range f.Providers {
		if f.Providers[i].ID == id && f.Providers[i].Hidden {
			f.Providers[i].Tucked = on
			if on {
				f.Providers[i].Quiet = true
			}
			return store(f)
		}
	}
	return nil
}

// QuietAccount stops reminding the user of an account they removed: its
// "Add it back" line goes, and it is offered only from the Add sheet.
func QuietAccount(id string) error {
	f, err := read()
	if err != nil {
		return err
	}
	for i := range f.Providers {
		if f.Providers[i].ID == id && f.Providers[i].Hidden {
			f.Providers[i].Quiet = true
			return store(f)
		}
	}
	return nil
}

// forgetKeptAccount marks a removed account signed out of magpie while its
// agent's own sign-in stays: Excluded leaves it out.
func forgetKeptAccount(id string) error {
	f, err := read()
	if err != nil {
		return err
	}
	for i := range f.Providers {
		if f.Providers[i].ID == id && f.Providers[i].Hidden {
			f.Providers[i].Forgot = true
			return store(f)
		}
	}
	return nil
}

// ShowAccount brings back the signed-in account of an agent the user had
// removed from magpie.
func ShowAccount(id string) error {
	f, err := read()
	if err != nil {
		return err
	}
	for i := range f.Providers {
		if f.Providers[i].ID == id && f.Providers[i].Hidden {
			f.Providers[i].Hidden, f.Providers[i].Quiet, f.Providers[i].Tucked, f.Providers[i].Forgot = false, false, false, false
			return store(f)
		}
	}
	return nil
}

// Delete removes a provider. An account, a built-in's or a plugin's, is
// only hidden from magpie (its accounts and model picks kept, shown again
// from Hidden or by signing in); signing out is each account's Remove. One
// a job is on a model of stays until that has another (InUse, #11601).
func Delete(id string) error {
	if err := providerInUse(id); err != nil {
		return err
	}
	f, err := read()
	if err != nil {
		return err
	}
	if _, ok := find(Accounts(), id); ok {
		for i := range f.Providers {
			if f.Providers[i].ID == id {
				f.Providers[i].Hidden = true
				return store(f)
			}
		}
		f.Providers = append(f.Providers, Provider{ID: id, Hidden: true})
		return store(f)
	}
	keep := f.Providers[:0]
	found := false
	for _, p := range f.Providers {
		if p.ID == id {
			found = true
			// its calls stay its own, not a provider's added later under
			// its id (cybercaius on Discord)
			f.Deleted = append(f.Deleted, Deleted{ID: p.ID, Name: p.Name, Icon: p.Icon, At: time.Now(), Was: slices.Clone(p.Was), Gave: slices.Clone(p.Gave)})
			continue
		}
		keep = append(keep, p)
	}
	if !found {
		return fmt.Errorf("no provider %q", id)
	}
	f.Providers = keep
	if err := store(f); err != nil {
		return err
	}
	// its StepFun, Qwen AI platform and Baidu Cloud console sign-ins go
	// with it, not to a provider added later under the same id
	if err := forgetStepFun(id); err != nil {
		return err
	}
	if err := forgetQianwen(id); err != nil {
		return err
	}
	if err := forgetQianfan(id); err != nil {
		return err
	}
	return forgetSkillsYes(id)
}

// forgetSkillsYes takes back the user's yes to sending the installed
// skills' descriptions to provider id (settings.TranslateSkills): it was
// about that provider, not one added later under its id. What it
// translated stays; a no stays too.
func forgetSkillsYes(id string) error {
	s, err := settings.SharedChecked()
	if err != nil {
		return err
	}
	if s.TranslateSkills[id] != settings.SkillsTranslated {
		return nil
	}
	return settings.Edit(func(s *settings.Settings) error {
		if s.TranslateSkills[id] == settings.SkillsTranslated {
			s.TranslateSkills[id] = settings.SkillsWereTranslated
		}
		return nil
	})
}

// keyOptional is true for a server on this computer or on the user's own
// network — a local model, a company's internal relay at a LAN address —
// which often takes no key. A keyless Codex relay at 192.168.x.x:8080 was
// left out of a CC Switch import ("it has no API key") and couldn't be
// saved by hand, while the same server at 127.0.0.1 could.
func keyOptional(p Provider) bool {
	if pr := Preset(p.Preset); pr != nil && pr.NoKey {
		return true
	}
	// Bedrock signed with an AWS access key in place of its API key (#7687)
	if p.SignsWithAccessKey() {
		return true
	}
	h := p.Host()
	if strings.HasPrefix(h, "localhost") || strings.HasPrefix(h, "127.0.0.1") || strings.HasPrefix(h, "0.0.0.0") {
		return true
	}
	return ownNetwork(h)
}

// cgnat is carrier-grade NAT's 100.64/10, where Tailscale puts its peers.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// ownNetwork is a host[:port] on the user's own network, read from the
// name alone (no lookup: Ready asks it often): a private, link-local,
// loopback or carrier-grade NAT address, or a .local name — what
// netproxy's onLAN sends around a proxy, without resolving names.
func ownNetwork(hostport string) bool {
	h := hostport
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		h = host
	}
	h = strings.ToLower(strings.TrimSuffix(strings.Trim(h, "[]"), "."))
	if strings.HasSuffix(h, ".local") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip))
}

// openAIEndpoints are the paths magpie asks under an OpenAI base (Chat's
// and Responses'), which a base given whole is cut of (openAIBase).
var openAIEndpoints = [...]string{"/chat/completions", "/responses"}

// DecisionsBaseOf is u, a Decisions URL typed in an editor, as a save
// keeps it: the base /decisions is asked under, so a test before the save
// asks where a request will after it.
func DecisionsBaseOf(u string) string {
	return decisionsBase(strings.TrimRight(WithScheme(u, "https"), "/"))
}

// decisionsBase is u, a Decisions base, without the /decisions a user may
// have pasted with it (…/v1/decisions is …/v1), so the endpoint is asked
// once; any case, a trailing slash or none.
func decisionsBase(u string) string {
	t := trimBase(u)
	const end = "/decisions"
	if len(t) > len(end) && strings.EqualFold(t[len(t)-len(end):], end) {
		if b := trimBase(t[:len(t)-len(end)]); hasHost(b) && HostOf(b) == HostOf(t) {
			return b
		}
	}
	return t
}

// openAIBase is u, an OpenAI base URL (Chat's or Responses'), without the
// endpoint it was given with: …/v1/responses or …/v1/chat/completions,
// any case, a trailing slash or none, is …/v1, which magpie asks
// /responses and /chat/completions under. Only an address with a host
// left is cut (https://host/responses is https://host). A base is never
// given back with a trailing slash, which would have its path asked as
// …/v1//responses. Every result is a part of u, so a base already right
// costs no allocation (Base is asked on every look, TestHostBuildsNoList).
func openAIBase(u string) string {
	t := trimBase(u)
	for _, end := range openAIEndpoints {
		if len(t) <= len(end) || !strings.EqualFold(t[len(t)-len(end):], end) {
			continue
		}
		if b := trimBase(t[:len(t)-len(end)]); hasHost(b) {
			return b
		}
	}
	return t
}

// anthropicBase is u, an Anthropic base URL, as the root /v1/messages is
// asked at: one given as …/v1 or …/v1/messages, as vendors' docs often
// show it, would have the version sent twice and every message turned
// away (404) while the model list, asked at both, still answers.
func anthropicBase(u string) string {
	t := trimBase(u)
	for _, end := range [...]string{"/v1/messages", "/v1"} {
		if len(t) <= len(end) || !strings.EqualFold(t[len(t)-len(end):], end) {
			continue
		}
		if b := trimBase(t[:len(t)-len(end)]); hasHost(b) {
			return b
		}
		break
	}
	return t
}

// DecideBase is u, a System One base, as POST …/systemone is asked under
// it. One given as the endpoint itself (…/v1/systemone, as a vendor's docs
// show it), any case, would have /systemone asked twice, a 404 on every
// question and on every model's test (bbdzdll15 on X: OpenRouter's Jev,
// "右键测试模型的时候提示404"). OpenRouter's API is under /api/v1 alone:
// its bare host, its /api (its Anthropic base) or a /v1 the editor added
// to the bare host is that. Every other base is as given, trimmed.
func DecideBase(u string) string {
	t := trimBase(u)
	const end = "/systemone"
	if len(t) > len(end) && strings.EqualFold(t[len(t)-len(end):], end) {
		// …/systemone cut off a path, never off the host (https://systemone)
		if b := trimBase(t[:len(t)-len(end)]); hasHost(b) && HostOf(b) == HostOf(t) {
			t = b
		}
	}
	if HostOf(t) == "openrouter.ai" {
		if i := strings.Index(t, "://"); i >= 0 {
			rest := t[i+3:]
			host, path, _ := strings.Cut(rest, "/")
			switch strings.ToLower("/" + path) {
			case "/", "/api", "/v1":
				return t[:i+3] + host + "/api/v1"
			}
		}
	}
	return t
}

// trimBase is u without the slashes it ends in, unless they are all the
// address has after its scheme ("https://" stays as it is).
func trimBase(u string) string {
	if t := strings.TrimRight(u, "/"); t != "" && !strings.HasSuffix(t, ":") {
		return t
	}
	return u
}

// hasHost reports whether u, a URL with its path cut, still names a host:
// a scheme with something after it, or with no scheme, anything at all.
func hasHost(u string) bool {
	if i := strings.Index(u, "://"); i >= 0 {
		return len(u) > i+len("://")
	}
	return u != ""
}

func normalize(p Provider) Provider {
	p.ID = strings.ToLower(strings.TrimSpace(p.ID))
	p.Name = termsafe.Line(p.Name)
	if p.Patience < 0 {
		p.Patience = PatienceOff
	}
	p.Patience = min(p.Patience, PatienceLongest)
	p.FirstToken = min(max(p.FirstToken, 0), FirstTokenLongest)
	if v, ok := ParseSocket(p.Socket); ok {
		p.Socket = v
	} else {
		p.Socket = ""
	}
	p.Key = strings.TrimSpace(p.Key)
	p.Proxy = strings.TrimSpace(p.Proxy)
	p.AccountProxies = normalAccountProxies(p.AccountProxies)
	p.AccountModels = normalAccountModels(p.AccountModels)
	p.AccountModelsAll = normalModelsAll(p.AccountModelsAll, p.AccountModels)
	p.AccountModelsSeen = normalModelsSeen(p.AccountModelsSeen, p.AccountModels)
	p.AccountAdded = normalAccountModels(p.AccountAdded)
	p.AccountCaps = normalAccountCaps(p.AccountCaps)
	p.AccountWindowCaps = normalWindowCaps(p.AccountWindowCaps)
	p.AccountCapsPermille = normalCapsPermille(p.AccountCapsPermille, p.AccountCaps)
	p.AccountWindowCapsPermille = normalWindowCapsPermille(p.AccountWindowCapsPermille, p.AccountWindowCaps)
	p.AccountWindowAmounts = normalWindowAmounts(p.AccountWindowAmounts)
	p.AccountWindowPaces = normalWindowPaces(p.AccountWindowPaces)
	p.AccountCapModels = normalAccountModels(p.AccountCapModels)
	p.AccountNames = normalAccountNames(p.AccountNames)
	p.KeySpendCaps = normalKeySpendCaps(p.KeySpendCaps)
	p.Budgets = normalBudgets(p.Budgets)
	p.KeyOwnBalances = normalKeyOwnBalances(p.KeyOwnBalances)
	p.KeyPriceRates = normalKeyPriceRates(p.KeyPriceRates)
	p.KeyRateFactors = normalKeyRateFactors(p.KeyRateFactors)
	p.EndpointPriceRates = normalEndpointPriceRates(p)
	p.AgentAccounts = normalAgentAccounts(p.AgentAccounts)
	p.OnlyAgents = normalOnlyAgents(p.OnlyAgents)
	p.KeyBalanceAuth = normalKeyBalanceAuth(p.KeyBalanceAuth, p)
	p.KeyAccessKeys = normalKeyAccessKeys(p.KeyAccessKeys, p)
	p.QuotaGroups = normalQuotaGroups(p.QuotaGroups)
	if TopUpRateOK(p.TopUpRate) != "" {
		p.TopUpRate = 0
	}
	if RateReadHoursOK(p.RateReadHours) != "" {
		p.RateReadHours = 0
	}
	p.Match = cleanMatch(p.Match)
	if p.picking() {
		p.NoModels = false // a pick is no longer Select none
		if p.DecideOnly() {
			// Bailian's decision model picked by the id it had before
			// 12-15 is the one it has now (DecideModelSent)
			p.Models = p.currentPicks(p.Models)
		}
	}
	if p.picking() || p.NoModels {
		p.BestInFamily = false // nor Best in family
		p.FreeOnly = false     // nor Free only
	}
	if p.BestInFamily {
		p.FreeOnly = false // one way of following the list at a time
	}
	p.ZhipuTeam = p.ZhipuTeam.normal()
	p.Vertex = p.Vertex.Normal()
	if !p.IsVertex() {
		p.Vertex = nil
	} else {
		// asked only at the address its project and location make (or its
		// BaseURL, with a key), with a Google token that no other address
		// is to be sent: the URLs of a provider put in providers.json by
		// hand are dropped. It has one key, or none.
		p.Chat, p.Responses, p.Decisions, p.Anthropic, p.Gemini, p.Decide, p.MediaURL = "", "", "", "", "", "", ""
		p.Key = strings.TrimSpace(p.Key)
		p.KeyName, p.Keys, p.KeyProtocol, p.KeyWeight, p.KeyWeightTenths, p.KeyPlan = "", nil, "", 0, 0, ""
		if p.Key == "" && p.Vertex != nil && p.Vertex.BaseURL != "" {
			// no key to go with it: Google's token must not go there
			v := *p.Vertex
			v.BaseURL = ""
			p.Vertex = v.Normal()
		}
	}
	p.remoteMagpieEndpoints()
	for _, u := range []*string{&p.Chat, &p.Responses, &p.Decisions, &p.Anthropic, &p.Gemini, &p.Decide, &p.MediaURL, &p.Website, &p.KeysURL} {
		// a scheme already there stays (WithScheme), whatever its case; one
		// saved twice by an older editor is one again
		*u = strings.TrimRight(WithScheme(*u, "https"), "/")
	}
	// an OpenAI base given as the endpoint itself (…/v1/responses,
	// …/v1/chat/completions), as a relay's docs often show it, would have
	// the endpoint asked twice (@roeaeor on X: POST /v1/responses/responses,
	// a 404, whatever was typed); and the Anthropic base is the root
	// /v1/messages is asked at (anthropicBase)
	p.Chat, p.Responses = openAIBase(p.Chat), openAIBase(p.Responses)
	p.Decisions = decisionsBase(p.Decisions)
	p.Anthropic = anthropicBase(p.Anthropic)
	p.Gemini = GeminiBase(p.Gemini)
	p.Decide = DecideBase(p.Decide)
	p.MediaAPI = MediaAPIOf(p.MediaAPI)
	p.aiStudioNative()
	// a pick whose URL is gone (cleared from the CLI) is no pick
	if p.BaseAPI != "" && p.baseOf(p.BaseAPI) == "" {
		p.BaseAPI = ""
	}
	if !p.IsRemoteMagpie() {
		p.customAddresses() // against its base URL as written above
	}
	p.Models, p.ByHand = cleanList(p.Models), cleanList(p.ByHand)
	if p.ID == "devin" {
		// picked from the built-in's list before its API was served
		// (ce8d0e065), which had Adaptive and Fusion: Devin's chat API
		// serves neither, and they were listed, and refused, ever after
		p.Models = withoutDevinRouters(p.Models)
		p.Delisted = withoutDevinRouters(p.Delisted)
	}
	p.Fallback = cleanList(p.Fallback)
	// a provider saved under an id a preset carried before (presetAliases:
	// qianfan's first day's, Tencent Cloud's plan and TokenHub's two) is
	// the preset since: its endpoints say the region, and its own id
	// stays, so whatever the agents, groups and usage named it by keeps
	// finding it
	if a, ok := presetAliases[p.Preset]; ok {
		p.Preset = a.preset
	}
	// a preset's endpoints its vendor has moved since (Tencent Cloud's
	// Token Plan 个人版, ysm119) are where they are now
	p.moveEndpoints()
	// OpenCode Zen serves its free models (-free) signed out, to the key
	// OpenCode itself sends then: a Zen provider saved with no key of its
	// own asks with that one
	if anon := p.AnonymousKey(); anon != "" && p.Key == "" {
		p.Key = anon
	}
	// a Zen or Go provider saved before its preset had System One for its
	// decision models (01huadalang: Zen's Jev was asked as a chat model,
	// and failed), an OpenRouter one before its decision models were listed
	// (ARNO), or a Vercel one before its evaluation models were offered at
	// the OpenAI-compatible Decisions API (#8377)
	if (p.Preset == "opencode-zen" || p.Preset == "opencode-go" || p.Preset == "openrouter" || p.Preset == "vercel") && p.Decide == "" && p.Chat != "" {
		if pr := Preset(p.Preset); pr != nil {
			p.Decide = pr.Decide
		}
	}
	// a Workers AI one saved while it had its decision models alone
	p.cloudflareSaved()
	// an oMLX, MLX-Serve, Ollama or llama.cpp provider saved before its preset had
	// System One (#1641; Nanka on Discord) asks it where its chat
	// completions are, at whatever address it was given
	if (p.Preset == OMLXPreset || p.Preset == MLXServePreset || p.Preset == "ollama" || p.Preset == "ollama-cloud" || p.Preset == LlamaCppPreset) && p.Decide == "" && p.Chat != "" {
		p.Decide = p.Chat
	}
	// one asked at Volcengine Ark's pay as you go, its preset's or a
	// custom one of either protocol, answers System One on the same key:
	// its decision model is offered with no URL to type (a user on
	// Discord found no System One endpoint for Ark, custom or preset)
	if p.Decide == "" {
		p.Decide = p.arkSystemOne()
	}
	// one asked at the Gemini Developer API on an AI Studio key, the
	// google preset's or a custom one, answers gemini-decision-1 at its
	// Decisions API on the same key (WangYeruo on X: it was asked at
	// OpenRouter instead, this provider having no decision API)
	if p.Decide == "" {
		p.Decide = p.googleDecisions()
	}
	// one asked at NVIDIA NIM's hosted API, the nvidia preset's or a
	// custom one at its host, answers Perplexity's decider at its
	// /v1/decisions on the same key (#9634)
	if p.Decide == "" {
		p.Decide = p.nvidiaDecisions()
	}
	if p.Routing != Ordered && p.Routing != Rotate && p.Routing != LeastUsed && p.Routing != Pace && p.Routing != Weighted && p.Routing != FreeFirst && p.Routing != Fastest && p.Routing != Drain && p.Routing != PaceDrain && !PluginRouting(p.Routing) {
		p.Routing = ""
	}
	if !slices.Contains(Affinities, p.Affinity) {
		p.Affinity = ""
	}
	if !slices.Contains(AuthChoices, p.AuthHeader) {
		p.AuthHeader = AuthBoth
	}
	if p.MaxConcurrency != nil && *p.MaxConcurrency < 0 {
		p.MaxConcurrency = new(int)
	}
	if p.MaxAccounts != nil {
		v := min(max(*p.MaxAccounts, 0), MaxLimit)
		p.MaxAccounts = &v
	}
	p.AccountConcurrency = normalAccountConcurrency(p.AccountConcurrency)
	p.AccountWeights, p.AccountWeightTenths = normalAccountWeights(p.AccountWeights, p.AccountWeightTenths)
	p.QueueLimit, p.QueueWait = min(max(p.QueueLimit, 0), MaxQueueLimit), min(max(p.QueueWait, 0), MaxQueueWait)
	p.MaxRPM = min(max(p.MaxRPM, 0), MaxRPMLimit)
	p.WindowRequests, p.WindowMinutes = normalWindow(p.WindowRequests, p.WindowMinutes)
	p.MaxSessions = min(max(p.MaxSessions, 0), MaxSessionsLimit)
	p.MaxImages = normalMaxImages(p.MaxImages)
	p.ImageSide = NormalImageSide(p.ImageSide)
	p.QuotaRest = min(max(p.QuotaRest, 0), MaxQuotaRest)
	if p.RestCap != RestCapOff {
		p.RestCap = min(max(p.RestCap, 0), MaxQuotaRest)
	}
	p.LimitRestCap = min(max(p.LimitRestCap, 0), MaxQuotaRest)
	p.RateRestOff = p.RestsOnlySpent()
	p.BalanceEvery = min(max(p.BalanceEvery, 0), MaxBalanceEvery)
	if _, err := ParseResetAt(p.QuotaResetAt); err != nil {
		p.QuotaResetAt = ""
	}
	p.Catalog = strings.Join(p.Catalogs(), ", ")
	// a Bedrock provider saved before the preset had its Responses API
	// (#176) gets it where its chat completions are: the runtime serves both
	// at /openai/v1
	if p.Responses == "" && strings.HasSuffix(p.Chat, "/openai/v1") && p.IsBedrock() {
		p.Responses = p.Chat
	}
	// and a Mistral provider saved before the preset had its Responses
	// API, where its chat completions are (mistral_responses.go)
	p.mistralResponsesFilled()
	// and a Bailian Token Plan provider saved before the preset had its
	// Responses API (#9203), where its chat completions are
	if p.Preset == "bailian-token-plan" && p.Account == nil && p.Responses == "" && strings.EqualFold(openAIBase(p.Chat), bailianTokenPlanBase) {
		p.Responses = bailianTokenPlanBase
	}
	// Azure OpenAI's resource, however its endpoint was pasted, is asked
	// on its v1 API, chat completions and Responses both (azure.go)
	p.azureEndpoints()
	// OpenCode Zen's or Go's other APIs, beside the one it was given (#1215)
	p.openCodeEndpoints()
	// Bedrock Mantle's other APIs, beside the one it was given
	p.mantleEndpoints()
	// a preset's provider keeps its headers too: the preset gives the
	// endpoints and catalog, the headers say which workspace or app it is
	p.Headers = cleanHeaders(p.Headers)
	p.ExtraBody = cleanExtraBody(p.ExtraBody)
	p.ReplyHeaders = cleanReplyHeaders(p.ReplyHeaders)
	p.PassHeaders = cleanRequestHeaders(p.PassHeaders)
	if pr := Preset(p.Preset); pr != nil {
		if p.Icon == "" {
			p.Icon = pr.Icon
		}
		if p.Catalog == "" {
			p.Catalog = pr.Catalog
		}
		if p.Website == "" {
			p.Website = pr.Website
		}
		if p.KeysURL == "" {
			p.KeysURL = pr.KeysURL
		}
		// a region's own key page goes with its endpoints (Qianfan's pay
		// as you go makes its keys on the IAM page, the plans at the
		// plan console), and its own docs and catalog (Tencent Cloud's
		// TokenHub, models.dev's tencent-tokenhub, beside China's
		// tencent-token-plan)
		if r := p.regionOf(pr); r != nil {
			p.KeysURL = cmp.Or(r.KeysURL, p.KeysURL)
			p.Website = cmp.Or(r.Website, p.Website)
			// the catalog follows the region unless the user gave one
			// of their own: the preset's or a region's is magpie's, and
			// so are Z.ai's from before it read its own dollar prices
			// (#8599), Zhipu's yuan catalog alone
			oldZai := p.Preset == "zai" && (p.Catalog == "zhipuai" || p.Catalog == "zai-coding-plan, zhipuai")
			if slices.ContainsFunc(pr.Regions, func(x Region) bool { return x.Catalog != "" }) &&
				(oldZai || p.Catalog == pr.Catalog || slices.ContainsFunc(pr.Regions, func(x Region) bool { return x.Catalog == p.Catalog })) {
				p.Catalog = cmp.Or(r.Catalog, pr.Catalog)
			}
		}
	}
	return p
}

// Catalogs are the models.dev ids the provider's models are looked up in,
// first match wins: a gateway that resells several vendors names them all
// ("openai, deepseek").
func (p *Provider) Catalogs() []string {
	return cleanList(strings.FieldsFunc(strings.ToLower(p.Catalog), func(r rune) bool { return r == ',' || r == ' ' }))
}

func cleanList(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" && !contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// cleanHeaders trims header names and values and drops entries with an empty
// name, returning nil when nothing is left so the field stays out of the JSON.
func cleanHeaders(h map[string]string) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		if k = strings.TrimSpace(k); k != "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	out = userIDHeader(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// userIDHeader is h with a header named by digits alone and no value
// read as the new-api user id it is, New-Api-User: the user id typed in
// a header's name box, where magpie's old hint asked for a header
// (zxc56823 on Discord, "272298" with its value left empty). Sent as it
// was, the relay is told a header it never reads and still no user. One
// with a New-Api-User of its own already has it; the digits are dropped.
// h itself when it has none.
func userIDHeader(h map[string]string) map[string]string {
	var out map[string]string
	for k, v := range h {
		if strings.TrimSpace(v) != "" || !allDigits(strings.TrimSpace(k)) {
			continue
		}
		if out == nil {
			out = maps.Clone(h)
		}
		delete(out, k)
		has := false
		for n, w := range out {
			if strings.EqualFold(n, NewAPIUserHeader) && strings.TrimSpace(w) != "" {
				has = true
			}
		}
		if !has {
			for n := range out {
				if strings.EqualFold(n, NewAPIUserHeader) {
					delete(out, n)
				}
			}
			out[NewAPIUserHeader] = strings.TrimSpace(k)
		}
	}
	if out == nil {
		return h
	}
	return out
}

// NewAPIUserHeader is where a new-api relay's /api/user/self wants the
// user's id, beside the access token.
const NewAPIUserHeader = "New-Api-User"

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// baseOf is the URL saved for one of the editor's Base URL APIs (BaseAPI),
// "" for an API it doesn't know.
func (p *Provider) baseOf(api string) string {
	switch api {
	case "chat":
		return p.Chat
	case "responses":
		return p.Responses
	case "anthropic":
		return p.Anthropic
	case "gemini":
		return p.Gemini
	case "decide":
		return p.Decide
	}
	return ""
}

// Base returns the base URL for a protocol, or "" when the vendor lacks it.
// A provider of the user's own is asked at its base however the URL was
// given, saved (normalize) or only typed in the editor and asked unsaved
// (a Test, a Detect, a list): an endpoint pasted whole is cut to its base
// (openAIBase, anthropicBase), so every request, probe and list that joins
// its path to Base asks it once.
func (p *Provider) Base(proto Protocol) string {
	switch proto {
	case Chat:
		// Vertex AI's partner models, on Google's OpenAI-compatible chat
		// completions at the project (VertexPartner)
		if p.IsVertex() {
			if b := p.vertexBase(); b != "" && !p.VertexExpress() {
				return b + "/endpoints/openapi"
			}
			return ""
		}
		if p.Account != nil {
			return p.Chat
		}
		return openAIBase(p.Chat)
	case Responses:
		if p.Account != nil {
			return p.Responses
		}
		// Mistral's, for a Studio key alone (mistral_responses.go)
		if p.mistralResponsesHeld() {
			return ""
		}
		return openAIBase(p.Responses)
	case Anthropic:
		// Vertex AI's Claude models, on Anthropic's Messages API at the
		// project, each at a path of its own (VertexClaudeRequest)
		if p.IsVertex() {
			if p.VertexExpress() {
				return "" // express mode serves Gemini alone
			}
			return p.vertexBase()
		}
		if p.Account != nil {
			return p.Anthropic
		}
		return anthropicBase(p.Anthropic)
	case CodeAssist:
		if p.Account != nil {
			return p.Account.codeAssist
		}
	case Gemini:
		// Factory's Gemini models are generateContent at /api/llm/g, not
		// Code Assist; Vertex AI's at the user's project (VertexPath)
		if p.FactoryGemini() {
			return factoryAPI + "/api/llm/g/v1"
		}
		if p.IsVertex() {
			return p.vertexBase()
		}
		return GeminiAsked(p.Gemini)
	}
	return ""
}

// speaksLooked counts Speaks' looks, for a test.
var speaksLooked atomic.Int64

// Speaks lists the protocols the vendor serves natively, preferred first.
func (p *Provider) Speaks() []Protocol {
	// into a buffer as long as the most a provider speaks, then copied
	// once: appended one at a time onto nothing, three protocols were
	// three allocations (room for 1, 2, then 4), on every look of every
	// provider of the Providers page
	var buf [6]Protocol
	s := p.speaksTo(buf[:0])
	if len(s) == 0 {
		return nil
	}
	return slices.Clone(s)
}

// speaksTo is Speaks appended to dst, for a caller that keeps none of it
// past the call and passes a buffer of its own.
func (p *Provider) speaksTo(dst []Protocol) []Protocol {
	speaksLooked.Add(1)
	// ranged over here, not handed to slices.AppendSeq: called through a
	// func value there, speaking's yield went to the heap, and the
	// caller's buffer with it
	for pr := range p.speaking {
		dst = append(dst, pr)
	}
	return dst
}

// speaking is Speaks one protocol at a time, for a look that wants only
// the first (Host): a list built for it was 8 MB of what twenty polls of
// the Providers page allocated with real accounts.
func (p *Provider) speaking(yield func(Protocol) bool) {
	// a Google sign-in speaks Code Assist, and only that
	if p.Account != nil && p.Account.codeAssist != "" && !p.IsPlugin() {
		yield(CodeAssist)
		return
	}
	for _, pr := range Protocols {
		if p.Base(pr) != "" && !yield(pr) {
			return
		}
	}
	// a plugin's Gemini models, beside what else it serves
	if p.IsPlugin() && p.Account.codeAssist != "" && !yield(CodeAssist) {
		return
	}
	// Factory's Gemini models, on generateContent. A model droid didn't
	// list stays on the other three (factoryAPIs); this is not one of them.
	// A custom provider's Gemini API comes after the others it has.
	// Vertex AI's Gemini models, on generateContent at its project, after
	// the chat completions its partner models are served on and the
	// Messages API its Claude models are (ListedAPIs gives each model its
	// one).
	if p.IsVertex() {
		if p.vertexBase() != "" {
			yield(Gemini)
		}
	} else if p.FactoryGemini() || p.Gemini != "" {
		yield(Gemini)
	}
}

// FactoryGemini is Factory's sign-in, whose Gemini models are asked on its
// own generate route (…/generate, the model in the body), not at
// models/{model}:streamGenerateContent as Google's Gemini API asks them.
func (p *Provider) FactoryGemini() bool { return p.ID == "factory" && p.Account != nil }

// ResponsesFirst: an OpenAI model on OpenAI's API, Copilot's, PipeLLM's or Bedrock's,
// which is best asked on the Responses API though Chat serves it too; and
// every model where only the Responses API tells what the vendor's cache
// answered (ResponsesTellsCache).
func (p *Provider) ResponsesFirst(model string) bool {
	if p.ResponsesTellsCache() {
		return true
	}
	if p.Responses != "" && p.IsBedrock() {
		return bedrockGPT(model)
	}
	// Azure OpenAI's deployments are named as the user likes; one named
	// for its model (gpt-5-codex, o4-mini) is taken for it
	if p.Responses == "" || (p.ID != "copilot" && HostOf(p.Responses) != "api.openai.com" && HostOf(p.Responses) != "api.pipellm.ai" && !p.IsAzure()) {
		return false
	}
	return openAIModel(model)
}

// ResponsesTellsCache is a provider whose Responses API says how much of
// the prompt its cache answered (input_tokens_details.cached_tokens) and
// what the model reasoned, while its Chat API, served by the same cache,
// says neither: ModelScope's API-Inference, by its preset or its host,
// China's or the global site's
// (#1578, sparrowbits: Claude Desktop, translated to Chat, read 0 of 34.9M
// tokens from cache; Codex on Responses, 94%). A translated request goes
// there on Responses, and an agent that asks each model on one API is
// wired to it. Other vendors with both URLs keep Chat: their Chat reports
// its cache (Groq, Volcengine Ark), their Claude-format requests go to
// their Anthropic URL as they are, or nothing is known of their Responses
// API (a relay the user added).
func (p *Provider) ResponsesTellsCache() bool {
	if p.Responses == "" || p.Chat == "" {
		return false
	}
	return p.Preset == "modelscope" || IsModelScopeHost(HostOf(p.Responses))
}

// IsModelScopeHost is ModelScope's API-Inference host, China's
// (modelscope.cn) or the global site's (modelscope.ai), which serve the
// same API.
func IsModelScopeHost(h string) bool {
	return h == "api-inference.modelscope.cn" || h == "api-inference.modelscope.ai"
}

// MessagesFirst: a Claude model where the provider has Anthropic's Messages
// API, which is best asked there though its Chat or Responses API serves
// it too — a relay that serves both drops cache_control on Chat, so every
// turn was billed uncached (#997; ReturnTrue on Discord: 0% cache hits
// until the relay's OpenAI URL was left empty), and thinking with it.
func (p *Provider) MessagesFirst(model string) bool {
	return p.Anthropic != "" && claudeModel(model)
}

// OnMessages: a Claude model MessagesFirst asks on Messages whatever API
// the client spoke, not only when the client's isn't served — unless the
// user set the API it is asked on, or the vendor's list names the APIs it
// serves it on (Copilot's Claude on Chat and Messages), where a request is
// relayed on the client's own API as before.
func (p *Provider) OnMessages(model string) bool {
	if !p.MessagesFirst(model) {
		return false
	}
	if _, ok := p.ModelAPI(model); ok {
		return false
	}
	return p.ListedAPIs(model) == nil
}

// claudeModel is whether model is one of Anthropic's Claude models by its
// name, after any vendor prefix (anthropic/claude-sonnet-4.5) or as
// Bedrock names it.
func claudeModel(model string) bool {
	m := strings.ToLower(model[strings.LastIndex(model, "/")+1:])
	return strings.HasPrefix(m, "claude") || bedrockClaude(m)
}

// ClaudeModel is claudeModel for another package: whether model, after any
// vendor prefix, is one of Anthropic's Claude models by its name.
func ClaudeModel(model string) bool { return claudeModel(model) }

// openAIModel is whether model is one of OpenAI's own by its name: a GPT,
// a Codex or an o-series model, after any vendor prefix.
func openAIModel(model string) bool {
	m := strings.ToLower(model[strings.LastIndex(model, "/")+1:])
	return strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "codex") ||
		len(m) > 1 && m[0] == 'o' && m[1] >= '0' && m[1] <= '9'
}

// Native is the API model is best asked on at this provider: one it serves
// the model on itself, so a request on it is relayed as it is rather than
// translated — Responses for a ChatGPT sign-in, or an OpenAI model on
// OpenAI's API or Copilot's; Anthropic's Messages for a Claude model
// where that is served; the API a custom provider's Base URL was given as
// (BaseAPI); the one a plugin declares its model on; Chat where that is
// served. "" when every request is translated anyway: a sign-in served
// through its agent's own API (Claude Code's binary, Devin, Code Assist).
func (p *Provider) Native(model string) Protocol {
	if p.Account != nil {
		switch p.Account.Agent {
		case "claude", "devin":
			return ""
		}
	}
	apis := p.APIs(model)
	speaks := p.Speaks()
	if p.IsPlugin() && len(apis) > 1 {
		// a plugin lists a model's own API first and then the others its
		// vendor serves it on (also): the own one is where the gateway
		// translates a request to (usable), and naming another beside it
		// is no reason to ask there. In Speaks' order, Chat first, a model
		// declared on Responses was asked on Chat once its plugin also
		// listed Chat (#11452).
		for _, pr := range apis {
			if slices.Contains(Protocols, pr) && slices.Contains(speaks, pr) {
				return pr
			}
		}
		return ""
	}
	var out []Protocol
	for _, pr := range speaks {
		if slices.Contains(Protocols, pr) && (apis == nil || slices.Contains(apis, pr)) {
			out = append(out, pr)
		}
	}
	if len(out) == 0 {
		return ""
	}
	// a remote magpie's own best API for it (magpie_prefers): its list
	// names every API the model goes on as it is in the order its provider
	// speaks them, Chat first, so a GPT its OpenAI key or ChatGPT sign-in
	// serves best on Responses, and a routing group whose members are,
	// was asked on Chat here — where OpenAI turns away the max effort
	// Responses takes (OoopsHh on X: Pi's openai/* and auto/* on
	// openai-completions, codex/* alone on openai-responses)
	if pr := p.RemotePrefers(model); pr != "" && slices.Contains(out, pr) {
		return pr
	}
	if p.ResponsesFirst(model) && slices.Contains(out, Responses) {
		return Responses
	}
	if p.MessagesFirst(model) && slices.Contains(out, Anthropic) {
		return Anthropic
	}
	// the API the user gave a custom provider's Base URL as, where it
	// serves the model: a relay whose Chat URL was found beside it (Detect
	// sets every API that answers) is still the Responses one they picked
	// (nb5p on Discord: dsh, Pi and droid asked its GPTs on Chat)
	if pr := Protocol(p.BaseAPI); pr != "" && slices.Contains(out, pr) {
		return pr
	}
	return out[0]
}

// Host is the vendor's API host, for display.
func (p *Provider) Host() string {
	if p.Account != nil && p.Account.moved {
		return p.Account.wasHost // not plugin://<id>
	}
	// a provider added by its address: the first of its saved URLs is
	// the host, as speaking would find it, without each protocol's base
	// built to get there. What Base cuts off a URL (a trailing slash,
	// /chat/completions, /v1/messages) is after the host, and Base is ""
	// only for a URL that is "". The Providers page asks this several
	// times for each model (IsBedrock, IsOpenCode), and the walk was 6%
	// of a poll.
	if p.Account == nil && !p.IsVertex() {
		switch {
		case p.Chat != "":
			return HostOf(p.Chat)
		case p.Responses != "" && !p.mistralResponsesHeld():
			return HostOf(p.Responses)
		case p.Anthropic != "":
			return HostOf(p.Anthropic)
		}
	}
	for pr := range p.speaking {
		if h, ok := p.baseHost(pr); ok {
			return h
		}
	}
	if p.Decide != "" {
		return HostOf(p.Decide)
	}
	return ""
}

// baseHost is HostOf(Base(pr)), and whether Base(pr) is set, without
// building the base: a Gemini base is asked at GeminiAsked, which parses
// the saved URL and may add /v1beta, five allocations a look (#6479).
// Neither the version nor the trimming changes the host, so the saved
// URL's host is the asked one's.
func (p *Provider) baseHost(pr Protocol) (string, bool) {
	if pr == Gemini && !p.FactoryGemini() && !p.IsVertex() {
		// a URL with its scheme and a host: what GeminiAsked trims or adds
		// is after the host; anything else is left to Base
		u := strings.TrimSpace(p.Gemini)
		if i := strings.Index(u, "://"); i > 0 && len(u) > i+3 && u[i+3] != '/' {
			return HostOf(u), true
		}
	}
	if u := p.Base(pr); u != "" {
		return HostOf(u), true
	}
	return "", false
}

// Where is what the provider's calls go to, as usage keeps it: the API's
// host, and for a subscription who is signed in there too. The id alone
// can't tell: it can be given to another vendor or account later.
func (p *Provider) Where() string {
	h := p.Host()
	if p.Account != nil && p.Account.User != "" {
		if h == "" {
			return p.Account.User
		}
		return h + " as " + p.Account.User
	}
	return h
}

// IsOpenCode reports whether the provider is OpenCode's gateway (Zen or Go),
// which routes and caches by conversation and turns away requests that do
// not name one in x-opencode-session.
func (p *Provider) IsOpenCode() bool { return openCodeAt(p.Host()) }

// openCodeAt is OpenCodeURL for a host as Host gives it, its port and
// any user aside, read without parsing a URL: the providers' page asks
// IsOpenCode for each model, and url.Parse there was 7 MB of what twenty
// window polls allocated.
func openCodeAt(h string) bool {
	if i := strings.LastIndexByte(h, '@'); i >= 0 {
		h = h[i+1:]
	}
	if strings.HasPrefix(h, "[") {
		return false // an IPv6 address
	}
	if i := strings.IndexByte(h, ':'); i >= 0 {
		h = h[:i]
	}
	return openCodeHost(h)
}

// IsBedrock reports whether the provider is Amazon Bedrock: its runtime
// (bedrock-runtime.{region}.amazonaws.com) or its Mantle endpoint
// (bedrock-mantle.{region}.api.aws), made from either's preset or at
// either's host. The two take the same Bedrock API key and share what
// Bedrock asks of a request: x-api-key alone on Messages, its own names
// for Anthropic's betas, no metadata.user_id, max_completion_tokens on
// chat completions, Claude on Messages and OpenAI's GPT models on
// Responses first. What only the runtime does (no list of models) is the
// preset's; what only Mantle does is IsBedrockMantle's.
func (p *Provider) IsBedrock() bool {
	if p.Preset == "bedrock" || p.Preset == "bedrock-mantle" {
		return true
	}
	// the host once: IsBedrockMantle's and the runtime's are the same
	// one, and Host walks every protocol's base (the providers' page asks
	// this several times for each model)
	h := p.Host()
	return mantleHost(h) || strings.HasPrefix(h, "bedrock-runtime.") && strings.HasSuffix(h, ".amazonaws.com")
}

// IsBedrockMantle reports whether the provider is Amazon Bedrock's Mantle
// endpoint (@marktoown on X): made from its preset, or added by its
// address at bedrock-mantle.{region}.api.aws.
func (p *Provider) IsBedrockMantle() bool {
	return p.Preset == "bedrock-mantle" || mantleHost(p.Host())
}

// mantleHost is a host of Bedrock's Mantle endpoint.
func mantleHost(h string) bool {
	return strings.HasPrefix(h, "bedrock-mantle.") && strings.HasSuffix(h, ".api.aws")
}

// mantleOpenAI is a model Mantle serves on its OpenAI APIs under
// /openai/v1 rather than /v1, as the model's card says: OpenAI's closed
// GPT models (GPT-6 Sol, GPT-5.5) and xAI's Grok. gpt-oss, Gemma and the
// other open models are at /v1. Asked at the other one, Mantle answers
// "model `x` isn't supported on this route".
func mantleOpenAI(model string) bool {
	return bedrockGPT(model) || strings.HasPrefix(strings.ToLower(model), "xai.")
}

// MantleBase is the base a request for model goes to on Mantle's chat
// completions or Responses API, given a Mantle provider's base for it
// (IsBedrockMantle): one ending /v1 or /openai/v1 goes at whichever of the
// two serves the model, or at the other when other is set (the model was
// refused at the first, so the gateway learned its prefix). A base ending
// otherwise, one the user typed, is given back as it is.
func MantleBase(base, model string, other bool) string {
	root, ok := strings.CutSuffix(strings.TrimRight(strings.TrimSpace(base), "/"), "/v1")
	if !ok {
		return base
	}
	root = strings.TrimSuffix(root, "/openai")
	if mantleOpenAI(model) != other {
		return root + "/openai/v1"
	}
	return root + "/v1"
}

// mantleEndpoints fills in the APIs of Bedrock's Mantle endpoint a
// provider added by its address was saved without: chat completions and
// Responses at /v1, Messages at /anthropic, as the preset gives them. A
// chat or Responses URL given at /openai/v1 is moved to /v1, where Mantle
// lists its models (/openai/v1/models is 404); the gateway still asks each
// model at the prefix that serves it (MantleBase). Any other URL the user
// gave an API keeps it.
func (p *Provider) mantleEndpoints() {
	if p.Preset != "" && p.Preset != "bedrock-mantle" {
		return
	}
	root := ""
	for _, b := range []string{p.Chat, p.Responses, p.Anthropic} {
		if u, err := url.Parse(strings.TrimSpace(b)); err == nil && u.Scheme != "" && mantleHost(strings.ToLower(u.Hostname())) {
			root = u.Scheme + "://" + u.Host
			break
		}
	}
	if root == "" {
		return
	}
	for _, b := range []*string{&p.Chat, &p.Responses} {
		if strings.TrimRight(strings.TrimSpace(*b), "/") == root+"/openai/v1" {
			*b = root + "/v1"
		}
	}
	p.Chat = cmp.Or(p.Chat, root+"/v1")
	p.Responses = cmp.Or(p.Responses, p.Chat)
	p.Anthropic = cmp.Or(p.Anthropic, root+"/anthropic")
}

// bedrockClaude is a Bedrock id of a Claude model: a model id
// (anthropic.claude-opus-4-8) or an inference profile's
// (apac.anthropic.claude-opus-5-5).
func bedrockClaude(model string) bool {
	return strings.Contains(strings.ToLower(model), "anthropic.claude")
}

// bedrockGPT is a Bedrock id of one of OpenAI's closed GPT models
// (global.openai.gpt-6-luna), which its runtime serves on the Responses
// API as well as chat completions, and with function tools and reasoning
// on Responses alone (#176: "Function tools with reasoning_effort are not
// supported for global.openai.gpt-6-luna in /v1/chat/completions"). Not
// gpt-oss, which the runtime serves on chat completions alone.
func bedrockGPT(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "openai.gpt-") && !strings.Contains(m, "gpt-oss")
}

// HostOf pulls the host out of a URL, for display.
func HostOf(u string) string {
	u = strings.TrimSpace(u)
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	return strings.ToLower(u)
}

// UpstreamOrigin is the scheme://host[:port] every endpoint p is sent to shares,
// for a middleware's onProvider to tell where a try goes whatever the
// provider is called (#8519). It carries no userinfo, path, query or
// fragment, so nothing a URL can hold a secret in. It is "" when p's
// protocols go to different hosts (the try's protocol isn't chosen yet
// when onProvider runs), for a plugin, whose transport is its own, and
// when a base isn't an http(s) URL.
func (p *Provider) UpstreamOrigin() string {
	if p.IsPlugin() {
		return ""
	}
	origin := ""
	for pr := range p.speaking {
		o := urlOrigin(p.Base(pr))
		if o == "" || origin != "" && o != origin {
			return ""
		}
		origin = o
	}
	return origin
}

// urlOrigin is u's lower-cased scheme://host[:port], an IPv6 host in
// brackets; "" when u isn't an http(s) URL with a host.
func urlOrigin(u string) string {
	v, err := url.Parse(strings.TrimSpace(u))
	if err != nil || v.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(v.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.ToLower(v.Hostname())
	if port := v.Port(); port != "" {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host
}

// MaskError hides the key a vendor repeated in its explanation of a failure.
func (p *Provider) MaskError(msg string) string {
	if p.Key == "" || !strings.Contains(msg, p.Key) {
		return msg
	}
	// A short key like "k" can also be part of a word like "unknown".
	if len(p.Key) <= 8 && shortKeyWord.MatchString(p.Key) {
		return regexp.MustCompile(`\b`+p.Key+`\b`).ReplaceAllString(msg, Mask(p.Key))
	}
	return strings.ReplaceAll(msg, p.Key, Mask(p.Key))
}

var shortKeyWord = lazyre.New(`^\w+$`)

// Mask hides all but the ends of a secret.
func Mask(s string) string {
	if len(s) <= 8 {
		return strings.Repeat("•", len(s))
	}
	return s[:4] + "…" + s[len(s)-4:]
}

// Ready reports whether the provider can be used: it has a key, needs
// none, is a signed-in agent, or is Vertex AI at a project (whose
// credentials are read when a request is signed).
func (p *Provider) Ready() bool {
	if p.IsVertex() {
		// signed with a Google token, at the address its project makes
		return p.vertexBase() != ""
	}
	return p.Account != nil || p.Key != "" || keyOptional(*p)
}

// On is whether the provider takes requests: ready, not switched off,
// not kept to its agent's own sign-in (KeptToAgent) and not a Remote
// magpie that is this magpie (SelfLeftOut).
func (p *Provider) On() bool { return p.Ready() && !p.Off && !p.KeptToAgent() && !p.SelfLeftOut() }

// KeptToAgent is whether the provider is Claude's subscription with
// SwitchOnly on: its accounts are Claude Code's own sign-in alone, which
// magpie moves to the next account with room and back, and the gateway
// sends no request to them, so none goes through Claude Code's SDK run,
// which spends more of the allowance than Claude Code's own sessions
// (myduso on Discord). Antigravity CLI's is the same (#1908): its
// accounts are agy's own sign-in, which magpie switches in the keyring
// (agy_switch.go). Codex's SwitchOnly only keeps failover out of its
// config.
func (p *Provider) KeptToAgent() bool {
	if !p.SwitchOnly || p.Account == nil {
		return false
	}
	return p.ID == "claude" && p.Account.Agent == "claude" || p.ID == agyCLIID && p.IsPlugin()
}

// KeptAgentName is the agent whose own sign-in a provider KeptToAgent is
// kept to, as a message names it.
func (p *Provider) KeptAgentName() string {
	if p.ID == agyCLIID {
		return "agy"
	}
	return "Claude Code"
}

// SetOff switches a provider off, or on again (see Provider.Off). Saving
// it brings the model lists written into agents' files up to date.
func SetOff(id string, off bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	// by hand: on, or off until switched on again, keeps no time
	p.Off, p.OffUntil = off, ""
	return Save(*p)
}

// SwitchedOff is the provider switched off in magpie that a model id
// names: as "provider/model", or a model only switched-off providers list.
// A request for it is refused as that, not as a model magpie doesn't know.
func SwitchedOff(id string) (Provider, bool) {
	id = strings.TrimSuffix(strings.TrimSpace(id), "[1m]")
	if pid, _, ok := strings.Cut(id, "/"); ok {
		if p, err := Find(pid); err == nil && (p.Off || p.KeptToAgent() || p.SelfLeftOut()) {
			return *p, true
		}
	}
	for _, p := range All() {
		if !p.Off && !p.KeptToAgent() && !p.SelfLeftOut() || !p.Ready() {
			continue
		}
		if slices.ContainsFunc(p.Exposed(), func(m catalog.Model) bool { return m.ID == id }) {
			return p, true
		}
	}
	return Provider{}, false
}
