// Package agent describes every coding agent magpie can drive: where its config
// lives, which fields matter (model, effort, …) and which values to offer.
package agent

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	syncatomic "sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Option is one value the picker offers for a field.
type Option struct {
	Value string   `json:"value"`
	Label string   `json:"label,omitempty"` // display name, when the value is an id
	Note  string   `json:"note"`
	Icon  string   `json:"icon,omitempty"`  // bundled icon name
	Icons []string `json:"icons,omitempty"` // a routing group's providers' icons, stacked
	Group string   `json:"group,omitempty"` // section header in the picker
	// GroupIcon is the group's own logo in the picker's rail, when it is
	// not the first model's (a provider serving other vendors' models)
	GroupIcon string `json:"groupIcon,omitempty"`
	Ref       string `json:"ref,omitempty"`  // the catalog model, the same in every agent
	Free      bool   `json:"free,omitempty"` // costs its subscription nothing
	// Zero is a model its provider lists at $0 (provider.PricedFree), where
	// Free is the vendor's own word: the picker says free by it too
	// (jiangguochao666 on X)
	Zero bool `json:"zero,omitempty"`
	// Rate and RateWas are the credits a request costs its subscription,
	// as a multiple, and before a discount running now (Qoder's 0.5×,
	// WorkBuddy's x0.03), when its vendor lists them
	Rate    float64 `json:"rate,omitempty"`
	RateWas float64 `json:"rateWas,omitempty"`
	// Tag is the model's own few words from its plugin (provider.Entry's),
	// drawn beside its load badge
	Tag string `json:"tag,omitempty"`
	// Context is the tokens the model takes, when known; the picker marks
	// the large ones
	Context int `json:"context,omitempty"`
	// Whole is the window prompt and reply share, when models.dev gives one
	// larger than Context, its input limit (catalog.WholeOf): GPT-5.4 and
	// later hold 1,050,000, of which a prompt 922,000. The picker marks the
	// model by it, as its vendor names it (plugins#2380)
	Whole int `json:"whole,omitempty"`
	// Takes, on an effort field's default (Value ""), is the level the
	// agent takes for the model with none set (Codex: the catalog entry's
	// default_reasoning_level), shown beside "default"
	Takes string `json:"takes,omitempty"`
	// Direct names who the agent asks for this model itself, on its own
	// sign-in or key, with magpie not in the way ("Anthropic"): its config
	// then names no magpie endpoint, which is right, not a failed setup
	Direct string `json:"direct,omitempty"`
	// Via is a model of the agent's own it asks through magpie's gateway,
	// on its own sign-in all the same (Codex's while routed by its base
	// URL): the picker says via magpie by it, as by a catalog model's
	Via bool `json:"via,omitempty"`
	// Same is a model magpie serves on the very account the agent is
	// signed in to itself, so the agent reaches it on its own too: the
	// picker folds these into one row a click opens (Claude Code, #496)
	Same bool `json:"same,omitempty"`
	// Served is a model of the agent's own that magpie's list shows it
	// too, on the very account it is signed in to (Codex's ChatGPT
	// models, its list's Codex section): not left out with the agent's
	// own models (Picks), as the list's tick decides it (shiqi_40904: a
	// routing group switched on took every one out of Codex's picker)
	Served bool `json:"served,omitempty"`
	// Alias is the value of the option a dated id is another name of
	// (claude-opus-4-5-20251101 → claude-opus-4-5): the picker shows one
	// row for the two, the alias, unless the dated one is the value set
	Alias string `json:"alias,omitempty"`
	// FastFor is the agent a catalog model with a fast mode (provider.
	// CanFast) is switched fast or not for, by the model in the picker
	// (#954): the one whose requests the gateway sends it on; Fast is
	// whether it is now (provider.IsFastPick)
	FastFor string `json:"fastFor,omitempty"`
	Fast    bool   `json:"fast,omitempty"`
	// OwnFast: its fast mode is a GPT model's on a provider the user added
	// by its address (provider.OwnFast, #1615), asked for there as OpenAI's
	// priority, which the provider may or may not serve
	OwnFast bool `json:"ownFast,omitempty"`
	// FastExtra: its fast mode is a Claude account's, billed by Anthropic
	// as extra usage (provider.FastExtra)
	FastExtra bool `json:"fastExtra,omitempty"`
	// UltraOK: an account offers the model as Ultrafast (provider.CanUltra,
	// #1954), so the fast switch has a third setting; Ultra is whether it
	// is on (provider.IsUltraPick)
	UltraOK bool `json:"ultraOk,omitempty"`
	Ultra   bool `json:"ultra,omitempty"`
	// Opens: a model for Codex's subagents that opens a task a lead on
	// the ChatGPT backend sealed (provider.CodexAccountEntry), so a GPT
	// lead's subagents go on it with "Codex subagents on any model" off;
	// on any other they go only with it on (zhb10087 on X)
	Opens bool `json:"opens,omitempty"`

	// own: served on the agent's own sign-in (viaMagpie), for Same
	own bool
	// sub: served on a subscription signed in in magpie, not a key; a
	// Claude account only for Claude Code, which alone may use it safely
	sub bool
	// described: a routing group's note, the user's own word on it
	// (provider.Entry.Note), which an agent's own list gives as its
	// description in place of "routing group" (pickerNote; asterwyx on
	// X). magpie's picker keeps Note.
	described string
	// vendor: its provider's own name where Group is the one the user
	// gave it (provider.Provider.Shown), which an agent's description of
	// the model says (pickerNote): an agent may write it into the prompt.
	vendor string
}

// Equal reports whether o and p are the same option, every field alike:
// what reflect.DeepEqual said, without walking each field by reflection
// (the state's option table compares options ~2,000 times a poll, and
// DeepEqual took 4-6% of its CPU). A field added to Option is added here
// too; TestOptionEqualSeesEveryField fails until it is.
func (o *Option) Equal(p *Option) bool {
	return o.Value == p.Value && o.Label == p.Label && o.Note == p.Note && o.Icon == p.Icon &&
		slices.Equal(o.Icons, p.Icons) && (o.Icons == nil) == (p.Icons == nil) &&
		o.Group == p.Group && o.GroupIcon == p.GroupIcon && o.Ref == p.Ref && o.Free == p.Free &&
		o.Zero == p.Zero && o.Rate == p.Rate && o.RateWas == p.RateWas && o.Tag == p.Tag &&
		o.Context == p.Context && o.Whole == p.Whole && o.Takes == p.Takes && o.Direct == p.Direct &&
		o.Via == p.Via && o.Same == p.Same && o.Served == p.Served && o.Alias == p.Alias &&
		o.FastFor == p.FastFor && o.Fast == p.Fast && o.OwnFast == p.OwnFast && o.FastExtra == p.FastExtra && o.UltraOK == p.UltraOK &&
		o.Ultra == p.Ultra && o.Opens == p.Opens && o.own == p.own && o.sub == p.sub && o.described == p.described && o.vendor == p.vendor
}

