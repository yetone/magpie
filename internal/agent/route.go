package agent

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Every agent's model picker has two halves: the models the agent reaches
// on its own (its sign-in, its own keys), and magpie's catalog — every model
// of every provider the user added, reached through the local gateway.
// A catalog model is spelled "provider/model"; an agent that sends that to
// the gateway gets the vendor's reply in whichever API the agent speaks.

// magpieID is the provider id agents know the gateway by.
const magpieID = "magpie"

// RoutingGroups is the picker's group of routing groups.
const RoutingGroups = "Routing groups"

// viaMagpie lists the catalog as agent is shown it, for a picker: the
// routing groups first, in one group of their own, then one group per
// provider. Built again only when provider.StampNow moved, or
// magpieModelsFor after it was; each caller is given its own copy.
func viaMagpie(agent, prefix string) []Option {
	return slices.Clone(viaMagpieShared(agent, prefix))
}

// viaMagpieShared is viaMagpie without a copy of its own, for a caller
// that only reads it or appends it onto a list of its own: a copy for each
// of an agent's fields was 42 MB of what twenty window polls allocated.
// An append onto it makes a copy, but its Options are never written into.
func viaMagpieShared(agent, prefix string) []Option {
	return builtOptions.shared(agent+"\x00"+prefix, func() []Option { return buildVia(agent, prefix) })
}

// withVia is append(own, viaMagpieShared(agent, prefix)...), the list a
// model field offers, kept while own reads the same and the catalog's list
// is the one kept: the append copied the whole catalog for each field of
// each agent, every poll, about 60 MB of what forty polls of the Agents
// page allocated with real accounts. Read only, as viaMagpieShared's.
func withVia(own []Option, agent, prefix string) []Option {
	via := viaMagpieShared(agent, prefix)
	if len(own) == 0 {
		return via
	}
	return joinedVia(own, via, [2]string{agent, prefix})
}

// joinedVia is append(own, via...) for a field whose via is a shared list,
// kept under key while own reads the same and via is the list kept (see
// withVia). Read only; with no own models it is still a list apart from
// via, as Claude Code's model field has always given.
func joinedVia(own, via []Option, key [2]string) []Option {
	joinedOptions.Lock()
	defer joinedOptions.Unlock()
	if j, ok := joinedOptions.m[key]; ok && sameList(j.via, via) && slices.EqualFunc(j.own, own, sameOption) {
		return j.out
	}
	out := make([]Option, 0, len(own)+len(via))
	out = append(append(out, own...), via...)
	if joinedOptions.m == nil {
		joinedOptions.m = map[[2]string]joinedList{}
	}
	joinedOptions.m[key] = joinedList{own: out[:len(own)], via: via, out: out}
	return out
}

var joinedOptions struct {
	sync.Mutex
	m map[[2]string]joinedList
}

type joinedList struct{ own, via, out []Option }

// sameList reports whether a and b are the one list kept: the same array,
// as long.
func sameList(a, b []Option) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// sameOption reports whether a and b read the same, field by field.
func sameOption(a, b Option) bool {
	return a.Value == b.Value && a.Label == b.Label && a.Note == b.Note && a.Icon == b.Icon &&
		slices.Equal(a.Icons, b.Icons) && a.Group == b.Group && a.GroupIcon == b.GroupIcon &&
		a.Ref == b.Ref && a.Free == b.Free && a.Zero == b.Zero && a.Rate == b.Rate && a.RateWas == b.RateWas && a.Tag == b.Tag &&
		a.Context == b.Context && a.Whole == b.Whole && a.Takes == b.Takes && a.Direct == b.Direct && a.Via == b.Via &&
		a.Same == b.Same && a.Served == b.Served && a.Alias == b.Alias && a.FastFor == b.FastFor &&
		a.Fast == b.Fast && a.OwnFast == b.OwnFast && a.FastExtra == b.FastExtra && a.UltraOK == b.UltraOK && a.Ultra == b.Ultra && a.Opens == b.Opens &&
		a.own == b.own && a.sub == b.sub && a.described == b.described && a.vendor == b.vendor
}

// builtOptions is what viaMagpie built last, per agent and prefix. Each
// agent's model field offers it, and the window's drift poll asked every
// field's options of every agent each 15s: Claude Code's alone
// (claudeViaMagpie) allocated 4.7 GB of the 33 GB a live magpie did in 53
// minutes.
var builtOptions stampedLists[Option]

