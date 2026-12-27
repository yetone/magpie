package gui

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Which of the catalog an agent's lists show, picked one model at a time
// on the Agents page (settings.HiddenModels, or settings.PickedModels for an
// agent shown only the models picked, #1337): the line under an agent's
// name counts them, and opens the list to pick in.

// modelCountJSON is how many models an agent's lists show, of those its
// visibility gives it.
type modelCountJSON struct {
	Shown  int `json:"shown"`
	Listed int `json:"listed"`
	// By is the models shown by whose they are, a connected agent's
	// expanded row's chips (OpenAI 6 · OpenRouter 24)
	By []modelGroupJSON `json:"by,omitempty"`
	// Names are the first few models shown by name, for a row that says
	// which it lists rather than how many (Claude Desktop's)
	Names []string `json:"names,omitempty"`
	// Menu is how many of them the agent's app's model menu takes at most,
	// when it takes fewer than magpie may list (agentMenus): the row says
	// when the rest are left out
	Menu int `json:"menu,omitempty"`
	// Unleveled are the models the app's menu lists with no effort to
	// pick though they have efforts (agentUnleveled), by the names it
	// shows; Entries is how many entries the menu takes, one an effort
	Unleveled []string `json:"unleveled,omitempty"`
	Entries   int      `json:"entries,omitempty"`
}

// agentMenus is how many models an agent's app's menu takes. The Codex
// app asks Codex's app-server for model/list with limit 100 and never for
// the next page (ChatGPT.app 26.930), so a model past them can't be picked
// there; the Codex CLI's /model asks for every one (#1262). Antigravity's
// backend keeps the first 32 of a gateway's catalog entries
// (gateway.AntigravityMenuMax), so the rest were missing from its menu
// while the row counted them (0xBCD18E on X); the levels of the model it
// starts on take some of them (gateway.AntigravityMenuModels). By the
// agent's own id: a WSL twin has no app.
var agentMenus = map[string]func() int{
	"codex":       func() int { return 100 },
	"antigravity": gateway.AntigravityMenuModels,
	// Infinitary's connection file refuses a connection of more (infinitary.go)
	"infinitary": func() int { return agent.InfinitaryMaxModels },
}

// agentMenu is how many models agent id's app's menu takes, 0 for every
// one (agentMenus).
func agentMenu(id string) int {
	if f := agentMenus[id]; f != nil {
		return f()
	}
	return 0
}

// agentUnleveled is, for an agent whose app's menu lists each effort of
// a model as an entry of its own, the models it lists with no effort to
// pick for want of room, and how many entries it takes. Antigravity's
// takes 32 (gateway.AntigravityMenuMax): its picker gave efforts to the
// first models and none to the later ones with the same efforts on,
// which read as a bug (Neo on Discord).
var agentUnleveled = map[string]struct {
	names   func() []string
	entries int
}{
	"antigravity": {gateway.AntigravityUnleveled, gateway.AntigravityMenuMax},
}

// withMenu sets c's Menu, and its Unleveled while every model fits the
// menu (past it, the row says first that the menu leaves models out).
func withMenu(c *modelCountJSON, id string) *modelCountJSON {
	c.Menu = agentMenu(id)
	if u, ok := agentUnleveled[id]; ok && (c.Menu == 0 || c.Shown <= c.Menu) {
		if c.Unleveled = u.names(); len(c.Unleveled) > 0 {
			c.Entries = u.entries
		}
	}
	return c
}

// countNames is how many models' names modelCount gives.
const countNames = 3

// modelGroupJSON is how many of the models shown one provider (or the
// routing groups) gives.
type modelGroupJSON struct {
	Name  string   `json:"name"`
	Icon  string   `json:"icon,omitempty"`
	Icons []string `json:"icons,omitempty"`
	N     int      `json:"n"`
}

