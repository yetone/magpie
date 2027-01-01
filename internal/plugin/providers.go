package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// Method is a way a plugin signs in: "oauth" (a browser, then a code
// pasted back or not) or "api" (a key).
type Method struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	// Labels is Label by the window's language ("zh", "zh-TW", "ja",
	// "de", "ko"), magpie's own field beside OpenCode's (host.js byLang)
	Labels map[string]string `json:"labels,omitempty"`
	// Placeholder is the hint an "api" method gives in its key's field
	// (magpie's own field: OpenCode's says "API key")
	Placeholder string `json:"placeholder,omitempty"`
	// Keyless skips personal-key entry; authorize supplies the credential.
	Keyless bool `json:"keyless,omitempty"`
	// KeyAsked is an "api" method whose own prompts ask its key: its
	// authorize turns their answers into it (host.js keyAsked), so no key
	// is asked beside them.
	KeyAsked bool `json:"keyAsked,omitempty"`
}

// NoKey is whether an "api" method is signed in to with no key of
// magpie's asking: keyless, or its prompts ask the key.
func (m Method) NoKey() bool { return m.Keyless || m.KeyAsked }

// TakesAPIKey is whether an "api" method asks the user for an API key
// (directly or through its prompts, as KeyAsked does), rather than being
// a keyless public sign-in or an OAuth flow.
func (m Method) TakesAPIKey() bool {
	return m.Type == "api" && (!m.Keyless || m.KeyAsked)
}

// KeyTitle is what an "api" method's key is asked as: its label, as
// OpenCode's dialog titles it, unless that only says "API key" (or
// nothing), when it is name's API key.
func (m Method) KeyTitle(name string) string {
	l := strings.TrimSpace(m.Label)
	if l == "" || strings.EqualFold(l, "API key") {
		return name + " API key"
	}
	return l
}

// Cost is a model's price as a plugin gives it: OpenCode's cost, in USD
// per 1M tokens, 0 where it gives none.
type Cost struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	Cache  struct {
		Read  float64 `json:"read"`
		Write float64 `json:"write"`
	} `json:"cache"`
}

// Model is a model a plugin's provider serves, as OpenCode lists it.
type Model struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	NPM     string `json:"npm"` // the AI SDK package it is spoken to with
	URL     string `json:"url"`
	APIID   string `json:"apiId"`
	Context int    `json:"context"`
	// MaxContext is the longest window the vendor offers above Context when
	// asked for, as the plugin gives it (m.maxContext; MiniMax Code's
	// DeepSeek-Flash is 400K by default and offers 1M at higher usage).
	MaxContext int      `json:"maxContext,omitempty"`
	Input      int      `json:"input"`
	Output     int      `json:"output"`
	Reasoning  bool     `json:"reasoning"`
	Image      bool     `json:"image"`
	Released   string   `json:"released"`
	Variants   []string `json:"variants"`
	// Free is set by the plugin on a model the plan serves at no cost to
	// its allowance (WorkBuddy's "credits": "x0.00")
	Free bool `json:"free"`
	// Rate is set by the plugin on a model whose price its vendor lists:
	// the credits a request costs, as a multiple (Qoder's price_factor
	// 0.5, WorkBuddy's "credits": "x0.03"), and RateWas the price before a
	// discount running now. The plugin gives either as a number or as the
	// vendor writes it ("x0.03"), on the model it lists (m.rate,
	// m.rateWas); 0 is none.
	Rate    float64 `json:"rate"`
	RateWas float64 `json:"rateWas"`
	// Cost is the model's price as the plugin gives it (Devin's own list,
	// 0.1.18)
	Cost *Cost `json:"cost"`
	// ImageSaid is whether the plugin (or models.dev) said if it takes
	// images: Image false without it is not known
	ImageSaid bool `json:"imageSaid"`
	// Inputs and Outputs are the kinds capabilities.input and .output say
	// the model takes and gives (text, image, audio, video, pdf), in
	// OpenCode's order: not image alone (#1595)
	Inputs  []string `json:"inputs,omitempty"`
	Outputs []string `json:"outputs,omitempty"`
	// OutputsSaid is whether capabilities.output said yes or no to any
	// kind: an embedding's {"text": false} gives no Outputs and is still
	// said (#3279), where a model said nothing of gives none and isn't
	OutputsSaid bool `json:"outputsSaid,omitempty"`
	// Temperature is whether the model takes temperature and top_p, where
	// something said so: the config model's temperature (Factory's OpenAI
	// route, plugins#154), models.dev's own, or the models hook's. Unsaid
	// is nil, which keeps what the client sent.
	Temperature *bool `json:"temperature,omitempty"`
	// InputsSaid is whether capabilities.input is someone's word on what
	// the model takes (models.dev, the config, the plugin's own models
	// hook): the host's default for a config model said nothing of, input
	// {"text": true} alone, is nobody's word (#1595, #4436)
	InputsSaid bool `json:"inputsSaid,omitempty"`
	// Fast is set by the plugin on a model it runs in its vendor's fast
	// mode when the request says service_tier "priority" (m.fast: Cursor's
	// plugin from 0.2.2, for a model Cursor has a fast variant of)
	Fast bool `json:"fast"`
	// ServiceTiers are the service tiers the plugin says its vendor serves
	// the model at (m.serviceTiers: "priority", "ultrafast"): Codex is
	// offered them, and a request asking for one reaches the plugin's
	// fetch with its service_tier (#2514)
	ServiceTiers []string `json:"serviceTiers,omitempty"`
	// AgentsV1 asks Codex to hand subagents plain text tasks on this model.
	AgentsV1 bool `json:"agentsV1,omitempty"`
	// Decides is set by the plugin on a model that answers System One's
	// questions rather than a conversation (m.decides: a decision model
	// not named jev-…, Clef or a vendor's own). It counts only where the
	// provider says it serves a decision API (Provider.Decide).
	Decides bool `json:"decides,omitempty"`
	// Serves is the API the plugin says a model serves in place of a
	// conversation (m.serves): "embedding" or "rerank", for one whose id
	// doesn't show it (vendor-bge-m3), or "" where it says nothing magpie
	// knows. It goes before what the id says (#10417).
	Serves string `json:"serves,omitempty"`
	// Searches is set by the plugin on a model that searches the web by
	// itself when asked in plain words (m.searches: Trae's search model),
	// which magpie may then search with for other models.
	Searches bool `json:"searches,omitempty"`
	// SearchTool is set by the plugin on a model its upstream runs a web
	// search tool for, offered on the model's Anthropic or Responses API
	// (m.searchTool): Provider.Searches for that model alone, for a
	// provider only some of whose models search (Command Code's, #1836).
	SearchTool bool `json:"searchTool,omitempty"`
	// Tag is the plugin's own few words on the model (m.tag: "1M context",
	// "fast, cheap"), drawn beside its load badge to tell it apart (Axel
	// Burks on Discord). The host gives it as one line of plain text of at
	// most 16 characters; "" is none.
	Tag string `json:"tag,omitempty"`
	// Also are the AI SDK packages of the other APIs the plugin says its
	// vendor serves the model on besides its own (NPM), as the packages
	// name them (m.also: Open Design's amr-link serves every model on
	// chat completions, Responses and Anthropic's messages, plugins#888).
	// A client's request on one of them is relayed there as it was sent,
	// not translated to the model's own API (gaubeebangeel on X).
	Also []string `json:"also,omitempty"`
	// Former are the ids the plugin listed this model by before (m.former):
	// a model it lists once with its efforts as variants where it listed
	// one model for each effort (agy-tui's claude-opus-5-5 for its -low and
	// -high, baranwang on X). A pick, a routing group's member, an agent's
	// setting or a key's list naming one is this model's, and a request
	// for one still reaches the plugin's fetch under that id.
	Former []string `json:"former,omitempty"`
}