// buildVia is viaMagpie built afresh.
func buildVia(agent, prefix string) []Option {
	agent, shown := catalogShown(agent)
	return viaOf(agent, prefix, shown)
}

// viaOf is buildVia of shown, the entries agent is offered.
func viaOf(agent, prefix string, shown []provider.Entry) []Option {
	var out, groups []Option
	// each provider's models the newest release first, unless the user put
	// the agent's models in an order of their own (elis_pina on X: a model
	// added late listed before the newer ones). CatalogFor itself stays in
	// the catalog's order: what fits an agent's own menu cap comes from it
	shown = provider.PickOrder(agent, shown)
	// own: whether a provider is the account the agent is signed in to,
	// asked once a provider (OwnPaused reads the saved logins); a plugin's
	// for the agent's own vendor (Grok moved onto its plugin) is when it
	// is the account the agent itself is signed in to
	own := map[string]bool{}
	for _, e := range shown {
		a := e.Provider.Account
		if a == nil || a.StandIn() {
			continue
		}
		if _, ok := own[e.Provider.ID]; ok {
			continue
		}
		if a.Agent == agent {
			own[e.Provider.ID] = !e.Provider.OwnPaused()
		} else if e.Provider.PluginProvider() == agent && a.User != "" {
			own[e.Provider.ID] = a.User == provider.AgentUser(agent)
		}
	}
	// firstUser: the account a request for a subscription's model goes to
	// first, which the note names. A Codex or Claude Code subscription is
	// the account the agent is signed in to (Account.User), but its
	// requests go to the first in magpie's order: another one when that
	// one is paused, or when the agent is kept signed in to an account
	// that isn't first (#1957, parkavenue9639: every codex/gpt-* read
	// "A · via magpie" while each went to B). Asked once a provider. The
	// note names it as the user named it (AccountShown).
	firsts := map[string]string{}
	firstUser := func(p provider.Provider) string {
		a := p.Account
		if a.Agent != p.ID || a.StandIn() {
			return a.User
		}
		u, ok := firsts[p.ID]
		if !ok {
			u = cmp.Or(provider.FirstLogin(a.Agent), a.User)
			firsts[p.ID] = u
		}
		return u
	}
	fast, ultra := provider.FastPicks(agent), provider.UltraPicks(agent)
	set := settings.Shared()   // the prices the user set, read once for the list
	var tiered map[string]bool // provider.UltraModels, read at the first fast model
	for _, e := range shown {
		if e.Group != "" {
			groups = append(groups, Option{Value: prefix + e.ID, Label: e.Name, Note: "routing group · via magpie",
				Icon: e.Provider.Icon, Icons: e.Icons, Group: RoutingGroups, Ref: e.ID, described: e.Note})
			continue
		}
		note := e.Provider.Shown() + " · via magpie"
		if a := e.Provider.Account; a != nil {
			note = e.Provider.AccountShown(firstUser(*e.Provider)) + " · via magpie"
		}
		o := Option{Value: prefix + e.ID, Label: e.Name, Note: note,
			Icon: e.Provider.Icon, Group: e.Provider.Shown(), vendor: e.Provider.Name, Ref: e.ID, Free: e.Free, Rate: e.Rate, RateWas: e.RateWas, Tag: e.Tag, Context: e.Context, Whole: wholeOf(e.ID, e.Context), own: own[e.Provider.ID],
			sub: e.Provider.Account != nil && (e.Provider.Account.Agent != "claude" || agent == "claude")}
		if !e.Free {
			o.Zero = e.Provider.PricedFree(&set, e.Model)
		}
		// the agent's own subscription's model, drawn as its own list draws it
		if _, mine := own[e.Provider.ID]; mine {
			o.Icon, o.GroupIcon = ownSubIcons(e.Provider, e.Model)
		}
		// a model with a fast mode is switched fast in the picker (#954)
		if provider.CanFast(*e.Provider, e.Model) {
			o.FastFor, o.Fast = agent, slices.Contains(fast, e.ID)
			o.OwnFast = provider.OwnFast(*e.Provider, e.Model)
			o.FastExtra = provider.FastExtra(*e.Provider, e.Model)
			if tiered == nil {
				tiered = provider.UltraModels()
			}
			if provider.UltraOn(*e.Provider, e.Model, tiered) {
				o.UltraOK, o.Ultra = true, o.Fast && slices.Contains(ultra, e.ID)
			}
		}
		out = append(out, o)
	}
	return append(groups, out...)
}