// Field is one tunable setting of an agent. Set with an empty value puts
// the field back to the agent's own default: anything magpie wired in (the
// gateway as a provider, its model catalog) comes out and the key is removed.
type Field struct {
	Key     string
	Label   string
	Get     func() string
	Set     func(string) error
	Options func(cur map[string]string) []Option
	// Quiet fields are left out of listings while empty: they follow
	// another field until set (Claude Code's per-tier models).
	Quiet bool
	// Live fields are magpie's own settings, read by the gateway on each
	// request (Claude Desktop's subagent model): a change to one needs no
	// restart of the agent, so its Notice isn't shown after it, unless
	// the pick connected the agent to magpie as well.
	Live bool
	// Follows is the key of the field a Quiet one takes after while empty
	// ("model" for Claude Code's tiers and subagents): a profile's details
	// say so, and Drift reads the field as on that one's model (#1050).
	Follows string
	// CLI fields are set with `magpie <agent> <key> <value>` and carried by
	// a profile sync, but no picker on the Agents page draws them (Pi's
	// compat knobs, pi_compat.go).
	CLI bool
	// Wire fields only put magpie in the agent's list or take it out, and
	// the agent starts a new session on a model of its own choosing (Pi
	// Roam): its opened row doesn't show one under New sessions. An agent
	// with one is connected when it says so, and only then (Wired).
	Wire bool
	// Own fields are the user's own settings of the agent's, never
	// magpie's wiring (Claude Code's permission mode): magpie writes one
	// only when the user picks it, so Disconnect, Reapply and a restore
	// leave it as it is, and a profile neither keeps nor writes it. A
	// value the user then sets in the agent itself stays theirs.
	Own bool
	// OwnValue says a value of a field that is otherwise magpie's wiring
	// is the user's own (one of their own models for Pi's subagents,
	// #8551): Apply doesn't record it as magpie's, and Disconnect and
	// Reapply leave it as it is
	OwnValue func(string) bool
	// Setting is what a plugin's agent says of an Own field of its own
	// (agentplug.Setting): its row's words, kind and default, which the
	// GUI draws in the agent's Settings box; nil for any other field
	Setting *agentplug.Setting
	// Rewire, when set, is how a pick of the user's (the Agents page, the
	// CLI, the TUI) changes the field, in place of Set: Codex's "applies
	// to" moves a connected Codex from one wiring to the other, where Set
	// alone only says which one the next connect takes.
	Rewire func(string) error
	// Gone, when set, is a value of the user's a sync took off the field,
	// its model no longer given to the agent, to be put back when it is
	// (Pi's subagents, piSubagentSynced): the row shows it, "" for none
	Gone func() string
	// Unpick, when set, is how Reseat takes the field off a model magpie
	// no longer serves when no other provider serves it, in place of
	// setting the agent's own default: dsh lists magpie's models beside its
	// own, and its own default is magpie's route out, so one provider
	// removed took every model of magpie's from its list (Howard on
	// Discord). dsh's start goes back to its own and the route stays.
	Unpick func() error
	// Back, when set, is Set("") and then Set(v) in one write: how
	// Disconnect puts back the value the field had before Connect. nil,
	// it sets the one and then the other.
	Back func(v string) error
}

// owns says v is the user's own in f: f is Own, or v is a value OwnValue
// takes for theirs.
func (f Field) owns(v string) bool {
	return f.Own || f.OwnValue != nil && f.OwnValue(v)
}

// Chosen is what an app that is given magpie's file and key by hand has to
// be told (Agent.ChosenIn).
type Chosen struct {
	Where string // where in the app the file is chosen, in its own words
	Key   string // the key to type there, "" when Err says why there is none
	// Address is the gateway's, for an app that takes that and the key and
	// no file (Claude for Microsoft 365)
	Address string
	// Old: the app still sends the key it was given before it had one of
	// its own (gateway.AppKeyOld), a word its replies may have in them
	Old bool
	Err error
	// Say is Old or Err in words for the user, one of Notices; with neither,
	// what to do with the Address and the key or, with no Address, what has
	// to be done before there is one
	Say string
}