// Provider is a provider a plugin signs in to.
type Provider struct {
	ID      string `json:"id"`   // OpenCode's: google, github-copilot
	Spec    string `json:"spec"` // the plugin
	Name    string `json:"name"`
	NPM     string `json:"npm"`
	API     string `json:"api"`
	Website string `json:"website,omitempty"`
	// KeysURL is the page where the provider's API keys are made, as the
	// plugin names it (the auth hook's keysUrl, else its config's): an
	// http(s) URL with a host and no user name or password, as the host
	// checked it (keysUrlOf). The GUI opens it only after the user has
	// seen its host, never on the plugin's word for whose page it is.
	KeysURL string   `json:"keysUrl,omitempty"`
	Methods []Method `json:"methods"`
	// Icon is the picture the plugin gives the provider, as it said it:
	// an https URL or a data:image URI (internal/provider keeps it)
	Icon string `json:"icon,omitempty"`
	// Usage says the plugin tells each account's allowance (auth.usage)
	Usage bool `json:"usage"`
	// Checkin says the plugin presses its vendor's daily check-in for each
	// account (auth.checkin)
	Checkin bool `json:"checkin,omitempty"`
	// Calls says the plugin lists each account's calls made outside
	// magpie, for the Usage page (auth.calls)
	Calls bool `json:"calls,omitempty"`
	// Actions says the plugin runs the buttons its usage cards name, on
	// the user's click (auth.action; Usage.Actions)
	Actions bool `json:"actions,omitempty"`
	// Renews says the plugin renews its accounts' sign-ins through magpie
	// (auth.refresh) and lets the gateway's magpie do it in the background
	// as each comes due (auth.keepAlive not false); RenewLead is how long
	// before a token expires it is due, in milliseconds (auth.refreshLead,
	// 5 minutes when not said), as the host reckons it (RenewAt).
	Renews    bool  `json:"renews,omitempty"`
	RenewLead int64 `json:"renewLead,omitempty"`
	// Rotating is the auth hook declaring that the vendor spends a refresh
	// token once (auth.rotating): renewed, the old one is refused
	// (invalid_grant). Two computers holding a copy would race to renew it
	// and the loser is signed out for good, so its sign-ins are never
	// carried by a backup or a sync (provider.CollectSignIns, #5583).
	Rotating bool `json:"rotating,omitempty"`
	// UsageCmdOnly is the auth hook declaring that its usage hook takes
	// usageCmdOnly (auth.usageCmdOnly): agy-cli then checks the agy it
	// runs itself and reads with `agy usage` alone, or answers NotRead
	// with no command run (AccountUsageCmdOnly, #9577). A declaration, not
	// a version, so no agy-cli that doesn't know the option is sent it.
	UsageCmdOnly bool `json:"usageCmdOnly,omitempty"`
	// Options are the switches the plugin declares for the provider
	// (auth.options, #2038), as the host checked them
	Options []Option `json:"options,omitempty"`
	// Decide says the plugin serves a decision API (TypeSafe's System
	// One) for this provider: its config hook set decide on it. magpie
	// posts the questions to the provider's own base, at /systemone,
	// through the plugin's fetch (#1514).
	Decide bool `json:"decide,omitempty"`
	// Searches says the provider's upstream answers a web search tool
	// offered on its API (Anthropic's, Responses', or a chat-only plugin's
	// chat completions) by itself, as a custom provider's Searches does
	// (#825): its config hook set searches on it (#2027).
	Searches bool `json:"searches,omitempty"`
	// DeferredTools says the provider's upstream takes Claude Code's
	// deferred tools on its Anthropic API as Anthropic's does: a tool
	// marked defer_loading, a tool_reference in a tool_result, the
	// tool_addition blocks. Its config hook set deferredTools on it. A
	// plugin that doesn't say so is sent them declared (#7350): a plugin
	// that writes the tools into its vendor's prompt reads none of them.
	DeferredTools bool `json:"deferredTools,omitempty"`
	// Passthrough says the provider's upstream wants the agent's request
	// as the agent sent it: its config hook set passthrough on it. A
	// request relayed in the agent's own API reaches the plugin's fetch
	// with the agent's bytes (the model alone named as the plugin knows
	// it), its path's query and its headers, none of magpie's changes;
	// the reply goes back as it came (gateway/plugin_as_sent.go).
	Passthrough bool `json:"passthrough,omitempty"`
	// Compaction declares support for Responses compaction_trigger and sealed items.
	// The user still enables it with provider.Provider.NativeCompaction.
	Compaction bool `json:"compaction,omitempty"`
	// Seals says the provider's upstream seals a Codex V2 lead's subagent
	// tasks as the ChatGPT backend does and opens them again on any of its
	// accounts (encrypted_function_args, an agent_message's
	// encrypted_content): its config hook set seals on it. A sealed task
	// then goes back to it as to a relay of that backend (#10456).
	Seals     bool    `json:"seals,omitempty"`
	SignedIn  bool    `json:"signedIn"`
	AuthType  string  `json:"authType"`
	AccountID string  `json:"accountId"`
	Models    []Model `json:"models"`
	// ListKept says Models are the last good list, kept because this
	// answer fell back (keepListed). The relist loop asks soon once, then
	// leaves a plugin that keeps falling back on its normal interval.
	// Never written: an answer kept so lists the same as the one before,
	// with no change to tell (sameList).
	ListKept bool `json:"-"`
	// FellBack says the plugin's models hook couldn't fetch its vendor's
	// list and gave the default one back.
	FellBack bool `json:"fellBack,omitempty"`
	// ListError is why it fell back, as the models hook threw it or its
	// last fetch failed: the editor says so over the short list.
	ListError string `json:"listError,omitempty"`
	// Quiet says the listing asked it nothing (listingArgs): its lists
	// are the ones told before (keepListed), and it is never kept.
	Quiet bool `json:"quiet,omitempty"`
	// Accounts are the accounts signed in to it, the one kept under its
	// own id first; SignedIn, AuthType and AccountID are that one's.
	Accounts []Account `json:"accounts"`
	// Single is the auth hook declaring that sign-in replaces one identity.
	Single bool `json:"single,omitempty"`
	// Importable says the plugin takes accounts from a file the user picks
	// (auth.import, magpie's own hook); ImportFrom is which file, as the
	// plugin says it, and ImportFroms the same in other languages.
	Importable  bool              `json:"importable,omitempty"`
	ImportFrom  string            `json:"importFrom,omitempty"`
	ImportFroms map[string]string `json:"importFroms,omitempty"`
	// CLI is the vendor CLI the plugin runs through and can install itself
	// (auth.cli, magpie's own hook): a sign-in on a machine without it,
	// magpie in a container above all, installs it first (CLIInstalled,
	// InstallCLI). nil for a plugin that names none.
	CLI *CLI `json:"cli,omitempty"`
	// MaxConcurrency is how many requests the plugin says each of its
	// accounts takes at once (magpie's own field, which OpenCode ignores:
	// the auth hook's maxConcurrency, else package.json's
	// magpie.maxConcurrency); 0 for none said. The user's setting on the
	// provider goes over it.
	MaxConcurrency int `json:"maxConcurrency,omitempty"`
	// MaxAccounts is how many of its accounts the plugin says may take
	// requests at the same time (the auth hook's maxAccounts, else
	// package.json's magpie.maxAccounts: a vendor that blocks an address
	// asking for more accounts at once); 0 for none said. The user's
	// setting on the provider goes over it.
	MaxAccounts int `json:"maxAccounts,omitempty"`
}

// TakesAPIKey is whether any of the provider's sign-in methods takes an
// API key from the user. A plugin whose methods are all OAuth (e.g.
// agy-tui, agy-cli) or keyless public access (e.g. OpenCode Zen Free)
// returns false, even when its callback saves an OpenCode "api" record
// holding an opaque handle or token instead of a refresh token.
func (p Provider) TakesAPIKey() bool {
	return slices.ContainsFunc(p.Methods, Method.TakesAPIKey)
}