// pickerNote is the description an agent's model list gives o, one of
// magpie's, beside label (#8645, imty42): its provider (or a routing
// group's note on it, else "routing group") unless the label says it,
// then "via magpie". A subscription's account goes after the provider
// only when another row has the same label: it tells two subscriptions of one vendor apart (#1136,
// cjyrainbow), and otherwise every row of the subscription said the
// user's email again, in a file of the agent's, while what it says (the
// account tried first) changes as magpie rotates. magpie's own picker
// still says it (Option.Note).
func pickerNote(o Option, label string, alike bool) string {
	by, ok := strings.CutSuffix(o.Note, " · "+provider.ViaMagpie)
	if !ok {
		return o.Note
	}
	if o.Group == "" || o.Group == RoutingGroups {
		// a routing group's note, where the user wrote one
		return provider.ViaNoteOf(label, "", cmp.Or(o.described, by))
	}
	id, _, _ := strings.Cut(o.Ref, "/")
	acct := ""
	if alike && by != o.Group {
		acct = by
	}
	return provider.ViaNoteOf(label, id, cmp.Or(o.vendor, o.Group), acct)
}

// listLabels are the names the agent's own list calls the catalog's models
// by, by id: provider.Labels, which follows the Provider in model names
// setting, where an Option's Label is the name alone for magpie's picker.
func listLabels(agent string) map[string]string {
	agent, shown := catalogShown(agent)
	labels := provider.LabelsFor(agent, shown)
	out := make(map[string]string, len(shown))
	for i, e := range shown {
		out[e.ID] = labels[i]
	}
	return out
}

// isMagpie reports whether a model value is a catalog reference: a model
// or group the user has in magpie, one whose provider is away for the
// moment among them (provider.Has). An agent on one of those is on magpie
// still, and what is asked with this (Wired, Drift, setting it again at
// another port, Disconnect) goes on taking it so; served says whether a
// request would be taken now.
func isMagpie(v string) bool {
	if pid, _, ok := strings.Cut(v, "/"); ok && dryProviders[pid] {
		return true
	}
	if !strings.Contains(v, "/") {
		return false
	}
	return magpieRefs.get(v, func() bool {
		return provider.Has(v)
	})
}

// magpieRefs keeps isMagpie's answers while provider.StampNow stays the
// same, for a minute at most. Outside a request that holds the catalog,
// each Resolve built every provider's entries again: the window's drift
// poll, every 15s, asked it for each agent's values, ~6 MB a poll (the
// procmem heap profile: 235 MB of 1.37 GB in 10 minutes of GUI use).
var magpieRefs stampedRefs

// stampedRefs is a model value → answer, dropped when the stamp moves,
// after a minute (what the stamp can't see: an account another program
// signed in to), or once it holds more values than any config has.
type stampedRefs struct {
	mu    sync.Mutex
	stamp provider.Stamp
	at    time.Time
	of    map[string]bool
}

const (
	stampedRefsFor = time.Minute
	stampedRefsMax = 4096
)

func (s *stampedRefs) get(v string, build func() bool) bool {
	st := provider.StampNow()
	s.mu.Lock()
	if s.stamp != st || time.Since(s.at) >= stampedRefsFor || len(s.of) >= stampedRefsMax {
		s.stamp, s.at, s.of = st, time.Now(), nil
	}
	if ok, found := s.of[v]; found {
		s.mu.Unlock()
		return ok
	}
	s.mu.Unlock()
	// built from what is there after st was taken: never older than st
	ok := build()
	s.mu.Lock()
	if s.stamp == st {
		if s.of == nil {
			s.of = map[string]bool{}
		}
		s.of[v] = ok
	}
	s.mu.Unlock()
	return ok
}

func firstOf(xs []string) string {
	if len(xs) > 0 {
		return xs[0]
	}
	return ""
}

// magpieModels is the catalog as agent is shown it, as catalog.Models, for
// agents that keep their own model files: built again only when
// provider.StampNow moved, or magpieModelsFor after it was, each caller
// given its own copy of the list.
func magpieModels(agent string) []catalog.Model {
	return builtModels.get(agent, func() []catalog.Model { return buildModels(agent) })
}

// sharedModels is magpieModels without the caller's own copy, for one
// that only reads it: a range over it copies each model, so it can't
// write into the list kept. A copy per call was 37 MB of what forty polls
// of the window allocated with real accounts, most of it Pi's and Claude
// Code's thinking levels, read per field.
func sharedModels(agent string) []catalog.Model {
	return builtModels.shared(agent, func() []catalog.Model { return buildModels(agent) })
}