// Agent is one supported coding agent.
type Agent struct {
	ID      string
	Name    string
	Icon    string // bundled icon name (internal/gui/assets/icons)
	Aliases []string
	Bin     string // executable name, used for detection
	Dir     string // config directory, used for detection
	Path    string // config file magpie edits
	// files are the ones magpie writes for the agent, Path among them or
	// not: one that can't be read is why what magpie wrote isn't found
	// (drift)
	files []string
	// keyed are files the agent's key to the gateway may be in, for one
	// outside the folders of Path and files, which are looked in for it
	// (keepKeysPrivate)
	keyed []string
	// secret tells edit of a file magpie wrote a vendor's key into
	// (edit.HoldsSecret), when it is there still
	secret func()
	// Plugin is the spec of the plugin that adds this agent (plugged.go),
	// "" for magpie's own
	Plugin string
	// Website, Description and Descriptions are optional metadata supplied
	// by an agent plugin (built-in agents resolve from agentAbouts via About).
	Website      string
	Description  string
	Descriptions map[string]string
	Fields       []Field
	Native       *NativeConnection
	// Notice, if set, is advice worth showing after a change: agents that
	// read their config once at start-up need a restart to see it.
	Notice func() string
	// Limit, if set, is a notice of what the installed version can't do
	// with magpie, "" when there is none: said on its row, connected or
	// not (Cursor Private Inference from 3.35.4)
	Limit func() string
	// UA is what the agent's User-Agent begins with, lower-case: how the
	// gateway tells its requests from others'
	UA []string
	// ListsModels: the agent's own model menu is magpie's models as picked
	// on the Agents page for it (settings.HiddenModels, PickedModels),
	// though no field of its picks among the catalog: the gateway's
	// /v1/models as asked with its key (Cursor Private Inference), or the
	// list magpie writes into its files, magpieModels(id), where its only
	// field puts magpie in its picker (ZCode, Pencil: #1508)
	ListsModels bool
	// MenuLive: it reads that list as it runs, so a change of the models
	// picked shows without a restart (Pi Roam)
	MenuLive bool
	// NoNames: the agent's own list doesn't name magpie's models as
	// Names in agents' lists says (provider.Labels): magpie hands it the
	// models' ids alone, its format having no name for one (Goose, Hermes,
	// jcode …), it lists no models of magpie's at all (Gemini CLI, Snow),
	// or it reads the gateway's /v1/models itself, whose display_name is
	// the name alone (Empryo, Cursor Private Inference). The setting says
	// so for each one connected, rather than seeming to do nothing.
	NoNames bool
	// Nested: the agent is a part of another one (a Hermes profile,
	// hermes#<name>; a bot of Orca's, orca#<folder>) that the Library gives
	// its own skills and servers. No list of agents or model picker shows it
	// (DetectedIn leaves it out); its model is a line of the parent's row,
	// and All and Find still reach it.
	Nested bool
	// Sync, for an agent that reads magpie's models from a file of its own
	// rather than asking the gateway, rewrites that list as the catalog is
	// now — where magpie wrote one; nothing else changes (see SyncCatalog).
	Sync func() error
	// ListOnly: Sync does nothing but bring a block of magpie's name in the
	// agent's files up to the catalog. A catalog sync runs it only while
	// the agent is connected (Wired), as its switch on the Agents page
	// says: switched off, nothing of magpie's writes its files. A custom
	// provider the user named magpie in the agent, with a few models picked
	// by hand (yyddbds on Discord, Xiaomi MiMo), was written over with the
	// whole catalog at every start. A list magpie wrote while connected
	// waits, while the agent runs a model of its own, until a model of
	// magpie's is picked again.
	ListOnly bool
	// Unwire, for an agent whose fields' default is the agent as installed
	// rather than what it had before magpie (Codex, Claude Code, Gemini
	// CLI), takes magpie out of its config and puts back what the stash
	// kept: the endpoint, provider and model the user had. Disconnect runs
	// it before the fields' defaults.
	Unwire func() error
	// whole, for an agent whose every change is one write (oneWrite), runs
	// do, a change of several fields, as one: on the agent do is given.
	whole func(do func(in *Agent) error) error
	// Restore, for an agent whose files magpie copied aside before its
	// first write (beforeMagpie), puts them back as they were where what
	// Disconnect left says the same. Disconnect runs it last.
	Restore func() error
	// Left, for an agent magpie made something for outside its config
	// (Claude Desktop's Claude Magpie.app, the key made for Infinitary),
	// takes that away once the user has disconnected it (Leave). A pause's
	// or a quit's Disconnect, which connects it again after, leaves it.
	Left func() error
	// Join, for an agent that can have magpie's models in its own list
	// while it stays on the model it was on (Codex signed in with ChatGPT),
	// connects it so, its model left as its own last pick; false where it
	// can't, and Connect then picks one of magpie's.
	Join func() (bool, error)
	// Joined reports an agent Join connected: magpie is in its config
	// though no field is on one of magpie's models.
	Joined func() bool
	// Beside reports an agent set on one of magpie's models beside its own
	// (Codex by the base URL beside its ChatGPT sign-in), now on one of its
	// own written in by the agent: still connected, as joined (#940), and
	// a pick in the agent rather than drift (#2424).
	Beside func() bool
	// OwnVia is the catalog id magpie serves one of the agent's own models
	// by on a sign-in of the user's, which its model field lists as its
	// own rather than as magpie's ("codex/gpt-5.5" for Codex's gpt-5.5),
	// "" for none: Connect keeps the agent on that model through magpie
	// where it can't Join (#940: Codex went to an unrelated model).
	OwnVia func(model string) string
	// AppOut reports magpie made Codex's provider for a ChatGPT sign-in
	// whose account is used up (codex.out): the Codex app, which reads
	// its sign-in only as it opens, sends nothing on it till it is opened
	// again (MasterYi on Discord).
	AppOut func() bool
	// AppOutOff reports the takeover (AppOut) is off: Codex's sign-in set
	// to anything but ChatGPT, magpie at the limit, or Codex not connected. The
	// takeover ending so is the user's change, not the reset's, and the
	// Codex app's app-server is restarted for it (CodexTakeoverOff).
	AppOutOff func() bool
	// DeskAt is when magpie named its model list for the Codex app in
	// Codex's config (deskList's model_catalog_json), zero while it
	// names none or the time isn't known (named by a magpie before it
	// was kept). The app-server reads the list only as it starts, so one
	// running from before shows Codex's own models alone (CodexAppDesk).
	DeskAt func() time.Time
	// DeskList is the models that list names now, "" while it names none
	// or can't be read: an app-server started on it is left for a later
	// naming of the same models (CodexAppDeskList, plugins#1884).
	DeskList func() string
	// DeskMissing reports that the Codex app should have magpie's list
	// (Codex beside its ChatGPT sign-in, with the app here) but its config
	// doesn't name it, or names a file that is gone: the app's picker
	// shows ChatGPT's own models alone (hh0592821 on Discord).
	// CodexDeskMissing has the gateway's loop write it again.
	DeskMissing func() bool
	// HoldMatters reports Codex takes magpie's models beside a ChatGPT
	// sign-in set to ChatGPT, magpie at the limit, so that magpie is its
	// provider while the Codex app holds
	// the account (out), or is that already: what the app holds is read
	// for it even with Codex switched off in magpie
	// (provider.CodexHoldMatters).
	HoldMatters func() bool
	// SideModel is the model Codex is set to when it is one of magpie's,
	// picked beside its ChatGPT sign-in (by the base URL, magpie not its
	// provider), "" otherwise: the gateway answers the Codex app's hidden
	// side turns (titles, descriptions, summaries), which it asks for on a
	// model of its own, on it rather than on the ChatGPT account.
	SideModel func() string
	// Routed reports that the agent's config sends whatever model it
	// names to magpie's gateway (Codex's openai_base_url or magpie as its
	// provider), so a model's name the gateway takes as a routing group
	// is that group's (#750).
	Routed func() bool
	// FailingOver reports an agent that isn't connected whose requests
	// still go through magpie's gateway, for account failover alone: what
	// a magpie from before wrote in Codex's config by itself (#1385), till
	// Sync takes it out (TylerBai_loveai on X). The Agents page says so,
	// and the gateway lists it only its own models.
	FailingOver func() bool
	// ThroughApp names the app whose settings put the agent on magpie's
	// gateway while it isn't connected on its own row: agy reads the
	// Antigravity app's gateway and has no setting of its own to stay off
	// it (agyThroughApp; KorwinTeo on X). "" when no app does. Only a row
	// not connected reads it.
	ThroughApp func() string
	// Runs are the agents installed here whose own settings this one runs
	// on, so it is on magpie exactly when they are and switches with them
	// (Orca runs the user's Codex and Claude Code: orca.go). OffTakes are
	// the ones its Disconnect takes off magpie with it. Linked and Along
	// name them for the Agents page and the CLI to say so (eerttreeeert
	// on X: Codex and Orca switched each other with nothing said why).
	Runs     func() []*Agent
	OffTakes func() []*Agent
	// MenuIn, for an app that runs other agents and puts magpie's models
	// in the model menu of one of them alone (Paseo: Claude Code's, not
	// Codex's), names that agent, and off says the app has it turned off,
	// as the app's own config says; false where that can't be read. The
	// Agents page says where the models went (BoYanZh, #9088).
	MenuIn func() (name string, off bool)
	// ChosenIn, for an app that reads the file magpie writes (Path) only
	// once the user chooses it in the app and approves it there, typing
	// the key in the app (Infinitary's connection file), is where in the
	// app the file is chosen and the key to type. The Agents page says so,
	// with the path and the key to copy. It makes the key, so it is asked
	// only while the agent is connected.
	ChosenIn func() Chosen
	// MenuOf is the id of the agent MenuIn names (Paseo's: claude). The
	// app passes each model to that agent here, which serves it only
	// while it is on magpie itself (MenuNotOn; BoYanZh on Discord).
	MenuOf string
	// EndFailover takes out what account failover wrote, for magpie
	// quitting: left there, the agent would be pointed at a gateway that
	// no longer answers, and retry till magpie is open again (Leon920717
	// on X).
	EndFailover func() error
	// TakeLeftovers takes out what magpie wrote that no Disconnect could
	// name: an address at magpie's gateway whose marks are gone (magpie's
	// folder deleted by hand, a fresh install beside an old config), which
	// reads as not connected, so uninstalling would leave it pointing at a
	// gateway that is gone for good (#3866). Uninstall runs it after the
	// disconnects. It answers whether it changed anything.
	TakeLeftovers func() (bool, error)
	// Follow, for an agent whose own picker moves its main model where
	// magpie keeps other settings following it (Claude Code's /model and
	// its tiers), brings those along to the model picked there. Run as the
	// Agents page is drawn, and for Claude Code as it asks (ClaudeCalled).
	Follow func() error
	// RenameRefs, for an agent whose config names magpie's models beyond
	// its fields (omp's other roles and fallback chains), moves those names
	// off provider from onto to, the rest of each kept; it answers whether
	// any moved. The fields themselves are RenameProvider's.
	RenameRefs func(from, to string) (bool, error)
	// renameKept, for an agent magpie remembers models of beyond its
	// config (Pi's subagent pick a sync took off), moves those records to
	// the refs renamed maps them to. A provider's or group's rename runs
	// it before the fields move, whose Set reads them.
	renameKept func(renamed func(ref string) (string, bool))
	// Check, for an agent magpie wires in beyond its model field, says what
	// of that wiring is gone while the model is still one of magpie's —
	// something else rewrote the config — or "" when it is all there
	// (see Drift).
	Check func() string
	// Outside, for an agent something beyond the config magpie writes can
	// take past magpie (Claude Code's managed settings, a provider switch
	// in its own settings or the shell), says what does, or "" when
	// nothing does. Setting the agent again can't change that, so it is
	// drift of its own kind, "outside", told how to fix rather than
	// offered a Reconnect that says it worked while it didn't (jimlee0824v2
	// on X). Check is asked first: a config gone off is "unwired", which
	// Rewire sets again on a port change whatever else holds.
	Outside func() string
	// LastUsed, for an agent that keeps a log of its own prompts, is when
	// it was last used — each prompt a request the gateway should have
	// seen, so one it didn't went round magpie (see Drift). Zero if unknown.
	LastUsed func() time.Time
	// Reached, for an agent that logs where its model requests go, is its
	// newest one since a time: when, the address it went to, and whether
	// nothing answered there. Zero if there is none.
	Reached func(since time.Time) (at time.Time, to string, refused bool)
	// Answered, for an agent that logs the answer to each model request it
	// sends over HTTP, is its newest one since a time: when, the URL, and
	// the status it was answered with. One answered at the gateway's
	// address that the gateway never saw was answered by a proxy on the
	// way (see Drift). Zero if there is none.
	Answered func(since time.Time) (at time.Time, to, status string)
	// WSL is the distro an agent inside WSL lives in, "" for this
	// machine's own (see wsl.go).
	WSL string
	// Home is a WSL agent's $HOME in its distro as magpie opens it
	// (\\wsl.localhost\<distro>\home\me), where its other files are; ""
	// for this machine's, and while the distro is stopped: opening it
	// would start it.
	Home string
	// Gateway is the gateway's address as the agent reaches it, a WSL
	// distro's own way to it; nil is gateway.URL.
	Gateway func() string
	// Import, for an app that takes magpie only through an import link of
	// its own, which the user confirms there (Cindy), is that link; the app
	// has no fields magpie sets. Added says whether it has magpie already,
	// known false when what it is read from couldn't be read: unknown,
	// never "not added". nil means the app exposes no way to read that
	// status.
	Import func() string
	Added  func() (added, known bool)
	// Launch, for an agent that takes the gateway only from its
	// environment (agy), is the command that starts it on magpie, while
	// it is on one of magpie's models; "" otherwise.
	Launch func() string
	// Typed, for such an agent, is what the user types in a new terminal
	// to start it on magpie, a function magpie gave their shells (agy);
	// "" when there is none, and Launch is the way.
	Typed func() string
	// Start, for such an agent, is what `magpie <id> run` starts it with:
	// its command, the variables and its model flag, the model "" while
	// it isn't on magpie's, when it starts as it is.
	Start func() Starting
	// SplitSuffix, for an agent whose model values carry something of its
	// own after the model that varies from value to value (omp's thinking
	// level, "…:max"), splits a value into the model the picker offers and
	// that suffix, "" when there is none. What matches a value against the
	// picker (drift, Reseat, RenameProvider, Spell) matches the model and
	// puts the suffix back after the one it moves to. A mark that is always
	// the same for a model (Claude Code's [1m]) rides on the option instead.
	// one is false for a value that is no one model but a list the agent
	// falls back through (omp's "a,b"): that is the user's own whatever it
	// names, never taken for one of magpie's models nor moved by what
	// matches the picker (RenameRefs moves the names in it).
	SplitSuffix func(v string) (model, suffix string, one bool)
	// Spelled, when set, says whether a value of the agent's fields is
	// spelled as one of magpie's there (prefixed: it starts with
	// "magpie/", its provider in the agent): one that isn't is a model of
	// one of the agent's own providers, never magpie's, even when magpie
	// has a provider of the same name (OpenHanako's own
	// deepseek/deepseek-v4-pro read as magpie's deepseek, #835).
	Spelled func(v string) bool
	// ModelAliases are the names the agent's model takes besides ids
	// (Claude Code's opus, best, opusplan). One that names a field as well
	// is the model's on the command line: magpie claude opus sets the
	// model, where another field's name alone shows that field.
	ModelAliases []string
	// Telemetry, when set, turns the agent's own telemetry to its vendor
	// off in its config (telemetry.go). It is not a field: a profile
	// saved before would turn it back on.
	Telemetry *Telemetry
	// detect, when set, says whether the agent is here in place of looking
	// for its files and binary: a distro's, probed once.
	detect func() bool
	// reach, when set, is the gateway's address as the agent's config has
	// it where that is kept apart from Gateway (this machine's Codex at an
	// address of the user's, #816): Drift tries it (see reach.go).
	reach func() string
	// reachFrom, when set, tries base from where the agent runs (inside
	// its WSL distro), as reachable does from here: the last answer, and
	// whether there is one. A WSL network's address answers from Windows
	// whatever its firewall lets in from WSL, so only this tells.
	reachFrom func(base string) (ok, known bool)
	// wslVersion is an agent in a WSL distro's CLI's version, as the
	// distro's probe asked it (wslKind.version); "" when not asked
	wslVersion string
	// unreached, for an agent in a WSL distro, is why its folder there
	// can't be opened: a link the distro couldn't resolve (distro.open)
	unreached      error
	claudeSettings *ClaudeSettings
	// move, when set, points the agent's config at to where it names the
	// gateway at from: an address of WSL's that changed (#1013).
	move func(from, to string) error
	// viaProxy, when set, says whether the agent's requests for the
	// gateway get there through the proxy it sends them by (ok), whether
	// that is known yet, and the proxy and where it is set; ok with no
	// proxy when it sends them straight there (see codex_proxy.go).
	viaProxy func() (ok, known bool, proxy, from string)
	// through, when set, puts magpie's provider in the agent's config at
	// the gateway behind a proxy's prefix ("" for the gateway itself):
	// Hermes's, through billion-context's /bili/ (HermesThrough)
	through func(prefix string) error
	// offSeen, while set, has setUp look past the user's switch-off
	// (Disconnected): Apply asks whether a value the user picked by hand
	// put the agent on magpie again
	offSeen bool
	// dirShared says Dir is a folder another agent keeps its files in too
	// (omp's, when PI_CODING_AGENT_DIR points it at Pi's): that it is there
	// says nothing of this agent.
	dirShared bool
	// shared, when set, is the name of what the agent keeps in a folder its
	// vendor's other app reads and writes the same way: Cursor CLI's
	// ~/.cursor (MCP servers, skills, hooks, chats) is the Cursor editor's
	// too, so the Library and Sessions call it Cursor (SharedName). Claude
	// Code's is its own Name: Cindy's bundled copy reads ~/.claude as it
	// does (cindyClaudeHere).
	shared string
	// sharedApp, when set, reports whether an app of the vendor's that
	// reads the shared folder is here, the folder or not: VS Code and
	// GitHub Copilot's JetBrains plugin read ~/.copilot's
	// copilot-instructions.md before anything has made the folder.
	sharedApp func() bool
	// sharedApps are the ids of the vendor's other agents on the Agents
	// page that read the shared folder (e.g. vscode, vscode-insiders and
	// copilot-jetbrains for copilot; cindy for claude and codex). When this
	// agent itself isn't installed and is in the Library only for them,
	// hiding every detected one hides this row in the Library too (#10798).
	sharedApps []string
	// pathOwn, when set, says whether the file at Path is this agent's,
	// not one another tool wrote there first: a JetBrains plugin's
	// settings.json in Qoder CN's folder (#1495).
	pathOwn func() bool
	// signIn is the file a sign-in added in magpie writes in Dir for the
	// agent when it has none of its own (Codex's auth.json, Claude Code's
	// .credentials.json off the Mac): a folder holding only that is
	// magpie's, no sign the agent is here (jiangshangmuyun on X: Codex,
	// never installed, listed after a ChatGPT account was added).
	signIn string
	// readHere are files in Dir another app reads there as its own, which
	// the user or magpie's Library writes for that app: Pi's AGENTS.md
	// and the rest of its instructions, which Cindy's Pi reads too, and
	// which the Library writes for Cindy with no Pi here (T_t__biu on X,
	// #7872). A folder holding only these (and skills) is no sign the
	// agent is here.
	readHere []string
	// readDirs are directories another app creates inside Dir, no sign of
	// this agent on their own: OpenCode's browser integration (#8068).
	readDirs []string
	// synced are the names in Dir magpie's Library writes for the agent
	// (a folder's with a trailing "/"), and syncedKeys the files it
	// writes some of the keys of, with those top-level keys: Codex's
	// AGENTS.md, hooks.json and agents/, and a config.toml of only
	// mcp_servers and shell_environment_policy. None is a sign the agent
	// is here: the Library gave them to it while it was a target for
	// something else (Cindy's copy, a sign-in's auth.json before #7994),
	// and they would keep it one, and list it, after that was gone.
	synced     []string
	syncedKeys map[string][]string
	// otherCopy, when set, says whether what is at Dir and Path is only
	// what another app's own copy of the agent made, nothing else of the
	// agent's being here: Cindy's bundled Claude Code makes ~/.claude and
	// ~/.claude.json on its first run (T_t__biu on X, #7872). They are
	// then no sign the agent is here.
	otherCopy func() bool
	// sign, when set, is one more sign the agent is here, for a folder
	// that is dirShared: a file only the agent (or its own app) writes
	// there (the Qoder app's status file, #2138).
	sign func() bool
	// binNot, when set, says whether a binary found for Bin is not this
	// agent's: another program's launcher of the same name (VS Code's
	// copilot launcher, #3269), which detection and the CLI's lookup are
	// not to take for the agent.
	binNot func(bin string) bool
	// claudeFolder, for a Claude Code config folder's row, is its folder
	// and the claude program it starts with (ClaudeFolder).
	claudeFolder func() (dir, bin string)
}