// Option is a switch a plugin declares for its provider (auth.options,
// #2038): magpie shows it, keeps the user's value in settings'
// PluginOptions and hands it to the plugin (input.magpie.option). A change
// has the providers listed again (SetProviderOptions); nothing else runs.
type Option struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Default     bool   `json:"default,omitempty"`
	// Confirm is asked before the switch is turned on, when the plugin
	// says turning it on does something the user should agree to
	Confirm string `json:"confirm,omitempty"`
	// Labels, Descriptions and Confirms are the same words in the window's
	// other languages, by its language ("zh", "zh-TW", "ja", "de", "ko"), as a
	// page's Titles are (plugins#590); the plain ones are the fallback
	Labels       map[string]string `json:"labels,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Confirms     map[string]string `json:"confirms,omitempty"`
	// FiltersModels says the plugin's model list leaves models out while
	// the switch is on (WorkBuddy's "Free models only"): the editor says
	// so by the models
	FiltersModels bool `json:"filtersModels,omitempty"`
	// Placement is where the editor draws the switch: "top" under the
	// accounts, above Routing, for a switch about the whole plugin
	// (#5269); "" under the models
	Placement string `json:"placement,omitempty"`
}

// OptionOn is option o of a provider as it stands with the user's values
// in chosen (settings' PluginOptions): theirs, else the plugin's default.
func OptionOn(chosen map[string]map[string]bool, provider string, o Option) bool {
	if v, ok := chosen[provider][o.Key]; ok {
		return v
	}
	return o.Default
}

// SetProviderOptions hands the user's option values (settings' PluginOptions) to
// the host running now; a host started later reads them at its start. The
// providers kept are asked again after: a models hook may list by an
// option (WorkBuddy's "Free models only", plugins#430), and the list
// follows the switch without a restart.
func SetProviderOptions(ctx context.Context) error {
	if !Running() {
		forgetProviders()
		return nil
	}
	opts := settings.Load().PluginOptions
	err := Call(ctx, "setProviderOptions", map[string]any{"options": opts}, nil)
	if err == nil {
		noteHanded(opts)
	}
	forgetProviders()
	return err
}

// handedOpts are the user's option values the running host was last
// handed, by its init or setProviderOptions, as JSON: what noticeOptions
// compares settings' PluginOptions with. One host runs at a time, and a
// host started anew records its own.
var handedOpts struct {
	sync.Mutex
	json string
	set  bool
}

func noteHanded(opts map[string]map[string]bool) {
	b, err := json.Marshal(opts)
	handedOpts.Lock()
	handedOpts.json, handedOpts.set = string(b), err == nil
	handedOpts.Unlock()
}

// noticeOptions hands the running host the user's option values when
// settings.json has others than it was handed. `magpie plugin options` in
// a terminal writes them from another process, whose host (if any) isn't
// this one's, so the running plugin went on with the old values until it
// was restarted (jjaychen1e, plugins#1402); the window's switch hands them
// over itself (POST /api/settings/plugin-option). An unreadable
// settings.json is no change: its values are unknown, not none. With no
// host up, the next one reads them at its init. The host's lock is waited
// for only when the values differ. It says whether the host was handed
// new values.
func noticeOptions(ctx context.Context) bool {
	handedOpts.Lock()
	set, was := handedOpts.set, handedOpts.json
	handedOpts.Unlock()
	if !set {
		return false
	}
	s, err := settings.SharedChecked()
	if err != nil {
		return false
	}
	b, err := json.Marshal(s.PluginOptions)
	if err != nil || string(b) == was {
		return false
	}
	if !Running() {
		// unless a host started since, and recorded its own
		handedOpts.Lock()
		if handedOpts.json == was {
			handedOpts.set = false
		}
		handedOpts.Unlock()
		return false
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return SetProviderOptions(c) == nil
}

// Account is one account a provider is signed in to: Key is where
// plugin-auth.json keeps it (the provider's id, else id#slot).
type Account struct {
	Key       string `json:"key"`
	Type      string `json:"type"`
	AccountID string `json:"accountId"`
	// Plan is the subscription plan kept in plugin-auth.json (metadata.plan
	// or plan), when the plugin records one.
	Plan string `json:"plan,omitempty"`
	// Hint tells an account with no id from another: the end of its key.
	Hint string `json:"hint,omitempty"`
	// Models are the ids of the provider's models this account has, when
	// the provider has more than one account; none, it has them all.
	Models    []string `json:"models,omitempty"`
	ListKept  bool     `json:"-"` // the last good list, kept as Provider.ListKept says
	FellBack  bool     `json:"fellBack,omitempty"`
	ListError string   `json:"listError,omitempty"`
}

var (
	provMu      sync.Mutex
	provWriteMu sync.Mutex
	provCache   []Provider
	// Failed reads keep the old list. Cached tries once per invalidation,
	// with bounded retries, then waits for a sign-in or plugin change.
	provGood   bool
	provBusy   bool
	provTried  bool
	provCancel context.CancelFunc
	// provEpoch counts the invalidations (forgetProviders), so a refresh
	// that began before one doesn't put what it read over the newer state.
	provEpoch uint64
	// provSettling is set while Settle runs: no refresh starts, nor goes
	// on to a newer invalidation, to start a host in a folder going away.
	provSettling bool
	// provOwn is set by an invalidation of magpie's own (a plugin added,
	// an account signed in from magpie) since the last listing began,
	// which is listed at once; one the host told (forgetProvidersBy)
	// waits its turn (relistWait). provEnd is when the last listing
	// ended, and provStreak how many began, each this soon after the one
	// before, for what the host told alone. provWaiting is set while a
	// listing waits its turn.
	provOwn     bool
	provEnd     time.Time
	provStreak  int
	provWaiting bool
	// provDone is closed when the background listing under way (provBusy)
	// ends, for WaitListed
	provDone chan struct{}
	// provScope is what the next listing asks, gathered from the
	// invalidations since the last one (listScope)
	provScope listScope
	// provKeptAt is when provCache was kept: plugin-providers.json's
	// time once this magpie wrote it, else when the list was kept. A
	// file another magpie wrote later is its newer listing
	// (listedElsewhere); one from before is no news, its own write
	// having failed (a rename Windows refused) or not.
	provKeptAt time.Time
)

// listScope is what a listing asks of the plugins. Its zero value asks
// every plugin's providers; with some set, only those of the plugins in
// specs, and the providers in with whichever plugin serves them now: a
// plugin installed, updated, removed or switched has its own providers
// listed again, and every other's keeps the list it told. Every such
// change asked every vendor, Antigravity's too. ask are the providers
// that act only when asked (ListingAskedOnly) to ask anyway: one just
// signed in to.
type listScope struct {
	some  bool
	specs map[string]bool
	with  map[string]bool
	ask   map[string]bool
}

// widen adds an invalidation's scope to s: specs nil is every plugin.
func (s *listScope) widen(specs, with, ask []string) {
	if specs == nil {
		s.some, s.specs, s.with = false, nil, nil
	} else if s.some {
		s.specs = addTo(s.specs, specs)
		s.with = addTo(s.with, with)
	}
	s.ask = addTo(s.ask, ask)
}

// addTo is m with each of add set, made when nil and add isn't empty.
func addTo(m map[string]bool, add []string) map[string]bool {
	for _, k := range add {
		if m == nil {
			m = map[string]bool{}
		}
		m[k] = true
	}
	return m
}

// clone is s with maps of its own, for a listing to read outside provMu.
func (s listScope) clone() listScope {
	s.specs, s.with, s.ask = maps.Clone(s.specs), maps.Clone(s.with), maps.Clone(s.ask)
	return s
}

// listed is s once a listing that asked it is kept: nothing waiting.
func (s *listScope) listed() { *s = listScope{some: true} }

// What the host tells (a plugin saving a sign-in) starts listings again
// at this pace at most: the first relistFree of a streak at once, then
// relistStep, doubled each time, up to relistMost. A listing that begins
// within relistGap of the last one's end is in its streak. Each listing
// asks every plugin its models, and a plugin's models hook may download
// its vendor's whole catalog: a host telling of a save as each listing
// ran had every plugin listed again at once, without end (JackChen on
// Discord: 5 GB in minutes).
var (
	relistGap  = 10 * time.Second
	relistFree = 2
	relistStep = time.Second
	relistMost = 10 * time.Minute
)

// relistWait is how long the listing about to begin waits, under
// provMu: none for magpie's own invalidation, else its place in the
// streak of listings the host's events began.
func relistWait() time.Duration {
	if provOwn {
		provOwn, provStreak = false, 0
		return 0
	}
	if !provEnd.IsZero() && time.Since(provEnd) < relistGap {
		provStreak++
	} else {
		provStreak = 0
	}
	if provStreak < relistFree {
		return 0
	}
	d := relistStep
	for i := relistFree; i < provStreak && d < relistMost; i++ {
		d *= 2
	}
	return min(d, relistMost)
}

func providersPath() string { return filepath.Join(settings.Dir(), "plugin-providers.json") }

// ListedAt is when the plugins last listed their providers and models, as
// a built-in's list is dated by when it was fetched.
func ListedAt() (time.Time, bool) {
	st, err := os.Stat(providersPath())
	if err != nil {
		return time.Time{}, false
	}
	return st.ModTime(), true
}

func forgetProviders() { forgetProvidersBy(false) }

// forgetProvidersBy has the plugins listed again. One magpie made
// stops a listing under way and is listed at once; one the host told
// lets the listing under way end, and the next waits its turn
// (relistWait): a save a plugin made as it was being listed stopped that
// listing and began the next, which saved again.
func forgetProvidersBy(host bool) { forgetListing(host, nil) }

// forgetListing is forgetProvidersBy for the plugins in specs alone (nil
// every plugin), and the providers they served last, which another
// plugin may serve now (Prefer); asking the providers in ask too though
// they act only when asked (listScope).
func forgetListing(host bool, specs []string, ask ...string) {
	var with []string
	if specs != nil {
		provMu.Lock()
		last := provCache
		provMu.Unlock()
		if last == nil {
			last = savedProviders()
		}
		for _, p := range last {
			if slices.Contains(specs, p.Spec) {
				with = append(with, p.ID)
			}
		}
	}
	provMu.Lock()
	provScope.widen(specs, with, ask)
	provGood = false
	provTried = false
	provEpoch++
	if !host {
		provOwn = true
		if provCancel != nil {
			provCancel()
		}
	}
	provMu.Unlock()
}

// listFailed is whether the plugins' last list said the provider's
// account at key fell back to its defaults or failed: a sign-in saved
// again may be what it lacked.
func listFailed(provider, key string) bool {
	provMu.Lock()
	defer provMu.Unlock()
	for _, p := range provCache {
		if p.ID != provider {
			continue
		}
		for _, a := range p.Accounts {
			if a.Key == key && (a.FellBack || a.ListError != "") {
				return true
			}
		}
		return p.FellBack || p.ListError != ""
	}
	return false
}

// Providers asks the plugins for their providers, starting the host if
// need be, and keeps the answer for Cached. A provider that acts only when
// asked (ListingAskedOnly) is asked nothing, unless it was signed in to
// since the last listing: the hourly listing is magpie's own.
func Providers(ctx context.Context) ([]Provider, error) { return ProvidersAsking(ctx) }

// ProvidersAsking is Providers asking the providers in ids too, though
// they act only when asked: the user's Fetch models or Refresh of one. On
// a ctx of the user's refresh (UserRefresh), the models hooks of the
// providers in ids are told refresh: true, and are asked though switched
// off in magpie (ListingOff): the user's own Fetch models of one kept the
// list it told last, an account signed out since included, and said "0
// models · same as last time" (plugins#2199). They alone are asked: every
// other provider's row keeps the list it had, so a slow one takes none
// of their time (#2803).
func ProvidersAsking(ctx context.Context, ids ...string) ([]Provider, error) {
	refresh := userRefresh(ctx) && len(ids) > 0
	provMu.Lock()
	epoch, scope := provEpoch, listScope{some: refresh}
	// A user's fetch asks just these providers (#2803). A sign-in
	// waiting for a listing of its own still gets that listing.
	if !refresh {
		scope.ask = maps.Clone(provScope.ask)
	}
	provMu.Unlock()
	scope.ask = addTo(scope.ask, ids)
	args := listingArgs(scope)
	if refresh {
		args["refresh"] = slices.Compact(slices.Sorted(slices.Values(ids)))
		if typed := typedOptionsOf(ctx, ids); len(typed) > 0 {
			args["typed"] = typed
		}
		if off, _ := args["off"].([]string); len(off) > 0 {
			off = slices.DeleteFunc(slices.Clone(off), func(id string) bool { return slices.Contains(ids, id) })
			if len(off) > 0 {
				args["off"] = off
			} else {
				delete(args, "off")
			}
		}
	}
	var ps []Provider
	if err := Call(ctx, "providers", args, &ps); err != nil {
		return nil, err
	}
	if refresh {
		ps, _ = publishProviders(ps, &epoch, ids)
		return ps, nil
	}
	ps = commitProviders(ps, nil)
	provMu.Lock()
	if provEpoch == epoch {
		provScope.listed()
	}
	provMu.Unlock()
	return ps, nil
}

// refreshKey marks a context as the user's own refresh (UserRefresh).
type refreshKey struct{}

// UserRefresh is ctx marked as the user's own refresh of model lists:
// the editor's Fetch models, `magpie provider refresh <id>`, and the
// Refresh of every list (provider.RefreshLists: /api/sync, `magpie
// sync`). A plugin that keeps its list and asks its vendor again only
// when told (Antigravity's agy-cli, agy-tui and antigravity) is told
// refresh: true through it; a listing magpie begins itself (a start's,
// the hourly one, a new provider's first) never tells it, or the idle
// traffic Google bans for would be back.
func UserRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, refreshKey{}, true)
}

// typedKey marks a context with the option values the editor's form
// holds before a Save (WithTypedOptions).
type typedKey struct{}

// WithTypedOptions is ctx carrying the option values (auth.options) the
// provider editor's form holds for the plugin provider id (OpenCode's id,
// as settings' PluginOptions keys it) before a Save. The user's Fetch
// models of that provider (ProvidersAsking on a UserRefresh) has its
// models hooks read them in place of the saved ones, so the list follows
// the switch as the form has it (withtee on X: "Free models only" turned
// off in the form and fetched still listed the free models alone). They
// are saved nowhere; every other provider, request and listing reads the
// saved values.
func WithTypedOptions(ctx context.Context, id string, opts map[string]bool) context.Context {
	if id == "" || len(opts) == 0 {
		return ctx
	}
	all := map[string]map[string]bool{}
	if was, ok := ctx.Value(typedKey{}).(map[string]map[string]bool); ok {
		maps.Copy(all, was)
	}
	all[id] = maps.Clone(opts)
	return context.WithValue(ctx, typedKey{}, all)
}

// typedOptionsOf are ctx's typed option values (WithTypedOptions) of the
// providers in ids.
func typedOptionsOf(ctx context.Context, ids []string) map[string]map[string]bool {
	all, _ := ctx.Value(typedKey{}).(map[string]map[string]bool)
	out := map[string]map[string]bool{}
	for _, id := range ids {
		if o := all[id]; len(o) > 0 {
			out[id] = o
		}
	}
	return out
}

// userRefresh is whether ctx is the user's own refresh (UserRefresh).
func userRefresh(ctx context.Context) bool {
	v, _ := ctx.Value(refreshKey{}).(bool)
	return v
}

// commitProviders keeps ps for Cached and on disk, with a list a plugin
// fell back to replaced by the one it told last, and gives what was kept.
// epoch, when given, is the invalidation the read began under: a newer
// one that went by meanwhile stands, and ps is then only given back.
func commitProviders(ps []Provider, epoch *uint64) []Provider {
	ps, _ = keepProviders(ps, epoch)
	return ps
}

// keepProviders is commitProviders, and gives the list kept before too
// when the one kept now is another: nil when it is the same, nothing was
// kept before, or a newer invalidation stood.
func keepProviders(ps []Provider, epoch *uint64) (kept, before []Provider) {
	return publishProviders(ps, epoch, nil)
}

// publishProviders is keepProviders, or with asked the user's fetch of
// those providers alone: the others' rows keep their lists (keepQuiet),
// and a listing of them waiting is neither answered nor stopped. A newer
// invalidation doesn't lose what the asked told, as it is often their own:
// a models hook that renewed its sign-in saved it (savedAgain). Their
// rows then go over the list as it is now, and nothing else of ps does.
func publishProviders(ps []Provider, epoch *uint64, asked []string) (kept, before []Provider) {
	// Serialize publishers without blocking Cached on Windows rename retries.
	provWriteMu.Lock()
	defer provWriteMu.Unlock()
	provMu.Lock()
	stale := epoch != nil && provEpoch != *epoch
	if stale && asked == nil {
		provMu.Unlock()
		return ps, nil
	}
	ps = keepListed(ps, provCache)
	if stale {
		ps = askedOver(ps, provCache, asked)
	}
	ps = keepUnloaded(ps, provCache)
	was := provCache
	provCache = ps
	provKeptAt = time.Now()
	if asked == nil {
		provGood, provTried = true, true
		if epoch != nil {
			provScope.listed()
		}
	}
	provMu.Unlock()
	b, err := json.Marshal(ps)
	if err == nil {
		if was == nil {
			// what an earlier run kept: a start that lists the same is no
			// change
			if kept, err := steady.ReadFile(providersPath()); err == nil {
				_ = json.Unmarshal(kept, &was)
			}
		}
		if writeWhole(providersPath(), b) == nil {
			if st, err := os.Stat(providersPath()); err == nil {
				provMu.Lock()
				provKeptAt = st.ModTime()
				provMu.Unlock()
			}
		}
	}
	if err != nil || !sameList(was, b) {
		listed()
		return ps, was
	}
	return ps, nil
}