// sharedModelsWith is sharedModels with the models the agent's config
// names after it, where the list hasn't got them and the gateway still
// answers the agent for them (provider.ServedFor): one unchecked for the
// agent, or that no list of its provider's has. An agent whose own file
// must have the model it starts on writes these. With the bare list a
// round took that model's entry out and left the config naming it, and
// connecting again put the same model back with none ("Droid's custom
// model … is gone"). One magpie can't tell about now (unsure) comes with
// nothing but its name, for a file that has no entry of it. A model the
// gateway refuses is left out, and so is "". Each keeps the ID it is asked
// by.
func sharedModelsWith(agent string, refs ...string) []catalog.Model {
	ms := sharedModels(agent)
	if strings.Contains(agent, genListMark) {
		// a generation's list holds its run's models only
		return ms
	}
	for _, ref := range refs {
		if ref == "" || slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == ref }) {
			continue
		}
		if with := unlisted(agent, ref); len(with) > 0 {
			ms = append(ms, with...)
		} else if !refused(agent, ref) {
			ms = append(ms, catalog.Model{ID: ref, Name: ref})
		}
	}
	return ms
}

// unsure reports whether magpie can't tell now what agent's model ref is,
// or whether it is still served: its plugin hasn't answered yet, its
// account is signed out, or a file these are read from can't be read
// (provider.Refuses). A writer then keeps the entry the agent's file has
// for it as it is, the gateway's address and key aside: what
// sharedModelsWith has of it is a name.
func unsure(agent, ref string) bool {
	return ref != "" && !strings.Contains(agent, genListMark) &&
		!slices.ContainsFunc(sharedModels(agent), func(m catalog.Model) bool { return m.ID == ref }) &&
		len(unlisted(agent, ref)) == 0 && !refused(agent, ref)
}

// keepUnsure puts agent's model ref back among tables as the config at path
// has it, in its table name, when magpie can't tell about it now (unsure);
// wiring are the keys it takes from the one in tables all the same. It
// reports whether it did.
func keepUnsure(agent, ref, path string, tables []edit.Table, name string, wiring ...string) (bool, error) {
	i := slices.IndexFunc(tables, func(t edit.Table) bool { return t.Name == name })
	if i < 0 || !unsure(agent, ref) {
		return false, nil
	}
	kvs, err := edit.TOMLTableKeys(path, name)
	if err != nil || len(kvs) == 0 {
		return false, err
	}
	for _, kv := range tables[i].KVs {
		if !slices.Contains(wiring, kv.Path) {
			continue
		}
		if j := slices.IndexFunc(kvs, func(k edit.KV) bool { return k.Path == kv.Path }); j >= 0 {
			kvs[j] = kv
		} else {
			kvs = append(kvs, kv)
		}
	}
	tables[i].KVs = kvs
	return true, nil
}

// unlistedMark is between an agent and a model its list hasn't got, in
// builtModels' keys.
const unlistedMark = "\x00with:"

// unlisted is the one model of sharedModelsWith that agent's list hasn't
// got, none when the gateway doesn't answer the agent for it now.
func unlisted(agent, ref string) []catalog.Model {
	return builtModels.shared(agent+unlistedMark+ref, func() []catalog.Model {
		defer provider.Hold()()
		e, ok := provider.ServedFor(agent, ref)
		if !ok {
			return nil
		}
		// named beside the rest of the list, as it was on it
		_, shown := catalogShown(agent)
		all, at := append(slices.Clip(shown), e), len(shown)
		labels := provider.LabelsFor(agent, all)
		vendors := provider.VendorLabels(agent, all, labels)
		ms := modelsOfEntries(agent, []provider.Entry{e}, labels[at:], vendors[at:])
		for i := range ms {
			ms[i].ID = ref
		}
		return ms
	})
}

// refused reports whether the gateway is known to refuse agent the model
// ref: never while magpie can't tell (provider.Refuses). isMagpie doesn't
// say: it takes a model the user turned off or left unticked in its
// provider's list, which the gateway refuses.
func refused(agent, ref string) bool {
	if pid, _, ok := strings.Cut(ref, "/"); ok && dryProviders[pid] {
		return false
	}
	if !strings.Contains(ref, "/") {
		return true
	}
	agent = genBase(agent)
	return refusedRefs.get(agent+"\x00"+ref, func() bool { return provider.Refuses(agent, ref) })
}