// agentModelJSON is a model an agent may be shown, as the list draws it.
type agentModelJSON struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Group string   `json:"group"` // its provider's name, or "Routing groups"
	Icon  string   `json:"icon,omitempty"`
	Icons []string `json:"icons,omitempty"`
	// Logo is its maker's: known by the model's family, or its provider's
	// when that is the maker; "" when neither says, and for a group, which
	// has Icons
	Logo string `json:"logo,omitempty"`
	// Maker is its maker's logo as a provider's editor groups it
	// (modelMaker), which the list groups it by when asked to (elis_pina
	// on X); "" for a group and a maker magpie doesn't know
	Maker   string `json:"maker,omitempty"`
	Context int    `json:"context,omitempty"`
	// Released is the day it came out (provider.Entry.ReleaseDate), which
	// the list puts each provider's or maker's newest first by unless the
	// user dragged an order (elis_pina on X); "" for a group and an undated one
	Released string `json:"released,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"`
	// InUse: the agent is set to it, so it can't be taken out
	InUse bool `json:"inUse,omitempty"`
	// Own: one of Codex's own, a ChatGPT account's, which Codex lists
	// ahead of magpie's until the user puts them in an order (#855)
	Own bool `json:"own,omitempty"`
	// Kept: the agent's visibility (magpie visible) keeps it out of its
	// lists, so it is off; ticked, the list sends it as widen, and its
	// provider or group is listed (whysugarsweet on X)
	Kept bool `json:"kept,omitempty"`
	// Off: turned off for every agent on the Gateway page
	// (provider.AgentsOff), so it is hidden and not to be ticked here; the
	// agent's own pick of it is kept for when it is turned on there
	Off bool `json:"off,omitempty"`
	// Server: its provider is a server of the user's own, one on their
	// computers (Ollama, LM Studio, ...: KindLocal) or another magpie
	// (KindRemote), so by maker its models stand under its name, as the
	// routing groups do, not among the makers' (maohy915 on X)
	Server bool `json:"server,omitempty"`
	// Route: one of a Remote magpie's routing groups, as its list said
	// (provider.Entry.RemoteGroup): still its provider's model here, which
	// its visibility and order go by, but drawn with the routing groups,
	// under the provider's name, not among its models (maohy915 on X)
	Route bool `json:"route,omitempty"`
	// Local: a server on one of the user's computers runs it
	// (provider.Entry.LocalServer): its provider is one here (Ollama, LM
	// Studio, ...: KindLocal), or, with RunBy, one there runs a Remote
	// magpie's model, which the list draws as a group of their own, after
	// the user's own, named RunBy · the Remote's name (maohy915 on X:
	// 远程magpie中Ollama的还没有单独列出)
	Local bool `json:"local,omitempty"`
	// RunBy and RunIcon: the server there that runs a Remote magpie's
	// model, as its list said: its name (magpie_by) and logo
	// (magpie_local)
	RunBy   string `json:"runBy,omitempty"`
	RunIcon string `json:"runIcon,omitempty"`
}

// takesCatalog reports whether an agent picks among magpie's catalog: some
// option of a field of its is a catalog entry.
func takesCatalog(fields []fieldJSON) bool {
	for _, f := range fields {
		for _, o := range f.Options {
			if o.Ref != "" {
				return true
			}
		}
	}
	return false
}

// agentFields are an agent's pickers as the Agents page draws them.
func agentFields(a *agent.Agent, vals map[string]string) []fieldJSON {
	return fieldsOf(a, vals, false)
}

// ownFields are its settings of the user's own (agent.Field.Own), which
// its Settings fold under Advanced and no picker draws.
func ownFields(a *agent.Agent, vals map[string]string) []fieldJSON {
	return fieldsOf(a, vals, true)
}