// sameList reports whether the providers was and the list b marshals to
// say the same.
func sameList(was []Provider, b []byte) bool {
	if was == nil {
		return false
	}
	w, err := json.Marshal(was)
	return err == nil && bytes.Equal(w, b)
}

// refreshDeadline bounds one providers RPC after host initialization: a plugin host
// that stays alive but never answers the providers call must not leave
// the refresh (and Refreshed, and Settle) waiting for ever.
var refreshDeadline = 30 * time.Second

// refreshTries is how many times one background refresh asks before it
// gives up until the next invalidation; refreshBackoff is how long it waits
// before the second ask, doubled for each one after.
var (
	refreshTries   = 3
	refreshBackoff = 250 * time.Millisecond
)

// refreshProviders is one bounded ask of the plugins for their providers,
// kept for Cached when it was answered while the invalidation it began
// under still stood. Tests replace it to stall or fail an ask without Bun.
var refreshProviders = func(ctx context.Context, epoch uint64) error {
	provMu.Lock()
	scope := provScope.clone()
	if provCache == nil {
		// no list kept here to keep the other plugins' from (as at a
		// start: the one on disk may be older): every plugin is asked
		scope.widen(nil, nil, nil)
	}
	provMu.Unlock()
	var ps []Provider
	if err := callWithTimeout(ctx, "providers", listingArgs(scope), &ps, refreshDeadline); err != nil {
		return err
	}
	if kept, before := keepProviders(ps, &epoch); before != nil {
		relisted(before, kept)
	}
	return nil
}

// refreshProvidersWithRetry asks the plugins for their providers with
// a deadline, retrying a failure with backoff a bounded number of times.
// A failure keeps the providers already kept, as it keeps the ones on
// disk; a newer invalidation during the refresh is not overwritten by it.
func refreshProvidersWithRetry(ctx context.Context, epoch uint64) {
	wait := refreshBackoff
	for try := 0; try < refreshTries; try++ {
		if try > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
			wait *= 2
		}
		err := refreshProviders(ctx, epoch)
		if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return
		}
		// a failure keeps what is kept already, and is retried; one that
		// began before a newer invalidation stops here rather than going
		// on with answers for a state that is gone
		provMu.Lock()
		stale := provEpoch != epoch
		provMu.Unlock()
		if stale {
			return
		}
	}
}

// Keep the same admission across intervening changes, so Refreshed waits for
// the latest state too. Invalidation cancels only the old listing, not startup.
func refreshProvidersInBackground(ctx context.Context, epoch uint64) {
	defer refreshing.Done()
	for {
		provMu.Lock()
		wait := relistWait()
		provWaiting = wait > 0
		provMu.Unlock()
		if wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				// magpie's own change (listed at once) or Settle: the
				// loop below goes on to it, or ends
			}
			provMu.Lock()
			provWaiting = false
			provMu.Unlock()
		}
		if ctx.Err() == nil && (Running() || HasBun()) {
			refreshProvidersWithRetry(ctx, epoch)
		}
		provMu.Lock()
		provEnd = time.Now()
		provCancel()
		if provEpoch != epoch && !provGood && !provTried && !provSettling {
			epoch = provEpoch
			ctx, provCancel = context.WithCancel(context.Background())
			provTried = true
			provMu.Unlock()
			continue
		}
		provBusy, provCancel = false, nil
		close(provDone)
		provMu.Unlock()
		return
	}
}

// WaitListed waits, up to ctx, for the plugins' answer to the latest
// change of them or their sign-ins: at once when what Cached keeps is
// that answer, else for the background listing Cached begins (or the one
// under way) to end. It asks nothing itself: the listing is the one
// every caller waiting shares, started at the pace relistWait keeps. A
// caller that asked the plugins directly instead (OnSignIn's handler,
// told of an account it couldn't find) began a listing of every plugin
// for each thing a host said, beside the paced one (#8064).
func WaitListed(ctx context.Context) {
	Cached()
	provMu.Lock()
	busy, done := provBusy, provDone
	provMu.Unlock()
	if !busy {
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Relisting is whether the plugins are being listed again after a change
// of them or their sign-ins, and the answer isn't in: what Cached gives
// meanwhile is the list from before the change. A sign-in just made had
// its provider offer the models from before it, its defaults, until a
// page read again once the listing was in (#8562).
func Relisting() bool {
	provMu.Lock()
	defer provMu.Unlock()
	return provBusy && !provGood
}

// ProxyFor is the proxy choice (netproxy.With's) of the provider's
// account at key, or of the provider for key "": set by the providers
// magpie keeps, which know them.
var ProxyFor func(provider, key string) string

// ListingOff is the plugin providers (by the plugin's own id) switched off
// in magpie: set by the providers magpie keeps, which know them. A
// listing asks none of them their models (ChangQiu on Discord): Off means no request
// goes to the provider, and a models hook asks its vendor, renewing the
// sign-in first.
var ListingOff func() []string

// ListingAskedOnly is the plugin providers (by the plugin's own id) that
// act only when asked, set by the providers magpie keeps
// (provider.AskedOnly): Google banned an Antigravity account that had
// only been added in magpie (🙌DPRK🙌 on Discord), and a listing asks
// each account's models of the vendor, renewing its sign-in first. They
// are listed on a sign-in to them (the host's auth event) and when the
// user fetches their models (ProvidersAsking). A listing magpie begins
// itself (at start, every hour, after a plugin's update) asks one only
// for the list its plugin makes of what it keeps on this computer, when
// the plugin says it makes one (provider.localModels): no renewal, no
// fetch, and none at all of a plugin that doesn't say so. A plugin's
// update brought new capabilities (agy-tui's PDF input) to none of them
// until the user fetched the list (#10574).
var ListingAskedOnly func() []string

// listingArgs is what a providers call is given: the proxies each list is
// asked through; the providers not to ask, which keep the list they told
// last (keepListed): those switched off (ListingOff), and with scope.some
// those of the plugins it doesn't name (only) but for the providers it
// does (with, ask); and those that act only when asked, unless scope asks
// them, to be asked only what their plugin keeps (local).
func listingArgs(scope listScope) map[string]any {
	args := map[string]any{"proxies": listingProxies()}
	var off, local []string
	if ListingOff != nil {
		off = ListingOff()
	}
	if ListingAskedOnly != nil {
		for _, id := range ListingAskedOnly() {
			if !scope.ask[id] && !slices.Contains(off, id) {
				local = append(local, id)
			}
		}
	}
	if len(off) > 0 {
		args["off"] = off
	}
	if len(local) > 0 {
		args["local"] = local
	}
	if scope.some {
		only := slices.Sorted(maps.Keys(scope.specs))
		if only == nil {
			only = []string{} // none: null would ask every plugin
		}
		args["only"] = only
		if len(scope.with) > 0 {
			args["with"] = slices.Sorted(maps.Keys(scope.with))
		}
	}
	if len(scope.ask) > 0 {
		args["ask"] = slices.Sorted(maps.Keys(scope.ask))
	}
	return args
}

// listingProxies are the proxies each provider's model list is asked
// through, by provider and account key ("" the provider's own): a
// built-in's list is fetched through the account's proxy, so a plugin's
// is too.
func listingProxies() map[string]map[string]string {
	out := map[string]map[string]string{}
	if ProxyFor == nil {
		return out
	}
	for k := range authRaw() {
		id := ProviderOf(k)
		if out[id] == nil {
			out[id] = map[string]string{"": forHost(ProxyFor(id, ""))}
		}
		out[id][k] = forHost(ProxyFor(id, k))
	}
	return out
}

// keepListed is ps with a list a plugin fell back to replaced by the one
// it told last: a built-in whose fetch fails keeps the list it fetched
// last too, so a vendor's hiccup never shrinks the models to the plugin's
// short defaults.
func keepListed(ps, last []Provider) []Provider {
	if last == nil {
		if b, err := steady.ReadFile(providersPath()); err == nil {
			_ = json.Unmarshal(b, &last)
		}
	}
	was := map[string]Provider{}
	for _, p := range last {
		was[p.Spec+"\x00"+p.ID] = p
	}
	for i, p := range ps {
		l, ok := was[p.Spec+"\x00"+p.ID]
		if p.Quiet {
			ps[i].Quiet = false
			if ok {
				ps[i] = keepQuiet(ps[i], l)
				continue
			}
		}
		if !ok {
			continue
		}
		if p.FellBack && !l.FellBack && len(l.Models) > 0 {
			ps[i].Models, ps[i].FellBack, ps[i].ListError = l.Models, false, ""
			ps[i].ListKept = true
			// the first account's list is the provider's: it is kept with it
			if len(ps[i].Accounts) > 0 && ps[i].Accounts[0].Models == nil {
				ps[i].Accounts[0].FellBack, ps[i].Accounts[0].ListError = false, ""
			}
		}
		for j, a := range p.Accounts {
			if !a.FellBack {
				continue
			}
			for _, b := range l.Accounts {
				if b.Key == a.Key && !b.FellBack && len(b.Models) > 0 {
					ps[i].Accounts[j].Models, ps[i].Accounts[j].FellBack, ps[i].Accounts[j].ListError = b.Models, false, ""
					ps[i].Accounts[j].ListKept = true
				}
			}
		}
	}
	return ps
}

// askedOver is last with the rows of the providers in asked as ps tells
// them; one that another plugin serves by now, or that left, stays so.
func askedOver(ps, last []Provider, asked []string) []Provider {
	if last == nil {
		if last = savedProviders(); last == nil {
			return ps
		}
	}
	out := slices.Clone(last)
	for i, l := range out {
		if !slices.Contains(asked, l.ID) {
			continue
		}
		if j := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == l.ID && p.Spec == l.Spec }); j >= 0 {
			out[i] = ps[j]
		}
	}
	return out
}

// keepQuiet is p, a row the listing asked nothing (Quiet), with the
// lists l told last: the provider's and each account's, as they were,
// fallen back or not. Only the provider's and a fallen-back account's
// were kept, and an account after the first, which a quiet row tells no
// list of its own, offered every model of the provider until it was asked
// again.
func keepQuiet(p, l Provider) Provider {
	p.Models, p.FellBack, p.ListError = l.Models, l.FellBack, l.ListError
	for j, a := range p.Accounts {
		for _, b := range l.Accounts {
			if b.Key == a.Key {
				p.Accounts[j].Models, p.Accounts[j].FellBack, p.Accounts[j].ListError = b.Models, b.FellBack, b.ListError
			}
		}
	}
	return p
}

