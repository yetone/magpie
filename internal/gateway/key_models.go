package gateway

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// A gateway key may be held to some models (#882, access.Key.Models): it
// is shown only those in the model lists, and a request of it for another
// is refused before any provider is asked. A model is held to by its
// provider's id and its own, "<provider>/<model>", whatever the agent
// called it. A routing group passes when the key names it, "group/<id>"
// (or "group/*", every group), a group magpie found by its auto/<model>
// too, either id passing for the other (allows), and then every member of
// it does, through it. A group of the user's own the key doesn't name is
// never the key's, however few models it has and all of them the key's
// (kautism on Discord: a key given gemini 3.8 was shown, and could use, a
// group the user made of gemini 3.8 alone, a group never handed out); a
// group magpie found, one model several providers serve, passes when
// every model in it does, as it is that model.

// magpieChoseKey marks, in a request's context, a call magpie makes for a
// model the user picked in its settings rather than the caller (a web
// search's, an image description's, a Codex title's): the key's models
// don't hold it.
type magpieChoseKey struct{}

func magpieChose(ctx context.Context) context.Context {
	return context.WithValue(ctx, magpieChoseKey{}, true)
}

// keyHolds is the calling key's models, when they hold this request: the
// models it lists, and those a limit of some models it has spent counts
// (access.Identity.Spent, zola_xynb on X), which hold magpie's own calls
// for the key too, as their spend counts in it.
func keyHolds(r *http.Request) (access.Identity, bool) {
	who := access.Caller(r.Context())
	if chose, _ := r.Context().Value(magpieChoseKey{}).(bool); chose {
		if len(who.Spent) == 0 {
			return who, false
		}
		who.Models, who.AccountModels = nil, false
		who.KeyID = "" // nor do the keys a group is bound to (groupBarred)
		return who, true
	}
	// the accounts its agent was set to use alone (HeldToAgent) hold which
	// account serves it, as accountHolds says, not what it may ask for
	return who, who.KeyHeld() || len(who.Spent) > 0
}

// keyAllows is whether the calling key may use one of p's models, nil when
// the key isn't held to any (keyHolds): for a model the client names inside
// a request, beside the one it asks for (Claude Code's advisor).
func keyAllows(r *http.Request, p provider.Provider) func(model string) bool {
	who, held := keyHolds(r)
	if !held {
		return nil
	}
	on := p // p itself, taken by the func, went to the heap for every request
	return func(model string) bool { return modelAllowed(who, on, model) }
}

// keyListHolds is keyHolds for a list of models shown to the key: a
// spent limit leaves its models listed, as a spent limit of the whole key
// does, and a request for one is told why it is refused.
func keyListHolds(r *http.Request) (access.Identity, bool) {
	// the accounts its agent was set to use hold which account serves it,
	// not the models listed to it (#8635)
	who := access.Caller(r.Context()).BeforeAgent()
	who.Spent = nil
	if !who.Restricted() {
		return who, false
	}
	if chose, _ := r.Context().Value(magpieChoseKey{}).(bool); chose {
		return who, false
	}
	return who, true
}

// spentFor is the key's spent limit that counts provider p's model, by
// any id the model goes by, the one that resets last when several do.
func spentFor(who access.Identity, p provider.Provider, model string) (access.SpentScope, bool) {
	if len(who.Spent) == 0 {
		return access.SpentScope{}, false
	}
	return who.SpentOn(p.CountedAs(model))
}

// spentRef is the spent limit a request for ref is refused by: a model's
// that counts it, or for a routing group the key may use, the one of its
// members' that resets last, when each member is spent or not the key's.
func spentRef(who access.Identity, ref string) (access.SpentScope, bool) {
	if len(who.Spent) == 0 {
		return access.SpentScope{}, false
	}
	if g, ms, isGroup := provider.FindGroup(ref); isGroup {
		if !groupAllowed(who, g, ms) {
			return access.SpentScope{}, false
		}
		return spentOfMembers(who, keyMembers(who, ms))
	}
	if sid, ok := provider.AutoStandIn(ref); ok {
		ref = sid
	}
	p, model, ok := provider.Resolve(ref)
	if !ok {
		return access.SpentScope{}, false
	}
	return spentFor(who, p, model)
}

// spentOfMembers is the spent limit of the key's that counts one of a
// routing group's members ms, the one that resets last when several do.
func spentOfMembers(who access.Identity, ms []provider.Member) (access.SpentScope, bool) {
	var out access.SpentScope
	found := false
	for _, m := range ms {
		if s, ok := spentFor(who, m.Provider, m.Model); ok && (!found || s.Reset.After(out.Reset)) {
			out, found = s, true
		}
	}
	return out, found
}

// keyGroupRefusal is keyModelRefusal for a routing group whose members ms
// a route found itself (an embedding, image or video group's, which
// provider.FindGroup's chat members leave out): its 429 when a spent limit
// counts one of them.
func keyGroupRefusal(w http.ResponseWriter, who access.Identity, ref string, ms []provider.Member) (int, string) {
	if s, ok := spentOfMembers(who, ms); ok {
		return spentRefusal(w, s)
	}
	return keyModelRefusal(w, who, ref)
}

// groupRefusal is keyGroupRefusal for the group g itself, whose members ms
// r's key may be served by may be none (groupShut).
func groupRefusal(w http.ResponseWriter, who access.Identity, ref string, g provider.Group, ms []provider.Member) (int, string) {
	if groupShut(who, g, ms) {
		return http.StatusForbidden, groupKeysError(who, g)
	}
	return keyGroupRefusal(w, who, ref, ms)
}

// keyModelRefusal is the status and message a request for ref its key may not
// use is answered with: a 429 saying the limit and when it resets, with
// Retry-After, when a limit of the key's spent on it is why, else
// keyModelError's 403. It names no reset in remoteKeyLimitHeader: a
// magpie using this one as a remote rests only the model on it, as the
// key's other models are still served.
func keyModelRefusal(w http.ResponseWriter, who access.Identity, ref string) (int, string) {
	if g, ms, ok := provider.FindGroup(ref); ok && groupShut(who, g, ms) {
		return http.StatusForbidden, groupKeysError(who, g)
	}
	if s, ok := spentRef(who, ref); ok {
		return spentRefusal(w, s)
	}
	return http.StatusForbidden, keyModelError(who, ref)
}

