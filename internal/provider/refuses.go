package provider

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Refuses reports whether the gateway is known to refuse agent the model
// ref. ServedFor's false alone doesn't say so: it is also what a provider
// that isn't there right now gives, and that one is still ref's. A plugin
// that hasn't answered since magpie started, or is moving, an account
// signed out, a key taken out, a provider switched off for a while, or
// one of the files these are read from unreadable: for all of them this is
// false, and a caller keeps what it wrote for the model and says nothing.
//
// True takes something the user did, seen: the provider removed or
// switched off, or kept to other agents, the model turned off or left
// unticked, the plugin taken out or turned off, the group removed or none
// of its models left.
func Refuses(agent, ref string) bool {
	id := ThroughSelf(strings.TrimSuffix(strings.TrimSpace(ref), "[1m]"))
	if _, ok := servedEntry(agent, id); ok {
		return false
	}
	return refusesID(agent, id, 0)
}

// Has reports whether id names a model or a group the user has in magpie:
// one it serves now (Resolve), or one that is away for the moment and is
// theirs still. Its provider is switched off for a while, signed out of or
// without its key, or its plugin gives no account now; its vendor's list
// left the model out; or a group's models are all so. An agent on such a
// model is on magpie all the same: read as another vendor's, it showed as
// taken off magpie each time the provider went away, and as changed outside
// magpie when the model was picked in the agent (Hexguu on X, Open Code
// Review).
//
// One the user took away (Refuses) isn't theirs any more, and one whose
// provider magpie never saw isn't known to be: a config's own
// anthropic/claude-… on OpenRouter is spelled the same way.
func Has(id string) bool {
	if _, _, _, ok := resolveRef(id); ok {
		return true
	}
	id = ThroughSelf(strings.TrimSuffix(strings.TrimSpace(id), "[1m]"))
	if _, group := GroupIDOf(id); !group && !seen(id) {
		return false
	}
	return !refusesID("", id, 0)
}

// seen reports whether the model id (provider/model) is of a provider
// magpie has, or had: one set up now, whichever model of it, as Resolve
// takes it while the provider is on; or, out of sight, one whose list as
// last fetched (an account signed out) or as its plugin last told it has
// the model, or that a plugin says it serves.
func seen(id string) bool {
	pid, model, ok := strings.Cut(id, "/")
	if !ok || model == "" {
		return false
	}
	if slices.ContainsFunc(sharedAll(), func(p Provider) bool { return p.ID == pid }) {
		return true
	}
	if ms, _, _ := catalog.LiveShared(pid); slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == model }) {
		return true
	}
	listed, _ := plugin.Listed()
	if i := slices.IndexFunc(listed, func(pp plugin.Provider) bool { return PluginID(pp.ID) == pid }); i >= 0 {
		ms := listed[i].Models
		return len(ms) == 0 || slices.ContainsFunc(ms, func(m plugin.Model) bool { return m.ID == model })
	}
	loaded, _ := plugin.LastLoaded()
	return slices.ContainsFunc(loaded, func(l plugin.Loaded) bool {
		return slices.ContainsFunc(l.Provides, func(id string) bool { return PluginID(id) == pid })
	})
}

// refusesDeep is how many groups in groups Refuses looks into.
const refusesDeep = 8

// refusesID is Refuses for id, which isn't served; agent "" asks for any
// agent (Has), whichever the provider is kept to.
func refusesID(agent, id string, deep int) bool {
	if gid, ok := GroupIDOf(id); ok {
		return refusesGroup(agent, gid, deep)
	}
	pid, model, ok := strings.Cut(id, "/")
	if !ok {
		return false
	}
	p := lookIn(sharedAll(), pid)
	switch {
	case p == nil:
		return providerGone(strings.ToLower(strings.TrimSpace(pid)))
	case p.Off:
		return p.OffUntil == "" // else it is on again by itself
	case p.KeptToAgent(), p.SelfLeftOut(), p.ServesNone():
		return true
	case agent != "" && !p.ServesAgent(agent):
		// unless a fallback magpie can't see right now would take it; a
		// fallback's own are not followed
		return !slices.ContainsFunc(Fallbacks(*p), func(id string) bool {
			return deep < refusesDeep && !refusesID(agent, id, refusesDeep)
		})
	case !p.Ready():
		return false // its key is missing, not its model
	case slices.Contains(p.Delisted, model):
		return false // the list left it out for a while, not the user
	}
	return true // it takes requests, and none for this model
}

// refusesGroup is Refuses for group/<gid>, which isn't served: it is gone,
// or none of its models is one the gateway might still take.
func refusesGroup(agent, gid string, deep int) bool {
	if deep >= refusesDeep || FileError() != nil {
		return false
	}
	f := storedFile()
	g, ok := groupOf(f.Groups, gid)
	if !ok {
		if i := slices.IndexFunc(f.Groups, func(g Group) bool { return g.ID == gid }); i >= 0 {
			// a group magpie found that the user removed; with found groups
			// off it is as if it had never been (AutoStandInFor)
			return !f.NoAutoGroups
		}
		if g, ok = routedGroupOf(f.Groups, gid); !ok {
			return !strings.HasPrefix(gid, "auto-") || !foundMayReturn(gid)
		}
	}
	if g.Disabled {
		return true
	}
	if len(g.Match) > 0 || g.Template != "" {
		return false // its models are found in the catalog as it is now
	}
	for _, m := range g.Members {
		if slices.Contains(g.Off, m) {
			continue
		}
		id, _ := MemberEffort(m)
		if e, ok := answeredEntry(agent, id); ok && !barsEntry(agent, e) || !refusesID(agent, id, deep+1) {
			return false
		}
	}
	return true
}