// keepUnloaded is ps with the providers last known of an installed
// plugin that told none this time: one that failed to load (a broken
// update, its files gone, Bun refusing it) keeps its providers, their
// accounts and what moved onto them in sight, its requests failing with
// why, rather than going as if it were removed.
func keepUnloaded(ps, last []Provider) []Provider {
	if last == nil {
		if b, err := steady.ReadFile(providersPath()); err == nil {
			_ = json.Unmarshal(b, &last)
		}
	}
	told, ids := map[string]bool{}, map[string]bool{}
	for _, p := range ps {
		told[p.Spec], ids[p.ID] = true, true
	}
	installed := map[string]bool{}
	for _, e := range list().Plugins {
		installed[e.Spec] = true
	}
	for _, p := range last {
		// a provider another plugin serves now (two plugins sign in to
		// it, and the other was installed or picked for it) isn't kept as
		// this one's too: it would be listed twice under one id
		if installed[p.Spec] && !told[p.Spec] && !ids[p.ID] {
			ps = append(ps, p)
		}
	}
	return ps
}

// keepListedMeanwhile is what checkList keeps for Cached while the host,
// started again with the plugins as they are now, lists them: the list
// kept here, with what another magpie listed since it (listedElsewhere)
// over it. checkList forgot the list kept here and left Cached the file
// alone, so whenever the file was missing, unreadable or older than the
// list (a write Windows refused), a plugin's models left /v1/models, the
// agents' lists and the pickers until the listing was in, though a
// request to one was still answered (#7863: two of a plugin's models
// gone for minutes on Windows as plugins updated in the background). A
// plugin removed or switched off leaves at once all the same: Cached
// gives nothing of a plugin plugins.json doesn't have on, and the next
// listing keeps nothing of one not installed (keepUnloaded).
func keepListedMeanwhile() {
	// no listing is kept meanwhile, as it would be lost under this one
	provWriteMu.Lock()
	defer provWriteMu.Unlock()
	provMu.Lock()
	last, at := provCache, provKeptAt
	provMu.Unlock()
	if last == nil {
		return // nothing kept here: Cached reads the file
	}
	saved, mod, ok := listedElsewhere(at)
	if !ok {
		return
	}
	// a list the other magpie's plugin fell back to is the one told
	// here, and a plugin it had none of keeps what it listed here
	ps := keepUnloaded(keepListed(saved, last), last)
	provMu.Lock()
	provCache, provKeptAt = ps, mod
	provMu.Unlock()
}

// listedElsewhere is plugin-providers.json, and when it was written, when
// another magpie wrote it after at: false when it was written before (this
// magpie's own list, or an older one its write didn't replace), is missing
// or can't be read. What it gives is its own to change.
func listedElsewhere(at time.Time) ([]Provider, time.Time, bool) {
	st, err := os.Stat(providersPath())
	if err != nil || !st.ModTime().After(at) {
		return nil, time.Time{}, false
	}
	b, err := steady.ReadFile(providersPath())
	var ps []Provider
	if err != nil || json.Unmarshal(b, &ps) != nil || ps == nil {
		return nil, time.Time{}, false
	}
	return ps, st.ModTime(), true
}

// UseCached is for tests: Cached answers with ps, as though the plugins
// had just been asked, without Bun; nil forgets them.
func UseCached(ps []Provider) {
	provMu.Lock()
	provCache, provGood, provTried = ps, ps != nil, ps != nil
	provKeptAt = time.Now()
	// a refresh in flight began under what this replaces: what it read
	// must not go over it
	provEpoch++
	if provCancel != nil {
		provCancel()
	}
	provMu.Unlock()
	// as asked with the plugins as they are now
	seeList(ps != nil)
}

// Listed is every provider the plugins last listed, an off plugin's among
// them, as Cached keeps them, with no sign-in read: false when no listing
// is known (none kept, plugin-providers.json missing or unreadable), which
// is never "no providers".
func Listed() ([]Provider, bool) {
	provMu.Lock()
	ps := provCache
	provMu.Unlock()
	if ps != nil {
		return slices.Clone(ps), true
	}
	b, err := steady.ReadFile(providersPath())
	if err != nil || json.Unmarshal(b, &ps) != nil {
		return nil, false
	}
	return ps, true
}

// refreshing is Cached's refreshes in the background.
var refreshing sync.WaitGroup

// ListInBackground sets whether Cached, finding the plugins not asked
// since this magpie started or since they changed, asks them in the
// background: true until it is set. The app, serve, web, tray and the TUI
// do; a command that does its work and ends (magpie version, magpie group
// <id>) reads what was listed last and asks nothing. Its ask started a
// second plugin host beside the running gateway's, which the command left
// running as it exited, its call to a browser-backed plugin's models still
// pending: that orphan opened the same Chrome profiles as the gateway's
// host, and Chrome refused them (#7146). It gives what was set before.
func ListInBackground(on bool) (was bool) { return !noBackgroundList.Swap(!on) }

var noBackgroundList atomic.Bool

// Refreshed waits for Cached's refreshes in the background to end, the
// host left running: for tests that watch the providers' list on disk.
func Refreshed() { refreshing.Wait() }

// Told waits for the hooks told of a change or a sign-in (OnChange,
// OnSignIn) to end: for tests, so that a change one test made is not told
// in the next, nor written into its folder as it goes.
func Told() {
	telling.Lock()
	for telling.n > 0 {
		telling.Wait()
	}
	telling.Unlock()
}

// Answered is whether what Cached gives now is the plugins' own answer,
// rather than what was kept from before they were last asked. A page that
// would otherwise read "signs in to nothing" out of an empty list can say
// so only when this holds: an empty list before the answer arrives means
// "not asked yet", not "none" (#1112).
func Answered() bool {
	provMu.Lock()
	defer provMu.Unlock()
	return provGood
}

var (
	onSettleMu sync.Mutex
	onSettle   []func()
)

// OnSettle registers f for Settle to wait for before it stops anything: the
// work a package above this one leaves running behind an answer, which asks
// the plugins and writes in the test's folder. The last registered runs
// first, as a package's init runs after those of the packages it imports,
// and its work is what may begin theirs.
func OnSettle(f func()) {
	onSettleMu.Lock()
	onSettle = append(onSettle, f)
	onSettleMu.Unlock()
}

// Settle waits for the work left running over the plugins (OnSettle) and
// Cached's refreshes to end, stops the host, waits for the hooks told of a
// change (Told) and forgets the plugins (UseCached nil): for tests, whose
// folders the host runs in go when they end, so
// the next test starts with nothing of this one's running or seen. Each
// ask is bounded and the retries are few, so this waits a bounded time
// even for a host that never answers.
//
// No refresh starts meanwhile: one a hook started after the last wait
// went on once Settle had returned, and its host started in the test's
// folder as it went, or in the next test's, while that one signed in
// (#2449).
func Settle() {
	onSettleMu.Lock()
	fs := slices.Clone(onSettle)
	onSettleMu.Unlock()
	for _, f := range slices.Backward(fs) {
		f()
	}
	// no change to the plugins waits to start a host (staleLater), and
	// the next test's path plugins are looked at whole until loaded
	staleStop()
	forgetFiles()
	provMu.Lock()
	provSettling = true
	// a listing waiting its turn (relistWait) is not waited for
	if provWaiting && provCancel != nil {
		provCancel()
	}
	provMu.Unlock()
	defer func() {
		provMu.Lock()
		provSettling = false
		provEnd, provStreak, provOwn = time.Time{}, 0, false
		provMu.Unlock()
	}()
	refreshing.Wait()
	Restart()
	// what the host said of a sign-in is written before the folder goes
	// (#1935); a hook that read the providers to know the account's
	// started a host again, which goes too
	Told()
	refreshing.Wait()
	Restart()
	// and no host goes on finishing its calls in a folder going away
	hostMu.Lock()
	hs := make([]*host, 0, len(retiring))
	for h := range retiring {
		hs = append(hs, h)
	}
	hostMu.Unlock()
	for _, h := range hs {
		h.stop()
	}
	// nor a sync the library started when a host noted its tools, which
	// writes agents' settings in the folder (#7611)
	toolsNoting.Wait()
	// nor is the restart, or a sign-in a host saved, told in the next test
	Told()
	// and the plugins go with the folder: the next test's, in a folder of
	// its own, are not taken for the plugins changed (checkList), nor
	// answered with these
	UseCached(nil)
	cancelCatalogSyncs()
	// nor a Bun download, which writes in the test's folder
	endBunFetches()
	SetEfficiencyMode(false)
}

// CachedBySpec returns the last known providers for every plugin in
// plugins.json, including plugins currently switched off, with sign-ins
// refreshed from plugin-auth.json and without starting the host.
func CachedBySpec() map[string][]Provider {
	checkList()
	l := list()
	if len(l.Plugins) == 0 {
		return nil
	}
	provMu.Lock()
	ps := provCache
	provMu.Unlock()
	if ps == nil {
		ps = savedProviders()
	}
	have := map[string]bool{}
	for _, e := range l.Plugins {
		have[e.Spec] = true
	}
	auth := readAuth()
	out := map[string][]Provider{}
	for _, p := range ps {
		if !have[p.Spec] {
			continue
		}
		p.Accounts = accountsOf(auth, p.ID)
		p.SignedIn = len(p.Accounts) > 0
		p.AuthType = ""
		if p.SignedIn {
			p.AuthType = p.Accounts[0].Type
			p.AccountID = p.Accounts[0].AccountID
		}
		out[p.Spec] = append(out[p.Spec], p)
	}
	return out
}

// Cached is the plugins' providers as last asked, without starting the
// host: what is known of them when magpie has only just started. A
// provider's sign-in is read afresh from plugin-auth.json.
func Cached() []Provider {
	checkList()
	l := list() // one read of plugins.json for the whole call
	provMu.Lock()
	ps := provCache
	good := provGood
	provMu.Unlock()
	if ps == nil {
		ps = savedProviders()
	}
	if len(l.Plugins) == 0 {
		return nil
	}
	auth := readAuth()
	out := make([]Provider, 0, len(ps))
	on := map[string]bool{}
	for _, e := range l.Plugins {
		if !e.Off {
			on[e.Spec] = true
		}
	}
	for _, p := range ps {
		if !on[p.Spec] {
			continue
		}
		was := p.Accounts
		p.Accounts = accountsOf(auth, p.ID)
		for i, a := range p.Accounts {
			for _, w := range was {
				if w.Key == a.Key {
					p.Accounts[i].Models, p.Accounts[i].FellBack, p.Accounts[i].ListError = w.Models, w.FellBack, w.ListError
				}
			}
		}
		p.SignedIn = len(p.Accounts) > 0
		p.AuthType = ""
		if p.SignedIn {
			p.AuthType = p.Accounts[0].Type
			p.AccountID = p.Accounts[0].AccountID
		}
		out = append(out, p)
	}
	if !good && len(l.Plugins) > 0 {
		// refreshed in the background: a sign-in or the plugins changed.
		// Whether one is already in flight is read and set under one lock,
		// so two callers asking at once start one refresh, not two.
		provMu.Lock()
		start := !provBusy && !provGood && !provTried && !provSettling && !noBackgroundList.Load()
		var ctx context.Context
		if start {
			ctx, provCancel = context.WithCancel(context.Background())
			provBusy, provTried = true, true
			provDone = make(chan struct{})
			refreshing.Add(1)
		}
		epoch := provEpoch
		provMu.Unlock()
		if start {
			go refreshProvidersInBackground(ctx, epoch)
		}
	}
	return out
}

