package provider

// Each key's own model list, for a provider of several keys (fetchPerKey).
//
// The keys were asked one after another: at 1.4 seconds a key, 50 of them
// took all 30 seconds a Fetch models has, the ones after those were never
// asked, on no fetch, and it said the list was fetched all the same
// (haha2009, #9997: 487 keys at NVIDIA). Now a few are asked at once, the
// ones not read yet before the others, and how many weren't read is told.

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// KeysRead is how a fetch of a provider's list went key by key: how many
// keys were to be asked, how many of their lists weren't read, and why
// (the first one's refusal, or why it wasn't asked when none was refused).
// A key whose list wasn't read keeps the models it had.
type KeysRead struct {
	Keys, Unread int
	Err          error
}

type keysReadKey struct{}

// CountKeysRead has a Fetch made with the context it gives fill in the
// KeysRead, which stays empty for a provider asked with one key.
func CountKeysRead(ctx context.Context) (context.Context, *KeysRead) {
	n := &KeysRead{}
	return context.WithValue(ctx, keysReadKey{}, n), n
}

// missed counts a key whose list wasn't read, for err.
func (n *KeysRead) missed(err error) {
	n.Unread++
	if n.Err == nil || keyNotAsked(n.Err) && !keyNotAsked(err) {
		n.Err = err
	}
}

var (
	// errKeyResting is a key's that KeyHeld holds
	errKeyResting = errors.New("not asked while it rests or is at its cap")
	// errKeyLimited is a key's whose turn came after its host had answered
	// another's with 429
	errKeyLimited = errors.New("not asked: its host said too many requests")
)

// keyNotAsked says err is a key's that wasn't asked for its list, not one
// its vendor refused.
func keyNotAsked(err error) bool {
	return errors.Is(err, errNoTurn) || errors.Is(err, errKeyResting) || errors.Is(err, errKeyLimited)
}

// KeyHeld is, set by the gateway, whether it passes the key k of p over
// now, whatever the model: it rests, or is at a usage or spend cap set on
// it. Such a key isn't asked for its list either.
var KeyHeld func(p Provider, k KeyAccount, now time.Time) bool

// keyRound is what the last fetch of a provider left undone, by keyID: the
// keys it didn't ask, which the next asks first, and those that answered
// with no list, which it asks last: a key its vendor always turns away
// with a 429 would end each fetch at its start.
type keyRound struct{ left, refused map[string]bool }

// keyRounds are the last rounds of the providers with more keys than are
// asked at once, by id.
var keyRounds = struct {
	sync.Mutex
	m map[string]keyRound
}{m: map[string]keyRound{}}

func keyRoundOf(id string) keyRound {
	keyRounds.Lock()
	defer keyRounds.Unlock()
	return keyRounds.m[id]
}

// missed keeps that the key id has no list this round, for err.
func (r *keyRound) missed(id string, err error) {
	if r.left == nil {
		r.left, r.refused = map[string]bool{}, map[string]bool{}
	}
	if keyNotAsked(err) {
		r.left[id] = true
	} else {
		r.refused[id] = true
	}
}

// keep has the next fetch of the provider id, of as many keys, go on from r.
func (r keyRound) keep(id string, keys int) {
	keyRounds.Lock()
	defer keyRounds.Unlock()
	if keys <= keyReadsAtOnce || r.left == nil {
		delete(keyRounds.m, id)
		return
	}
	keyRounds.m[id] = r
}

type keyAnswer struct {
	fetched
	err  error
	late bool // the time was over by then: a part asked for beside the list may be missing
}

// keyAsk is a key to ask for its list, and the provider it is of.
type keyAsk struct {
	p Provider
	k KeyAccount
}

// askKeys asks each key for its list in one round (askRound), in keyOrder's
// order, and gives each one's answer where it stands in keys: errKeyResting
// for one held.
func (p *Provider) askKeys(ctx context.Context, keys []KeyAccount, old []catalog.Model, fresh map[string]bool) []chan keyAnswer {
	order, held := p.keyOrder(keys, old, fresh)
	asks := make([]keyAsk, len(order))
	for n, i := range order {
		asks[n] = keyAsk{*p, keys[i]}
	}
	answers := make([]chan keyAnswer, len(keys))
	for n, a := range askRound(ctx, asks) {
		answers[order[n]] = a
	}
	for _, i := range held {
		answers[i] = make(chan keyAnswer, 1)
		answers[i] <- keyAnswer{err: errKeyResting}
	}
	return answers
}

