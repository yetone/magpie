package gui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/middleware"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// groupsJSON is what the Routing view manages: the routing groups, the
// models they can be made of, and each provider with several keys or
// accounts on — which any of its models routes over already.
type groupsJSON struct {
	Groups []groupJSON `json:"groups"`
	Models []modelRef  `json:"models"`
	Pools  []poolJSON  `json:"pools"`
	// Deciders: the decision providers' models (Jev), which may only be a
	// group's classifier
	Deciders []modelRef `json:"deciders"`
	// Decisions: the OpenAI keys' Decisions models ticked in their
	// editors (provider.OpenAIDeciders; new_niu_ma on X), which a
	// classifier picker offers under System One beside Deciders: asked
	// at OpenAI's Decisions API there. Apart from Deciders, as these
	// providers chat too: a member picker reads a Decider as one that
	// doesn't
	Decisions []modelRef `json:"decisions"`
	// Drawers: the providers' image models (gateway.OfferedDrawers) not
	// among Models, which a group may hold to draw with at the images API
	// (jzw690 on X); agents are never offered them for a conversation
	Drawers []modelRef `json:"drawers"`
	// Media: the providers' video, embedding, rerank, speech and
	// transcription models (gateway.MediaModels) not among Models or
	// Drawers, each with what it is for in Makes or Serves. A group may
	// hold them, each asked at its own API; agents are never offered them
	// (cheez_ai on X)
	Media []modelRef `json:"media"`
	// Found: magpie finds groups on its own (provider.AutoGroupsOn)
	Found bool `json:"found"`
	// OfOne: a model one provider alone serves is a found group too
	// (provider.AutoGroupsOfOneOn), set under the page's Advanced
	OfOne bool `json:"ofOne"`
	// Skip: the providers kept out of found groups, by id
	// (provider.AutoGroupSkip); Skippable: those that can be, each a
	// provider ready to serve, switched off or not, and one in Skip that
	// is no more, so it can be let back in
	Skip      []string        `json:"skip"`
	Skippable []skippableJSON `json:"skippable"`
	// Moved: the agents turning found groups off moved off one of them,
	// to its model from one provider (agent.Reseat)
	Moved []agent.Move `json:"moved,omitempty"`
	// Templates: groups for common needs made of the user's own models,
	// which the page adds in a click (provider.Templates)
	Templates []provider.Template `json:"templates"`
	// Clock: this computer's time zone, which the gateway reads a rule's
	// hours on when they name no zone of their own; the page tells a rule's
	// zone beside its hours when the two differ (gaubeebangeel on X: magpie
	// on a server in UTC, its user in Beijing)
	Clock clockJSON `json:"clock"`
	// Shared: share's answer, the group as text to paste into another
	// magpie (provider.ShareGroup)
	Shared string `json:"shared,omitempty"`
	// Imported: import's answer, the group added and what of the text
	// this magpie has none of (provider.ImportGroup)
	Imported *provider.Imported `json:"imported,omitempty"`
	// Published: publish's answer, the group's link on usemagpie.ai
	// (groupshare.Publish)
	Published *groupshare.Mine `json:"published,omitempty"`
	// Links: the groups the user shared on usemagpie.ai, by id here; From:
	// those imported from one there, the shared group's id and version
	Links map[string]linkJSON        `json:"links"`
	From  map[string]groupshare.From `json:"from"`
	// Accounts: by provider id, the accounts and keys a group may be held
	// to (Group.Accounts), as a gateway key's list has them (#905): each
	// provider with more than one, or one a group names already
	Accounts map[string][]keyModelJSON `json:"accounts"`
	// GatewayKeys: the gateway keys a group may be bound to (Group.Keys),
	// each a key of the user's that may ask for models: one issued under
	// another follows its issuer, and a read-only or browser key asks for
	// none
	GatewayKeys []groupKeyJSON `json:"gatewayKeys"`
	// Defaults: what every group follows when it sets no value of its own
	// (settings.GroupSink, GroupFirstToken, GroupPatience), and how a new
	// one starts masked (RedactNewGroups)
	Defaults groupDefaultsJSON `json:"defaults"`
	// JSRoutings: the routings JS gateway plugins serve now, as in the
	// state, read again each time the page is shown: one installed since
	// the state was read is offered at once (guhailin3 on X)
	JSRoutings []middleware.Routing `json:"jsRoutings"`
	// Names: how many models and groups the agents' lists show by each
	// name (provider.NamesListed), so the editor's "Agents' lists show"
	// says the "· routing group" a group named as a model keeps under Off
	Names map[string]provider.NameCount `json:"names"`
	// SuggestedClassifier: the default lightweight classifier auto-picked
	// when creating or switching to a Dynamic routing group
	SuggestedClassifier string `json:"suggestedClassifier,omitempty"`
}

type groupKeyJSON struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Masked string `json:"masked,omitempty"`
	Off    bool   `json:"off,omitempty"`
}

// groupKeys is groupsJSON's GatewayKeys: nil (null) when the keys can't
// be read, so the page doesn't take a bound key for one deleted.
func groupKeys() []groupKeyJSON {
	keys, err := access.List()
	if err != nil {
		return nil
	}
	out := []groupKeyJSON{}
	for _, k := range keys {
		if k.Issuer != "" || k.Browser || k.ReadOnly {
			continue
		}
		out = append(out, groupKeyJSON{ID: k.ID, Name: k.Name, Masked: k.Masked, Off: k.Off})
	}
	return out
}

type groupDefaultsJSON struct {
	Sink       bool `json:"sink"`
	FirstToken int  `json:"firstToken"`
	Patience   int  `json:"patience"`
	Redact     bool `json:"redact"`
}

type skippableJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"` // the provider's logo, for its row and chip
}

// linkJSON is a shared group, and what its share sheet opens with.
type linkJSON struct {
	groupshare.Mine
	Opens groupshare.Meta `json:"opens"`
}