// groupKeysError is what a key is told of a routing group bound to other
// keys (groupBarred), or whose every model is in groups that are
// (groupShut); those aren't named to a key that may not see them.
func groupKeysError(who access.Identity, g provider.Group) string {
	if !groupBarred(who, g) {
		return fmt.Sprintf("The gateway key %q may not use %s: every model in the routing group is in a group bound to other gateway keys. Bind this key to that group too in its editor on magpie's Routing page, or use another model.",
			who.KeyName, g.Ref())
	}
	return fmt.Sprintf("The gateway key %q may not use %s: the routing group is bound to other gateway keys. Bind this key to it in the group's editor on magpie's Routing page, or use another model.",
		who.KeyName, g.Ref())
}

// spentRefusal is keyModelRefusal's 429 for the spent limit s.
func spentRefusal(w http.ResponseWriter, s access.SpentScope) (int, string) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(s.Reset.Sub(limitClock()).Seconds()+0.999))))
	w.Header().Set("X-Should-Retry", "false")
	return http.StatusTooManyRequests, s.Why
}

// spentAmong is the spent limit of the key's that counts one of cs, the
// one that resets last when several do.
func spentAmong(who access.Identity, cs []candidate) (access.SpentScope, bool) {
	var out access.SpentScope
	found := false
	for _, c := range cs {
		if s, ok := spentFor(who, c.p, c.model); ok && (!found || s.Reset.After(out.Reset)) {
			out, found = s, true
		}
	}
	return out, found
}

// accountHolds is the calling key's accounts, when they hold this
// request: magpie's own calls for the key — a web search, a picture
// described, a Codex title — are of the models the user picked, so the
// models don't hold them, but their spend lands on an account or key all
// the same, and the accounts hold them too.
func accountHolds(r *http.Request) (access.Identity, bool) {
	who := access.Caller(r.Context())
	return who, len(who.Accounts) > 0
}

// accountHoldsOn is accountHolds for a way to provider pid that goes
// around routing (Codex's own sign-in): held by a key's or a group's
// accounts, on every provider as ever; by those its agent was set to use
// alone (HeldToAgent), only on a provider they name.
func accountHoldsOn(r *http.Request, pid string) bool {
	who, held := accountHolds(r)
	return held && (!who.AgentOnly() || who.NamesProvider(pid))
}

// allows is who.Allows, a found group named by either of its ids: a key
// held to auto/<model> (as the model lists give it, any spelling of the
// model) may use group/auto-<slug>, the id the gateway routes it by, and
// one held to group/auto-<slug> or group/* the auto/<model> an agent asks
// for, which the gateway takes back to that id (validateModel). A pattern
// of auto/ ids ("auto/*") holds to the groups' auto/<model>.
func allows(who access.Identity, ids ...string) bool {
	if who.Allows(ids...) {
		return true
	}
	for _, id := range ids {
		if !strings.HasPrefix(id, provider.GroupPrefix+"auto-") {
			continue
		}
		if pub := provider.PublicRef(id); pub != id && who.Allows(pub) {
			return true
		}
		for _, p := range who.Models {
			if !strings.Contains(p, "*") && strings.HasPrefix(p, provider.AutoPrefix) && strings.EqualFold(provider.CanonicalRef(p), id) {
				return true
			}
		}
	}
	return false
}

// modelAllowed says the key may use provider p's model. A model the user lists by an id of their own (provider.SetModelID) is
// the one model by either id, so a key held to one may use the other:
// one written before the id was given, or an agent's old ref to the
// provider's own id.
func modelAllowed(who access.Identity, p provider.Provider, model string) bool {
	if _, spent := spentFor(who, p, model); spent {
		return false // a limit of the key's that counts it is spent
	}
	return modelListed(who, p, model)
}

// modelListed is modelAllowed by the key's models alone.
func modelListed(who access.Identity, p provider.Provider, model string) bool {
	if allows(who, p.ID+"/"+model) {
		return true
	}
	if own := p.OwnModelID(model); own != model {
		return allows(who, p.ID+"/"+own)
	}
	if local := p.ListedModelID(model); local != model {
		return allows(who, p.ID+"/"+local)
	}
	return false
}

// memberAllowed says the key may use a routing group's member: the model,
// or a group it is reached through that the key names.
func memberAllowed(who access.Identity, m provider.Member) bool {
	return modelAllowed(who, m.Provider, m.Model) || len(m.Path) > 0 && allows(who, m.Path...)
}

// groupNamed says the key names the routing group g itself.
func groupNamed(who access.Identity, g provider.Group) bool {
	return g.ID != "" && (allows(who, provider.GroupPrefix+g.ID) || who.Allows(g.Ref()))
}

// groupAllowed says the key may use the routing group g: it names it, or
// g is a group magpie found (foundGroup) and the key may use every member
// of it. A group of the user's own that a key listing models doesn't name
// is not its, every member its or not: what the key lists is what it was
// given (kautism). A key that names accounts and no model was given every
// model of their providers (access.HeldModels, Linka), and a group of
// those alone is one of them, as before.
// Every route asks this: the model lists (entryAllowed), a request on
// each API, count_tokens, embeddings, images, videos, the decision
// groups, a subagent's and masking's route.
// A member a spent limit counts doesn't take the group away from the key:
// the request goes on to the others (groupKeeps).
func groupAllowed(who access.Identity, g provider.Group, ms []provider.Member) bool {
	if groupShut(who, g, ms) {
		return false
	}
	ms = keyMembers(who, ms)
	who.Spent = nil
	return groupNamed(who, g) || (foundGroup(g) || who.AccountModels) && membersAllowed(who, ms)
}