// askRound asks keys, of one provider or several, for their lists,
// keyReadsAtOnce at a time in all and in their order, and gives each one's
// answer in its place. Once a host has answered one with 429, too many
// requests, no other key of that host is asked beyond the ones asked with
// it. One not asked has errKeyLimited or, the time being over, errNoTurn.
func askRound(ctx context.Context, asks []keyAsk) []chan keyAnswer {
	answers := make([]chan keyAnswer, len(asks))
	for i := range answers {
		answers[i] = make(chan keyAnswer, 1)
	}
	var mu sync.Mutex
	limited := map[string]bool{} // by listHostOf
	ctx = catalog.WithListLimited(ctx, func(url string) {
		mu.Lock()
		defer mu.Unlock()
		limited[listHostOf(url)] = true
	})
	var taken atomic.Int64
	for range min(keyReadsAtOnce, len(asks)) {
		go func() {
			for n := int(taken.Add(1)); n <= len(asks); n = int(taken.Add(1)) {
				a := asks[n-1]
				l, err := a.p.askKey(ctx, a.k, func(q Provider) bool {
					if n <= keyReadsAtOnce {
						return false // the first ones are asked together
					}
					q.Keys = nil // its own hosts, not the others'
					hosts := q.listHosts()
					mu.Lock()
					defer mu.Unlock()
					return slices.ContainsFunc(hosts, func(h string) bool { return limited[h] })
				})
				answers[n-1] <- keyAnswer{l, err, ctx.Err() != nil}
			}
		}()
	}
	return answers
}

// askKey is the list of p's key k: errKeyLimited when its host said too
// many requests to another (limited).
func (p *Provider) askKey(ctx context.Context, k KeyAccount, limited func(Provider) bool) (fetched, error) {
	q := p.WithKey(k)
	if ms, ok := q.planOnly(); ok {
		// a key at a plan with no list to ask (Volcengine's Agent
		// Plan beside its pay as you go): the plan's models, unasked
		return fetched{models: ms, base: cmp.Or(q.Base(Chat), q.Base(Anthropic))}, nil
	}
	if ctx.Err() != nil {
		return fetched{}, errNoTurn
	}
	if limited(q) {
		return fetched{}, errKeyLimited
	}
	// through the key's own proxy (AccountProxies), not the first key's
	// that ctx came with
	return q.fetchOne(q.Via(ctx))
}

// keyOrder is the order keys are asked for their lists in, as places in
// keys, and those that aren't as they are held (KeyHeld), however long
// their list is unread. The ones just added (fresh, by keyID) come first,
// then the ones left by the fetch before and those no model of old is
// marked with, the ones refused in it last, and those that stand alike in
// no fixed order, so that when the time is over before the last key's turn
// none is always the one left out. With every key held, the ones read
// before are asked as a provider's only key is.
func (p *Provider) keyOrder(keys []KeyAccount, old []catalog.Model, fresh map[string]bool) (order, held []int) {
	read := map[string]bool{} // by keyID
	for _, m := range old {
		for _, id := range m.Keys {
			read[id] = true
		}
	}
	last, now := keyRoundOf(p.ID), time.Now()
	rank := make([]int, len(keys))
	order = rand.Perm(len(keys))
	for i, k := range keys {
		switch id := keyID(k.Key); {
		case fresh[id]:
			rank[i] = 0
		case last.refused[id]:
			rank[i] = 3
		case read[id] && !last.left[id]:
			rank[i] = 2
		default:
			rank[i] = 1
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rank[a], rank[b]) })
	if KeyHeld == nil || len(keys) < 2 {
		return order, nil
	}
	var free []int
	for _, i := range order {
		if _, unasked := ptrTo(p.WithKey(keys[i])).planOnly(); !unasked && KeyHeld(*p, keys[i], now) {
			held = append(held, i)
		} else {
			free = append(free, i)
		}
	}
	if len(free) > 0 {
		return free, held
	}
	order, held = nil, nil
	for i, k := range keys {
		if read[keyID(k.Key)] {
			order = append(order, i)
		} else {
			held = append(held, i)
		}
	}
	return order, held
}
