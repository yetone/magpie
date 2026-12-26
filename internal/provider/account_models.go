package provider

// An account's own models (#474): one account of several may be one the
// user keeps for some of the provider's models only — an account with a
// small allowance but a verified standing, kept for the cheap models so
// the big ones don't spend it. Its list is a subset of the provider's;
// an account without one serves every model the provider does, as before.
// The gateway never sends a model to an account whose list leaves it out
// (gateway/fallback.go).
//
// A list is the user's pick from the models the provider had then, not a
// rule about models to come (xybioinfo on X: two Codex accounts each
// kept for the GPT-6 and GPT-6.1 models it had, and GPT-6.2-Sol and
// GPT-6.2-Astra, out after, were "set not to serve" on every account:
// the test failed and every request was refused). A model the vendor
// added since an account's list was saved is one the user never left
// out, so it isn't barred by that list when it would otherwise be barred
// everywhere: when no account or key that's on serves it by its own
// list, those that never saw it serve it. A list that held every model
// it was picked from (Select all available) takes the new ones beside
// its others always, as the provider's own picks do (withNewlyListed).
// A model the user saw in an account's picker and left un-ticked stays
// out of that account, whatever else serves it.
//
// What the picker offered is kept with the list (AccountModelsSeen) from
// this change on. A list saved before has no such record: a model is new
// to it when models.dev dates its release after every model in the list,
// and a model with no date, or a list with none, is read as seen, so
// nothing the user may have left out is served.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// AccountServes says whether the account or key ref (a signed-in
// account's name, a key's KeyID) is let serve model: true when it has no
// list of its own, and for a model no list can hold: one Codex calls by
// itself (codexOwnHidden), or the vendor's own decision model beside its
// chat models (decisionUnlisted).
//
// A model the user lists by an id of theirs (SetModelID) is in the list
// by that id, or by the vendor's own one a list kept from before has.
//
// A model the vendor added since the list was saved (newToList) is served
// when the list held every model it was picked from, or when no account
// or key that's on serves it by its own list.
func (p *Provider) AccountServes(ref, model string) bool {
	// a model added to accounts (AccountAdded) goes to those that added
	// it, and to no other unless the provider lists it anyway
	if p.accountAdds(ref, model) {
		return true
	}
	if len(p.AccountAdded) > 0 && p.addedOnly(model) {
		return false
	}
	if p.ownServes(ref, model) {
		return true
	}
	if isNew, _ := p.newToList(ref, model); !isNew {
		return false
	}
	for _, r := range p.refsOn() {
		if p.ownServes(r, model) {
			return false // one that's on serves it: the new model goes there
		}
	}
	return true
}

// ownServes is AccountServes without looking at the others: the list
// serves the model, or the model is new to a list that held every model
// it was picked from.
func (p *Provider) ownServes(ref, model string) bool {
	if p.listServes(ref, model) {
		return true
	}
	isNew, heldAll := p.newToList(ref, model)
	return isNew && heldAll
}

// listServes is AccountServes by the list alone: the account or key has
// none, or it names the model.
func (p *Provider) listServes(ref, model string) bool {
	ms, ok := p.AccountModels[accountKey(ref)]
	if !ok || len(ms) == 0 || slices.Contains(ms, model) || p.servesUnlisted(model) {
		return true
	}
	own := p.OwnModelID(model)
	if own != model && slices.Contains(ms, own) {
		return true
	}
	// an id a plugin's model was listed by before (plugin_former.go)
	now := p.nowListedAs(model)
	return now != model && slices.Contains(ms, now)
}

// newToList says whether model is one the vendor added after the list of
// the account or key ref was saved, and heldAll whether that list held
// every model it was picked from. A list kept with what its picker offered
// (AccountModelsSeen) knows; one saved before goes by models.dev's release
// dates, and never held all as far as magpie can tell.
func (p *Provider) newToList(ref, model string) (isNew, heldAll bool) {
	key := accountKey(ref)
	ms := p.AccountModels[key]
	ids := p.modelIDs(model)
	if seen, ok := p.AccountModelsSeen[key]; ok && len(seen) > 0 {
		if slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(seen, id) }) {
			return false, false
		}
		if !p.listsNow(ids) {
			return false, false // not one the vendor added: one it doesn't list
		}
		heldAll = !slices.ContainsFunc(seen, func(id string) bool {
			return !slices.ContainsFunc(p.modelIDs(id), func(x string) bool { return slices.Contains(ms, x) })
		})
		return true, heldAll
	}
	newest := ""
	for _, m := range ms {
		newest = max(newest, releasedOf(*p, m))
	}
	day := releasedOf(*p, model)
	return newest != "" && day != "" && day > newest && p.listsNow(ids), false
}