// savedProviders is plugin-providers.json, what the plugins last listed,
// parsed once for each version of the file: while the host hasn't
// listed them (just started, or it can't start, offline or a plugin that
// fails), every Cached read and decoded the whole file again, a few
// hundred KB for each look at a model of a plugin. What it gives is
// shared: the caller must not change it.
func savedProviders() []Provider {
	ps, _ := filememo.Read("plugin-providers", providersPath(), func(b []byte) ([]Provider, error) {
		var ps []Provider
		_ = json.Unmarshal(b, &ps) // what decodes is kept, as it always was
		return ps, nil
	})
	return ps
}

type storedAuth struct {
	Type string `json:"type"`
	// Expires is when an OAuth sign-in's token ends, in epoch
	// milliseconds, as the host reads it (a number, or a string of one)
	Expires   json.RawMessage `json:"expires"`
	AccountID string          `json:"accountId"`
	Email     string          `json:"email"`
	Plan      string          `json:"plan"`
	Key       string          `json:"key"`
	Metadata  struct {
		Email string `json:"email"`
		Plan  string `json:"plan"`
	} `json:"metadata"`
}

// RenewAt is when the sign-in kept under key, an account of p, comes due
// to be renewed in the background, as host.js's renewAt reckons it: an
// OAuth sign-in's expires less p.RenewLead. False when it never does: p
// doesn't renew in the background, the sign-in isn't OAuth, has no
// expiry or isn't kept.
func RenewAt(p Provider, key string) (time.Time, bool) {
	if !p.Renews {
		return time.Time{}, false
	}
	a, ok := readAuth()[key]
	if !ok || a.Type != "oauth" {
		return time.Time{}, false
	}
	exp, ok := expiresOf(a.Expires)
	if !ok {
		return time.Time{}, false
	}
	return time.UnixMilli(max(1, exp-p.RenewLead)), true
}