// refusedRefs keeps refused's answers as magpieRefs keeps isMagpie's: an
// agent's Check asks it on each poll of the window while the model's entry
// is gone.
var refusedRefs stampedRefs

// builtModels is what magpieModels built last, per agent. The window asks
// /api/drift every 15s, and each agent's Drift asked for its list again
// per field, each built whole with its prices and Vision's ranking of the
// models that see: 14.5 GB of the 33 GB a live magpie allocated in 53
// minutes, the garbage its footprint peaks on.
var builtModels stampedLists[catalog.Model]

// stampedLists keeps a list built per key while provider.StampNow stays
// the same, magpieModelsFor at most, and gives each caller a copy.
type stampedLists[T any] struct {
	sync.Mutex
	m map[string]stampedList[T]
	// sweeping says a sweep is armed. A list past magpieModelsFor is
	// built again on the next ask, so it is let go then: Pi's alone was
	// ~11 MB of an idle heap with real accounts, kept for the life of the
	// process after one window poll.
	sweeping bool
}

// sweep lets go of the lists past magpieModelsFor, and looks again when
// the next of the rest will be.
func (s *stampedLists[T]) sweep() {
	s.Lock()
	defer s.Unlock()
	next := magpieModelsFor
	for k, b := range s.m {
		if left := magpieModelsFor - time.Since(b.at); left <= 0 {
			delete(s.m, k)
		} else if left < next {
			next = left
		}
	}
	if len(s.m) == 0 {
		s.m, s.sweeping = nil, false
		return
	}
	time.AfterFunc(next, s.sweep)
}

type stampedList[T any] struct {
	list  []T
	stamp provider.Stamp
	at    time.Time
}

func (s *stampedLists[T]) get(key string, build func() []T) []T {
	return slices.Clone(s.shared(key, build))
}

// shared is get without the caller's own copy: the list kept, read only.
func (s *stampedLists[T]) shared(key string, build func() []T) []T {
	s.Lock()
	b, ok := s.m[key]
	s.Unlock()
	// the stamp is read before the list is built: a change while it is
	// moves it past the one kept, and the next call builds it again
	stamp := provider.StampNow()
	if !ok || b.stamp != stamp || time.Since(b.at) >= magpieModelsFor {
		b = stampedList[T]{build(), stamp, time.Now()}
		s.Lock()
		if s.m == nil {
			s.m = map[string]stampedList[T]{}
		}
		s.m[key] = b
		if !s.sweeping {
			s.sweeping = true
			time.AfterFunc(magpieModelsFor, s.sweep)
		}
		s.Unlock()
	}
	return slices.Clip(b.list)
}

// magpieModelsFor is how long a list is kept while provider.StampNow says
// nothing changed: what the stamp can't see (another app rewriting an
// account's file, a model retired by its date, a provider resting, which
// Vision's pick of a model that sees follows) reaches the lists within it.
const magpieModelsFor = time.Minute

// buildModels is magpieModels built afresh. A model's own lists are
// clipped, so a caller appending to one in its copy makes a new one and
// never writes into the list kept.
func buildModels(agent string) []catalog.Model {
	// the providers built once for all the models' prices, not for each:
	// dsh's round at every start built them for each of hundreds
	defer provider.Hold()()
	return modelsShown(catalogShown(agent))
}

// codexCatalogModels are the models agent is shown, for the catalog of a
// Codex that agent runs (T3 Code's): with the levels Codex alone has, Ultra
// and Persistent, which magpieModels leaves out of every other agent's list
// (provider.CodexLevelsFor). Which models are in it stays agent's own pick.
func codexCatalogModels(agent string) []catalog.Model {
	return builtModels.get(agent+codexListMark, func() []catalog.Model {
		defer provider.Hold()()
		return modelsShown(agent, provider.CatalogWithCodexLevels(agent))
	})
}

// codexListMark, after an agent's id, is codexCatalogModels' key among
// builtModels'.
const codexListMark = "\x00codex"

// modelsShown are the entries agent is shown, as catalog.Models.
func modelsShown(agent string, shown []provider.Entry) []catalog.Model {
	labels := provider.LabelsFor(agent, shown)
	return modelsOfEntries(agent, shown, labels, provider.VendorLabels(agent, shown, labels))
}