func fieldsOf(a *agent.Agent, vals map[string]string, own bool) []fieldJSON {
	out := []fieldJSON{}
	// read once an agent, for a field that offers routing groups
	unserved := lazy.Value(func() []provider.UnservedGroup { return provider.UnservedGroups(a.ListsFor()) })
	for i, f := range a.Fields {
		if f.Own != own || f.CLI {
			continue
		}
		opts := a.Picks(f, vals)
		// a setting of the user's own with nothing to pick and nothing
		// set is not one now (Antigravity's flash model while it isn't on
		// magpie, the only time it is written)
		if own && f.Setting == nil && len(opts) == 0 && vals[f.Key] == "" {
			continue
		}
		if opts == nil {
			opts = []agent.Option{}
		}
		gone := ""
		if f.Gone != nil {
			gone = f.Gone()
		}
		out = append(out, fieldJSON{Key: f.Key, Label: f.Label, Value: vals[f.Key], Options: opts,
			Unserved: unservedIn(opts, i == 0 && !own, unserved), Setting: settingOf(f.Setting), Gone: gone, Wire: f.Wire})
	}
	return out
}

// settingOf is a plugin agent's setting as its row is drawn, nil for any
// other field.
func settingOf(s *agentplug.Setting) *settingJSON {
	if s == nil {
		return nil
	}
	return &settingJSON{Type: s.Type, Label: s.Label, Labels: s.Labels, Hint: s.Hint, Hints: s.Hints, Default: s.DefaultText(),
		Advanced: s.Advanced, File: s.File, Path: s.Path, Options: s.Options}
}

// unservedIn are the user's routing groups a field's picker shows, not to
// be picked, each with why its options lack it: for a field that offers
// routing groups, or the agent's model field (its first) when it offers
// magpie's models and not one group, as with every group of the user's
// left out. A group's value is as the field gives magpie's models
// (Codex's group/<id>, another agent's magpie/group/<id>).
func unservedIn(opts []agent.Option, first bool, unserved func() []provider.UnservedGroup) []unservedJSON {
	prefix, ok, groups := "", false, false
	for _, o := range opts {
		if o.Ref == "" || !strings.HasSuffix(o.Value, o.Ref) {
			continue
		}
		if o.Group == agent.RoutingGroups {
			groups = true
		}
		if !ok || o.Group == agent.RoutingGroups {
			prefix, ok = strings.TrimSuffix(o.Value, o.Ref), true
		}
	}
	if !ok || !groups && !first {
		return nil
	}
	var out []unservedJSON
	for _, g := range unserved() {
		if slices.ContainsFunc(opts, func(o agent.Option) bool { return o.Ref == g.Ref }) {
			continue
		}
		// one the agent's lists offer and the field doesn't: an agent that
		// can't take its members (a protocol none of them speaks)
		why := cmp.Or(g.Why, provider.WhyGroupAgentCant)
		out = append(out, unservedJSON{Value: prefix + g.Ref, Label: g.Name, Icons: g.Icons, Ref: g.Ref, Why: why,
			Pick: g.Pickable()})
	}
	return out
}

// agentModelCount is the line under an agent's name, nil for an agent that
// doesn't pick among the catalog nor has its menu from the gateway's list
// (agent.ListsModels). Its pickers list only the models shown, so
// with every one taken out they have no catalog entry left, yet the line is
// the one way to put them back (#356): it stays while any is hidden.
func agentModelCount(a *agent.Agent, fields []fieldJSON) *modelCountJSON {
	id := a.ListsFor()
	if takesCatalog(fields) || a.ListsModels {
		return withMenu(modelCount(id), a.ID)
	}
	if _, only := provider.PickedModels(id); !only && len(provider.HiddenModels(id)) == 0 && len(provider.AgentsOff()) == 0 {
		return nil
	}
	if c := modelCount(id); c.Shown < c.Listed {
		return withMenu(c, a.ID)
	}
	return nil
}

// modelCounts keeps each agent's count while provider.StampNow stays the
// same, for a minute at most, as the agents' model lists are kept
// (agent's magpieModelsFor): every poll of the Agents page counted each
// agent's list anew, ListedFor built whole for a number (0.27 GB of the
// 2.6 GB a real config allocated over 20 polls).
var modelCounts struct {
	sync.Mutex
	m map[string]keptCount
}

type keptCount struct {
	c     modelCountJSON
	stamp provider.Stamp
	at    time.Time
}