// groupBarred says the routing group g is bound to some gateway keys
// (provider.Group.Keys, Xerxes754 on X) and who's key is none of them,
// nor issued under one: such a key may neither use the group nor see it
// listed, whatever models it may use, a key held to none included. It
// is the one check a key not held to some models goes through too
// (groupGiven, keyAllowed, keyListed); a key held to some is asked it in
// groupAllowed. A request with no key — this computer's own, which key
// limits never hold either — is never barred.
func groupBarred(who access.Identity, g provider.Group) bool {
	if len(g.Keys) == 0 || who.KeyID == "" {
		return false
	}
	for k := &who; k != nil; k = k.Issuer {
		if k.KeyID != "" && slices.Contains(g.Keys, k.KeyID) {
			return false
		}
	}
	return true
}

// keyMembers is the members ms of a routing group who's key may be served
// by: a group bound to other keys (groupBarred) is closed to it inside
// another group too, where it is a member, a fallback or one of a group
// that is, or any key that may use the outer group had its models through
// that (#5827). A model the outer group has at an open place as well is
// served from there.
func keyMembers(who access.Identity, ms []provider.Member) []provider.Member {
	if who.KeyID == "" {
		return ms
	}
	return provider.GroupsOut(ms, func(g provider.Group) bool { return groupBarred(who, g) })
}

// groupShut says the routing group g, its members ms, has nothing for
// who's key: g is bound to other keys (groupBarred), or every member of
// it is in a group that is (keyMembers).
func groupShut(who access.Identity, g provider.Group, ms []provider.Member) bool {
	return groupBarred(who, g) || len(ms) > 0 && len(keyMembers(who, ms)) == 0
}

// openMembers is keyMembers for a request: ms as they are on one no key
// bars (withGatewayKey), and when none would be left, which groupGiven,
// asked of every routing group before it is sent to, refuses.
func openMembers(r *http.Request, ms []provider.Member) []provider.Member {
	if !withGatewayKey(r) {
		return ms
	}
	if open := keyMembers(access.Caller(r.Context()), ms); len(open) > 0 {
		return open
	}
	return ms
}

// openLead is openMembers with p's model, the member a request that names
// the group resolved to: the first member left when that one is closed to
// its key, so what is sent to the group's first by itself (a token count,
// a drawing nothing was planned for) isn't sent there.
func openLead(r *http.Request, p provider.Provider, model string, ms []provider.Member) (provider.Provider, string, []provider.Member) {
	open := openMembers(r, ms)
	if len(open) < len(ms) && !slices.ContainsFunc(open, func(m provider.Member) bool { return m.Provider.ID == p.ID && m.Model == model }) {
		p, model = open[0].Provider, open[0].Model
	}
	return p, model, open
}

// countedLead is openLead for a count of id's tokens, a model or a routing
// group as a request may name one; p's model as it is for a model.
func countedLead(r *http.Request, id string, p provider.Provider, model string) (provider.Provider, string) {
	if !withGatewayKey(r) || !provider.GroupsBound() {
		return p, model
	}
	if gid, ok := provider.GroupFor(id); ok {
		id = gid
	}
	if sid, ok := provider.AutoStandIn(id); ok {
		id = sid
	}
	if _, ms, ok := provider.FindGroup(id); ok {
		p, model, _ = openLead(r, p, model, ms)
	}
	return p, model
}

// groupGiven says a request may use the routing group g: held to some
// models (keyHolds' who and held), as groupAllowed says; else unless g
// is closed to its key (groupShut). A call magpie makes for
// a model the user picked in its settings (magpieChose) is held by no
// key, as keyHolds says.
func groupGiven(r *http.Request, who access.Identity, held bool, g provider.Group, ms []provider.Member) bool {
	if held {
		return groupAllowed(who, g, ms)
	}
	if chose, _ := r.Context().Value(magpieChoseKey{}).(bool); chose {
		return true
	}
	return !groupShut(access.Caller(r.Context()), g, ms)
}

// withGatewayKey says r comes with a gateway key that a routing group bound to
// other keys bars (groupBarred): any key, but on a call magpie makes for
// a model the user picked (magpieChose).
func withGatewayKey(r *http.Request) bool {
	if chose, _ := r.Context().Value(magpieChoseKey{}).(bool); chose {
		return false
	}
	return access.Caller(r.Context()).KeyID != ""
}

// foundGroup says g is a group magpie found (one model several providers
// serve, auto/<model>), the user's changes to it kept or not.
func foundGroup(g provider.Group) bool {
	return g.Auto || strings.HasPrefix(g.ID, "auto-")
}

// keyGroupFor is provider.GroupFor for the request's gateway key: a bare
// name that is a routing group of the user's the key may not use, and a
// model it may use, is that model for the key, as it would be were there
// no such group — the key is held away from the group, not from the model
// (a group the user named gemini-3.8, a key given google/gemini-3.8
// asking for gemini-3.8). Every other name is GroupFor's.
func keyGroupFor(r *http.Request, id string) (string, bool) {
	gid, ok := provider.GroupFor(id)
	if !ok {
		return gid, ok
	}
	who, held := keyHolds(r)
	if !held && !withGatewayKey(r) {
		return gid, true
	}
	if g, ms, found := provider.FindGroup(gid); !found || groupGiven(r, who, held, g, ms) {
		return gid, true
	}
	if p, model, served := provider.Resolve(id); served && !provider.IsGroupRef(id) && (!held || modelAllowed(who, p, model)) {
		return "", false
	}
	return gid, true
}

// groupKeeps is the members of g a request through it may go to for the
// key: every one when it names g, else those it may use; neither one a
// spent limit of the key's counts (zola_xynb: a group goes on to the
// models left, midway too, as the next request finds the limit spent).
func groupKeeps(who access.Identity, g provider.Group, ms []provider.Member) map[string]bool {
	out := map[string]bool{}
	named := groupNamed(who, g)
	for _, m := range ms {
		if _, spent := spentFor(who, m.Provider, m.Model); spent {
			continue
		}
		if named || memberAllowed(who, m) {
			out[m.Provider.ID+"/"+m.Model] = true
		}
	}
	return out
}