// modelsOfEntries are the entries of agent's list, named by labels, as
// catalog.Models. vendors are the labels with each subscription's vendor in
// them (provider.VendorLabels), which Codex's catalog has as a model's Name:
// its description goes into the prompt.
func modelsOfEntries(agent string, shown []provider.Entry, labels, vendors []string) []catalog.Model {
	var out []catalog.Model
	// a Codex here is handed its list from a file magpie writes
	// (magpie-models.json, T3 Code's magpie-codex-models.json), not from
	// the gateway's answer, and names two entries its picker would call
	// the same apart there too: a group magpie found and one of the
	// user's own, named alike (#10092)
	var apart []string
	codexCatalog := agent == "codex" || agent == "t3code"
	if codexCatalog {
		apart = provider.CodexApart(shown, labels)
	}
	// a model magpie describes images to takes them (provider.Described)
	seen := describedNow()
	// the agent's own Long conversations, if it has one (ForAgent); T3 Code's
	// magpie-codex-models.json runs Codex, so it follows Codex's Long
	// conversations as codexcat.entriesAt does (#10904)
	compactAgent := agent
	if codexCatalog {
		compactAgent = "codex"
	}
	st, find := settings.Load().ForAgent(compactAgent), provider.FoundOnce(provider.GroupFinder())
	priceOf := provider.AgentPricer(st, find)
	members := func(id string) []provider.Member {
		_, ms, _ := find(id)
		return ms
	}
	// the APIs set on models, read once a list (apisSet)
	modelAPIsSet := sync.OnceValue(func() map[string]string { return settings.Load().ModelAPIs })
	// the models Codex's accounts offer Ultrafast on, read once a list
	ultra := sync.OnceValue(provider.UltraModels)
	// dsh's picker heads its models by route, so with Provider before
	// model names it gets a route per provider (dshRouteOf)
	headed := isDshList(agent) && provider.SuffixModeFor(agent) == provider.SuffixFirst
	// one heading per name the prefix says: a vendor added twice, by its
	// OpenAI-compatible URL and by its Anthropic one, under one name, is
	// one heading, keyed by the first of them (Kanade_01022 on X)
	headingKey := map[string]string{}
	for i, e := range shown {
		efforts := entryEfforts(agent, e)
		// the kinds the model's source listed (a video, say), which an
		// agent that can send them is told of (zcodeInputs, #5098)
		inputs, outputs := e.Modalities()
		m := catalog.Model{ID: e.ID, Name: labels[i], Provider: firstOf(e.Provider.Catalogs()), Efforts: efforts, Images: e.Images || seen, ImageInput: e.ImageInput, InputModalities: inputs, OutputModalities: outputs, Context: e.Context, Output: e.Output, OutputSet: e.OutputSet, AgentsV2: e.AgentsV2, Reasoning: e.Thinks(),
			AlwaysThinks: e.AlwaysThinks, DynamicTools: e.DynamicTools, DefaultEffort: e.DefaultEffort, LevelsNamed: e.LevelsNamed}
		if codexCatalog {
			m.Apart = apart[i]
			m.AgentsV1 = e.AgentsV1
			if m.Name = vendors[i]; labels[i] != vendors[i] {
				m.Shown = labels[i]
			}
		}
		if headed {
			m.Heading = dshGroupsHeading
			if e.Group == "" && e.Provider != nil {
				m.Heading = cmp.Or(e.Provider.Shown(), e.Provider.ID)
				// by its own name, so giving it another moves no model
				// to another route: dsh keeps a pick by its route
				name := strings.ToLower(strings.TrimSpace(cmp.Or(e.Provider.Name, e.Provider.ID)))
				if _, ok := headingKey[name]; !ok {
					headingKey[name] = e.Provider.ID
				}
				m.HeadingKey = headingKey[name]
			}
		}
		if e.Group == "" {
			m.ImageCountBudget = e.Provider.ImageCapOf(e.Provider.ListedModelID(e.Model))
		} else {
			for _, member := range members(e.ID) {
				cap := member.Provider.ImageCapOf(member.Provider.ListedModelID(member.Model))
				if cap > 0 && (m.ImageCountBudget == 0 || cap < m.ImageCountBudget) {
					m.ImageCountBudget = cap
				}
			}
		}
		// where Codex and Claude Code compact it (#876): a threshold the
		// user set on the model or on its provider, else a window they
		// typed whole (#1809), else the one for every model, which codexcat
		// answers from the settings it is given
		m.Compact = provider.CompactFor(&st, e, find)
		// what a call costs the user (Pi's cost, #781)
		if pr, ok := priceOf(e); ok {
			m.Price = &pr
		}
		if seen && !e.Images {
			yes := true
			m.ImageInput = &yes
		}
		// APIs is the preferred client protocol, preserving the vendor's
		// own content where possible (entryAPIs)
		m.APIs, m.AsksAdaptively = entryAPIs(agent, e, members)
		m.Interactions = entryInteractions(e)
		if isDshList(agent) {
			// what moves a model off the route dsh has it on (dshStays)
			m.APIsSet = apisSet(e, find, modelAPIsSet())
		}
		// the service tiers Codex is offered on it, as the gateway's own
		// lists offer them: Fast in the Codex CLI magpie writes
		// magpie-models.json for (#1530)
		provider.CodexTiersWith(&m, e, members, ultra)
		if agent == "codex" {
			provider.CodexSeals(&m, e, members)
		}
		if agent == "codex" {
			// the entry its vendor lists the model under in Codex's own
			// shape, handed on as it is (codexcat)
			m.Codex = e.Codex
		}
		// the gateway paths it goes on untranslated, as /v1/models says
		// them: what an agent plugin's connect is told (cleary5779)
		m.Endpoints = provider.NativeEndpoints(e)
		if e.Group != "" {
			groupMembers := members(e.ID)
			// the group's members as the ids they are served under here:
			// codexcat gives the group its members' instructions when they
			// all resolve to the same ones (#10198)
			for _, member := range groupMembers {
				m.Members = append(m.Members, member.Provider.ID+"/"+member.Model)
			}
			// a group's, the APIs every member relays as it is
			// (provider.GroupEndpoints), which /v1/models leaves out: a
			// remote magpie sends a group's request on in the client's
			// API, for the other side to pick per member
			m.Endpoints = provider.GroupEndpoints(groupMembers)
		}
		// Codex's /fast on a ChatGPT account's own GPT model, which
		// OpenCode has no command for and takes as variants (#2379); a
		// group is sent fast as the group says, as a fast pick is
		if a := e.Provider.Account; e.Group == "" && a != nil && a.Agent == "codex" {
			m.CodexFast = provider.CanFast(*e.Provider, e.Model)
		}
		m.Efforts, m.Keys, m.APIs, m.Endpoints = slices.Clip(m.Efforts), slices.Clip(m.Keys), slices.Clip(m.APIs), slices.Clip(m.Endpoints)
		m.InputModalities, m.OutputModalities, m.Tiers, m.Codex = slices.Clip(m.InputModalities), slices.Clip(m.OutputModalities), slices.Clip(m.Tiers), slices.Clip(m.Codex)
		out = append(out, m)
	}
	return out
}