// expiresOf is a sign-in's expires as JavaScript's Number reads it, when
// it is a time after the epoch.
func expiresOf(raw json.RawMessage) (int64, bool) {
	v := strings.TrimSpace(string(raw))
	if s, err := strconv.Unquote(v); err == nil {
		v = strings.TrimSpace(s)
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 || f > math.MaxInt64/2 {
		return 0, false
	}
	return int64(f), true
}

// KeptSignedIn is what came of KeepSignedIn: Due false, the sign-in
// wasn't due (renewed meanwhile); Renewed, it is a new one; else Err is
// why it couldn't be, Gone whether the vendor turned it away for good
// (the host marks the account, as OnSignIn tells), and Waiting that a
// renewal failed lately and isn't tried again yet.
type KeptSignedIn struct {
	Due     bool   `json:"due"`
	Renewed bool   `json:"renewed"`
	Waiting bool   `json:"waiting"`
	Gone    bool   `json:"gone"`
	Err     string `json:"error"`
}

// KeepSignedIn renews account's sign-in of provider if it is due, as a
// request on it would, under the same once-at-a-time renewal and lock,
// and waits for it.
func KeepSignedIn(ctx context.Context, provider, account string) (KeptSignedIn, error) {
	var k KeptSignedIn
	err := Call(ctx, "keepSignedIn", map[string]any{"provider": provider, "account": account, "proxy": proxyOf(ctx)}, &k)
	return k, err
}

// ProviderOf is the provider an account key is one of.
func ProviderOf(key string) string {
	id, _, _ := strings.Cut(key, "#")
	return id
}

// accountsOf are provider's accounts in auth, as the host lists them.
func accountsOf(auth map[string]storedAuth, provider string) []Account {
	var out []Account
	for k, a := range auth {
		if ProviderOf(k) != provider {
			continue
		}
		who := firstNonEmpty(a.AccountID, a.Metadata.Email, a.Email)
		plan := strings.TrimSpace(firstNonEmpty(a.Metadata.Plan, a.Plan))
		acct := Account{Key: k, Type: a.Type, AccountID: who, Plan: plan}
		if a.Type == "api" && len(a.Key) >= 12 {
			acct.Hint = a.Key[len(a.Key)-4:]
		}
		out = append(out, acct)
	}
	slices.SortFunc(out, func(a, b Account) int {
		switch {
		case a.Key == provider:
			return -1
		case b.Key == provider:
			return 1
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// readAuth is plugin-auth.json's sign-ins as storedAuth, by key. What it
// returns is shared: the caller must not change it.
func readAuth() map[string]storedAuth {
	m, _ := filememo.Read("plugin-auth:stored", AuthPath(), func(b []byte) (map[string]storedAuth, error) {
		raw, err := parseAuth(b)
		out := make(map[string]storedAuth, len(raw))
		for k, v := range raw {
			var a storedAuth
			_ = json.Unmarshal(v, &a)
			out[k] = a
		}
		return out, err
	})
	return m
}

// authRaw is plugin-auth.json's sign-ins by key, each as it is written.
// What it returns is shared: the caller must not change it.
func authRaw() map[string]json.RawMessage {
	m, _ := filememo.Read("plugin-auth", AuthPath(), parseAuth)
	return m
}

// authParses counts plugin-auth.json's parses, for tests.
var authParses atomic.Int64

// parseAuth is plugin-auth.json's contents b, or its last good generation
// when b doesn't read (#1505). It is parsed once for each version of the
// file (filememo): the providers' every build read it whole, and parsed
// it twice over, for each plugin signed in to, on every request the
// gateway served (#2502).
func parseAuth(b []byte) (map[string]json.RawMessage, error) {
	authParses.Add(1)
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		bak, err := lastgood.Fallback(AuthPath(), b, validAuth)
		if err != nil {
			return nil, err
		}
		m = nil
		_ = json.Unmarshal(bak, &m)
	}
	return m, nil
}

// validAuth is plugin-auth.json's contents: one object of sign-ins.
func validAuth(b []byte) bool {
	var m map[string]json.RawMessage
	return json.Unmarshal(b, &m) == nil
}

// readAuthFile is plugin-auth.json, or its last good generation when a
// crash left it all zero (#1505): sign-ins that don't read are unknown,
// never none.
func readAuthFile() ([]byte, error) { return lastgood.Read(AuthPath(), validAuth) }

// SignedIn is whether a plugin sign-in is kept for provider.
func SignedIn(provider string) bool {
	return len(accountsOf(readAuth(), provider)) > 0
}

// Prompt is a question a sign-in method asks before it starts.
type Prompt struct {
	Type    string `json:"type"` // text, select, password (text typed unseen, #1982)
	Key     string `json:"key"`
	Message string `json:"message"`
	// Messages, an option's Labels and Hints are those words by the
	// window's language, as Method.Labels
	Messages    map[string]string `json:"messages,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Options     []struct {
		Label  string            `json:"label"`
		Value  string            `json:"value"`
		Hint   string            `json:"hint,omitempty"`
		Labels map[string]string `json:"labels,omitempty"`
		Hints  map[string]string `json:"hints,omitempty"`
	} `json:"options,omitempty"`
}

// NextPrompt is the method's next question given the answers so far; nil
// when it has asked them all.
func NextPrompt(ctx context.Context, provider string, method int, inputs map[string]string) (*Prompt, error) {
	var r struct {
		Prompt *Prompt `json:"prompt"`
	}
	err := Call(ctx, "prompt", map[string]any{"provider": provider, "method": method, "inputs": inputs}, &r)
	return r.Prompt, err
}

// Validate is what the method says is wrong with value as the answer to
// key, "" when nothing is.
func Validate(ctx context.Context, provider string, method int, key, value string) (string, error) {
	var r struct {
		Error *string `json:"error"`
	}
	if err := Call(ctx, "validate", map[string]any{"provider": provider, "method": method, "key": key, "value": value}, &r); err != nil {
		return "", err
	}
	if r.Error == nil {
		return "", nil
	}
	return *r.Error, nil
}

// Authorization is an OAuth sign-in begun: the page to open, and whether
// the plugin waits for it itself ("auto") or needs the code the page
// shows pasted back ("code").
type Authorization struct {
	Session      string `json:"session"`
	URL          string `json:"url"`
	Instructions string `json:"instructions"`
	Method       string `json:"method"`
	// Opened is a page the plugin (its vendor's CLI) opened already, not
	// to be opened again
	Opened bool `json:"opened"`
	// Parallel is a code method that keeps each authorization independent.
	Parallel bool `json:"parallel"`
}

// NewAccount is the account a sign-in goes to when it is a new one: the
// provider's own id while nothing is kept there. A sign-in to an account
// already signed in replaces that one's instead.
const NewAccount = "new"

// Authorize begins an OAuth sign-in to account (a key, or NewAccount),
// through the proxy ctx names (netproxy.With): the plugin's requests for
// it, there and in Finish, go through that one (#1663).
// A plugin that can't start one says why ({ type: "failed", error }), and
// that is the error (plugins#658).
func Authorize(ctx context.Context, provider string, method int, inputs map[string]string, account string) (Authorization, error) {
	return authorize(ctx, provider, method, inputs, account, "")
}

// AuthorizeAgain is Authorize for a new account, started for the account
// again (its key) from that account's row: the sign-in is kept there when
// it is that account (the same name, or what the plugin's auth.same says),
// and goes beside it, or to the account it is, when it isn't. A WorkBuddy
// account its vendor now named another way was added again under the new
// name, its own row still saying to sign in again (Yanzhongixuy on X).
func AuthorizeAgain(ctx context.Context, provider string, method int, inputs map[string]string, again string) (Authorization, error) {
	return authorize(ctx, provider, method, inputs, NewAccount, again)
}

func authorize(ctx context.Context, provider string, method int, inputs map[string]string, account, again string) (Authorization, error) {
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Authorization
	}
	args := map[string]any{"provider": provider, "method": method, "inputs": inputs, "account": account, "proxy": proxyOf(ctx)}
	if again != "" {
		args["again"] = again
	}
	if err := Call(ctx, "authorize", args, &r); err != nil {
		return Authorization{}, err
	}
	if !r.OK {
		return Authorization{}, failure(r.Error)
	}
	return r.Authorization, nil
}

// CancelAuthorization releases a code the user never submitted. A stopped
// host took all its sessions with it; don't start one for cleanup.
func CancelAuthorization(session string) {
	hostMu.Lock()
	h := current
	hostMu.Unlock()
	if h != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.call(ctx, "cancelAuthorization", map[string]string{"session": session}, nil)
	}
}

// Saved is where a sign-in was kept: the provider (a plugin may sign in
// to another than asked) and the account's key.
type Saved struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
}

// ErrFailed is a sign-in the plugin says failed.
var ErrFailed = errors.New("the sign-in failed")

// failure is ErrFailed with why, where the plugin told it.
func failure(why string) error {
	if why == "" {
		return ErrFailed
	}
	return fmt.Errorf("%w: %s", ErrFailed, why)
}

// Finish waits for an OAuth sign-in to finish: an "auto" one on its own,
// a "code" one with the code pasted back, through the proxy Authorize was
// given. It gives where the sign-in was saved.
func Finish(ctx context.Context, session, code string) (Saved, error) {
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Saved
	}
	if err := Call(ctx, "callback", map[string]any{"session": session, "code": code}, &r); err != nil {
		return Saved{}, err
	}
	if !r.OK {
		return Saved{}, signInFailure(ctx, r.Error)
	}
	return r.Saved, nil
}

// APIKey signs in to account (a key, or NewAccount) with a key, as an
// "api" method does, through the proxy ctx names.
func APIKey(ctx context.Context, provider string, method int, inputs map[string]string, key, account string) (Saved, error) {
	return apiKey(ctx, provider, method, inputs, key, account, "")
}

// APIKeyAgain is APIKey for a new account, started for the account again
// (its key), as AuthorizeAgain.
func APIKeyAgain(ctx context.Context, provider string, method int, inputs map[string]string, key, again string) (Saved, error) {
	return apiKey(ctx, provider, method, inputs, key, NewAccount, again)
}

func apiKey(ctx context.Context, provider string, method int, inputs map[string]string, key, account, again string) (Saved, error) {
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Saved
	}
	args := map[string]any{"provider": provider, "method": method, "inputs": inputs, "key": key, "account": account, "proxy": proxyOf(ctx)}
	if again != "" {
		args["again"] = again
	}
	if err := Call(ctx, "apiKey", args, &r); err != nil {
		return Saved{}, err
	}
	if !r.OK {
		return Saved{}, signInFailure(ctx, r.Error)
	}
	return r.Saved, nil
}

// signInFailure is why a sign-in kept nothing: that ctx ended, when it did,
// else the plugin's reason.
func signInFailure(ctx context.Context, why string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return failure(why)
}

// Imported is one account a plugin's import from a file gave: Status
// "added", "updated" (the account was signed in already) or "failed",
// with why; Provider and Account are where it is kept.
type Imported struct {
	Status   string `json:"status"`
	User     string `json:"user"`
	Error    string `json:"error"`
	Provider string `json:"provider"`
	Account  string `json:"account"`
}

// ImportFiles hands the texts of the files the user picked to provider's
// import hook (auth.import) and keeps each account it took, through the
// proxy ctx carries.
func ImportFiles(ctx context.Context, provider string, texts []string) ([]Imported, error) {
	var r struct {
		Results []Imported `json:"results"`
	}
	if err := Call(ctx, "importFiles", map[string]any{"provider": provider, "texts": texts, "proxy": proxyOf(ctx)}, &r); err != nil {
		return nil, err
	}
	return r.Results, nil
}

// CLI is a vendor CLI a plugin can install: its name, and how a person
// installs it, told when the plugin's install fails ("" for none said).
type CLI struct {
	Name   string `json:"name"`
	Manual string `json:"manual,omitempty"`
}

// CLIInstalled asks the plugin whether the CLI its Provider.CLI names is
// on this machine.
func CLIInstalled(ctx context.Context, provider string) (bool, error) {
	var r struct {
		Installed bool `json:"installed"`
	}
	if err := Call(ctx, "cliInstalled", map[string]any{"provider": provider}, &r); err != nil {
		return false, err
	}
	return r.Installed, nil
}

// InstallCLI has the plugin install the CLI its Provider.CLI names,
// through the proxy ctx carries; it returns once the plugin says it is
// there, or why not.
func InstallCLI(ctx context.Context, provider string) error {
	return InstallCLIProgress(ctx, provider, nil)
}

// InstallCLIProgress is InstallCLI, telling progress how much the plugin
// has downloaded of how much (total 0 when it can't say) while it installs,
// so a sign-in shows more than a spinner through OpenCode's 113 MB
// (tmr11235 on X). progress is called on the host's reader: it only notes
// the numbers.
func InstallCLIProgress(ctx context.Context, provider string, progress func(done, total int64)) error {
	if progress != nil {
		stop := listenCLIProgress(provider, progress)
		defer stop()
	}
	return Call(ctx, "installCli", map[string]any{"provider": provider, "proxy": proxyOf(ctx)}, nil)
}

// cliProgress are the installs under way that want the host's
// "cliProgress" events, by provider: two sign-ins to one subscription may
// wait on one install.
var cliProgress struct {
	sync.Mutex
	next int
	m    map[string]map[int]func(done, total int64)
}

func listenCLIProgress(provider string, f func(done, total int64)) (stop func()) {
	cliProgress.Lock()
	defer cliProgress.Unlock()
	if cliProgress.m == nil {
		cliProgress.m = map[string]map[int]func(done, total int64){}
	}
	if cliProgress.m[provider] == nil {
		cliProgress.m[provider] = map[int]func(done, total int64){}
	}
	cliProgress.next++
	n := cliProgress.next
	cliProgress.m[provider][n] = f
	return func() {
		cliProgress.Lock()
		defer cliProgress.Unlock()
		delete(cliProgress.m[provider], n)
		if len(cliProgress.m[provider]) == 0 {
			delete(cliProgress.m, provider)
		}
	}
}

// toldCLIProgress hands a "cliProgress" event to each install of
// provider's that waits on it.
func toldCLIProgress(provider string, done, total int64) {
	if done < 0 || total < 0 {
		return
	}
	cliProgress.Lock()
	fs := make([]func(done, total int64), 0, len(cliProgress.m[provider]))
	for _, f := range cliProgress.m[provider] {
		fs = append(fs, f)
	}
	cliProgress.Unlock()
	for _, f := range fs {
		f(done, total)
	}
}

// SignOut forgets one account of the provider's, every one when account
// is "".
func SignOut(ctx context.Context, provider, account string) error {
	if Running() {
		return Call(ctx, "signOut", map[string]any{"provider": provider, "account": account}, nil)
	}
	unlock := lockAuth()
	defer unlock()
	var m map[string]json.RawMessage
	b, err := readAuthFile()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err // sign-ins that don't read are not written over
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	for k := range m {
		if k == account || account == "" && ProviderOf(k) == provider {
			delete(m, k)
		}
	}
	b, _ = json.MarshalIndent(m, "", "  ")
	if err := lastgood.Keep(AuthPath(), validAuth, 0o600); err != nil {
		return err
	}
	if err := writeWhole(AuthPath(), append(b, '\n')); err != nil {
		return err
	}
	changed()
	return nil
}

// Options is what the provider's auth loader gave: where its requests
// go, the key the AI SDK would send, and whether it carries them itself.
type Options struct {
	BaseURL string            `json:"baseURL"`
	APIKey  string            `json:"apiKey"`
	Headers map[string]string `json:"headers"`
	Fetch   bool              `json:"fetch"`
}

var (
	optMu    sync.Mutex
	optCache = map[string]optEntry{}
	optGen   int64
)

// optEntry is a loader's options, with the sign-in they were made from
// (signInOf). Another magpie may save the account again (the window while
// the gateway runs as a service): its host's "auth" event reaches only
// its own magpie, so what was made from the old sign-in is made again
// when the sign-in on disk reads otherwise (mayne_wong on X).
type optEntry struct {
	o    Options
	from string
}

// signInOf is account's sign-in as plugin-auth.json has it, every one of
// the provider's for account "" (its first, which may change).
func signInOf(provider, account string) string {
	raw := authRaw()
	if account != "" {
		return string(raw[account])
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		if ProviderOf(k) == provider {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte(0)
		b.Write(raw[k])
		b.WriteByte(0)
	}
	return b.String()
}

// LoaderOptions runs the provider's auth loader for account (once per
// sign-in and host) and gives what it returned; account "" is the
// provider's first.
func LoaderOptions(ctx context.Context, provider, account string) (Options, error) {
	ck := provider + "\x00" + account
	from := signInOf(provider, account)
	optMu.Lock()
	if optGen != generation.Load() {
		optCache, optGen = map[string]optEntry{}, generation.Load()
	}
	e, ok := optCache[ck]
	optMu.Unlock()
	if ok && e.from == from {
		return e.o, nil
	}
	var o Options
	if err := Call(ctx, "load", map[string]any{"provider": provider, "account": account, "proxy": proxyOf(ctx)}, &o); err != nil {
		return Options{}, notLoaded(ctx, provider, err)
	}
	optMu.Lock()
	if optGen == generation.Load() {
		optCache[ck] = optEntry{o, from}
	}
	optMu.Unlock()
	return o, nil
}

func init() {
	OnChange(func() {
		optMu.Lock()
		optCache = map[string]optEntry{}
		optMu.Unlock()
	})
}

// Import keeps auth (a plugin-auth.json entry) as one more of provider's
// accounts — or, the same account as one kept already, in its place — and
// gives the account's key. The plugin's host is started for it: it alone
// writes the file while it runs.
func Import(ctx context.Context, provider string, auth map[string]any) (string, error) {
	var r struct {
		Account string `json:"account"`
	}
	if err := Call(ctx, "import", map[string]any{"provider": provider, "auth": auth}, &r); err != nil {
		return "", err
	}
	return r.Account, nil
}

// Checked is what trying an account gave: the model ids the plugin lists
// for it, its usage read (nil when the plugin tells none), and why its
// models hook said the vendor refused the sign-in, if it did.
type Checked struct {
	Models  []string `json:"models"`
	Usage   *Usage   `json:"usage"`
	Refused string   `json:"refused"`
}

// Check tries one of provider's accounts as a request would — its auth
// loader, then its models as the plugin lists them for it — and reads its
// usage, which asks the vendor of the account itself. It fails when the
// plugin reached none of the places it asked (the vendor offline): a
// models hook falling back to a list it keeps proves nothing.
func Check(ctx context.Context, provider, account string) (Checked, error) {
	var r Checked
	if err := Call(ctx, "check", map[string]any{"provider": provider, "account": account, "proxy": proxyOf(ctx)}, &r); err != nil {
		return Checked{}, err
	}
	return r, nil
}

// Auths are provider's sign-ins as plugin-auth.json keeps them, by key.
func Auths(provider string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for k, v := range authRaw() {
		if ProviderOf(k) != provider {
			continue
		}
		// the caller's own: decoded afresh from what is shared
		var a map[string]any
		_ = json.Unmarshal(v, &a)
		out[k] = a
	}
	return out
}

// Take gives provider's accounts named by keys (every one when there are
// none) and signs them out in one step, so the plugin renews none of their
// tokens after it gave them.
func Take(ctx context.Context, provider string, keys []string) (map[string]map[string]any, error) {
	var r struct {
		Auths map[string]map[string]any `json:"auths"`
	}
	if err := Call(ctx, "take", map[string]any{"provider": provider, "accounts": keys}, &r); err != nil {
		return nil, err
	}
	return r.Auths, nil
}

// Restore puts auth back as provider's account key.
func Restore(ctx context.Context, provider, key string, auth map[string]any) error {
	return Call(ctx, "import", map[string]any{"provider": provider, "key": key, "auth": auth}, nil)
}

// Usage is how much of its allowance one account has used, as the
// plugin's auth.usage tells it (host.js has the shape).
type Usage struct {
	// Kind is how quota outputs report this account: "subscription",
	// "plan" or "balance"; "" defaults to "subscription" (#10794).
	Kind    string        `json:"kind,omitempty"`
	Plan    string        `json:"plan"`
	Until   string        `json:"until"` // RFC 3339, "" when not told
	Renew   string        `json:"renew"`
	Balance string        `json:"balance"`
	Error   string        `json:"error"`
	User    string        `json:"user"`
	SignIn  string        `json:"signIn"` // "expired", "kept", "renewed" or ""
	Windows []UsageWindow `json:"windows"`
	Resets  *UsageResets  `json:"resets"`
	// Actions are the buttons the account's card shows, which the plugin
	// runs on the user's click (AccountAction); none when it has no
	// auth.action
	Actions []UsageAction `json:"actions,omitempty"`
	// NotRead says the plugin made no usage request (agy-cli's usageCmdOnly
	// when the agy it runs has no `agy usage`, or the app's gateway is on),
	// rather than a read that failed or an empty quota.
	NotRead bool `json:"notRead,omitempty"`
}

// UsageAction is a button a plugin's usage card shows: ID is what the
// plugin is asked to run, Label what the button says, and Confirm, when
// set, the question the user answers before it runs. Labels and Confirms
// are the same words in the window's other languages, by language code.
type UsageAction struct {
	ID       string            `json:"id"`
	Label    string            `json:"label"`
	Confirm  string            `json:"confirm,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
	Confirms map[string]string `json:"confirms,omitempty"`
}

// ActionResult is what came of a card action: Message is the plugin's
// word on it (Messages the same in other languages), URL an https page
// to open in the browser after the click (the vendor's own, for what
// magpie doesn't do).
type ActionResult struct {
	Message  string            `json:"message"`
	Messages map[string]string `json:"messages,omitempty"`
	URL      string            `json:"url"`
}

// AccountAction runs the card action id for provider's account, as the
// plugin's auth.action does it. Only an id the account's last usage
// reading named runs; it is the user's click, never magpie's own.
func AccountAction(ctx context.Context, provider, account, id string) (ActionResult, error) {
	var r ActionResult
	err := Call(ctx, "action", map[string]any{"provider": provider, "account": account, "id": id, "proxy": proxyOf(ctx)}, &r)
	return r, err
}

// UsageResets are the rate-limit resets an account may spend.
type UsageResets struct {
	Count    int    `json:"count"`
	Until    string `json:"until"`
	ByWindow bool   `json:"byWindow"`
	FiveHour int    `json:"fiveHour"`
	Weekly   int    `json:"weekly"`
	Team     bool   `json:"team"` // a team plan's, not the person's own
	Each     []struct {
		// ID is the vendor's own id of that card, which a use by hand
		// names; "": the plugin did not say.
		ID     string `json:"id"`
		Until  string `json:"until"` // RFC 3339, "": it never runs out
		Window string `json:"window"`
	} `json:"each"`
}

type UsageWindow struct {
	Name      string   `json:"name"`
	Used      *float64 `json:"used"`     // percent; nil when the plugin didn't say
	ResetsAt  string   `json:"resetsAt"` // RFC 3339
	StartsAt  string   `json:"startsAt"` // RFC 3339, "": the plugin didn't say
	ResetSecs int64    `json:"resetSecs"`
	Display   string   `json:"display"`
	Amount    float64  `json:"amount"` // of Limit, in Unit: the window's own count, used
	Limit     float64  `json:"limit"`
	Unit      string   `json:"unit"`
	Span      float64  `json:"span"` // seconds
	Model     string   `json:"model"`
	Models    []string `json:"models"`
	NotModels []string `json:"notModels"`
	Aside     bool     `json:"aside"`
	// Pool is the group of models that share one allowance, and Family the
	// model family a per-model window belongs to, as Antigravity's quota
	// says them (QuotaWindow.Pool, QuotaWindow.Family)
	Pool   string `json:"pool"`
	Family string `json:"family"`
	// RunsOutAt (RFC 3339) is when the soonest credits left in the window
	// are lost, and RunsOut how many, when the vendor's credits expire
	// apart from the window's reset (WorkBuddy's packages)
	RunsOutAt string  `json:"runsOutAt"`
	RunsOut   float64 `json:"runsOut"`
	// Outlasts is how much of what is left, in Unit, outlasts the
	// window's reset (provider.QuotaWindow.Outlasts)
	Outlasts float64 `json:"outlasts"`
	// Credits: used up, the window doesn't stop the account, which goes on
	// past it on credits it holds and its vendor spends after the
	// window's (a Kiro trial's). Sent with Aside, which a magpie that
	// doesn't know it goes by (provider.QuotaWindow.Credits).
	Credits bool `json:"credits"`
	// Free: what is left in the window was given for nothing (a daily
	// check-in's credits, a monthly free grant), whatever the account's
	// plan. A group that spends free quota first counts an account with
	// any of it left as free (provider.QuotaWindow.Free).
	Free bool `json:"free"`
	// Balance is how much is left in Unit, a prepaid wallet's reading,
	// with no share to tell (#3950); nil when the plugin didn't say.
	Balance *float64 `json:"balance"`
	// BalanceText is what a window with a Balance says in place of
	// magpie's "6,291 积分 left": the plugin's own words for the figure,
	// which still goes for routing (#9532). Ignored with no Balance.
	BalanceText string `json:"balanceText"`
	// Marker is a share used, 0 to 100, the meter draws a line at: a
	// position the vendor names on the window's allowance (#9314). Nil
	// draws none.
	Marker *float64 `json:"marker"`
}

// Checkin is what came of an account's daily check-in, as the plugin's
// auth.checkin said: Outcome is one of claimed, done, ineligible,
// inactive, captcha, action_required and failed. Until (RFC 3339, "" when not told) is when
// the vendor's own day turns and the answer stops holding: Qoder's daily
// credits open at 10:00 UTC+8, not at Beijing midnight.
type Checkin struct {
	Outcome string  `json:"outcome"`
	Credit  float64 `json:"credit"`
	Streak  int     `json:"streak"`
	Message string  `json:"message"`
	Until   string  `json:"until"`
}

// AccountCheckin asks the plugin to check account of provider in for the
// day.
func AccountCheckin(ctx context.Context, provider, account string) (Checkin, error) {
	var c Checkin
	err := Call(ctx, "checkin", map[string]any{"provider": provider, "account": account, "proxy": proxyOf(ctx)}, &c)
	return c, err
}

// OutsideCall is one call an account made outside magpie, as the plugin's
// auth.calls said it: RID is the vendor's id of it, T its time (epoch ms),
// In the input tokens with the cache apart, Cost its USD price as the
// vendor gave it (nil when not said), Session the conversation it was in.
// Own is a call the plugin made for magpie's gateway, listed only so magpie
// knows the account's listing of it is counted here (plugins#1835).
type OutsideCall struct {
	RID        string   `json:"rid"`
	T          int64    `json:"t"`
	Model      string   `json:"model"`
	In         int64    `json:"in"`
	Out        int64    `json:"out"`
	CacheRead  int64    `json:"cache_read"`
	CacheWrite int64    `json:"cache_write"`
	Cost       *float64 `json:"cost"`
	Session    string   `json:"session"`
	Own        bool     `json:"own"`
}

// AccountCalls asks the plugin for account's calls of provider made
// outside magpie, from since on.
func AccountCalls(ctx context.Context, provider, account string, since time.Time) ([]OutsideCall, error) {
	var r struct {
		Calls []OutsideCall `json:"calls"`
	}
	err := Call(ctx, "calls", map[string]any{"provider": provider, "account": account, "proxy": proxyOf(ctx), "since": since.UnixMilli()}, &r)
	return r.Calls, err
}

// AccountUsage asks the plugin for account's usage of provider.
func AccountUsage(ctx context.Context, provider, account string) (Usage, error) {
	return accountUsage(ctx, provider, account, false, false, false, false)
}

// AccountUsagePrintOnly is AccountUsage with printOnly in the hook's
// options: agy-cli reads with `agy -p /usage` alone then, never agy acp
// or agy's TUI (plugins#1824). magpie asks so for the one reading of agy's
// usage the user asks for; a plugin that doesn't know it reads as usual.
func AccountUsagePrintOnly(ctx context.Context, provider, account string) (Usage, error) {
	return accountUsage(ctx, provider, account, true, false, false, false)
}

// AccountUsageCmdOnly is AccountUsagePrintOnly with usageCmdOnly in the
// hook's options too: magpie's own ten-minute auto-read of the account agy
// is on (agy_auto_read.go). agy-cli checks the agy it actually runs (its
// own copy in magpie-agy-cli included) and runs `agy usage` alone, or
// answers Usage{NotRead: true} with no command run whenever that agy lacks
// `agy usage`, is missing or of unknown version, or sits behind the
// Antigravity app's gateway.
func AccountUsageCmdOnly(ctx context.Context, provider, account string) (Usage, error) {
	return accountUsage(ctx, provider, account, true, false, true, false)
}

// AccountUsageAsked is AccountUsagePrintOnly with asked in the hook's
// options too: the user started this read (a refresh they pressed or
// ran), not magpie by itself. agy-cli lets agy renew an ended sign-in
// then, which can open Google's sign-in page, and never on a read magpie
// makes by itself (plugins#1923). A plugin that doesn't know it reads as
// usual.
func AccountUsageAsked(ctx context.Context, provider, account string) (Usage, error) {
	return accountUsage(ctx, provider, account, true, true, false, false)
}

// AccountUsageTimed is AccountUsage with timed in the hook's options:
// magpie makes this read by itself, not for the user. workbuddy asks for
// the credits alone then, while the lists behind them are recent (#2156).
// A plugin that doesn't know it reads as usual.
func AccountUsageTimed(ctx context.Context, provider, account string) (Usage, error) {
	return accountUsage(ctx, provider, account, false, false, false, true)
}

func accountUsage(ctx context.Context, provider, account string, printOnly, asked, usageCmdOnly, timed bool) (Usage, error) {
	var u Usage
	params := map[string]any{"provider": provider, "account": account, "proxy": proxyOf(ctx)}
	if printOnly {
		params["printOnly"] = true
	}
	if asked {
		params["asked"] = true
	}
	if usageCmdOnly {
		params["usageCmdOnly"] = true
	}
	if timed {
		params["timed"] = true
	}
	err := Call(ctx, "usage", params, &u)
	return u, err
}