// membersAllowed says the key may use every member of a routing group:
// one it may use only some of is the key's no more than an empty one.
func membersAllowed(who access.Identity, ms []provider.Member) bool {
	if len(ms) == 0 {
		return !who.Restricted()
	}
	for _, m := range ms {
		if !memberAllowed(who, m) {
			return false
		}
	}
	return true
}

// keyList weighs a model list's entries for one request's key (#1762):
// the routing groups are read once for the list, not once an entry —
// each read is every provider's models, its files stat'ed again, and a
// list of 1,000 models with 500 groups took seconds — and each
// provider's accounts and keys once, not once a model. Nothing is kept
// past the request, so the next sees a group, account or key's models
// changed, as before.
type keyList struct {
	who  access.Identity
	find func(string) (provider.Group, []provider.Member, bool)
	refs map[string][]provider.AccountRef
}

func newKeyList(who access.Identity) *keyList {
	return &keyList{who: who, find: provider.GroupFinder(), refs: map[string][]provider.AccountRef{}}
}

// entryAllowed says the key is shown a model of the catalog — and some
// account or key it may use serves it (#905): one the provider's
// accounts are set not to serve (#474) is none of the key's.
func (k *keyList) entryAllowed(e provider.Entry) bool {
	who := k.who
	if !who.Restricted() {
		return true
	}
	if e.Group != "" {
		g, ms, ok := k.find(e.ID)
		if !ok || !groupAllowed(who, g, ms) {
			return false
		}
		for _, m := range ms {
			if k.accountServes(m.Provider, m.Model) {
				return true
			}
		}
		return false
	}
	if !modelAllowed(who, *e.Provider, e.Model) {
		return false
	}
	return k.accountServes(*e.Provider, e.Model)
}

// accountServes is accountServes with p's accounts and keys read once
// for the list.
func (k *keyList) accountServes(p provider.Provider, model string) bool {
	if len(k.who.Accounts) == 0 {
		return true
	}
	refs, ok := k.refs[p.ID]
	if !ok {
		refs = p.AccountIDs()
		k.refs[p.ID] = refs
	}
	return accountServesOn(k.who, p, model, refs)
}

// accountServes says some account or key the key may use serves the provider's
// model: an account of several set to serve other models only (#474) is
// one the key may use, and none of the key's.
func accountServes(who access.Identity, p provider.Provider, model string) bool {
	if len(who.Accounts) == 0 {
		return true
	}
	return accountServesOn(who, p, model, p.AccountIDs())
}

// accountServesOn is accountServes over refs, p's accounts and keys.
func accountServesOn(who access.Identity, p provider.Provider, model string, refs []provider.AccountRef) bool {
	if len(refs) == 0 {
		// a provider with no account and no key (a local ollama): the
		// list holds a key to some accounts of the providers it names
		// (AllowsAccount's rule), so one it names none of serves as it
		// always did; one it names — an entry kept after its last account
		// or key went — serves none, holding the key closer
		return who.AllowsAccount(p.ID, "")
	}
	for _, r := range refs {
		if !who.AllowsAccount(p.ID, r.ID) {
			continue
		}
		ref := r.User
		if r.Key {
			ref = r.ID // a key's own list is keyed by its fingerprint
		}
		if p.AccountServes(ref, model) {
			return true
		}
	}
	return false
}

// keyAllowed filters the catalog to what the calling key may use.
func keyAllowed(r *http.Request, es []provider.Entry) []provider.Entry {
	who, held := keyListHolds(r)
	if !held {
		if !withGatewayKey(r) || !provider.GroupsBound() {
			return es
		}
		// a key held to no models still isn't shown a group bound to
		// other keys (groupBarred)
		find := provider.GroupFinder()
		return slices.DeleteFunc(slices.Clone(es), func(e provider.Entry) bool {
			if e.Group == "" {
				return false
			}
			g, ms, ok := find(e.ID)
			return ok && groupShut(who, g, ms)
		})
	}
	k := newKeyList(who)
	out := make([]provider.Entry, 0, len(es))
	for _, e := range es {
		if k.entryAllowed(e) {
			out = append(out, e)
		}
	}
	return out
}

// keyListed is keyAllowed for a list given to a caller (shown, from
// CatalogFor or CatalogOf): a model a routing group listing alone keeps
// out of the lists (provider.GroupStandIns) is the group's there only for
// a caller the group is given. A key that may use none of the groups
// standing in for it is listed the model itself, when it may use it, as
// nothing stands in for it for the key (luckymanjc on Discord, 11-05: a
// key held to every Codex model and his three accounts, his Remote
// magpie's, was listed GPT-6-Luna alone, the one Codex model no group of
// his listed alone). So is one its provider leaves to the groups that have it
// (Provider.HideGrouped). agent is whose list it is, "" no agent's; off is
// the list's own picks (ModelOff), nil for none; a model they leave out
// stays out.
func keyListed(r *http.Request, agent string, shown []provider.Entry, off func(string) bool) []provider.Entry {
	shown = notesUntold(r, keyHeldListed(r, agent, shown, off))
	// a list not made for the agent asking (CatalogOf), and what a group
	// stood in for, still have the providers kept from it
	if kept := provider.KeptFrom(heldAs(r)); kept != nil {
		shown = slices.DeleteFunc(slices.Clone(shown), kept)
	}
	return keyLevelsListed(r, shown)
}

// notesUntold is shown without the user's notes on their routing groups
// (provider.Entry.Note, each group's description in the lists) for a
// caller the gateway is shared with (listTrimmed: a gateway key, or
// another computer): the notes are the owner's own words, as the
// provider labels it isn't told are (toldModels). shown is shared and
// read only, so a list with a note is copied first.
func notesUntold(r *http.Request, shown []provider.Entry) []provider.Entry {
	if !listTrimmed(r) || !slices.ContainsFunc(shown, func(e provider.Entry) bool { return e.Note != "" }) {
		return shown
	}
	shown = slices.Clone(shown)
	for i := range shown {
		shown[i].Note = ""
	}
	return shown
}