// listsNow says whether the provider lists the model now, by any of ids.
// Read last, when nothing cheaper has settled it: the whole list.
func (p *Provider) listsNow(ids []string) bool {
	for _, m := range p.Available() {
		if slices.Contains(ids, m.ID) {
			return true
		}
	}
	return false
}

// modelIDs is model by every id a list may name it by: as asked, by the
// vendor's own id, and by the one the provider lists it by.
func (p *Provider) modelIDs(model string) []string {
	out := []string{model}
	for _, id := range []string{p.OwnModelID(model), p.ListedModelID(model)} {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// releasedOf is the day models.dev says model came out, by any id it is
// known by; "" when it doesn't know.
func releasedOf(p Provider, model string) string {
	for _, id := range p.modelIDs(model) {
		if d := catalog.ReleasedOf(id); d != "" {
			return d
		}
	}
	return ""
}

// refsOn are the provider's accounts, or keys, that are on, as
// AccountModels knows them, as routing takes them (AccountsOn, KeysOn).
func (p *Provider) refsOn() []string {
	var out []string
	if p.Account == nil {
		if p.Key == "" {
			return nil
		}
		for _, k := range append([]KeyAccount{p.first()}, p.Keys...) {
			if k.Key == "" || k.Off && k.Key != p.Key {
				continue
			}
			if id := keyID(k.Key); !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	also := p.alsoOn(false)
	if p.Account.User != "" && (len(also) == 0 || !p.OwnPaused()) {
		out = append(out, p.Account.User)
	}
	for _, q := range also {
		if q.Account != nil && q.Account.User != "" {
			out = append(out, q.Account.User)
		}
	}
	return out
}

// decisionUnlisted says model is the decision model a vendor serves on
// the same key beside its chat models (Google's gemini-decision-<n>,
// Bailian's and Ark's, vendorDecision) that holds no conversation. A
// key's own list is picked from the chat models, which never name it
// (Google lists it for createDecision alone, and magpie keeps the
// generateContent ones), so a list of any key's barred it on every key:
// google/gemini-decision-1 was a 403 telling the user to add it to a
// key's models, which no editor could (bunnybit0121 on X, #7788).
func (p *Provider) decisionUnlisted(model string) bool {
	return vendorDecides(p.Decide, model) && p.bailianApart() && p.OnlyDecides(model)
}

// servesUnlisted says p serves model though no list of its can name it:
// codex-auto-review on a Codex account (codexOwnHidden), the vendor's
// decision model beside its chat models (decisionUnlisted), Codex's
// dictation model (CodexTranscriber), and ChatGPT's desktop models
// (SkydiveModel). An account's list lets each through
// (listServes), and a routing group keeps it as a member (unpicked,
// unlistedInLive): the provider's own list leaves it out, never the
// vendor's serving.
func (p *Provider) servesUnlisted(model string) bool {
	return codexOwnHidden(*p, model) || p.decisionUnlisted(model) || p.TranscribesCodex() && p.OwnModelID(model) == CodexTranscriber || p.skydives(model)
}

// codexOwnHidden says model is one a Codex account serves that its list
// of models can't name: codex-auto-review, the model Codex's auto-review
// of an approval (the guardian) asks for. It is hidden from the
// provider's models, so an account's list, picked from those, never had
// it, and a list kept for the big models turned every approval away as
// "every account barred" once Codex's turns went through magpie's
// account failover (#1959, parkavenue9639). ChatGPT serves it to every
// plan, free since 2026-10-06 (#1593).
func codexOwnHidden(p Provider, model string) bool {
	return p.Account != nil && p.Account.Agent == "codex" && strings.EqualFold(strings.TrimSpace(model), "codex-auto-review")
}

// AccountRefs are the provider's accounts, or keys, as AccountModels
// knows them: a signed-in account's name, a key's KeyID.
func (p *Provider) AccountRefs() []string {
	var out []string
	if p.Account == nil {
		for _, k := range p.KeyList() {
			out = append(out, k.ID)
		}
		return out
	}
	agent := p.Account.Agent
	if p.IsPlugin() {
		agent = p.ID
	}
	if p.Account.User != "" {
		out = append(out, p.Account.User)
	}
	for _, l := range Logins(agent) {
		if !slices.ContainsFunc(out, func(u string) bool { return accountKey(u) == accountKey(l.User) }) {
			out = append(out, l.User)
		}
	}
	return out
}

// AccountRef is one of a provider's accounts or keys as a gateway key's
// account list knows it (#905): ID what the list keeps — an account's
// stable id, kept through renames, a key's fingerprint — User and Plan
// what it is shown as.
type AccountRef struct {
	ID   string
	User string
	Plan string
	Key  bool // one of the provider's keys, not a signed-in account
}

// AccountIDs are the provider's accounts and keys as a gateway key's
// account list knows them (#905): an account by its stable id, a key by
// its fingerprint, with the name and plan each is shown by.
func (p *Provider) AccountIDs() []AccountRef {
	var out []AccountRef
	if p.Account == nil {
		for _, k := range p.KeyList() {
			out = append(out, AccountRef{ID: k.ID, User: k.Shown(), Key: true})
		}
		return out
	}
	agent := p.Account.Agent
	if p.IsPlugin() {
		agent = p.ID
	}
	if p.Account.User != "" {
		out = append(out, AccountRef{ID: LoginID(agent, p.Account.User), User: p.Account.User, Plan: p.Account.Plan})
	}
	for _, l := range Logins(agent) {
		if !slices.ContainsFunc(out, func(r AccountRef) bool { return accountKey(r.User) == accountKey(l.User) }) {
			out = append(out, AccountRef{ID: LoginID(agent, l.User), User: l.User, Plan: l.Plan})
		}
	}
	return out
}

// ResolveAccount is the entry "<provider>/<id>" an account list — a
// gateway key's (#905), a routing group's — keeps for provider pid's
// account or key ref: an account named by its stable id or the name it
// is shown by, resolved to that id, a key by its fingerprint. It fails
// for a provider magpie doesn't have, or one with no such account or key.
func ResolveAccount(pid, ref string) (string, error) {
	p, err := Find(pid)
	if err != nil {
		return "", err
	}
	for _, r := range p.AccountIDs() {
		if strings.EqualFold(r.ID, ref) || strings.EqualFold(r.User, ref) {
			return p.ID + "/" + r.ID, nil
		}
	}
	if p.Account == nil {
		return "", fmt.Errorf("%s has no key %q", p.Name, ref)
	}
	return "", fmt.Errorf("%s has no account %q", p.Name, ref)
}

// AccountID is the stable id of p's account or key as a gateway key's
// account list knows it (#905): the account's, kept through renames, or
// a key's fingerprint.
func (p *Provider) AccountID() string {
	if a := p.Account; a != nil && a.User != "" {
		agent := a.Agent
		if p.IsPlugin() {
			agent = p.ID
		}
		return LoginID(agent, a.User)
	}
	return KeyID(p.Key)
}

// AccountNames maps every account and key a gateway key may name (#905),
// "<provider>/<id>", to how it is shown, "<provider>/<user>", an account
// by the name the user gave it (AccountShown); what no provider has now
// maps to itself.
func AccountNames() map[string]string {
	out := map[string]string{}
	for _, p := range All() {
		for _, a := range p.AccountIDs() {
			out[p.ID+"/"+a.ID] = p.ID + "/" + a.Shown(p)
		}
	}
	// a Remote magpie's own accounts, as last read (RemoteAccountNames)
	for k, v := range RemoteAccountNames() {
		out[k] = v
	}
	return out
}

// Shown is how the account or key a is shown on p: an account by the
// name the user gave it, a key by its own name.
func (a AccountRef) Shown(p Provider) string {
	if a.Key {
		return a.User
	}
	return p.AccountShown(a.User)
}

// accountRef is the account or key of p that ref names: a signed-in
// account by its name, else by the name the user gave it when that is one
// account's and no other's email (AccountByName; #4532), else by its
// stable id (AccountIDs, which the CLI lists beside a plugin's accounts:
// "API key …57c6" is hard to type; #8143), a key by its KeyID or its
// name, in any case. An account's own name goes first: the GUI passes it,
// and a name given to another account never takes it.
func (p *Provider) accountRef(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	for _, r := range p.AccountRefs() {
		if accountKey(r) == accountKey(ref) {
			return r, true
		}
	}
	if p.Account != nil {
		if u, err := AccountByName(p.ID, p.AccountRefs(), ref); err == nil && u != "" {
			return u, true
		}
		for _, a := range p.AccountIDs() {
			if strings.EqualFold(a.ID, ref) {
				return a.User, true
			}
		}
	}
	if p.Account == nil {
		for _, k := range p.KeyList() {
			if k.Name != "" && strings.EqualFold(k.Name, ref) {
				return k.ID, true
			}
		}
	}
	return "", false
}

// SetAccountModels gives the account or key ref of the provider id the
// models it alone serves; none gives it every model the provider has again.
// offered are the models its picker showed beside the provider's (its
// image and video models), kept with the provider's as the models the
// user picked from.
func SetAccountModels(id, ref string, models []string, offered ...string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	r, ok := p.accountRef(ref)
	if !ok {
		if p.Account == nil {
			return fmt.Errorf("%s has no key %q", p.Name, ref)
		}
		return fmt.Errorf("%s has no account %q", p.Name, ref)
	}
	ms := normalModels(models)
	// what the picker offered, so a model the vendor adds later is told
	// apart from one the user left out (AccountServes); unknown, and none
	// kept, when the provider's list can't be read now
	var seen []string
	if len(ms) > 0 {
		for _, m := range p.Exposed() {
			seen = append(seen, m.ID)
		}
		if seen = normalModels(append(seen, offered...)); len(seen) > 0 {
			seen = normalModels(append(seen, ms...))
		}
	}
	// a key set to every model by the user is remembered as theirs, so a
	// Fetch models doesn't tick its own list for it again
	all := len(ms) == 0 && p.Account == nil
	if len(ms) == 0 && p.AccountModels[accountKey(r)] == nil && (!all || p.AccountModelsAll[accountKey(r)]) {
		return nil
	}
	sm := maps.Clone(p.AccountModelsSeen)
	if seen == nil {
		delete(sm, accountKey(r))
	} else {
		if sm == nil {
			sm = map[string][]string{}
		}
		sm[accountKey(r)] = seen
	}
	p.AccountModelsSeen = sm
	am := map[string][]string{}
	for k, v := range p.AccountModels {
		am[k] = v
	}
	if len(ms) == 0 {
		delete(am, accountKey(r))
	} else {
		am[accountKey(r)] = ms
	}
	p.AccountModels = am
	ma := maps.Clone(p.AccountModelsAll)
	if all {
		if ma == nil {
			ma = map[string]bool{}
		}
		ma[accountKey(r)] = true
	} else {
		delete(ma, accountKey(r))
	}
	p.AccountModelsAll = ma
	return Save(*p)
}

// AccountModelsOf is the models the account or key ref of the provider id
// alone serves, and the account or key as AccountModels knows it; no
// models when it serves all the provider's.
func AccountModelsOf(id, ref string) (string, []string, error) {
	p, err := Find(id)
	if err != nil {
		return "", nil, err
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return "", nil, fmt.Errorf("%s has no account or key %q", p.Name, ref)
	}
	return r, p.AccountModels[accountKey(r)], nil
}

// SetModels gives the provider id the models the user picked for its
// agents; none gives them the vendor's list again, its patterns (Match)
// gone too. Picks that are the ones saved, with a model listed since
// served beside them (withNewlyListed), leave it out: the user unticked
// it (SavePicks).
func SetModels(id string, models []string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	ms := normalModels(models)
	if slices.Equal(ms, normalModels(p.Picks())) && !p.ServesNone() && !p.BestInFamily && !p.FreeOnly && (len(ms) > 0 || len(p.Match) == 0) {
		return nil
	}
	p.Models, p.NoModels, p.BestInFamily, p.FreeOnly = ms, false, false, false
	if len(ms) == 0 {
		p.Match = nil // the vendor's list again, as none picked says
	}
	return SavePicks(*p)
}

// normalModels is a list of model ids as it is kept: trimmed, each once,
// in the order given.
func normalModels(ms []string) []string {
	var out []string
	for _, m := range ms {
		if m = strings.TrimSpace(m); m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// normalModelsAll is the keys set back to every model as they are kept:
// in lower case, and only those with no models of their own in am.
func normalModelsAll(m map[string]bool, am map[string][]string) map[string]bool {
	var out map[string]bool
	for u, on := range m {
		u = accountKey(u)
		if !on || u == "" || am[u] != nil {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[u] = true
	}
	return out
}

// normalModelsSeen is what each list was picked from as it is kept: in
// lower case keys, only for accounts and keys with a list in am.
func normalModelsSeen(m map[string][]string, am map[string][]string) map[string][]string {
	var out map[string][]string
	for u, ms := range m {
		u, ms = accountKey(u), normalModels(ms)
		if u == "" || len(ms) == 0 || am[u] == nil {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		out[u] = ms
	}
	return out
}

// normalAccountModels is m as it is kept: keys in lower case, lists
// normalized, accounts serving all the provider's models left out; nil
// for none.
func normalAccountModels(m map[string][]string) map[string][]string {
	var out map[string][]string
	for u, ms := range m {
		u, ms = accountKey(u), normalModels(ms)
		if u == "" || len(ms) == 0 {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		out[u] = ms
	}
	return out
}