// entryEfforts are e's levels in agent's list.
func entryEfforts(agent string, e provider.Entry) []string {
	if agent == "codex" {
		// the levels Codex's picker offers, a model magpie has no word
		// on included (provider.CodexEfforts)
		return provider.CodexEfforts(e)
	}
	return e.Efforts
}

// entryAPIs are e's APIs in agent's list (catalog.Model.APIs), and for
// dsh whether it asks adaptively. A group's members may differ, so a
// group has Responses when one member is best there and every other takes
// it as it is too (provider.GroupAPI; #1594, ObsidianArch02): Pi, omp,
// droid and dsh then ask it there, and a GPT group's tool-call arguments
// stream as the member sends them instead of being held for a Chat answer.
// entryInteractions says the gateway asks e on Copilot's own Interactions
// API (provider.Provider.ServesInteractions); never a routing group, whose
// member is picked per request.
func entryInteractions(e provider.Entry) bool {
	return e.Group == "" && e.Provider != nil && e.Provider.ServesInteractions(e.Model)
}

func isDshList(agent string) bool {
	return agent == "dsh" || agent == dsbotID || agent == dshDesktopID
}

func entryAPIs(agent string, e provider.Entry, members func(string) []provider.Member) ([]string, bool) {
	if e.Group == "" {
		return modelAPIs(e.Provider, e.Model), false
	}
	if api := provider.GroupAPI(members(e.ID)); api != "" {
		return []string{string(api)}, false
	}
	if isDshList(agent) {
		// dsh has a route per API, so a group every member of which is
		// best on Messages or Gemini's goes on that route, as each member
		// alone would (01huadalang on Discord)
		return dshGroupAPIs(members(e.ID))
	}
	return nil, false
}