// modelCountFor is how long a count is kept while the stamp says nothing
// changed: what it can't see (another app rewriting an account's file, a
// model retired by its date) reaches the count within it.
const modelCountFor = time.Minute

func modelCount(id string) *modelCountJSON {
	modelCounts.Lock()
	k, ok := modelCounts.m[id]
	modelCounts.Unlock()
	// the stamp is read before the count is made: a change while it is
	// moves it past the one kept, and the next call counts again
	stamp := provider.StampNow()
	if !ok || k.stamp != stamp || time.Since(k.at) >= modelCountFor {
		k = keptCount{countModels(id), stamp, time.Now()}
		modelCounts.Lock()
		if modelCounts.m == nil {
			modelCounts.m = map[string]keptCount{}
		}
		modelCounts.m[id] = k
		modelCounts.Unlock()
	}
	c := k.c
	c.By, c.Names = slices.Clone(c.By), slices.Clone(c.Names)
	return &c
}

func countModels(id string) modelCountJSON {
	listed, _ := provider.ListedFor(id)
	off := provider.ModelOff(id)
	c := &modelCountJSON{Listed: len(listed)}
	set := settings.Shared() // Model IDs as names, read once for the list
	at := map[string]int{}
	for _, e := range listed {
		if off(e.ID) {
			continue
		}
		c.Shown++
		if len(c.Names) < countNames {
			c.Names = append(c.Names, cmp.Or(e.Shown(&set), e.Model, e.ID))
		}
		g := modelGroupJSON{Name: e.Provider.Shown(), Icon: e.Provider.Icon}
		if e.Group != "" {
			g = modelGroupJSON{Name: agent.RoutingGroups, Icons: e.Icons}
		}
		i, ok := at[g.Name]
		if !ok {
			i = len(c.By)
			at[g.Name] = i
			c.By = append(c.By, g)
		}
		c.By[i].N++
	}
	return *c
}

// usedBy reports whether one of the agent's values is the entry: its id,
// with a prefix the agent's files give it (magpie/…), or, for the agent's
// own account, the vendor's model id alone.
func usedBy(a *agent.Agent, vals map[string]string, e provider.Entry) bool {
	for _, v := range vals {
		if v == "" {
			continue
		}
		if v == e.ID || strings.HasSuffix(v, "/"+e.ID) {
			return true
		}
		if acc := e.Provider.Account; e.Group == "" && acc != nil && acc.Agent == a.ListsFor() && v == e.Model {
			return true
		}
	}
	return false
}

func agentModelList(a *agent.Agent) []agentModelJSON {
	id := a.ListsFor()
	listed, kept := provider.ListedFor(id)
	off, every := provider.ModelOff(id), provider.AgentsOff()
	vals := a.Values()
	set := settings.Shared() // Model IDs as names, read once for the list
	out := []agentModelJSON{}
	// the ones its visibility keeps after the rest, off, so a provider
	// added after the agent was narrowed is still in its list to tick
	n := len(listed)
	for i, e := range append(listed, kept...) {
		m := agentModelJSON{ID: e.ID, Name: e.Shown(&set), Group: e.Provider.Shown(), Icon: e.Provider.Icon, Context: e.Context,
			Hidden: off(e.ID), InUse: usedBy(a, vals, e), Own: id == "codex" && provider.CodexOwn(e), Off: every[e.ID]}
		if i >= n {
			m.Hidden, m.Kept = true, true
		}
		if m.Name == "" {
			m.Name = e.Model
		}
		m.Maker = modelMaker(e.Model, e.Name)
		m.Logo, m.Released = m.Maker, e.ReleaseDate()
		if e.Group != "" {
			// a group shows its providers' icons, as it does everywhere else
			m.Group, m.Icons, m.Logo, m.Maker = agent.RoutingGroups, e.Icons, "", ""
		} else if p := provider.Preset(e.Provider.Preset); p != nil {
			if m.Logo == "" && p.Kind == provider.KindVendor {
				m.Logo = e.Provider.Icon
			}
			m.Server = p.Kind == provider.KindLocal || p.Kind == provider.KindRemote
		}
		if e.RemoteGroup() {
			// a group has no maker: a name like a model's doesn't make one
			m.Route, m.Logo, m.Maker, m.Released = true, "", "", ""
		}
		if lg := e.LocalServer(); lg != "" {
			m.Local = true
			if e.Provider.IsRemoteMagpie() {
				// named as that magpie names it, else by its logo
				m.RunBy, m.RunIcon = cmp.Or(e.ByShown, e.By, lg), lg
			}
		}
		out = append(out, m)
	}
	return out
}