// keyHeldListed is keyListed with the notes as they are.
func keyHeldListed(r *http.Request, agent string, shown []provider.Entry, off func(string) bool) []provider.Entry {
	who, held := keyListHolds(r)
	if !held && (!withGatewayKey(r) || !provider.GroupsBound()) {
		return shown
	}
	if ins := provider.GroupStandIns(agent); len(ins) > 0 {
		find := provider.GroupFinder()
		given := func(id string) bool {
			g, ms, ok := find(id)
			return ok && (held && groupAllowed(who, g, ms) || !held && !groupShut(who, g, ms))
		}
		in := make(map[string]bool, len(shown))
		for _, e := range shown {
			in[e.ID] = true
		}
		shown = slices.Clone(shown)
		for _, s := range ins {
			e := s.Entry
			if in[e.ID] || off != nil && off(e.ID) || held && !modelAllowed(who, *e.Provider, e.Model) || slices.ContainsFunc(s.Groups, given) {
				continue
			}
			// beside its provider's other models, where it would be
			// listed were no group listing alone
			at := len(shown)
			for i := len(shown) - 1; i >= 0; i-- {
				if shown[i].Group == "" && shown[i].Provider.ID == e.Provider.ID {
					at = i + 1
					break
				}
			}
			shown = slices.Insert(shown, at, e)
			in[e.ID] = true
		}
	}
	return keyAllowed(r, shown)
}

// allowedCandidates leaves out of a plan the providers' models the key
// may not use — a model's fallbacks are other models — and the accounts
// and keys it may not either, through a named group too: naming a group
// is not naming its accounts. The plan's order keeps step with what is
// left, and an account the key may not use is said on the plan's left,
// held. members are the group's the key may go to through it
// (groupKeeps), nil for a model. held says every candidate was an
// account or key the key may not use.
func allowedCandidates(who access.Identity, cs []candidate, pl planned, members map[string]bool) ([]candidate, planned, bool) {
	out := cs[:0:0]
	order := pl.order[:0:0]
	held := false
	for i, c := range cs {
		if !members[c.p.ID+"/"+c.model] && !modelAllowed(who, c.p, c.model) {
			continue // a model the key may not use: skipped, as before
		}
		if !accountAllowed(who, &c) {
			held = true
			if i < len(pl.order) {
				w := pl.order[i]
				w.Held, w.HeldBy = true, who.Group
				pl.left = append(pl.left, w)
			}
			continue
		}
		out = append(out, c)
		if i < len(pl.order) {
			order = append(order, pl.order[i])
		}
	}
	pl.order = order
	// nor is one held for its credits there for a reset to bring back, or
	// one past its cap for a conversation kept strictly on it
	gone := func(c *candidate) bool {
		return !members[c.p.ID+"/"+c.model] && !modelAllowed(who, c.p, c.model) || !accountAllowed(who, c)
	}
	pl.held = lessThose(pl.held, gone)
	pl.capped = lessThose(pl.capped, gone)
	// nor one whose own list lacks the model, asked once those that list
	// it refused the model (unlistedNext)
	var unlisted []candidate
	var unlistedW []Weighed
	for i, c := range pl.unlisted {
		if !gone(&c) {
			unlisted, unlistedW = append(unlisted, c), append(unlistedW, pl.unlistedW[i])
		}
	}
	pl.unlisted, pl.unlistedW = unlisted, unlistedW
	return out, pl, held && len(out) == 0
}

// accountAllowed says the key may use a candidate's account or key: a
// signed-in account by its stable id, kept through renames, a key by its
// fingerprint — "<provider>/<ref>", told apart in lower case, as
// accounts are. A key that lists none uses every account, as keys
// always did.
func accountAllowed(who access.Identity, c *candidate) bool {
	if len(who.Accounts) == 0 {
		return true
	}
	// held to some of a Remote magpie's own accounts: it serves only when
	// it holds the request to them (passOnHold), which one from before
	// wouldn't
	if c.p.IsRemoteMagpie() {
		if _, held := who.RemoteHeld(c.p.ID); held && !provider.RemoteHolds(context.Background(), c.p) {
			return false
		}
	}
	return who.AllowsAccount(c.p.ID, c.p.AccountID())
}

// heldByGroup is r with its caller held to the routing group g's own
// accounts too (Group.Accounts, duanckham on X): a request through the
// group is held to them by everything that holds one to its gateway key's
// accounts (accountHolds, accountAllowed, onKeys, allowedKey), on every
// route, as one rule (access.HeldToGroup). A group with none is r.
func heldByGroup(r *http.Request, g provider.Group) *http.Request {
	if len(g.Accounts) == 0 {
		return r
	}
	who := access.Caller(r.Context()).HeldToGroup(cmp.Or(g.Name, g.ID), g.Accounts)
	return r.WithContext(access.WithIdentity(r.Context(), who))
}

// memberOn is r held to the one account m is sent on, when it names one
// (EastonXvii on X), for the paths that go over a member's accounts
// themselves (a drawing's, a video's): r for a member on any.
func memberOn(r *http.Request, g provider.Group, m provider.Member) *http.Request {
	if m.Account == "" {
		return r
	}
	if len(m.Via) > 0 {
		g = m.Via[len(m.Via)-1]
	}
	who := access.Caller(r.Context()).HeldToGroup(cmp.Or(g.Name, g.ID), []string{m.Account})
	return r.WithContext(access.WithIdentity(r.Context(), who))
}

// heldByGroupAt is heldByGroup for the routing group id names, as a
// request may name one (a bare group's name, auto/<model>); r when it
// names none.
func heldByGroupAt(r *http.Request, id string) *http.Request {
	if gid, ok := provider.GroupFor(id); ok {
		id = gid
	}
	if sid, ok := provider.AutoStandIn(id); ok {
		id = sid
	}
	if g, ms, ok := provider.FindGroup(id); ok {
		r = heldByGroup(r, g)
		// counted on the member it resolves to: on its own account alone
		// when it names one (EastonXvii on X), as planLevel sends it
		if p, model, ok := provider.Resolve(id); ok {
			p, model, ms := openLead(r, p, model, ms)
			if i := slices.IndexFunc(ms, func(m provider.Member) bool { return m.Provider.ID == p.ID && m.Model == model }); i >= 0 && ms[i].Account != "" {
				g := g
				if len(ms[i].Via) > 0 {
					g = ms[i].Via[len(ms[i].Via)-1]
				}
				who := access.Caller(r.Context()).HeldToGroup(cmp.Or(g.Name, g.ID), []string{ms[i].Account})
				r = r.WithContext(access.WithIdentity(r.Context(), who))
			}
		}
	}
	return r
}