// ownBin is where the agent's own command is: the first of Bin's
// programs, as binAt ranks them, that binNot doesn't turn away as another
// program's (binPast). "" for an agent with no Bin, and when every one
// found is another program's.
func (a *Agent) ownBin() string {
	if a.Bin == "" {
		return ""
	}
	return binPast(binAt(a.Bin), a.Bin, a.binNot)
}

// Running reports whether a process whose command line matches any pattern
// (an extended regexp, as for pgrep -f) is alive. Windows can't be asked
// what runs, so anything may be: every caller is the advice an agent's own
// lists need after magpie changed what it reads at start ("restart Codex",
// "open a new dsh session"), and a Windows that answered no here dropped
// that advice silently — a model picked in magpie looked like it had done
// nothing at all. claudeRunning and Pencil's own check already say they
// can't be told, and say yes for the same reason. A var so tests can say
// what runs, as claudeRunning is: magpie's own CLI tests printed "restart
// the Codex app" on a Mac with Codex open, and on every Windows.
var Running = func(patterns ...string) bool {
	if runtime.GOOS == "windows" {
		return len(patterns) > 0
	}
	for _, pat := range patterns {
		if ps, err := proc.Matching(context.Background(), pat); err == nil && len(ps) > 0 {
			return true
		}
	}
	return false
}