type groupJSON struct {
	provider.Group
	Ready bool         `json:"ready"` // a member is: agents can pick it
	Info  []memberJSON `json:"memberInfo"`
	// Holds: the groups in it, at any depth — none of which can have it in
	// turn
	Holds []string `json:"holds"`
	// Offers: the reasoning levels agents are offered for it; Shared: those
	// its members have in common, which it offers unless it names its own
	Offers []string `json:"offers"`
	Shared []string `json:"shared"`
	// Picked: the member a manual group sends every request to
	Picked string `json:"picked,omitempty"`
	// Windows: the context windows of the models requests to it reach,
	// smallest first, as the gateway counts them (provider.MemberWindows):
	// none switched off in it, nor a model or provider turned off. Its
	// editor reads them for a group that is a member of another, whose
	// smallest is that of every model reached through it (GokoShiki on
	// Discord)
	Windows []int `json:"windows,omitempty"`
	// Patterns: its patterns, each with how many models it matches now
	// (#766), so one that matches nothing is said on its card
	Patterns []provider.PatternHit `json:"patterns"`
	// Decides: it is a group of decision models, asked at /v1/systemone
	// and by a group's classifier, never by an agent
	Decides bool `json:"decides,omitempty"`
	// Ref: the id agents pick it by (provider.Group.Ref): auto/<model> for
	// a group magpie found, group/<listed> for one the user listed by a
	// name of their own (ListedAs), group/<id> for any other
	Ref string `json:"ref"`
	// ClassifierFailed: its classifier couldn't say the last time this
	// group asked it, and why (gateway.GroupClassifierFailure), which its
	// card says (#1929): otherwise only each request's details did
	ClassifierFailed *classifierFailedJSON `json:"classifierFailed,omitempty"`
	// Deciding: how long its classifier kept its turns waiting over the
	// last 7 days (gateway.GroupDeciding), which its card says beside
	// what routing saved
	Deciding *gateway.Deciding `json:"deciding,omitempty"`
	// Corrections: each member's turns over the last 7 days and how many
	// the user's next message said went wrong (gateway.GroupCorrections),
	// which its card says beside what routing saved
	Corrections []gateway.Corrected `json:"corrections,omitempty"`
	// Moves: how its turns moved between members within them over the
	// last 7 days (gateway.GroupMoves), which its card says beside what
	// routing saved
	Moves *gateway.Moves `json:"moves,omitempty"`
	// Refind: a group magpie found that the user changed, which magpie
	// still finds, so its menu can give it back to magpie
	// (provider.RefindGroup)
	Refind bool `json:"refind,omitempty"`
	// DynamicLanes: live virtual tier leaders (Frontier / Workhorse / Fast)
	// compiled dry-run for a Dynamic routing group's card
	DynamicLanes *gateway.DynamicLanesSnapshot `json:"dynamicLanes,omitempty"`
}

type classifierFailedJSON struct {
	Error string    `json:"error"`
	At    time.Time `json:"at"`
}

// classifierFailure is gateway.GroupClassifierFailure, which a test stands
// in for
var classifierFailure = gateway.GroupClassifierFailure

// groupDeciding is gateway.GroupDeciding, which a test stands in for
var groupDeciding = gateway.GroupDeciding

// groupCorrections is gateway.GroupCorrections, which a test stands in for
var groupCorrections = gateway.GroupCorrections

// offWhy is why p, which a member names, takes no request
// (Provider.On), as the Routing page says it: "off", switched off in
// Providers; "unready", not set up (no key or sign-in, a Vertex project
// missing); "kept", its accounts kept to its agent's own sign-in
// (Provider.KeptToAgent, "Only switch agy's sign-in"; agent names that
// agent), whose switch in Providers stays on; "self", a Remote magpie that
// is this one (Provider.SelfLeftOut). Kelen_Yc on X saw an Antigravity CLI
// member said as switched off while its switch was on and it had allowance.
func offWhy(p provider.Provider) (why, agent string) {
	switch {
	case p.Off:
		return "off", ""
	case !p.Ready():
		return "unready", ""
	case p.KeptToAgent():
		return "kept", p.KeptAgentName()
	case p.SelfLeftOut():
		return "self", ""
	}
	return "off", ""
}

// groupMoves is gateway.GroupMoves, which a test stands in for
var groupMoves = gateway.GroupMoves