// groupHeld is the name of the first of gs, routing groups a candidate is
// reached through, held to accounts (Group.Accounts) that leave its account
// or key out — by AllowsAccount, a gateway key's rule; "" for none.
func groupHeld(c *candidate, gs []provider.Group) string {
	for _, g := range gs {
		if len(g.Accounts) > 0 && !(access.Identity{Accounts: g.Accounts}).AllowsAccount(c.p.ID, c.p.AccountID()) {
			return cmp.Or(g.Name, g.ID)
		}
	}
	return ""
}

// onAccountOf is whether m is sent on the account or key of its provider
// whose stable id is account: any, when it names none of its own.
func onAccountOf(m provider.Member, account string) bool {
	return m.Account == "" || (access.Identity{Accounts: []string{m.Account}}).AllowsAccount(m.Provider.ID, account)
}

// memberHeld is the name of g, the group m is a member of, when m names
// an account of its own (Member.Account, EastonXvii on X) other than c's;
// "" when it names none or c's.
func memberHeld(c *candidate, m provider.Member, g provider.Group) string {
	if onAccountOf(m, c.p.AccountID()) {
		return ""
	}
	if len(m.Via) > 0 {
		g = m.Via[len(m.Via)-1] // the group in the group that names it
	}
	return cmp.Or(g.Name, g.ID)
}

// allowedKey is p sent on the first of its keys in use the calling key
// may use (#905), for the paths that send on one key of the provider
// rather than over its candidates — a Grok or Volcengine video, which is
// asked after on the first key again — in place of the first, which may
// be one the key may not: a key held to a later one is sent on it, and
// refused only when it may use none. A provider of an account keeps its
// one account, checked as it is; one with no account and no key (a local
// ollama) has nothing to hold. A key's own list of models (#474) is not
// weighed here; the paths that can go over the keys do (onKeys, a
// drawing's, the decision path's).
func allowedKey(who access.Identity, p provider.Provider, model string) (provider.Provider, bool) {
	if p.Key == "" {
		return p, p.Account == nil && !who.Bars(p.ID) || accountAllowed(who, &candidate{p: p, model: model})
	}
	for _, k := range p.KeysOn() {
		if q := p.WithKey(k); accountAllowed(who, &candidate{p: q, model: model}) {
			return q, true
		}
	}
	return p, false
}

// onKeys is the keys or accounts of p a request for model that isn't a
// chat goes over (a drawing, a video, an embedding), as a chat's go over
// them (#1657): in its routing's order, a key or account whose own list
// of models (#474) leaves the model out never, one the vendor lists the
// model to another only after those that list it, and those the calling
// key may not use (#905) left out. p's fallback models are not among
// them. With none left it gives the status and what the caller is told:
// 403 when every one is set not to serve the model, or is one the calling
// key may not use. A provider with no key and no account (a local ollama)
// is itself, unless it is kept to other agents (Identity.Bars).
func (s *Server) onKeys(r *http.Request, p provider.Provider, model, asked string) ([]candidate, int, string) {
	cs, _, code, msg := s.onKeysPlanned(r, p, model, asked, planned{media: true})
	return cs, code, msg
}

// onKeysPlanned is onKeys with the plan too, its order in step with the
// candidates and what was left out on its left, a refusal's as well: an
// account the request pins (pinTo) is looked for in both. of says what the
// request is: a media one's, or a Skydive session's, which is weighed as
// the chats its account answers (planFor).
func (s *Server) onKeysPlanned(r *http.Request, p provider.Provider, model, asked string, of planned) ([]candidate, planned, int, string) {
	if provider.StaysHere(r.Context(), p) {
		// it works in a folder on this computer, and the agent asking
		// isn't connected here (local_folder.go)
		return nil, planned{}, http.StatusForbidden, provider.LocalFolderError(p, asked)
	}
	if p.Account == nil && p.Key == "" && len(p.BudgetsOn()) == 0 {
		if who := access.Caller(r.Context()); who.Bars(p.ID) {
			return nil, planned{}, http.StatusForbidden, keyAccountsError(who, asked)
		}
		return []candidate{{p: p, model: model, rest: p.ID}}, planned{}, 0, ""
	}
	q := p.Alone()
	cs, pl := s.planFor(q, model, provider.Chat, nil, of)
	if len(cs) == 0 && slices.ContainsFunc(pl.left, func(w Weighed) bool { return w.Capped > 0 }) {
		// every key held at its spend cap, or the provider at its
		// budget (#1410): refused as a chat or a drawing is
		// (drawingAccounts), never sent on regardless
		msg, _ := cappedError(asked, toldTo(withKey(r.Context()), pl.left), time.Now())
		return nil, pl, http.StatusTooManyRequests, msg
	}
	if len(cs) == 0 && slices.ContainsFunc(pl.left, func(w Weighed) bool { return w.Barred }) && !slices.ContainsFunc(pl.left, func(w Weighed) bool { return !w.Barred && !w.StandIn }) {
		return nil, pl, http.StatusForbidden, barredError(asked, pl.left)
	}
	if keyWho, held := accountHolds(r); held {
		// whether the key may use the model is the caller's to say, which
		// may go to it through a group: here it is the accounts alone
		models := map[string]bool{}
		for _, c := range cs {
			models[c.p.ID+"/"+c.model] = true
		}
		cs, pl, _ = allowedCandidates(keyWho, cs, pl, models)
		if len(cs) == 0 {
			return nil, pl, http.StatusForbidden, keyAccountsError(keyWho, asked)
		}
	}
	if len(cs) == 0 {
		cs = []candidate{{p: p, model: model, rest: p.ID}}
	}
	return cs, pl, 0, ""
}