// SharedName is the agent's name over what it keeps where another app of
// its vendor's reads it too (the Library's MCP servers and skills, the
// chats Sessions lists): Cursor for Cursor CLI, whose ~/.cursor the Cursor
// editor shares; Name for any other.
func (a *Agent) SharedName() string {
	if a.shared != "" {
		return a.shared
	}
	return a.Name
}

// SharedHere reports whether the folder the agent shares with its vendor's
// other app is here (Cursor CLI's ~/.cursor, made by the Cursor editor),
// whether the agent is or not. The agent isn't Detected for it (dirShared),
// but what the other app reads there too, the Library's MCP servers and
// skills, is still given.
// What the agent's sign-in, another app or magpie's Library wrote there
// (notSign) is no sign of that app either: a ~/.codex holding only the
// auth.json a sign-in in magpie wrote, and the skills the Library then
// linked there, made Codex a target with no Codex, Codex app or Cindy
// here (TomXPRIME, #7994).
func (a *Agent) SharedHere() bool {
	ok, _ := a.SharedHereAnswer()
	return ok
}

// SharedHereAnswer is SharedHere, and whether that is known: false when
// its look hasn't answered and none has before (answer).
func (a *Agent) SharedHereAnswer() (ok, known bool) {
	if a.shared == "" || a.WSL != "" || a.Dir == "" {
		return false, true
	}
	// SharedRead's check runs inside this look, not in a look of its own
	// (detectwait.go)
	return a.answer("shared here", func() bool {
		return !Taken(a.Dir) && (agentDirBut(a.Dir, a.notSign) || a.sharedRead())
	})
}

// SharedRead reports whether an app of the agent's vendor that reads its
// shared folder is here (sharedApp): VS Code, or GitHub Copilot's JetBrains
// plugin, for Copilot CLI's ~/.copilot. A folder left by the CLI's
// uninstall is then no leftover: that app still reads it.
func (a *Agent) SharedRead() bool {
	ok, _ := a.SharedReadAnswer()
	return ok
}

// SharedReadAnswer is SharedRead, and whether that is known (answer).
func (a *Agent) SharedReadAnswer() (ok, known bool) {
	if a.shared == "" || a.WSL != "" || a.Dir == "" || a.sharedApp == nil {
		return false, true
	}
	return a.answer("shared read", a.sharedRead)
}

// SharedApps are the ids of the vendor's other agents on the Agents page
// that read this agent's shared folder (sharedApps).
func (a *Agent) SharedApps() []string { return a.sharedApps }

func (a *Agent) sharedRead() bool {
	return a.shared != "" && a.WSL == "" && a.Dir != "" && a.sharedApp != nil && !Taken(a.Dir) && a.sharedApp()
}

// Detected reports whether the agent seems to be installed or configured.
// A look that hasn't answered in detectWait gives the last answer, or
// false with none (answer; DetectedKnown tells that case apart).
func (a *Agent) Detected() bool {
	ok, _ := a.DetectedAnswer()
	return ok
}

// DetectedAnswer is Detected, and whether that is known: false when its
// look hasn't answered in detectWait and none has before. Not found and
// unknown then read the same in Detected; what acts on an agent being
// gone (mcp_reap's ending of a dropped server) tells them apart here.
func (a *Agent) DetectedAnswer() (ok, known bool) {
	return a.answer("detected", a.detected)
}

func (a *Agent) detected() bool {
	if a.detect != nil {
		return a.detect()
	}
	// a file where the agent keeps its folder is another tool's (a shell's
	// ~/.dsh), and the agent can't be here: it couldn't make its folder
	gone := false
	if a.Dir != "" {
		var taken bool
		if taken, gone = takenGone(a.Dir); taken {
			return false
		}
	}
	if a.configHereGone(gone) && (a.otherCopy == nil || !a.otherCopy()) {
		return true
	}
	if a.sign != nil && a.sign() {
		return true
	}
	if a.ownBin() != "" {
		return true
	}
	// one with no Bin, as its command's name is other tools' too, that
	// Homebrew installed (Grok Build's grok-build cask) and hasn't run yet
	if a.Bin == "" && a.WSL == "" && brewBin(cliSpecs[a.ID]) != "" {
		return true
	}
	return false
}

