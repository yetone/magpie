package provider

import (
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin reports how busy each model is (magpie.load), for the provider
// as a whole or for one of its accounts (Axel Burks on Discord: each
// account's plan, permissions and pool make its load its own). Routing
// reads the candidate account's own (busyOf, plugin.AccountLoad); the
// GUI shows a model's figure over the accounts that serve it, one value
// when they agree and the lowest to the highest when they don't.

// AccountLoad is how busy a model is on one of a plugin provider's
// accounts, as its plugin last said, and when: the account's own figure,
// else the provider's as a whole. User is who the account is, "" for a
// provider whose accounts aren't listed.
type AccountLoad struct {
	User string    `json:"user,omitempty"`
	Load float64   `json:"load"`
	At   time.Time `json:"at,omitzero"`
}

// LoadSpan is a model's load over the accounts that report one: Lo and Hi
// the least and most busy, the same when they agree.
type LoadSpan struct {
	Lo, Hi float64
	Each   []AccountLoad
}

// spanOf is the span of loads, ok false for none.
func spanOf(loads []AccountLoad) (LoadSpan, bool) {
	if len(loads) == 0 {
		return LoadSpan{}, false
	}
	s := LoadSpan{Lo: loads[0].Load, Hi: loads[0].Load, Each: loads}
	for _, l := range loads[1:] {
		s.Lo, s.Hi = min(s.Lo, l.Load), max(s.Hi, l.Load)
	}
	return s, true
}

// JSON is the span as /api/model-loads gives it: one number when every
// account agrees, as it was before accounts had their own, else [lo, hi].
func (s LoadSpan) JSON() any {
	if s.Lo == s.Hi {
		return s.Lo
	}
	return [2]float64{s.Lo, s.Hi}
}

// Named are the accounts of s that have a name, each without its time:
// what the GUI lists under a model's load, a lone account too (Axel Burks
// on Discord: one account's load says whose it is, as two do). A
// provider whose accounts aren't listed names none.
func (s LoadSpan) Named() []AccountLoad {
	var out []AccountLoad
	for _, l := range s.Each {
		if l.User != "" {
			out = append(out, AccountLoad{User: l.User, Load: l.Load})
		}
	}
	return out
}

// loadAccounts are the accounts of pp on, whose loads a span is over;
// nil for a provider whose accounts aren't listed (a test's, or one
// signed in before its logins were written), read by the provider's
// figure alone.
func loadAccounts(pp plugin.Provider) []pluginLogin {
	return slices.DeleteFunc(pluginLogins(pp), func(l pluginLogin) bool { return !l.On })
}

// servesOwn is whether an account whose plugin told its list (ms) serves
// the model the plugin calls own; a model@size by its model too.
func servesOwn(ms []string, own string) bool {
	base := own
	if i := strings.LastIndexByte(own, '@'); i > 0 {
		base = own[:i]
	}
	return slices.ContainsFunc(ms, func(m string) bool { return strings.EqualFold(m, own) || strings.EqualFold(m, base) })
}

// accountLoads are the loads of the plugin's own model id own on each of
// accounts that serves it and has a figure (its own or the provider's),
// in the accounts' order; with no accounts listed, the provider's figure.
func accountLoads(pp plugin.Provider, accounts []pluginLogin, own string, now time.Time) []AccountLoad {
	if accounts == nil {
		if pct, at, ok := plugin.ModelLoad(pp.ID, own, now); ok {
			return []AccountLoad{{Load: pct, At: at}}
		}
		return nil
	}
	var out []AccountLoad
	for _, l := range accounts {
		if ms := toldList(l.acct); ms != nil && !servesOwn(ms, own) {
			continue
		}
		if pct, at, ok := plugin.AccountLoad(pp.ID, l.acct.Key, own, now); ok {
			out = append(out, AccountLoad{User: l.User, Load: pct, At: at})
		}
	}
	return out
}

// ModelLoadSpans is, for the provider editor's figure by each model, how
// busy a model (the id p lists it by) is over plugin provider p's
// accounts on that serve it; its ok is false for a model with no figure
// on any of them. A plugin reports a model by its own id, so one the user
// lists by another is read by that (axelburks on Discord). nil for a
// provider not a plugin's, or one with no load reported at all, whose
// accounts are then never read.
func (p *Provider) ModelLoadSpans(now time.Time) func(model string) (LoadSpan, bool) {
	if !p.IsPlugin() {
		return nil
	}
	pp := *p.Account.plugin
	if _, ok := plugin.LoadedModels(now)[pp.ID]; !ok {
		return nil
	}
	if cur, ok := PluginOf(p.ID); ok {
		pp = cur
	}
	accounts := loadAccounts(pp)
	on := *p // the answer's own: p stays its caller's
	return func(model string) (LoadSpan, bool) {
		return spanOf(accountLoads(pp, accounts, on.OwnModelID(model), now))
	}
}

// ModelLoads is how busy each model is that a plugin reported a load for
// in the last plugin.LoadFresh, by the ref an agent's model picker gives
// it ("provider/model", lowercased), each a LoadSpan's JSON over the
// provider's accounts on that serve it: a model the user lists by another
// id (SetModelID) under that id, one listed as its own under its own. A
// model@size the plugin reported only by its model is left for the reader
// to look up by the model (axelburks on Discord: the Agents page shows it
// too). "@each" names each account's figure by the same refs, for the
// load's title on the Agents page and in the picker, as the editor's
// does (Axel Burks on Discord). "@held" has, for each agent set to one
// account of a plugin provider (Provider.AgentAccounts), that provider's
// models' figures on that account alone, by agent and then provider id,
// with an "@each" of that account's alone: the agent's picker reads
// those, and a provider held with no figure for the account says
// nothing. "@tags" has each model's tag its plugin changed while it runs
// (magpie.tag), by the same refs, "" for none: the pages draw it over the
// listed one with no new read of the list (Axel Burks on Discord).
// Nothing reported, nothing more is read.
func ModelLoads(now time.Time) map[string]any {
	out := map[string]any{}
	if tags := modelTags(); tags != nil {
		out["@tags"] = tags
	}
	loaded := plugin.LoadedModels(now)
	if len(loaded) == 0 {
		return out
	}
	type reader struct {
		pp       plugin.Provider
		accounts []pluginLogin
		models   []string
	}
	readers := map[string]reader{} // by magpie's provider id
	for ppID, models := range loaded {
		id := PluginID(ppID)
		pp := plugin.Provider{ID: ppID}
		if cur, ok := PluginOf(id); ok {
			pp = cur
		}
		readers[id] = reader{pp, loadAccounts(pp), models}
	}
	put := func(into map[string]any, id string, r reader, accounts []pluginLogin) {
		each, _ := into["@each"].(map[string][]AccountLoad)
		add := func(ref, own string) {
			s, ok := spanOf(accountLoads(r.pp, accounts, own, now))
			if !ok {
				return
			}
			into[ref] = s.JSON()
			if named := s.Named(); named != nil {
				if each == nil {
					each = map[string][]AccountLoad{}
					into["@each"] = each
				}
				each[ref] = named
			}
		}
		for _, own := range r.models {
			add(strings.ToLower(id+"/"+own), own)
		}
		for own, listed := range modelIDsOf(id).local {
			add(strings.ToLower(id+"/"+listed), own)
		}
	}
	for id, r := range readers {
		put(out, id, r, r.accounts)
	}
	held := map[string]map[string]map[string]any{}
	for _, p := range storedProviders() {
		r, ok := readers[p.ID]
		if !ok || len(p.AgentAccounts) == 0 {
			continue
		}
		for agent, ref := range normalAgentAccounts(p.AgentAccounts) {
			var one []pluginLogin
			for _, l := range r.accounts {
				if strings.EqualFold(LoginID(p.ID, l.User), ref) || strings.EqualFold(l.User, ref) {
					one = append(one, l)
				}
			}
			if one == nil {
				continue // an account it no longer has holds nothing
			}
			if held[agent] == nil {
				held[agent] = map[string]map[string]any{}
			}
			m := map[string]any{}
			put(m, p.ID, r, one)
			held[agent][strings.ToLower(p.ID)] = m
		}
	}
	if len(held) > 0 {
		out["@held"] = held
	}
	return out
}

// modelTags are the tags plugins changed (plugin.ModelTags) by ref,
// lowercased: a model the user lists by another id under that id too.
// One not listed yet is there by its own id, for when it is.
func modelTags() map[string]string {
	all := plugin.ModelTags()
	if all == nil {
		return nil
	}
	out := map[string]string{}
	for ppID, tags := range all {
		id := PluginID(ppID)
		for own, tag := range tags {
			out[strings.ToLower(id+"/"+own)] = tag
		}
		for own, listed := range modelIDsOf(id).local {
			if tag, ok := tags[strings.ToLower(own)]; ok {
				out[strings.ToLower(id+"/"+listed)] = tag
			}
		}
	}
	return out
}

// PluginTag is the tag p's plugin gave model since it listed it
// (magpie.tag), by the id the user lists it by or its own, "" for none;
// ok is false when it gave none, or p isn't a plugin's.
func (p *Provider) PluginTag(model string) (string, bool) {
	if !p.IsPlugin() {
		return "", false
	}
	return plugin.ModelTag(p.Account.plugin.ID, p.OwnModelID(model))
}