// keyModelError is what a request for a model its key may not use is told.
func keyModelError(who access.Identity, model string) string {
	return fmt.Sprintf("The gateway key %q may not use %s; it may use %s. Change the key's models in magpie's Gateway page, or use a model it has.",
		who.KeyName, model, strings.Join(who.Models, ", "))
}

// keyAccountsError is what a request every candidate of which was an
// account or key its key may not use is told — or its routing group,
// held to some accounts (who.Group).
func keyAccountsError(who access.Identity, model string) string {
	if who.AgentOnly() {
		return agentAccountsError(who, model)
	}
	also := keyAgentAlso(who)
	if who.Group != "" {
		msg := fmt.Sprintf("The routing group %q is held to some accounts, and none of the accounts or keys behind %s is one of them; it may use %s. Change the group's accounts in magpie's Routing page",
			who.Group, model, keyAccountNames(who))
		if who.KeyName != "" {
			msg += fmt.Sprintf(" (and the gateway key %q's in its Gateway page)", who.KeyName)
		}
		return msg + ", or use an account it has." + also
	}
	return fmt.Sprintf("The gateway key %q is not allowed to use the accounts behind %s: no account or key behind it is one the key may use; it may use %s. Change the key's accounts in magpie's Gateway page, or use an account it has.",
		who.KeyName, model, keyAccountNames(who)) + also
}

// keyAgentAlso is what a key's 403 adds when the request's agent is set
// to use some accounts alone too: the key's accounts and the agent's
// share none. The agent's are not named: none is the key's, and the
// key's holder may be someone the key was shared with, who is told only
// the accounts the key may use (keyAccountNames).
func keyAgentAlso(who access.Identity) string {
	if who.Agent == "" {
		return ""
	}
	if len(agentAccounts(who.Agent)) == 0 {
		return fmt.Sprintf(" %s is kept from some providers, too (the provider's settings in magpie, Advanced, Allowed agents).", agentShown(who.Agent))
	}
	return fmt.Sprintf(" %s is set to use other accounts alone (the provider's settings in magpie, Advanced, Accounts by agent).",
		agentShown(who.Agent))
}

// keyListsError is keyAccountsError when some of the accounts the key
// (or its routing group, who.Group) may use are behind the model, left
// out only as they don't serve it: the vendor's list for the account's
// plan leaves it out, or the vendor refused it there lately (pl.unlisted
// the hold kept), or the account's own list in magpie does
// (Weighed.Barred). The accounts serving it are outside the key's, so
// the 403 said no account behind the model was one the key may use, and
// "it may use copilot/<account>" read as a contradiction: the account
// was behind the model, its plan was what left the model out (#9749,
// moooyo: a key held to one of two Copilot accounts, a model only the
// other's plan lists). With none so, it is keyAccountsError
// (groupBarredError for a group).
func keyListsError(who access.Identity, model string, pl planned) string {
	if who.AgentOnly() {
		return agentAccountsError(who, model)
	}
	add := func(to []string, w Weighed) []string {
		if name := strings.TrimSpace(w.Name + " " + w.shown()); !slices.Contains(to, name) {
			to = append(to, name)
		}
		return to
	}
	var unlisted, barred []string
	serving := false
	pid := ""
	for i := range pl.unlisted {
		// the ones allowedCandidates kept: the key's, its group's members
		if i < len(pl.unlistedW) {
			unlisted = add(unlisted, pl.unlistedW[i])
		}
	}
	for _, w := range pl.left {
		switch {
		case w.Held && w.HeldBy == who.Group:
			// held by allowedCandidates: an account the key may not use,
			// so it is never named to the key's holder, who may be a
			// friend the key was shared with; the user's own trace and
			// the Requests page name it
			serving = true
		case w.Barred && who.AllowsAccount(w.barredAccount[0], w.barredAccount[1]):
			barred = add(barred, w)
			pid = cmp.Or(pid, w.Provider)
		}
	}
	if len(unlisted) == 0 {
		if who.Group != "" {
			return groupBarredError(who, model, pl.left)
		}
		if len(barred) == 0 {
			return keyAccountsError(who, model)
		}
	}
	var why []string
	if len(unlisted) > 0 {
		why = append(why, fmt.Sprintf("%s doesn't serve %s on its plan: its provider's list of models for the account leaves it out, or the provider refused it there lately",
			strings.Join(unlisted, ", "), model))
	}
	if len(barred) > 0 {
		why = append(why, fmt.Sprintf("%s has its own list of models in magpie, which leaves out %s (add it in Providers → the account's Models, or with magpie provider account-models %s)",
			strings.Join(barred, ", "), model, pid))
	}
	held := fmt.Sprintf("The gateway key %q is held to some accounts (%s)", who.KeyName, keyAccountNames(who))
	change := "Change the key's accounts in magpie's Gateway page"
	if who.Group != "" {
		held = fmt.Sprintf("The routing group %q is held to some accounts (%s)", who.Group, keyAccountNames(who))
		change = "Change the group's accounts in magpie's Routing page"
	}
	msg := held + ". Of those, " + strings.Join(why, "; and ") + "."
	if serving {
		msg += " An account outside them serves it."
	}
	return msg + " " + change + ", or use a model its accounts serve." + keyAgentAlso(who)
}

// groupBarredError is keyAccountsError for a routing group held to some
// accounts, when one of them has model but leaves it out of its own list
// of models (Weighed.Barred) and the ones serving it are outside the
// group: the 403 said only that none was the group's, so the user changed
// the group's accounts while the account's list was what left the model
// out (#8603, fobenshidao86). With none of the group's so, it is
// keyAccountsError.
func groupBarredError(who access.Identity, model string, left []Weighed) string {
	var barred []string
	pid := ""
	for _, w := range left {
		if !w.Barred || !who.AllowsAccount(w.barredAccount[0], w.barredAccount[1]) {
			continue
		}
		if name := strings.TrimSpace(w.Name + " " + w.shown()); !slices.Contains(barred, name) {
			barred = append(barred, name)
		}
		pid = cmp.Or(pid, w.Provider)
	}
	if len(barred) == 0 {
		return keyAccountsError(who, model)
	}
	return fmt.Sprintf("The routing group %q is held to some accounts (%s). Of those, %s has its own list of models in magpie, which leaves out %s, and the accounts or keys serving it are not the group's. Add it in Providers → the account's Models, or with magpie provider account-models %s; or change the group's accounts in magpie's Routing page.",
		who.Group, keyAccountNames(who), strings.Join(barred, ", "), model, pid)
}