// configHere reports whether the agent's config file, or a folder it made
// itself, is here.
func (a *Agent) configHere() bool { return a.configHereGone(false) }

// configHereGone is configHere, told that nothing is at Dir (gone): a
// config file in it isn't looked for, nor is it listed. Most agents'
// folders aren't on a machine, and each poll looked in each of them
// twice more after finding it missing.
func (a *Agent) configHereGone(gone bool) bool {
	under := gone && len(a.Path) > len(a.Dir) && strings.HasPrefix(a.Path, a.Dir) && os.IsPathSeparator(a.Path[len(a.Dir)])
	if !under {
		configLooks.Add(1)
		if _, ok := statKind(a.Path); ok && (a.pathOwn == nil || a.pathOwn()) && !a.syncedOnly(a.Path) && !a.integrationOnly(a.Path) {
			return true
		}
	}
	return a.Dir != "" && !a.dirShared && !gone && agentDirBut(a.Dir, a.notSign)
}

// notSign reports whether e, an entry in Dir, says nothing of the agent:
// the sign-in magpie wrote (signIn), a file another app reads there
// (readHere), a directory another app creates (readDirs), what magpie's
// Library wrote there (synced, syncedKeys), or a known third-party
// integration's hooks with no agent settings (integrationOnly).
func (a *Agent) notSign(e os.DirEntry) bool {
	n := e.Name()
	if e.IsDir() {
		return slices.Contains(a.readDirs, n) || slices.Contains(a.synced, n+"/")
	}
	p := filepath.Join(a.Dir, n)
	return n == a.signIn || slices.Contains(a.readHere, n) || slices.Contains(a.synced, n) || a.syncedOnly(p) || a.integrationOnly(p)
}

// binAt is where the agent's command name is, as magpie runs it: on
// magpie's own PATH, else, on Windows, where a terminal opened now finds it
// or a user's tools are installed (proc.FindTool: the registry's PATH now,
// ~/.local/bin, npm's, bun's, Volta's, pnpm's). Windows has no login shell
// to lend magpie its PATH (proc.UserPath does nothing there), so a magpie
// started before Claude Code's installer put claude.exe in ~/.local/bin
// and added that to the user's PATH, or a self-update restarting with the
// PATH it had then, never listed it, while the sign-in, which asked
// FindTool, found it (#839, #1482). A mise wrapper script found there is
// given as the program it runs (proc.LookPath). Linux and macOS are no
// different when magpie is started from a desktop launcher: its PATH has no
// ~/.local/bin, where the official Antigravity CLI installer puts agy
// (Xuanwo on X). "" when it is in none.
func binAt(name string) string {
	if p, err := proc.LookPath(name); err == nil {
		return p
	}
	return proc.FindTool(name)
}

// binPast is first, the program a lookup found for the command name, when
// not (nil: nothing) doesn't turn it away as some other program's, else
// the next of name's programs this machine has that not doesn't: each
// further folder of PATH, with every PATHEXT on Windows, then the folders
// a user's tools are installed in and the registry's PATH (proc.FindTools).
// A command name an editor or another tool also puts on PATH is not the
// end of the search: VS Code's bin\copilot-shim before the GitHub Copilot
// CLI's own folder on PATH had magpie say the CLI wasn't installed, though
// copilot.exe was there further down (ailinician on Discord, #3269); a
// terminal running `copilot` would get the editor's launcher, but magpie
// runs the CLI by its path. "" when first is "" (nothing found), and when
// every one is turned away. When first is not turned away it is the
// answer, and nothing else is looked for.
func binPast(first, name string, not func(string) bool) string {
	for bin := range binsFrom(first, name) {
		if not == nil || !not(bin) {
			return bin
		}
	}
	return ""
}

// binsFrom is first, then every other program this machine has for name,
// in the order proc.FindTools ranks them; the others are looked for only
// once first is passed over. Nothing when first is "".
func binsFrom(first, name string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if first == "" || !yield(first) {
			return
		}
		for _, bin := range proc.FindTools(name) {
			if bin != first && !yield(bin) {
				return
			}
		}
	}
}

// launches is what the launcher at bin says it starts, for a binNot that
// tells a package's command from another program of the same name by
// more than its folder: the first 8KB of the file a link leads to (npm's,
// pnpm's and yarn's shims and a script name the script they run), then
// what a package manager keeps beside a launcher that names nothing.
// `bun add -g` on Windows makes <name>.exe, one program for every package,
// and <name>.bunx beside it, the script's path in UTF-16 (bun's
// BinLinkingShim). Volta's launcher is a link to its volta-shim (macOS,
// Linux) or `volta run %~n0` (Windows), and the package it runs is in
// <Volta>/tools/user/bins/<name>.json. Taking bun's mu.exe for some other
// mu had mu "CLI not found" on Windows, once its desktop app made its
// absence tell there (JunOnes1 on X).
func launches(bin string) string {
	var b bytes.Buffer
	if f, err := os.Open(evalLink(bin)); err == nil {
		io.Copy(&b, io.LimitReader(f, 8<<10))
		f.Close()
	}
	stem := strings.TrimSuffix(filepath.Base(bin), filepath.Ext(bin))
	if strings.EqualFold(filepath.Ext(bin), ".exe") {
		if f, err := os.Open(filepath.Join(filepath.Dir(bin), stem+".bunx")); err == nil {
			raw, _ := io.ReadAll(io.LimitReader(f, 8<<10))
			f.Close()
			u := make([]uint16, len(raw)/2)
			for i := range u {
				u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
			}
			b.WriteByte('\n')
			b.WriteString(string(utf16.Decode(u)))
		}
	}
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(bin)), "tools", "user", "bins", stem+".json")); err == nil {
		var c struct {
			Package string `json:"package"`
		}
		if json.Unmarshal(raw, &c) == nil && c.Package != "" {
			b.WriteString("\nnode_modules/" + c.Package + "/")
		}
	}
	return b.String()
}

// agentDir reports whether p is a folder an agent itself made. Skill
// installers (npx skills and the like) make <folder>/skills for every agent
// they know, installed or not; a folder holding nothing else is theirs.
// own names a file magpie may have written there itself (Agent.signIn),
// or one another app reads there (Agent.readHere), no sign either.
func agentDir(p string, own ...string) bool {
	return agentDirBut(p, func(e os.DirEntry) bool { return !e.IsDir() && slices.Contains(own, e.Name()) })
}

// agentDirBut is agentDir with not saying which entries are no sign.
func agentDirBut(p string, not func(os.DirEntry) bool) bool {
	es, err := os.ReadDir(p)
	if err != nil {
		// nothing there is no folder: most agents' folders aren't, and a
		// stat after the failed open told each state poll so again
		if errors.Is(err, fs.ErrNotExist) {
			return false
		}
		return isDir(p)
	}
	if len(es) == 0 {
		return true
	}
	for _, e := range es {
		if n := e.Name(); n != "skills" && n != ".DS_Store" && !(e.IsDir() && leftover[strings.ToLower(n)]) && !not(e) {
			return true
		}
	}
	return false
}

// leftover are the folders an agent writes as it runs, not as it is set
// up, and that stay behind when it is uninstalled: ~/.codebuddy holding
// only logs/ and diagnostics/, ~/.qwen's debug/ (#1495, v5tech). A folder
// holding only these (and skills) is no sign the agent is here. A file of
// the same name, or anything else beside them, still is.
var leftover = map[string]bool{"logs": true, "log": true, "debug": true, "diagnostics": true, "cache": true}