type memberJSON struct {
	ID       string `json:"id"`
	Ready    bool   `json:"ready"`
	Provider string `json:"provider,omitempty"`
	Name     string `json:"name,omitempty"` // the provider's
	Icon     string `json:"icon,omitempty"`
	Model    string `json:"model,omitempty"` // what the vendor is asked for
	On       int    `json:"on"`              // its keys or accounts on
	Group    bool   `json:"group,omitempty"` // a routing group in the group; Name is its
	// ProviderOff: its provider takes no request, so the group skips it
	// until it does; Provider, Name, Icon and Model are still said, and
	// OffWhy why (offWhy), KeptTo the agent when that is "kept"
	ProviderOff bool   `json:"providerOff,omitempty"`
	OffWhy      string `json:"offWhy,omitempty"`
	KeptTo      string `json:"keptTo,omitempty"`
	// Makes is what its model makes when that is images or videos and no
	// chat (provider.MakesOnly): "image" or "video". A chat sent to the
	// group never reaches it, which the Routing page says on its row.
	Makes string `json:"makes,omitempty"`
	// Serves is the API that is no chat its model is made for, when it
	// makes no images or videos: catalog.ServesEmbedding, ServesRerank,
	// ServesSpeech or ServesTranscription (gateway.MediaMember).
	Serves string `json:"serves,omitempty"`
	// Decides is true when this member is a decision model (System One /
	// Decisions API), kept on memberInfo so a member whose provider is
	// switched off or whose model is unexposed is still recognised as a
	// decider by the Routing page's editor (#10483).
	Decides bool `json:"decides,omitempty"`
	// Of is the model's id without the effort the member is fixed at, and
	// Effort that effort ("provider/model:low"); "" for one without
	Of     string `json:"of,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Account is the one account or key the member is sent on,
	// "<provider>/<id>" as Accounts has them ("provider/model#<id>",
	// EastonXvii on X); "" for every one the group allows
	Account string `json:"account,omitempty"`
	// Cards, on a member a Remote magpie serves, is the id here of the
	// cards of the provider serving it there (provider.RemoteCardOf,
	// "office/codex"), which the Routing page draws its plan bar from as
	// it does a provider's own (baranwang on X); "" for any other member
	Cards string `json:"cards,omitempty"`
	// Billing is how its provider bills: plan, payg or mixed, "" when
	// unknown (provider.BillingKind; EV_John_Liu on X)
	Billing string `json:"billing,omitempty"`
	// Fast: the group sends it in its vendor's fast mode; CanFast: its
	// model has one (provider.CanFast)
	Fast    bool `json:"fast,omitempty"`
	CanFast bool `json:"canFast,omitempty"`
	// FastExtra: that fast mode is a Claude account's, billed by
	// Anthropic as extra usage (provider.FastExtra, k0255947 on X)
	FastExtra bool `json:"fastExtra,omitempty"`
	// Ultra: it is sent in the faster mode still; UltraOK: an account
	// offers one (provider.UltraOn, kdajenks on X)
	Ultra   bool `json:"ultra,omitempty"`
	UltraOK bool `json:"ultraOK,omitempty"`
	// OwnFast: that fast mode is asked of a provider the user added by its
	// address, which may or may not serve it (provider.OwnFast, #1615)
	OwnFast bool `json:"ownFast,omitempty"`
	// ModelTest is why its model can't be sent a test request of its own,
	// as its provider says it (provider.ModelTest): "decide" for a decision
	// API whose models are tested as one endpoint, "own-api" for a sign-in
	// reached through its agent's own API. "" when it can be tested, which
	// is what the row's Test reads.
	ModelTest string `json:"modelTest,omitempty"`
	// Efforts: the reasoning levels this member is offered. A model's own,
	// or — a member that is itself a group — the levels it passes on to
	// agents, which are the ones every model in it has (provider.groupEntries).
	// The editor says them in the same chips a model's row does (modelInfo).
	Efforts []string `json:"efforts,omitempty"`
	// what a rule may send it: the tokens it takes, when known, and images
	Context int  `json:"context,omitempty"`
	Images  bool `json:"images,omitempty"`
	// ImagesUnknown: nothing was read of its images either way, so it counts
	// text-only for a describer (gateway.blindTo) without its list having
	// said it takes none. Sent only when true: a model magpie has an answer
	// for carries no such key, which is what the page reads as known (its
	// own `images` decides then). Named apart from the Gateway page's
	// `imageSet`, which means the user answered for the model themselves
	ImagesUnknown bool `json:"imagesUnknown,omitempty"`
	// Inputs: video and audio, when its source lists them (mediaInputs of
	// provider.Entry.Inputs; a group in the group's, any one of its
	// models'), which the editor's chips say beside its images
	Inputs []string `json:"inputs,omitempty"`
	// Free: Free first and Cheapest first count it as costing nothing
	// (provider.FreeModel): its provider is the user's Free for me, or its
	// vendor serves it free. The Routing page tags it (jiabubu on Discord)
	Free bool `json:"free,omitempty"`
}

type modelRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	PName    string `json:"providerName"`
	Icon     string `json:"icon,omitempty"`
	// Icons: a routing group's providers' icons, stacked in the model
	// picker as the Agents page stacks them
	Icons   []string `json:"icons,omitempty"`
	Context int      `json:"context,omitempty"` // the tokens it takes, when known
	// Efforts: the model's reasoning levels, when known — those a group's
	// member of it may be fixed at
	Efforts []string `json:"efforts,omitempty"`
	// CanFast: a group's member of it may be sent in its vendor's fast
	// mode (provider.CanFast); FastExtra: a Claude account's, billed by
	// Anthropic as extra usage (provider.FastExtra)
	CanFast   bool `json:"canFast,omitempty"`
	FastExtra bool `json:"fastExtra,omitempty"`
	// UltraOK: an account serves it Ultrafast (provider.UltraOn), so a
	// member of it may be sent so
	UltraOK bool `json:"ultraOK,omitempty"`
	// OwnFast: asked of a provider the user added by its address, which may
	// or may not serve it (provider.OwnFast, #1615)
	OwnFast bool `json:"ownFast,omitempty"`
	// ModelTest is why it can't be sent a test request of its own, as its
	// provider says it (provider.ModelTest), so a member added to a group
	// not saved yet is tested as one of a saved group is. "" when it can
	ModelTest string `json:"modelTest,omitempty"`
	// Images: agents are told it takes images (provider.Entry.Images); a
	// group's editor says of each member what it says of it (#756).
	// ImagesUnknown: nothing was read of it either way (imagesUnknown),
	// sent only when true
	Images        bool `json:"images,omitempty"`
	ImagesUnknown bool `json:"imagesUnknown,omitempty"`
	// Inputs: video and audio, when its source lists them (mediaInputs)
	Inputs []string `json:"inputs,omitempty"`
	// Sub: a subscription account serves it (Provider.Account), so a
	// group's classifier set to it asks that subscription at every turn,
	// which the Routing page says (#1839)
	Sub bool `json:"sub,omitempty"`
	// VendorPicks: an image model whose vendor picks the model itself,
	// whichever is named (a ChatGPT account's, #1865), which Settings ›
	// Images says
	VendorPicks bool `json:"vendorPicks,omitempty"`
	// Free: it costs its subscription nothing (the vendor's word); Zero: its
	// provider lists it at $0 (provider.PricedFree). The add-a-model picker
	// says free by either (jiangguochao666 on X)
	Free bool `json:"free,omitempty"`
	Zero bool `json:"zero,omitempty"`
	// Released is the day it came out (provider.Entry.ReleaseDate): the
	// Routing page's pickers offer each provider's newest first (elis_pina
	// on X); "" when nothing dates it
	Released string `json:"released,omitempty"`
	// Makes: "image" or "video" for a model that makes those and no chat
	// (provider.MakesOnly), which a group's chats never reach
	Makes string `json:"makes,omitempty"`
	// Serves: the API that is no chat the model is made for, one of Media
	// or one listed to chat with that the user marked so
	// (provider.ServesOnly), as memberJSON.Serves says it of a member
	Serves string `json:"serves,omitempty"`
}

// shownRefs names each of rs as magpie's own pickers name it
// (provider.ShownName): by its provider/model id with Model IDs as names
// on, as the agents' lists name it (#8645).
func shownRefs(s settings.Settings, rs []modelRef) {
	if !s.IDNames {
		return
	}
	for i := range rs {
		rs[i].Name = provider.ShownName(&s, rs[i].ID, rs[i].Name)
	}
}

// servedRef is a served model as the Routing page lists it
func servedRef(e provider.Entry, s settings.Settings) modelRef {
	return modelRef{Free: e.Free, Zero: !e.Free && e.Provider.PricedFree(&s, e.Model), ID: e.ID, Name: e.Name, Provider: e.Provider.ID, PName: e.Provider.Shown(), Icon: e.Provider.Icon, Context: e.Context, Efforts: e.Efforts, CanFast: provider.CanFast(*e.Provider, e.Model), FastExtra: provider.FastExtra(*e.Provider, e.Model), OwnFast: provider.OwnFast(*e.Provider, e.Model), Images: seesImages(e), ImagesUnknown: imagesUnknown(e), Inputs: mediaInputs(e.Inputs), Sub: e.Provider.Account != nil, Released: e.ReleaseDate()}
}

type poolJSON struct {
	Provider string   `json:"provider"`
	Name     string   `json:"name"`
	Icon     string   `json:"icon,omitempty"`
	Kind     string   `json:"kind"` // "account" or "key"
	Who      []string `json:"who"`
	Own      []bool   `json:"own,omitempty"` // which of Who the user named: no account to hide
	Routing  string   `json:"routing"`
	Affinity string   `json:"affinity"`
	Sink     bool     `json:"sink,omitempty"` // provider.Provider.Sink
	// Protocol: the one its keys are made for, when the provider's keys are
	// made for more than one — each protocol's keys are a pool of their own
	Protocol provider.Protocol `json:"protocol,omitempty"`
}

// seesImages is whether agents are told the model takes images: its list
// says so, and nothing said otherwise (provider.Entry).
func seesImages(e provider.Entry) bool { return e.Images && (e.ImageInput == nil || *e.ImageInput) }

// sightRef is e as a picker of models that see lists it, false for one that
// isn't to be offered: it takes no images, or its provider isn't set up.
func sightRef(e provider.Entry) (modelRef, bool) {
	if !seesImages(e) || e.Group == "" && !e.Provider.Ready() {
		return modelRef{}, false
	}
	m := modelRef{ID: e.ID, Name: e.Name, Provider: e.Provider.ID, PName: e.Provider.Shown(), Icon: e.Provider.Icon}
	if e.Group != "" {
		m.Provider, m.PName = "", e.Group
	}
	return m, true
}

// imagesUnknown is whether nothing was read of the model's images either way:
// no list said so, and what magpie reads of it doesn't say it sees. Such a
// model counts text-only for a describer (gateway.blindTo), which is not its
// list saying it takes none, and the page says unknown rather than text-only.
func imagesUnknown(e provider.Entry) bool { return e.ImageInput == nil && !e.Images }

// onOf is who a provider's requests spread over: its accounts, by the
// name the user gave each (provider.AccountShown), or keys.
func onOf(p provider.Provider) (kind string, who []string) {
	if p.Account != nil {
		who = append(who, p.AccountShown(p.Account.User))
		for _, q := range p.AlsoOn() {
			who = append(who, p.AccountShown(q.Account.User))
		}
		return "account", who
	}
	for _, k := range p.KeysOn() {
		who = append(who, provider.KeyShown(k.Name, k.Key))
	}
	return "key", who
}

// ownOn is which of onOf's accounts go by a name the user gave: that is
// theirs to read, where an account's own name is one "Hide accounts" hides
// (noteAccounts in app.js, #2462).
func ownOn(p provider.Provider) []bool {
	own := []bool{p.AccountName(p.Account.User) != ""}
	for _, q := range p.AlsoOn() {
		own = append(own, p.AccountName(q.Account.User) != "")
	}
	return own
}

// keyPools is a provider's keys by the protocol they're made for, as the
// gateway routes over them: keys made for different protocols are not one
// pool (gateway.perKeyOf).
func keyPools(p provider.Provider) []poolJSON {
	var out []poolJSON
	at := map[provider.Protocol]int{}
	for _, k := range p.KeysOn() {
		if on := p.WithKey(k); len(on.Speaks()) == 0 {
			continue // made for a protocol this provider has no endpoint for
		}
		i, ok := at[k.Protocol]
		if !ok {
			i = len(out)
			at[k.Protocol] = i
			out = append(out, poolJSON{Protocol: k.Protocol})
		}
		out[i].Who = append(out[i].Who, provider.KeyShown(k.Name, k.Key))
	}
	return out
}

// clockJSON is a computer's time zone: its IANA name when it has one,
// and how far ahead of UTC it is now, in seconds.
type clockJSON struct {
	Zone   string `json:"zone,omitempty"`
	Offset int    `json:"offset"`
}

// groupAccounts is groupsJSON's Accounts: the accounts and keys of each
// provider with more than one, which a group may be held to some of, and
// of each one a group in gs names already, so its choice can be undone.
func groupAccounts(gs []provider.Group) map[string][]keyModelJSON {
	named := map[string]bool{}
	for _, g := range gs {
		for _, a := range g.Accounts {
			if pid, _, ok := strings.Cut(a, "/"); ok {
				named[strings.ToLower(pid)] = true
			}
		}
		for _, m := range g.Members {
			// a member on an account of its own (EastonXvii on X)
			if _, acct := provider.MemberAccount(m); acct != "" {
				if pid, _, ok := strings.Cut(m, "/"); ok {
					named[strings.ToLower(pid)] = true
				}
			}
		}
	}
	out := map[string][]keyModelJSON{}
	for _, p := range provider.All() {
		refs := p.AccountIDs()
		if len(refs) < 2 && !named[strings.ToLower(p.ID)] {
			continue
		}
		for _, a := range refs {
			out[p.ID] = append(out[p.ID], groupAccount(p, a))
		}
	}
	return out
}

// groupAccount is p's account or key a as groupAccounts lists it: its
// User as its plan card names it, which the Routing page ties the card to
// it by (abcd___1 on Discord)
func groupAccount(p provider.Provider, a provider.AccountRef) keyModelJSON {
	return keyModelJSON{ID: p.ID + "/" + a.ID, Name: a.Shown(p), Provider: p.ID, ProviderName: cmp.Or(p.Shown(), p.ID), Account: !a.Key, Key: a.Key, Plan: a.Plan, User: a.User}
}

func groupsState() groupsJSON {
	_, offset := time.Now().Zone()
	out := groupsJSON{Groups: []groupJSON{}, Models: []modelRef{}, Pools: []poolJSON{}, Deciders: []modelRef{}, Decisions: []modelRef{}, Drawers: []modelRef{}, Media: []modelRef{}, Found: provider.AutoGroupsOn(), OfOne: provider.AutoGroupsOfOneOn(), Templates: provider.Templates(),
		Clock: clockJSON{Zone: provider.LocalZone(), Offset: offset}}
	out.JSRoutings = middleware.Routings()
	out.Names = provider.NamesListed("")
	out.SuggestedClassifier = provider.SuggestedClassifier("")
	out.Links, out.From = map[string]linkJSON{}, groupshare.Sources()
	links := groupshare.Shared()
	def := settings.Load()
	out.Defaults = groupDefaultsJSON{Sink: def.GroupSink, FirstToken: def.GroupFirstToken, Patience: def.GroupPatience, Redact: def.RedactNewGroups}
	for i := range out.Templates {
		if out.Templates[i].Group.Members == nil {
			out.Templates[i].Group.Members = []string{} // one that can't be made has none
		}
	}
	// ModelTest read once for each provider: the page says why a member's
	// model can't be tested on its own, on every one of its rows, and tests
	// a model of a group not saved yet from the models list too (#4540)
	tests := map[string]string{}
	testWhy := func(p provider.Provider) string {
		if why, ok := tests[p.ID]; ok {
			return why
		}
		why := p.ModelTest()
		tests[p.ID] = why
		return why
	}
	// a decision model is asked a System One question where its API takes
	// one (AsksDecideModels), as the Providers page's chip tests it, even
	// on a provider whose other models are chats
	testWhyOf := func(p provider.Provider, model string) string {
		if p.DecidesModel(model) {
			if p.AsksDecideModels() {
				return ""
			}
			return "decide"
		}
		return testWhy(p)
	}
	// whether a member's model is free, read from its provider's list built
	// once for every member of that provider (FreeModels): FreeModel built
	// the whole list again for each, 15.6 MB of the 21.3 MB a load of the
	// Routing page allocated with 20 groups of 49 members
	type freeKey struct {
		id   string
		acct *provider.Account
	}
	frees := map[freeKey]func(string) bool{}
	freeOf := func(p provider.Provider, model string) bool {
		k := freeKey{p.ID, p.Account}
		f := frees[k]
		if f == nil {
			f = p.FreeModels()
			frees[k] = f
		}
		return f(model)
	}
	// the models the groups name: a drawing model one names is listed
	// whatever its editor hides
	named, all := map[string]bool{}, provider.Groups()
	for _, g := range all {
		for _, m := range g.Members {
			named[m] = true
		}
		for _, c := range g.Classifiers() {
			named[c] = true
		}
	}
	out.Deciders = deciderRefs(testWhyOf)
	out.Decisions = decisionRefs()
	out.Accounts = groupAccounts(all)
	out.GatewayKeys = groupKeys()
	served := provider.Served()
	chat := map[string]bool{}
	set := settings.Shared() // the prices the user set, for each model's free tag
	ultra := lazy.Value(provider.UltraModels)
	for _, e := range served {
		if e.Group == "" {
			chat[e.ID] = true
			ref := servedRef(e, set)
			ref.UltraOK = ref.CanFast && provider.UltraOn(*e.Provider, e.Model, ultra())
			ref.ModelTest = testWhyOf(*e.Provider, e.Model)
			outs := e.Outputs
			if outs == nil {
				outs = []string{} // a chat entry: its fetched row isn't read again
			}
			if ref.Makes = provider.MakesOnly(*e.Provider, e.Model, outs); ref.Makes == "" {
				ref.Serves = provider.ServesOnly(*e.Provider, e.Model, true)
			}
			out.Models = append(out.Models, ref)
		}
	}
	// the models of the APIs that are no chat: those that draw, make
	// videos, embed, rank, speak or transcribe, as those APIs read them
	// (gateway.MediaModels), less those disabled in Settings › Models,
	// which every route refuses, and those unticked in their provider's
	// editor, but one a group names already, so its card still reads it.
	// draws: every image model, an unticked one included, which draws all
	// the same. It holds each provider by address: held by value, a
	// provider was copied to the heap for each of its image models, 5 MB
	// of what 16 GUI polls allocated in a sandbox
	draws, byID := map[string]*provider.Provider{}, map[string]*provider.Provider{}
	ps := provider.All()
	for i := range ps {
		byID[ps[i].ID] = &ps[i]
	}
	for _, m := range gateway.MediaModels() {
		p := byID[m.Provider]
		if p == nil {
			continue // removed since the list was kept
		}
		if m.Kind == provider.KindImage {
			draws[m.ID] = p
		}
		if chat[m.ID] || m.Disabled || m.Unticked && !named[m.ID] {
			continue
		}
		ref := modelRef{ID: m.ID, Name: m.Name, Provider: p.ID, PName: p.Shown(), Icon: p.Icon, ModelTest: testWhy(*p), Released: m.Released}
		switch m.Kind {
		case provider.KindImage:
			ref.VendorPicks = gateway.VendorPicksDrawer(*p)
			out.Drawers = append(out.Drawers, ref)
			continue
		case provider.KindVideo:
			ref.Makes = m.Kind
		default:
			ref.Serves = m.Kind
		}
		out.Media = append(out.Media, ref)
	}
	shownRefs(set, out.Models)
	shownRefs(set, out.Deciders)
	shownRefs(set, out.Decisions)
	shownRefs(set, out.Drawers)
	shownRefs(set, out.Media)
	// every provider's models read once for the groups, not once a group
	// (#1762)
	find := provider.GroupFinder()
	refind := provider.FoundChanged()
	for _, g := range all {
		gj := groupJSON{Group: g, Info: []memberJSON{}, Holds: []string{}, Offers: []string{}, Shared: []string{}, Patterns: []provider.PatternHit{}, Refind: refind[g.ID]}
		if gj.Members == nil {
			// a group of patterns that match nothing now — a plugin's
			// models not listed — has none, said as [] rather than null,
			// which the Routing page couldn't draw (#1585)
			gj.Members = []string{}
		}
		gj.Patterns = append(gj.Patterns, provider.PatternHits(g)...)
		gj.Decides = g.Decides()
		gj.Ref = g.Ref()
		if g.Classifier != "" {
			if why, at, ok := classifierFailure(g.ID, gateway.ClassifiersKey(g.Classifiers())); ok {
				gj.ClassifierFailed = &classifierFailedJSON{Error: why, At: at}
			}
			if d, ok := groupDeciding(g.ID, time.Now()); ok {
				gj.Deciding = &d
			}
		}
		if g.Ruled() || g.Routing == provider.Dynamic {
			gj.Corrections = groupCorrections(g.ID, time.Now())
			if m, ok := groupMoves(g.ID, time.Now()); ok {
				gj.Moves = &m
			}
		}
		if g.Routing == provider.Dynamic {
			gj.DynamicLanes = gateway.DynamicLanesOf(g)
		}
		for _, e := range served {
			if e.Group == g.ID {
				gj.Offers, gj.Shared = append(gj.Offers, e.Efforts...), append(gj.Shared, e.Shared...)
				break
			}
		}
		if _, ms, ok := find(provider.GroupPrefix + g.ID); ok {
			gj.Windows = provider.MemberWindows(ms)
			for _, m := range ms {
				for _, v := range m.Groups() {
					if !slices.Contains(gj.Holds, v) {
						gj.Holds = append(gj.Holds, v)
					}
				}
			}
		}
		ultraModels := lazy.Value(provider.UltraModels)
		for _, id := range g.Members {
			m := memberJSON{ID: id}
			if gid, ok := strings.CutPrefix(id, provider.GroupPrefix); ok {
				// a group in the group: what agents see of it
				m.Group = true
				for _, e := range served {
					if e.Group == gid {
						_, ms, _ := find(id)
						m.Ready, m.Name, m.Icon, m.On = true, e.Name, e.Provider.Icon, len(ms)
						m.Context, m.Images, m.ImagesUnknown, m.Inputs = e.Context, seesImages(e), imagesUnknown(e), mediaInputs(e.Inputs)
						// the levels it offers agents: those every model in
						// it has, not one of them its own
						m.Efforts = e.Efforts
						gj.Ready = gj.Ready || !g.IsOff(id)
						break
					}
				}
				// a group magpie found stays linked to its model when it
				// finds the model under other ids since (a release told
				// apart, a provider gone): those count here too
				if strings.HasPrefix(gid, "auto-") {
					if lg, on, ok := provider.LinkedGroup(gid); ok && on > 0 && (!m.Ready || on > m.On) {
						if !m.Ready {
							m.Ready, m.Name = true, lg.Name
							gj.Ready = gj.Ready || !g.IsOff(id)
						}
						m.On = on
					}
				}
				if m.Name == "" {
					m.Name = gid
				}
				gj.Info = append(gj.Info, m)
				continue
			}
			of, effort := provider.MemberEffort(id)
			m.Of, m.Effort = of, effort
			if _, acct := provider.MemberAccount(id); acct != "" {
				if pid, _, ok := strings.Cut(of, "/"); ok {
					m.Account = pid + "/" + acct
				}
			}
			if p, model, ok := provider.ResolveRoute(of); ok {
				_, who := onOf(p)
				m.Ready, m.Provider, m.Name, m.Icon, m.Model, m.On = true, p.ID, p.Shown(), p.Icon, model, max(len(who), 1)
				if m.Account != "" {
					m.On = 1 // its own account alone
				}
				m.Cards = provider.RemoteCardOf(p, model)
				m.CanFast = provider.CanFast(p, model)
				m.OwnFast = m.CanFast && provider.OwnFast(p, model)
				m.FastExtra = m.CanFast && provider.FastExtra(p, model)
				m.Fast = m.CanFast && g.IsFast(id)
				m.UltraOK = m.CanFast && provider.UltraOn(p, model, ultraModels())
				m.Ultra = m.Fast && m.UltraOK && g.IsUltra(id)
				m.Free = freeOf(p, model)
				m.Billing = p.BillingKind()
				m.ModelTest = testWhyOf(p, model)
				var outputs []string // nil: no chat entry of p's (MakesOnly)
				for _, e := range served {
					if e.Group == "" && e.Provider.ID == p.ID && e.Model == model {
						m.Context, m.Images, m.ImagesUnknown, m.Inputs = e.Context, seesImages(e), imagesUnknown(e), mediaInputs(e.Inputs)
						m.Efforts = e.Efforts
						if outputs = e.Outputs; outputs == nil {
							outputs = []string{}
						}
						break
					}
				}
				m.Makes = provider.MakesOnly(p, model, outputs)
				if outputs == nil {
					// a provider's models that chat nowhere, "routing
					// only" (Unlisted), resolve all the same
					if s := gateway.MediaKind(p, model); s != provider.KindVideo {
						m.Serves = s
					}
				}
				if m.Serves == "" && m.Makes == "" {
					// what the gateway keeps the group's chats from it for,
					// one listed among p's chats all the same included
					m.Serves = provider.ServesOnly(p, model, outputs != nil)
				}
				m.Decides = effort == "" && p.DecidesModel(model) && (gj.Decides || !p.ChatsToo(model))
				gj.Ready = gj.Ready || !g.IsOff(id)
			} else if drawn, ok := draws[of]; ok && effort == "" {
				p := *drawn
				// an image model its provider's picks leave out: the group
				// draws on it (gateway.drawingMembers)
				_, who := onOf(p)
				_, model, _ := strings.Cut(of, "/")
				m.Ready, m.Provider, m.Name, m.Icon, m.Model, m.On = true, p.ID, p.Shown(), p.Icon, model, max(len(who), 1)
				m.ModelTest = testWhy(p)
				// no chat reaches it: it isn't one of p's (unpicked)
				m.Makes = cmp.Or(provider.MakesOnly(p, model, nil), provider.KindImage)
				gj.Ready = gj.Ready || !g.IsOff(id)
			} else if p, model, kind, ok := gateway.MediaMember(of); ok && effort == "" {
				// a model made for another API, in no chat list: that
				// API's route asks it (gateway.mediaMembers)
				_, who := onOf(p)
				m.Ready, m.Provider, m.Name, m.Icon, m.Model, m.On = true, p.ID, p.Shown(), p.Icon, model, max(len(who), 1)
				if m.Account != "" {
					m.On = 1 // its own account alone
				}
				m.ModelTest = testWhy(p)
				if kind == provider.KindVideo {
					m.Makes = kind
				} else {
					m.Serves = kind
				}
				gj.Ready = gj.Ready || !g.IsOff(id)
			} else if pid, model, ok := strings.Cut(of, "/"); ok {
				if p, err := provider.Find(pid); err == nil {
					m.Decides = effort == "" && p.DecidesModel(model) && (gj.Decides || !p.ChatsToo(model))
					if !p.On() {
						m.ProviderOff, m.Provider, m.Name, m.Icon, m.Model = true, p.ID, p.Shown(), p.Icon, model
						m.OffWhy, m.KeptTo = offWhy(*p)
						m.ModelTest = testWhyOf(*p, model)
					}
				}
			}
			gj.Info = append(gj.Info, m)
		}
		// gj.Ready above counted no member switched off in the group: the
		// gateway asks it no more (Group.routes, #8881). A manual group's
		// pick is asked switched off or not.
		if g.Routing == provider.Manual {
			// agents can pick it while the member picked can answer
			gj.Picked = g.Picked()
			i := slices.IndexFunc(gj.Info, func(m memberJSON) bool { return m.ID == gj.Picked })
			gj.Ready = i >= 0 && gj.Info[i].Ready
		}
		if m, ok := links[g.ID]; ok {
			out.Links[g.ID] = linkJSON{m, m.Opens(g)}
		}
		out.Groups = append(out.Groups, gj)
	}
	out.Skip = provider.AutoGroupSkip()
	if out.Skip == nil {
		out.Skip = []string{}
	}
	out.Skippable = []skippableJSON{}
	for _, p := range provider.All() {
		if p.Ready() || slices.Contains(out.Skip, p.ID) {
			out.Skippable = append(out.Skippable, skippableJSON{ID: p.ID, Name: p.Shown(), Icon: p.Icon})
		}
	}
	for _, id := range out.Skip {
		if !slices.ContainsFunc(out.Skippable, func(k skippableJSON) bool { return k.ID == id }) {
			out.Skippable = append(out.Skippable, skippableJSON{ID: id, Name: id})
		}
	}
	for _, p := range provider.All() {
		if !p.On() {
			continue
		}
		if kind, who := onOf(p); kind == "account" && len(who) > 1 {
			out.Pools = append(out.Pools, poolJSON{Provider: p.ID, Name: p.Shown(), Icon: p.Icon, Kind: kind, Who: who, Own: ownOn(p), Routing: p.Routing, Affinity: p.Affinity, Sink: p.Sink})
			continue
		}
		pools := keyPools(p)
		for _, kp := range pools {
			// Keys made for different protocols are separate pools, so a
			// provider with two enabled keys can have one key in each pool
			if len(kp.Who) > 1 || len(pools) > 1 {
				kp.Provider, kp.Name, kp.Icon, kp.Kind, kp.Routing, kp.Affinity, kp.Sink = p.ID, p.Shown(), p.Icon, "key", p.Routing, p.Affinity, p.Sink
				if len(pools) == 1 {
					kp.Protocol = ""
				}
				out.Pools = append(out.Pools, kp)
			}
		}
	}
	return out
}

func groupRoutes(mux *http.ServeMux) {
	groupSavingsRoutes(mux)
	groupTokensRoutes(mux)
	groupDraftRoute(mux)
	groupReplayRoute(mux)
	groupPlanRoute(mux)
	groupPatternsRoute(mux)
	mux.HandleFunc("GET /api/groups", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, groupsState())
	})
	mux.HandleFunc("POST /api/groups/{action}", func(rw http.ResponseWriter, r *http.Request) {
		var body struct {
			provider.Group
			From string `json:"from"` // the id the group had: another is a rename
			// save: the group was pinned (Group.First) after the order it
			// is saved with was made, in its open editor
			PinnedSince bool `json:"pinnedSince"`
			// save: the version of its share the group was at as its
			// editor opened (groupshare.Behind)
			SharedAt int  `json:"sharedAt"`
			On       bool `json:"on"` // found: magpie finds groups on its own; ofone: of one provider too; pin: held at the top
			// skip: the providers kept out of found groups
			// (provider.SetAutoGroupSkip)
			Skip []string `json:"skip"`
			// arrange: the groups by id, in the order the Routing page
			// lists them (#779), which /v1/models follows too
			Order []string `json:"order"`
			// delete: several groups at once, all or none
			IDs []string `json:"ids"`
			// template: which one, saved under the group's name
			// (provider.AddTemplate)
			Kind string `json:"kind"`
			// import: a group shared as text (provider.ShareGroup)
			Text string `json:"text"`
			// Replace: the text's id, when it is a group of the user's,
			// replaces that group (provider.ImportGroupOver)
			Replace bool `json:"replace"`
			// sharing on usemagpie.ai (groups_share.go), and Version, which
			// restore reads too: a field of that name here would leave the
			// sharing actions' own at 0
			groupShareBody
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			fail(rw, err)
			return
		}
		in := body.Group
		if groupShareAction(rw, r, r.PathValue("action"), in.ID, body.Text, body.Replace, body.On, body.groupShareBody) {
			return
		}
		if r.PathValue("action") == "history" {
			// the versions kept of the group, oldest first
			vs, err := provider.GroupHistory(in.ID)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"versions": vs})
			return
		}
		var err error
		var moved []agent.Move
		var shared string
		switch r.PathValue("action") {
		case "found":
			// off, an agent set to a found group is moved to its model
			// from one provider; a request still naming one goes there too
			// (provider.AutoStandIn)
			moved, err = agent.Reseat(func() error { return provider.SetAutoGroups(body.On) })
		case "ofone":
			// off, an agent set to a group of one is moved to its model,
			// as turning found groups off does
			moved, err = agent.Reseat(func() error { return provider.SetAutoGroupsOfOne(body.On) })
		case "skip":
			// an agent set to a found group skipping took away is moved to
			// its model from one provider, as turning found groups off does
			moved, err = agent.Reseat(func() error { return provider.SetAutoGroupSkip(body.Skip) })
		case "save":
			to := strings.ToLower(strings.TrimSpace(in.ID))
			save := agent.SaveGroup
			if body.PinnedSince {
				save = agent.SaveGroupPinnedSince
			}
			// the agents on it follow a change to the id it is listed by
			// (agent.SaveGroup), as they do a new id
			if body.From == "" || body.From == to {
				_, err = save(in)
				break
			}
			if to == "" || to != provider.GroupSlug(to) {
				err = fmt.Errorf("a group's id must be lowercase letters, digits, dots and dashes, not %q", in.ID)
				break
			}
			in.ID = body.From
			if _, err = save(in); err == nil {
				// the agents on group/<from> move to group/<to>
				_, err = agent.RenameGroup(body.From, to)
			}
		case "delete":
			// the agents on it are moved, and said (#11568)
			if len(body.IDs) > 0 {
				moved, err = agent.DeleteGroups(body.IDs)
			} else {
				moved, err = agent.DeleteGroup(in.ID)
			}
		case "show":
			err = provider.ShowGroup(in.ID)
		case "refind":
			// a found group the user changed, magpie's again: the one it
			// finds now, their version kept in its history
			err = provider.RefindGroup(in.ID)
		case "copy":
			// a group as it is, under name (provider.CopyGroup)
			_, err = provider.CopyGroup(in.ID, in.Name)
		case "share":
			// the group as text for another magpie: no key goes with it
			shared, err = provider.ShareGroup(in.ID)
		case "template":
			_, err = provider.AddTemplate(body.Kind, in.Name)
		case "switch":
			// a group of the user's on or off, kept as it is (PAMI on Discord)
			err = provider.SwitchGroup(in.ID, body.On)
		case "pin":
			// a group of the user's held at the top of the page's list,
			// which is all it changes (the order agents and fallbacks
			// see is arrange's)
			err = provider.PinGroup(in.ID, body.On)
		case "arrange":
			err = provider.SetGroupOrder(body.Order)
		case "defaults":
			// what every group follows when it sets no value of its own
			// (jiezhengj on Discord: set once, not in each group)
			err = settings.SetGroupDefaults(in.Sink, in.FirstToken, in.Patience)
		case "restore":
			// the group as a version of its history was, saved as a new one;
			// one listed by another name moves the agents on it there
			_, err = agent.RestoreGroup(in.ID, body.Version)
		case "pick":
			// a Manual group's member every request goes to, and nothing
			// else of it (#2489: the tray panel switches it)
			err = provider.PickGroup(in.ID, in.Pick)
		case "first":
			// the account a click on the Routing page put ahead of the
			// group's own order, "" to let that order go first again
			// (xiaoyumuxi on Discord), and nothing else of it
			err = provider.FirstInGroup(in.ID, in.First)
		default:
			http.NotFound(rw, r)
			return
		}
		if err == nil && r.PathValue("action") == "save" {
			err = groupshare.Behind(strings.ToLower(strings.TrimSpace(body.Group.ID)), body.SharedAt)
		}
		if err != nil {
			fail(rw, err)
			return
		}
		st := groupsState()
		st.Moved, st.Shared = moved, shared
		writeJSON(rw, st)
	})
}

// decisionRefs are the OpenAI keys' Decisions models a classifier picker
// offers under System One (provider.OpenAIDeciders), named as the
// providers' lists name them.
func decisionRefs() []modelRef {
	out := []modelRef{}
	for _, d := range provider.OpenAIDeciders() {
		p, name := d.Provider, d.Model
		if ms := catalog.LiveByIDShared(p.ID, d.Model); len(ms) > 0 && ms[0].Name != "" {
			name = ms[0].Name
		}
		out = append(out, modelRef{ID: p.ID + "/" + d.Model, Name: name, Provider: p.ID, PName: p.Shown(), Icon: p.Icon, Released: catalog.ReleasedOf(d.Model)})
	}
	return out
}

// deciderRefs are the decision models a picker of one offers
// (provider.PickerDeciders): a routing group's classifier and member
// pickers, and a model's Effort in its Model settings, which made a
// list of its own in the page and missed a Jev the routing groups
// offered (GoldenLoaf12h on X). testWhy says why one can't be tested on
// its own; nil leaves it unsaid.
func deciderRefs(testWhy func(p provider.Provider, model string) string) []modelRef {
	out := []modelRef{}
	for _, e := range provider.PickerDeciders() {
		r := modelRef{ID: e.ID, Name: e.Name, Provider: e.Provider.ID, PName: e.Provider.Shown(), Icon: e.Provider.Icon, Sub: e.Provider.Account != nil, Released: e.ReleaseDate()}
		if testWhy != nil {
			r.ModelTest = testWhy(*e.Provider, e.Model)
		}
		out = append(out, r)
	}
	return out
}