// leftOutJSON names a provider missing from an agent's list and says why.
type leftOutJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	// Reason is "off" or "usage" for a provider serving no models, "kept"
	// for one kept to other agents (OnlyAgents). Only the providers left
	// out for routing groups have a list to count.
	Reason string   `json:"reason,omitempty"`
	Models []string `json:"models"`
	// Unlisted: its own "Only through routing groups"; else By are the
	// groups listing alone that keep its models out, and, with Grouped,
	// the groups in this agent's list that its own "Hide those in a routing
	// group" leaves them to (provider.LeftToGroups)
	Unlisted bool     `json:"unlisted,omitempty"`
	Grouped  bool     `json:"grouped,omitempty"`
	By       []string `json:"by,omitempty"`
	// Via are the routing groups agents are listed, by name, its models
	// are used through, the user's own first, then those magpie found (a
	// model the same on several providers, named as the model); none when
	// no such group has them
	Via []string `json:"via"`
}

// agentLeftOut is every provider missing from an agent's list: first those
// serving only through routing groups (in providers' order), then those
// switched off, set to Usage only or kept to other agents, without fetching
// their catalogs (#10181).
func agentLeftOut(agentID string, models []agentModelJSON) []leftOutJSON {
	out := []leftOutJSON{}
	barred := provider.BarredFor(agentID)
	at := map[string]int{}
	// the providers some model of which the list has: a provider's id
	// has no slash, so a model's "provider/model" starts with it
	shown := map[string]bool{}
	for _, m := range models {
		if pid, _, ok := strings.Cut(m.ID, "/"); ok && m.Group != agent.RoutingGroups {
			shown[pid] = true
		}
	}
	if es := provider.UnlistedFor(agentID); len(es) > 0 {
		// the groups agents are listed, by the "group/<id>" MemberGroups names
		// them as: a group magpie found is listed as auto/<model> (Ref), so
		// by its entry's Group; a hidden or turned off one isn't here
		groups, _ := provider.CatalogGroups()
		names := make(map[string]provider.Entry, len(groups))
		for _, g := range groups {
			names[provider.GroupPrefix+g.Group] = g
		}
		in, by, left := provider.MemberGroups(), provider.GroupKept(), provider.LeftToGroups(agentID)
		named := map[string]bool{}
		set := settings.Shared() // Model IDs as names, read once for the list
		for _, e := range es {
			pid := e.Provider.ID
			if shown[pid] || slices.Contains(barred, pid) {
				continue
			}
			i, ok := at[pid]
			if !ok {
				i, at[pid] = len(out), len(out)
				out = append(out, leftOutJSON{ID: pid, Name: e.Provider.Shown(), Icon: e.Provider.Icon, Models: []string{}, Unlisted: e.Provider.Unlisted, Via: []string{}})
			}
			l := &out[i]
			l.Models = append(l.Models, cmp.Or(e.Shown(&set), e.Model))
			for _, g := range in[e.ID] {
				if ge, ok := names[g]; ok {
					if n := cmp.Or(ge.Name, ge.Group); !slices.Contains(l.Via, n) {
						l.Via = append(l.Via, n)
						named[n] = ge.Named
					}
				}
			}
			if !l.Unlisted {
				l.Grouped = l.Grouped || len(left[e.ID]) > 0
				for _, ns := range [][]string{by[e.ID], left[e.ID]} {
					for _, n := range ns {
						if !slices.Contains(l.By, n) {
							l.By = append(l.By, n)
						}
					}
				}
			}
		}
		// the user's own groups before those magpie found (one a model the
		// same on several providers), which the list may name only in part
		for i := range out {
			slices.SortStableFunc(out[i].Via, func(a, b string) int {
				switch {
				case named[a] == named[b]:
					return 0
				case named[a]:
					return -1
				}
				return 1
			})
		}
	}
	for _, p := range provider.All() {
		if shown[p.ID] {
			continue
		}
		if _, dup := at[p.ID]; dup {
			continue
		}
		var reason string
		switch {
		case p.Off:
			reason = "off"
		case p.ServesNone():
			reason = "usage"
		case slices.Contains(barred, p.ID):
			reason = "kept"
		default:
			continue
		}
		out = append(out, leftOutJSON{ID: p.ID, Name: p.Shown(), Icon: p.Icon, Models: []string{}, Reason: reason})
	}
	return out
}