// apisSet is catalog.Model.APIsSet for e: the API the user set its model
// to be asked on (Provider.ModelAPI); for a group, the ones set on each
// member it names (set, settings' ModelAPIs), whether found now or not, so
// a member whose provider is off or out of keys doesn't change it, or for
// a group magpie found, its members'. "" where none is set.
func apisSet(e provider.Entry, find func(string) (provider.Group, []provider.Member, bool), set map[string]string) string {
	if e.Group == "" {
		if e.Provider == nil {
			return ""
		}
		if api, ok := e.Provider.ModelAPI(e.Model); ok {
			return string(api)
		}
		return ""
	}
	g, ms, _ := find(e.ID)
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, ref := range g.Members {
		ref, _ = provider.MemberAccount(ref)
		for k, api := range set {
			if api != "" && (ref == k || strings.HasPrefix(ref, k+":")) {
				add(k + "=" + api)
			}
		}
	}
	if len(g.Members) == 0 {
		for _, m := range ms {
			if api, ok := m.Provider.ModelAPI(m.Model); ok {
				add(m.Provider.ID + "/" + m.Model + "=" + string(api))
			}
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// modelAPIs are a model's APIs in an agent's list (catalog.Model.APIs):
// the one its provider serves it on best (Provider.Native), after
// Gemini's where that is served too; none when every request to it is
// translated anyway.
func modelAPIs(p *provider.Provider, model string) []string {
	if p.AgentGemini(model) {
		// a Gemini model its provider serves on Gemini's API: there for
		// omp and OmO, which take it first, not translated from
		// Anthropic's (provider.AgentGemini); an agent with no Gemini API
		// of its own (Pi, droid, dsh) keeps the one Native names
		apis := []string{string(provider.Gemini)}
		if n := p.Native(model); n != "" {
			apis = append(apis, string(n))
		}
		return apis
	}
	if n := p.Native(model); n != "" {
		return []string{string(n)}
	}
	// Gemini clients also reach Code Assist and Google plugins through the
	// gateway's Gemini API, with translation as needed.
	apis := p.APIs(model)
	for _, pr := range p.Speaks() {
		if (pr == provider.Gemini || pr == provider.CodeAssist) && (apis == nil || slices.Contains(apis, pr)) {
			return []string{string(provider.Gemini)}
		}
	}
	return nil
}

// describedNow is provider.Described, asked once for every agent's list
// while provider.StampNow stays the same, magpieModelsFor at most, as the
// lists are kept: each list built asked the gateway's Vision pick again,
// which ranks every provider's models that see, 553 MB of what a live
// magpie allocated in 37 minutes for the same answer a dozen times over.
func describedNow() bool {
	return builtSeen.shared("", func() []bool {
		return []bool{provider.Described != nil && provider.Described()}
	})[0]
}

var builtSeen stampedLists[bool]

// maxTokens is the output limit an agent is handed for m, kept within the
// context window it is handed with it: models.dev lists some models' output
// above their window (deepseek-chat's 384000 against 128000). An unknown
// window leaves the output as it is.
func maxTokens(m catalog.Model) int { return provider.OutputWithin(m.Context, m.Output) }

// outputOr is the output limit an agent is handed for m: the Max output the
// user set for it (catalog.Model.OutputSet), kept within its window, else
// capped, the agent's own trim of the vendor's figure. A cap of magpie's
// never overrides the user's number: DeepSeek V4.1 Flash set to 384k reached
// VS Code as 250000 and WorkBuddy as 128000 (#2064).
func outputOr(m catalog.Model, capped int) int {
	if n := maxTokens(m); m.OutputSet && n > 0 {
		return n
	}
	return capped
}

// group tags every option with a group name.
func group(name string, opts []Option) []Option {
	for i := range opts {
		opts[i].Group = name
	}
	return opts
}

func gatewayV1() string { return gateway.URL() + "/v1" }

// unknownWindow is the window an agent is told of a model whose own magpie
// doesn't know: the agent's default n, held to the longest context the user
// set for every model (settings.ContextCap) like every window that is known
// (ul3140773077392 on X, #6259).
func unknownWindow(n int) int { return settings.Shared().Capped(n) }

// wholeOf is a picker option's Whole: the window prompt and reply share
// that models.dev gives model ref beside an input limit of window, when it
// is larger; 0 when models.dev pairs that window with none (most windows a
// user types, a vendor's own list's).
func wholeOf(ref string, window int) int {
	if w := catalog.WholeOf(ref, window); w > window {
		return w
	}
	return 0
}