// Taken reports whether something that isn't a folder is where the folder
// p, or one it is in, would be: nothing can be written under it.
//
// What p is in is asked once while a request holds the catalog
// (provider.Held): every agent's folder missing asked again whether its
// home was a folder, ~120 stats of the same few folders a state poll.
func Taken(p string) bool {
	taken, _ := takenGone(p)
	return taken
}

// takenGone is Taken, and whether nothing at all is at p: then nothing is
// under it either.
func takenGone(p string) (taken, gone bool) {
	d := filepath.Clean(p)
	dir, ok, gone := statGone(d)
	if ok {
		return !dir, false
	}
	up := filepath.Dir(d)
	if up == d {
		return false, gone
	}
	return provider.Held(takenKey(up), func() bool { takenUpLooks.Add(1); return Taken(up) }), gone
}

// configLooks counts configHere's looks for a config file, for a test.
var configLooks syncatomic.Int64

// takenUpLooks counts Taken's looks at what a folder is in, for a test.
var takenUpLooks syncatomic.Int64

// takenKeys are Taken's held keys, by folder, made once each: the folders
// asked are the same few on every poll.
var takenKeys struct {
	sync.Mutex
	m map[string]string
}

func takenKey(d string) string {
	takenKeys.Lock()
	defer takenKeys.Unlock()
	k, ok := takenKeys.m[d]
	if !ok {
		if takenKeys.m == nil {
			takenKeys.m = map[string]string{}
		}
		k = "agent taken\x00" + d
		takenKeys.m[d] = k
	}
	return k
}

// goProgram reports whether bin was built by Go: another tool of the same
// name, not the agent, when the agent is not written in Go. Reading a
// binary's build info parses its whole symbol table (~150ms for a large
// one), and detection runs on every state the window asks for, so the
// answer is kept while the file is the same.
func goProgram(bin string) bool {
	st, err := os.Stat(bin)
	if err != nil {
		return false
	}
	key := goProgramKey{bin, st.Size(), st.ModTime()}
	goPrograms.Lock()
	defer goPrograms.Unlock()
	if v, ok := goPrograms.m[key]; ok {
		return v
	}
	is := hasGoMagic(bin)
	if is {
		_, err = buildinfo.ReadFile(bin)
		is = err == nil
	}
	if goPrograms.m == nil {
		goPrograms.m = map[goProgramKey]bool{}
	}
	goPrograms.m[key] = is
	return is
}

// goBuildInfoMagic begins a Go program's build info, the bytes
// debug/buildinfo looks for.
var goBuildInfoMagic = []byte("\xff Go buildinf:")

// hasGoMagic reports whether bin holds Go's build-info magic anywhere,
// read through a small buffer. buildinfo.ReadFile parses the binary's
// whole symbol and string tables first: for Block's goose, a 260 MB Rust
// program, that was 200 MB allocated on the first state the window asked
// for, which the heap kept as room long after. A file without the magic
// is no Go program; one with it is still asked of buildinfo.
func hasGoMagic(bin string) bool {
	f, err := os.Open(bin)
	if err != nil {
		return false
	}
	defer f.Close()
	n := len(goBuildInfoMagic)
	buf := make([]byte, 256<<10)
	kept := 0 // the last n-1 bytes of the read before, for a magic across two reads
	for {
		m, err := io.ReadFull(f, buf[kept:])
		if bytes.Contains(buf[:kept+m], goBuildInfoMagic) {
			return true
		}
		if err != nil {
			return false
		}
		kept = n - 1
		copy(buf, buf[len(buf)-kept:])
	}
}

type goProgramKey struct {
	path string
	size int64
	mod  time.Time
}

var goPrograms struct {
	sync.Mutex
	m map[goProgramKey]bool
}

// Field looks a field up by key, in any case, as Find looks an agent up
// (magpie codex Model was written as the model).
func (a *Agent) Field(key string) *Field {
	for i := range a.Fields {
		if strings.EqualFold(a.Fields[i].Key, key) {
			return &a.Fields[i]
		}
	}
	for i := range a.Fields {
		if strings.EqualFold(a.Fields[i].Label, key) { // `magpie gemini auth …`: the label as shown
			return &a.Fields[i]
		}
	}
	return nil
}

// Values reads every field.
func (a *Agent) Values() map[string]string {
	m := make(map[string]string, len(a.Fields))
	for _, f := range a.Fields {
		m[f.Key] = f.Get()
	}
	return m
}

// Picks are the options f's picker offers: all of them, unless the user
// asked a's pickers to offer magpie's models alone (#1642, MizuIro-H). Then
// a field that picks among magpie's catalog leaves out the models the agent
// reaches on its own (DeepSeek Harness's DeepSeek ones), but for its
// default and the one it is set to.
//
// Each of magpie's models is labelled as magpie's own window names it
// (provider.ShownName): by its provider/model id with Model IDs as names
// on, as the agents' lists name it (#8645).
func (a *Agent) Picks(f Field, cur map[string]string) []Option {
	// a field typed in (Codex's account name) offers none
	if f.Options == nil {
		return nil
	}
	opts := shownLabels(f.Options(cur))
	if !provider.OwnModelsLeftOut(a.ListsFor()) || !slices.ContainsFunc(opts, func(o Option) bool { return o.Ref != "" }) {
		return opts
	}
	return slices.DeleteFunc(slices.Clone(opts), func(o Option) bool { return Own(o) && o.Value != cur[f.Key] })
}

// shownLabels is opts with each of magpie's models (Ref) labelled by
// provider.ShownName; opts itself, which a field may share, when that
// changes nothing.
func shownLabels(opts []Option) []Option {
	s := settings.Shared()
	if !s.IDNames {
		return opts
	}
	var out []Option
	for i, o := range opts {
		if o.Ref == "" {
			continue
		}
		if l := provider.ShownName(&s, o.Ref, o.Label); l != o.Label {
			if out == nil {
				out = slices.Clone(opts)
			}
			out[i].Label = l
		}
	}
	if out == nil {
		return opts
	}
	return out
}

// Own reports whether o is a model the agent reaches on its own, not one of
// magpie's catalog: what Picks leaves out on the user's word. One magpie's
// list shows the agent too (Served) is the list's to show or not.
func Own(o Option) bool { return o.Ref == "" && o.Value != "" && !o.Served }

// OwnModels reports whether one of a's pickers that picks among magpie's
// catalog offers models of the agent's own too, which Picks can leave out.
func (a *Agent) OwnModels(cur map[string]string) bool {
	for _, f := range a.Fields {
		if f.Options == nil {
			continue
		}
		opts := f.Options(cur)
		if slices.ContainsFunc(opts, func(o Option) bool { return o.Ref != "" }) && slices.ContainsFunc(opts, Own) {
			return true
		}
	}
	return false
}

// Detected returns the agents present on this machine, in display order.
func Detected() []*Agent { return DetectedIn(All()) }

// DetectedIn is Detected among all, a list of All() the caller has built
// already: a page that lists the agents and looks them up by name builds
// All once, not once for each.
func DetectedIn(all []*Agent) []*Agent {
	var out []*Agent
	for i, r := range detectedAnswers(all) {
		if a := all[i]; r.ok && !a.Nested {
			out = append(out, a)
		}
	}
	return out
}

// Find resolves a user-typed name (id, alias, or unique prefix).
func Find(q string) (*Agent, error) { return FindIn(All(), q) }