// providerGone reports whether the provider pid, which isn't among the
// providers now, is one the user took away, rather than one magpie can't
// see at the moment.
func providerGone(pid string) bool {
	if FileError() != nil {
		return false
	}
	if ownStored().picks[pid].Hidden {
		return true
	}
	mv, _ := MigrationOf(pid)
	if mv.State == MoveMoving {
		return false
	}
	noAccounts := settings.AccountDiscoveryOffIn(*heldSettings())
	if slices.Contains(builtinOrder, pid) && mv.State != MovePlugin && mv.State != MoveRemoved {
		// signed out, its sign-in unread, or waiting for its plugin
		return noAccounts && !BuiltinRetired(pid)
	}
	if Preset(pid) != nil && !PluginServes(pid) {
		return true // no plugin's provider has a preset's id (PluginID)
	}
	return !pluginMayServe(pid, noAccounts)
}

// foundMayReturn reports whether gid, a group magpie finds, that isn't there
// now and whose model nothing serves, may be back without the user: one of
// the providers it was found from may be one magpie can't use, or can't
// see, at the moment. Which those were isn't kept, so it is one whose
// models, as last listed, have the group's.
func foundMayReturn(gid string) bool {
	same := heldSettings().ModelSameAs
	is := func(pid, model string) bool {
		return AutoGroupID(model) == gid || "auto-"+Slug(mergeKey(pid, model, same)) == gid
	}
	// off for a while, or its key missing
	for _, e := range entriesOf(func(p Provider) bool { return p.OffUntil != "" || !p.Off && !p.Ready() }, disabledNow()) {
		if is(e.Provider.ID, e.Model) {
			return true
		}
	}
	there := map[string]bool{}
	for _, p := range sharedAll() {
		there[p.ID] = true
		if !p.Off && slices.ContainsFunc(p.Delisted, func(m string) bool { return is(p.ID, m) }) {
			return true
		}
	}
	// signed out
	was := func(pid string) bool {
		if there[pid] || providerGone(pid) {
			return false
		}
		ms, _, _ := catalog.LiveShared(pid)
		return slices.ContainsFunc(ms, func(m catalog.Model) bool { return is(pid, m.ID) })
	}
	if slices.ContainsFunc(builtinOrder, was) {
		return true
	}
	on, err := pluginsOn()
	if err != nil {
		return true
	}
	if len(on) == 0 {
		return false
	}
	listed, known := plugin.Listed()
	of := map[string]bool{}
	for _, pp := range listed {
		pid := PluginID(pp.ID)
		of[pid] = true
		if on[pp.Spec] && !there[pid] && !providerGone(pid) &&
			(was(pid) || slices.ContainsFunc(pp.Models, func(m plugin.Model) bool { return is(pid, m.ID) })) {
			return true
		}
	}
	return !known || pluginSilent(on, func(pid string) bool { return !of[pid] })
}

// pluginMayServe reports whether the provider pid may be one of a plugin
// that is on: signed out of, or the plugins haven't said what they serve.
func pluginMayServe(pid string, noAccounts bool) bool {
	on, err := pluginsOn()
	if err != nil {
		return true
	}
	if len(on) == 0 {
		return false
	}
	listed, known := plugin.Listed()
	for _, pp := range listed {
		if PluginID(pp.ID) == pid && on[pp.Spec] {
			return !noAccounts || publicPlugin(pp)
		}
	}
	// no list has it
	return !known || pluginSilent(on, func(id string) bool { return id == pid })
}

// pluginsOn are the plugins that are on, by spec.
func pluginsOn() (map[string]bool, error) {
	l, err := plugin.LoadNow()
	if err != nil {
		return nil, err
	}
	on := map[string]bool{}
	for _, e := range l.Plugins {
		if !e.Off {
			on[e.Spec] = true
		}
	}
	return on, nil
}

// pluginSilent reports whether one of the plugins on hasn't said what it
// serves since it was last loaded: it wasn't asked, it didn't load, or it
// provides one of the providers of and gave no list with it.
func pluginSilent(on map[string]bool, of func(pid string) bool) bool {
	loaded, ok := plugin.LastLoaded()
	if !ok {
		return !plugin.Answered()
	}
	heard := map[string]bool{}
	for _, x := range loaded {
		if !on[x.Spec] {
			continue
		}
		if x.Error != "" || slices.ContainsFunc(x.Provides, func(id string) bool { return of(PluginID(id)) }) {
			return true
		}
		heard[x.Spec] = true
	}
	return len(heard) < len(on)
}
