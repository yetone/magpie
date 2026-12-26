package provider

// A key's own models when it is added (Young on Discord): a provider of
// several keys, each of a group of the relay's that serves some of its
// models, had every new key take every model (AccountModels' "all"), and
// the user narrowed each by hand. A key added now is asked for its own
// list, with that key alone, and is given what it answers as its models,
// when that leaves out a model the provider's other keys serve.
//
// Only a key that is new and has no list of its own is given one: an
// existing key's list, or one the user set, is never changed. A key whose
// list can't be read now (an error, a timeout, a base that didn't answer,
// an empty list) is unknown and keeps every model, as before; so does a
// key of a vendor with no list to ask (Preset.NoList, a plan's preset
// models), and a key whose list has every model the others have, which a
// list would only hold back from what the vendor adds later.

import (
	"context"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// prefillWait is the longest an add waits for the keys' lists.
const prefillWait = 8 * time.Second

// KeysHeld is the keys, on or off, each provider of ids (every provider
// when none is named) has now, by provider id and KeyID: what
// PrefillNewKeys tells the keys added since by.
func KeysHeld(ids ...string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, p := range All() {
		if len(ids) > 0 && !slices.Contains(ids, p.ID) {
			continue
		}
		set := map[string]bool{}
		for _, k := range p.KeyList() {
			set[k.ID] = true
		}
		out[p.ID] = set
	}
	return out
}

// newKeys are those of keys, p's keys on, by keyID, that p didn't have
// before (KeysHeld's set of it) and that have no models of their own yet;
// none for a provider of one key, whose list is the provider's.
func (p *Provider) newKeys(keys []KeyAccount, before map[string]bool) map[string]bool {
	if len(keys) < 2 {
		return nil
	}
	out := map[string]bool{}
	for _, k := range keys {
		if id := keyID(k.Key); !before[id] && p.AccountModels[accountKey(id)] == nil {
			out[id] = true
		}
	}
	return out
}

// PrefillNewKeys gives each key on that a provider of ids (every provider
// when none is named) has and before didn't — a provider before has no
// entry for is new, all its keys with it — the models its own list
// answers, as AccountModels: only a key with no models of its own yet, of
// a provider with more than one key on, whose list leaves out a model the
// provider's others list. It answers how many keys were given a list.
//
// The keys are asked in one round (askRound): an import of a thousand keys
// is not a thousand requests to one relay at once, nor one more to a relay
// that has said too many. One that is held (KeyHeld) isn't asked. Where the
// provider's list is fetched as well, FetchNewKeys does both.
func PrefillNewKeys(ctx context.Context, before map[string]map[string]bool, ids ...string) int {
	ctx, cancel := context.WithTimeout(ctx, prefillWait)
	defer cancel()
	now := time.Now()
	var asks []keyAsk
	for _, p := range All() {
		if len(ids) > 0 && !slices.Contains(ids, p.ID) {
			continue
		}
		// one switched off is asked nothing
		if p.Account != nil || p.IsPlugin() || !p.Ready() || p.Off {
			continue
		}
		keys := p.KeysOn()
		fresh := p.newKeys(keys, before[p.ID])
		for _, k := range keys {
			if fresh[keyID(k.Key)] && ptrTo(p.WithKey(k)).listsOwn() && (KeyHeld == nil || !KeyHeld(p, k, now)) {
				asks = append(asks, keyAsk{p, k})
			}
		}
	}
	// in no fixed order: one provider's many don't take all the time there
	// is from another's few
	rand.Shuffle(len(asks), func(i, j int) { asks[i], asks[j] = asks[j], asks[i] })
	type owned struct {
		p     Provider
		lists map[string][]string
	}
	own := map[string]owned{} // by provider id
	for i, answer := range askRound(ctx, asks) {
		p, k := asks[i].p, asks[i].k
		if _, ok := own[p.ID]; !ok {
			own[p.ID] = owned{p, map[string][]string{}}
		}
		own[p.ID].lists[keyID(k.Key)] = (<-answer).own()
	}
	n := 0
	for _, o := range own {
		n += o.p.giveOwnLists(o.lists)
	}
	return n
}

type keysBeforeKey struct{}

// keysBefore are the keys, by KeyID, the provider id had before some were
// added.
type keysBefore struct {
	id  string
	had map[string]bool
}

// FetchNewKeys is Fetch of a provider given keys since before (KeysHeld),
// each of which is given its own list as PrefillNewKeys gives it. The two
// are one round: a key is asked for its list once, the new ones first,
// and a host that says too many requests is left alone by both. They ran
// side by side, sixteen keys at once and each new key asked twice, and the
// one went on after the other was told 429 (#9997). With before nil it is
// Fetch.
func (p *Provider) FetchNewKeys(ctx context.Context, before map[string]map[string]bool) ([]catalog.Model, error) {
	if before != nil {
		ctx = context.WithValue(ctx, keysBeforeKey{}, keysBefore{p.ID, before[p.ID]})
	}
	return p.Fetch(ctx)
}

// freshKeys are the newKeys of a FetchNewKeys made with ctx; none in any
// other fetch.
func (p *Provider) freshKeys(ctx context.Context, keys []KeyAccount) map[string]bool {
	if b, ok := ctx.Value(keysBeforeKey{}).(keysBefore); ok && b.id == p.ID {
		return p.newKeys(keys, b.had)
	}
	return nil
}

// giveOwnLists gives each key of own, by its keyID, the list it answered
// as its models, where that leaves out a model of p's saved list or of
// another's in own, and answers how many were given one. A key with none
// (keyAnswer.own) is unknown and keeps every model, as before.
func (p *Provider) giveOwnLists(own map[string][]string) int {
	// what the provider's keys list between them
	every := map[string]bool{}
	for _, ms := range own {
		for _, m := range ms {
			every[m] = true
		}
	}
	if len(every) == 0 {
		return 0
	}
	if live, ok := p.liveAll(); ok {
		for _, m := range live {
			every[m.ID] = true
		}
	}
	// read again: the user may have set a key's models, or removed it,
	// while its list was asked for
	learnMu.Lock()
	defer learnMu.Unlock()
	q, err := Find(p.ID)
	if err != nil {
		return 0
	}
	has := map[string]bool{}
	for _, k := range q.KeyList() {
		has[k.ID] = true
	}
	am := map[string][]string{}
	for k, v := range q.AccountModels {
		am[k] = v
	}
	n := 0
	for kid, ms := range own {
		if len(ms) == 0 || len(ms) == len(every) {
			continue // unknown, or it serves all the provider has: a list adds nothing
		}
		if k := accountKey(kid); has[kid] && am[k] == nil && !q.AccountModelsAll[k] {
			am[k] = ms
			n++
		}
	}
	if n == 0 {
		return 0
	}
	q.AccountModels = am
	if Save(*q) != nil {
		return 0
	}
	return n
}

// listsOwn is whether the vendor can be asked what q, a provider seen with
// one of its keys, serves with that key alone: not one with no list to ask,
// nor one whose list is a feed of its own, not a key's /models.
func (q *Provider) listsOwn() bool {
	if !q.ListAsks() || q.IsCline() || q.IsKilo() {
		return false
	}
	_, plan := q.planOnly()
	return !plan
}

// own is the ids of the models a says its key is listed by the vendor now;
// nil when that can't be told: a list that failed or answered nothing, or
// one of its bases that didn't answer, whose part is filled in from the
// provider's list saved before.
func (a keyAnswer) own() []string {
	if a.err != nil || a.late {
		return nil
	}
	for b := range a.sides {
		if !a.answered[b] {
			return nil // a base kept from before, not this key's answer
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range a.models {
		if m.ID != "" && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m.ID)
		}
	}
	return out
}