// FindIn is Find among all, a list of All() the caller has built already.
func FindIn(all []*Agent, q string) (*Agent, error) {
	q = strings.ToLower(strings.TrimSpace(q))
	var prefix []*Agent
	for _, a := range all {
		if strings.EqualFold(a.ID, q) { // codex@wsl:Ubuntu
			return a, nil
		}
		for _, al := range a.Aliases {
			if al == q {
				return a, nil
			}
		}
		if strings.HasPrefix(a.ID, q) || strings.HasPrefix(strings.ToLower(a.Name), q) {
			prefix = append(prefix, a)
		}
	}
	switch len(prefix) {
	case 1:
		return prefix[0], nil
	case 0:
		return nil, fmt.Errorf("unknown agent %q (try: %s)", q, strings.Join(ids(all), ", "))
	}
	return nil, fmt.Errorf("%q is ambiguous: %s", q, strings.Join(ids(prefix), ", "))
}

func ids(as []*Agent) []string {
	s := make([]string, len(as))
	for i, a := range as {
		s[i] = a.ID
	}
	sort.Strings(s)
	return s
}

// Spell puts a value typed for field key the way this agent spells it: a
// catalog model is "copilot/gpt-6" in some agents and "magpie/copilot/gpt-6"
// in others, and either is taken in both. A value the picker offers as is
// stays, and so does one it doesn't know (a model the agent reaches on its
// own that isn't listed); a "magpie/…" value the catalog doesn't have is an
// error rather than a model the agent would ask its own vendor for, and so
// is one of magpie's the agent isn't shown (notOffered). The
// agent's suffix after the model (SplitSuffix) stays as typed, and so does
// a list of models, the user's own.
func (a *Agent) Spell(key, v string) (string, error) {
	f := a.Field(key)
	if f == nil || f.Options == nil || v == "" {
		return v, nil
	}
	model, suffix, one := a.split(v)
	if !one {
		return v, nil
	}
	opts := f.Options(a.Values())
	for _, o := range opts {
		if o.Value == model {
			return v, nil
		}
	}
	ref, prefixed := strings.CutPrefix(model, magpieID+"/")
	// a provider renamed since (a profile saved before) is the same one
	refs := []string{ref}
	if r := provider.RenamedRef(ref); r != ref {
		refs = append(refs, r)
	}
	// a found group by its id before (group/auto-<slug>) is its auto/<model>
	if r := provider.PublicRef(ref); r != ref {
		refs = append(refs, r)
	}
	for _, r := range refs {
		for _, o := range opts {
			if o.Ref != "" && o.Ref == r {
				return o.Value + suffix, nil
			}
		}
	}
	if prefixed {
		return "", fmt.Errorf("%s isn't a model in magpie's catalog (magpie models lists them)", ref)
	}
	if err := a.notOffered(ref, opts); err != nil {
		return "", err
	}
	return v, nil
}

// Offers says whether v is a value field key's list offers: one of its
// options by value, or one of magpie's models by id as Spell takes them
// (magpie/…, a renamed provider's, a found group's id before), the agent's
// suffix after it aside. A field with no list offers anything. The CLI's
// bare `magpie <agent> <word>` sets only what this offers, so a word meant
// as a command (`magpie codex provider`, #10923) changes nothing.
func (a *Agent) Offers(key, v string) bool {
	f := a.Field(key)
	if f == nil || f.Options == nil || v == "" {
		return true
	}
	model, _, one := a.split(v)
	if !one {
		return true
	}
	ref, _ := strings.CutPrefix(model, magpieID+"/")
	ids := []string{ref, provider.RenamedRef(ref), provider.PublicRef(ref)}
	return slices.ContainsFunc(f.Options(a.Values()), func(o Option) bool {
		return o.Value == model || o.Ref != "" && slices.Contains(ids, o.Ref)
	})
}

// notOffered refuses a value that names one of magpie's models, or one of
// its providers or routing groups, that the agent isn't shown: kept from
// the agent (magpie visible, a model not ticked for it) or not on its
// provider's list yet (a remote magpie's group added there since the list
// was fetched). Taken as the agent's own, Pi read remote/group/smart as
// its own provider "remote" and model "group/smart", and was taken out of
// magpie for a provider it doesn't have (#2376). A provider id the agent's
// own models go by too (openai/… in Pi) stays the agent's.
func (a *Agent) notOffered(ref string, opts []Option) error {
	pid, model, ok := strings.Cut(ref, "/")
	if !ok || pid == "" || model == "" {
		return nil
	}
	if slices.ContainsFunc(opts, func(o Option) bool { return Own(o) && strings.HasPrefix(o.Value, pid+"/") }) {
		return nil
	}
	ids := []string{ref, provider.RenamedRef(ref), provider.PublicRef(ref)}
	shown, _ := provider.CatalogFor(a.ListsFor())
	if slices.ContainsFunc(shown, func(e provider.Entry) bool { return slices.Contains(ids, e.ID) }) {
		return nil // shown the agent: a field may offer fewer (Claude Desktop's tiers)
	}
	every := provider.AgentsOff()
	for _, e := range provider.Catalog() {
		if slices.Contains(ids, e.ID) && every[e.ID] {
			return fmt.Errorf("%s is turned off for agents on magpie's Gateway page, so %s isn't shown it: turn it back on there, or pick a routing group it is in", ref, a.Name)
		}
		if slices.Contains(ids, e.ID) {
			return fmt.Errorf("%s is one of magpie's models, but %s isn't shown it: magpie models %s says why, and magpie visible %s all shows it every model", ref, a.Name, a.ID, a.ID)
		}
	}
	if pid+"/" == provider.GroupPrefix || provider.IsGroupRef(ref) {
		return fmt.Errorf("magpie has no routing group %s (magpie models lists them)", ref)
	}
	if p, err := provider.Find(pid); err == nil && (p.ID == pid || slices.Contains(p.Was, pid)) {
		return fmt.Errorf("%s's model list has no %s: magpie provider refresh %s fetches the list again (or add the model to it in its editor), and magpie models %s lists what %s is shown", p.ID, model, p.ID, a.ID, a.Name)
	}
	return nil
}

// split is v as the model the picker offers and the agent's suffix after
// it (SplitSuffix), one false for a list of models; the whole of v for an
// agent without one.
func (a *Agent) split(v string) (model, suffix string, one bool) {
	if a.SplitSuffix == nil {
		return v, "", true
	}
	return a.SplitSuffix(v)
}

// atomic makes each of an agent's field sets, and its Sync, one edit of the
// files at paths: one that fails part way puts them all back as they were,
// rather than leaving, say, Codex's config.toml with magpie's provider table
// written but its model not (#253).
func atomic(a *Agent, paths ...string) *Agent {
	a.files = paths
	for i := range a.Fields {
		if set := a.Fields[i].Set; set != nil {
			a.Fields[i].Set = func(v string) error {
				return edit.Atomically(func() error { return set(v) }, paths...)
			}
		}
		if back := a.Fields[i].Back; back != nil {
			a.Fields[i].Back = func(v string) error {
				return edit.Atomically(func() error { return back(v) }, paths...)
			}
		}
	}
	if sync := a.Sync; sync != nil {
		a.Sync = func() error { return edit.Atomically(sync, paths...) }
	}
	if follow := a.Follow; follow != nil {
		a.Follow = func() error { return edit.Atomically(follow, paths...) }
	}
	if unwire := a.Unwire; unwire != nil {
		a.Unwire = func() error { return edit.Atomically(unwire, paths...) }
	}
	return a
}