// agentAccountsError is keyAccountsError for a request held by the
// accounts its agent was set to use alone (HeldToAgent): the account or
// key set for it is off, resting with no other to take its place, or
// doesn't serve the model. keptError when the model's provider is kept to
// other agents.
func agentAccountsError(who access.Identity, model string) string {
	if msg := keptError(who, model); msg != "" {
		return msg
	}
	set := agentShown(who.Agent) + " is"
	if who.Agent == OwnAgent {
		set = "magpie's own requests are"
	}
	return fmt.Sprintf("%s set to use %s alone, and none of the accounts or keys behind %s is one of them. Change it in the provider's settings in magpie (Advanced, Accounts by agent), or use a model it serves.",
		set, keyAccountNames(who), model)
}

// keptError is agentAccountsError for a model of a provider kept to other
// agents than who's (Provider.OnlyAgents), "" for any other: its provider
// by its id, as the model's own is, which a caller the gateway is shared
// with may be told (toldModels).
func keptError(who access.Identity, model string) string {
	p, _, ok := resolveServed(model)
	switch {
	case ok && who.Bars(p.ID):
		model = p.ID
	case len(agentAccounts(who.Agent)) > 0 || !slices.ContainsFunc(who.Accounts, access.IsNone):
		return ""
	}
	who1 := agentShown(who.Agent) + " may not use it"
	switch who.Agent {
	case OwnAgent:
		who1 = "magpie's own requests may not use it"
	case "", "other": // agentOf's for a request that names none
		who1 = "magpie can't tell which agent this request is from, so it may not use it"
	}
	return fmt.Sprintf("%s is kept to other agents: %s. Change it in the provider's settings in magpie (Advanced, Allowed agents), or use another provider's model.", model, who1)
}

// groupsHeldError is what a request is told when every account or key
// left was one a routing group it went through — a group in the group, a
// group a fallback reached — is held away from (Weighed.HeldBy). A Barred
// row that passed a group's hold in planLevel (groupMay) is one the group
// may use that leaves the model out of its own list: that list is named,
// as groupBarredError does (#8603).
func groupsHeldError(model string, left []Weighed) string {
	var by, barred []string
	pid := ""
	for _, w := range left {
		if w.HeldBy != "" && !slices.Contains(by, w.HeldBy) {
			by = append(by, w.HeldBy)
		}
		if !w.Barred || !w.groupMay {
			continue
		}
		if name := strings.TrimSpace(w.Name + " " + w.shown()); !slices.Contains(barred, name) {
			barred = append(barred, name)
		}
		pid = cmp.Or(pid, w.Provider)
	}
	if len(barred) > 0 {
		return fmt.Sprintf("The routing group %s holds %s to some accounts. Of those, %s has its own list of models in magpie, which leaves out the model. Add it in Providers → the account's Models, or with magpie provider account-models %s; or change the group's accounts in magpie's Routing page.",
			strings.Join(by, ", "), model, strings.Join(barred, ", "), pid)
	}
	return fmt.Sprintf("Every account or key behind %s is one the routing group %s is held away from: it is held to other accounts, or names another account for the model. Change the group's accounts in magpie's Routing page, or use an account it has.",
		model, strings.Join(by, ", "))
}

// keyAccountNames is the key's accounts as an error message shows them:
// named as the accounts list names them, "<provider>/<user>" where a
// provider has the account now, the id alone otherwise.
func keyAccountNames(who access.Identity) string {
	accounts := who.ShownAccounts()
	if len(accounts) == 0 {
		return "none"
	}
	return access.AccountsShown(provider.AccountNames(), accounts)
}

// resolveServed is what serve and count_tokens take id to be:
// provider.Resolve, else a bare claude-* id no list has as the Claude
// subscription's (provider.ClaudeUnlisted). A key's hold is checked
// against the same, so a key held to some models is refused such an id as
// it is "claude/<id>".
func resolveServed(id string) (provider.Provider, string, bool) {
	if p, model, ok := provider.Resolve(id); ok {
		return p, model, true
	}
	return provider.ClaudeUnlisted(id)
}

// countHeld answers the 403 a gateway key held to some models (#882) gets
// for counting tokens on one it may not use, as it would be refused
// serving it: Anthropic's count_tokens and Gemini's :countTokens, id the
// model as each asks it, resolved — a bare group's name, an auto group's
// stand-in — and a group judged as a request to it is (groupAllowed).
// proto is the API the error is answered on. The refusal names asked,
// the model as the client named it, not where magpie found it.
func countHeld(w http.ResponseWriter, r *http.Request, proto provider.Protocol, id, asked string) bool {
	keyWho, held := keyHolds(r)
	if !held && !withGatewayKey(r) {
		return false
	}
	if gid, ok := keyGroupFor(r, id); ok {
		id = gid
	}
	if sid, ok := provider.AutoStandIn(id); ok {
		id = sid
	}
	p, model, ok := resolveServed(id)
	if !ok {
		return false // counted nowhere: a local estimate, as before
	}
	g, ms, isGroup := provider.FindGroup(id)
	if isGroup && !groupGiven(r, keyWho, held, g, ms) || held && !isGroup && !modelAllowed(keyWho, p, model) {
		st, msg := keyModelRefusal(w, keyWho, id)
		if st == http.StatusForbidden && !(isGroup && groupShut(keyWho, g, ms)) && asked != "" && asked != id {
			msg = keyModelError(keyWho, asked) // as asked, not where magpie found it (aiandcloud on X)
		}
		writeError(w, proto, st, msg)
		return true
	}
	return false
}