func agentModelsAPI(mux *http.ServeMux) {
	// a model the agent picks sent in its vendor's fast mode, or not (#954):
	// for is the option's fastFor, the agent whose requests it goes on. Ultra
	// sends it as Ultrafast where the account offers that (#1954)
	mux.HandleFunc("POST /api/agent-fast", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			For, Ref    string
			Fast, Ultra bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		tier := ""
		switch {
		case in.Fast && in.Ultra:
			tier = "ultrafast"
		case in.Fast:
			tier = "priority"
		}
		if err := provider.SetFastTier(in.For, in.Ref, tier); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"fast": provider.IsFastPick(in.For, in.Ref), "ultra": provider.IsUltraPick(in.For, in.Ref)})
	})
	mux.HandleFunc("GET /api/agent-models/{id}", func(rw http.ResponseWriter, r *http.Request) {
		a, err := agent.Find(r.PathValue("id"))
		if err != nil {
			fail(rw, err)
			return
		}
		_, only := provider.PickedModels(a.ListsFor())
		// own: its pickers offer models of the agent's own beside
		// magpie's, which ownHidden leaves out (#1642); joins: shown only
		// its picks, it takes in a provider's too (provider.PicksJoin)
		// left: the providers its list leaves out and why (agentLeftOut)
		models := agentModelList(a)
		id := a.ListsFor()
		writeJSON(rw, map[string]any{"models": models, "left": agentLeftOut(id, models), "ordered": len(provider.ModelOrder(id)) > 0, "only": only,
			"disabledRules": len(provider.DisabledModels()),
			"joins":         provider.PicksJoin(id),
			"own":           a.OwnModels(a.Values()), "ownHidden": provider.OwnModelsLeftOut(id),
			"tierRows": id == "claude", "tierRowsHidden": provider.PickerTiersHidden(id)})
	})
	// hidden is every entry to take out of the agent's lists; the others
	// are shown, and one the agent is set to is kept in whatever is asked
	//
	// order, instead, is the order the agent's list puts them in (#855):
	// the ones named first, as named; none puts back magpie's own. Every
	// agent's (#1052): its list, the gateway's /models and the files magpie
	// writes for it all come from provider.CatalogFor, which keeps it
	//
	// only switches the agent between being shown new models and being
	// shown only the models picked for it (#1337), the ones shown now
	// staying as they are; shown, for an agent shown only its picks, is
	// every entry its lists show, the others not, a model that comes later
	// among them
	//
	// ownHidden switches the agent's pickers between offering its own
	// models beside magpie's and offering magpie's alone (#1642)
	//
	// joins switches whether an agent shown only its picks takes in the
	// models picked in a provider's editor too (eiyuuzaki2333 on X)
	mux.HandleFunc("POST /api/agent-models/{id}", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Hidden []string
			Shown  *[]string
			Order  *[]string
			Only   *bool
			// OwnHidden, sent as ownHidden
			OwnHidden      *bool
			TierRowsHidden *bool
			Joins          *bool
			// Widen: models its visibility keeps that were ticked, whose
			// providers or groups it is shown from now on
			Widen []string
			// Show: an entry its lists leave out, picked in one of its
			// pickers (a routing group made after they were narrowed),
			// put back in them (provider.ShowFor)
			Show string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		a, err := agent.Find(r.PathValue("id"))
		if err != nil {
			fail(rw, err)
			return
		}
		if in.Show != "" {
			if err := provider.ShowFor(a.ListsFor(), in.Show); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"count": modelCount(a.ListsFor())})
			return
		}
		if in.OwnHidden != nil {
			if err := provider.SetOwnModelsHidden(a.ListsFor(), *in.OwnHidden); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"ownHidden": provider.OwnModelsLeftOut(a.ListsFor())})
			return
		}
		if in.TierRowsHidden != nil {
			if err := provider.SetPickerTiersHidden(a.ListsFor(), *in.TierRowsHidden); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"tierRowsHidden": provider.PickerTiersHidden(a.ListsFor())})
			return
		}
		if in.Joins != nil {
			if err := provider.SetPicksJoin(a.ListsFor(), *in.Joins); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"joins": provider.PicksJoin(a.ListsFor())})
			return
		}
		if in.Order != nil {
			if err := provider.SetModelOrder(a.ListsFor(), *in.Order); err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, map[string]any{"models": agentModelList(a), "ordered": len(provider.ModelOrder(a.ListsFor())) > 0})
			return
		}
		id := a.ListsFor()
		answer := func() {
			_, only := provider.PickedModels(id)
			writeJSON(rw, map[string]any{"models": agentModelList(a), "count": modelCount(id), "only": only})
		}
		if in.Only != nil {
			if err := provider.SetOnlyPicked(id, *in.Only); err != nil {
				fail(rw, err)
				return
			}
			answer()
			return
		}
		if err := provider.Widen(id, in.Widen); err != nil {
			fail(rw, err)
			return
		}
		used := map[string]bool{}
		// what the visibility still keeps is neither picked nor taken out:
		// it isn't listed
		keptID := map[string]bool{}
		listed := slices.DeleteFunc(agentModelList(a), func(m agentModelJSON) bool {
			keptID[m.ID] = m.Kept
			return m.Kept
		})
		// one turned off for every agent keeps the agent's own pick of it,
		// whatever the list sends: it is not to be ticked here
		every, own := provider.AgentsOff(), provider.PicksOff(id)
		for _, m := range listed {
			used[m.ID] = m.InUse
		}
		// one the agent is set to is kept in whatever is asked, so it is
		// among the picks too
		if _, only := provider.PickedModels(id); only {
			shown := map[string]bool{}
			if in.Shown != nil {
				for _, s := range *in.Shown {
					shown[s] = true
				}
			} else {
				// a list still sending what it hides, as it did before
				// there were picks (one opened before the switch, in
				// another window): every other listed one is shown
				for _, m := range listed {
					shown[m.ID] = !slices.Contains(in.Hidden, m.ID)
				}
			}
			var picks []string
			for _, m := range listed {
				if every[m.ID] && !own(m.ID) || !every[m.ID] && (shown[m.ID] || used[m.ID]) {
					picks = append(picks, m.ID)
				}
			}
			if err := provider.SetPickedModels(id, picks); err != nil {
				fail(rw, err)
				return
			}
			answer()
			return
		}
		var hidden []string
		if in.Shown != nil {
			// a list opened while the agent was shown only its picks, sent
			// after it was switched back: every other listed one is hidden
			for _, m := range listed {
				if !slices.Contains(*in.Shown, m.ID) {
					hidden = append(hidden, m.ID)
				}
			}
		} else {
			hidden = in.Hidden
		}
		hidden = slices.DeleteFunc(slices.Clone(hidden), func(s string) bool { return used[s] || keptID[s] || every[s] })
		for _, m := range listed {
			if every[m.ID] && own(m.ID) {
				hidden = append(hidden, m.ID)
			}
		}
		if err := provider.SetHiddenModels(id, hidden); err != nil {
			fail(rw, err)
			return
		}
		answer()
	})
}
