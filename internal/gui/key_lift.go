package gui

import (
	"context"
	"log"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// A key's rest and its limit notice are kept by its fingerprint
// (provider.KeyID), so a key removed and added again found its old
// "429 · quota used up since …" waiting, and a model test that answered
// on it left the line in place: nothing but a routed request on the key
// let it go (sidifensen1 on Discord). keysChanged and liftAnswered let
// them go where the key is known to be new to the gateway, or answering.

// keyRefs are the fingerprints of id's keys and which of them are on, as
// they are before a key is added or removed; nil when it can't be read.
func keyRefs(id string) map[string]bool {
	p, err := provider.Find(id)
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, k := range p.KeyList() {
		out[k.ID] = out[k.ID] || k.On
	}
	return out
}

// keysChanged lifts the rests and notices of each key added to id since
// before (keyRefs), as a key replaced has its lifted: its value is yet
// to be refused here. A key removed has its own let go too, and the
// provider's where it was the one key on (provider.RestKey), so nothing
// of it is waiting when it is added again.
func keysChanged(id string, before map[string]bool) {
	if before == nil {
		return
	}
	now := keyRefs(id)
	if now == nil {
		return
	}
	nowOn := 0
	for _, o := range now {
		if o {
			nowOn++
		}
	}
	var keys []string
	for ref, isOn := range now {
		if _, had := before[ref]; !had {
			keys = append(keys, id+"#"+ref)
			if isOn && nowOn == 1 {
				// single-key mode stores rests/notices under bare id (provider.RestKey)
				keys = append(keys, id)
			}
		}
	}
	on := 0
	for _, o := range before {
		if o {
			on++
		}
	}
	for ref, wasOn := range before {
		if _, kept := now[ref]; kept {
			continue
		}
		keys = append(keys, id+"#"+ref)
		if wasOn && on == 1 {
			keys = append(keys, id)
		}
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		liftRests(slices.Compact(keys))
	}
}

// liftAnswered lets go of the rest and the notice of what a test just had
// answered: the key or account it was sent to, whole, and each model that
// answered on it, as a routed request's answer does (gateway's served).
// saved is the provider as saved, tested as it was asked (the editor's
// form, a key pasted over the saved one: that key's answer says nothing
// of the saved one's, so only a key saved with the same value is let go).
// ref is the key the test was pinned to; "" finds each answer's key by the
// name the result gives it, and lifts nothing where two keys share it.
// Only what is shown is lifted, so a test of a key with nothing resting
// changes nothing.
func liftAnswered(saved, tested provider.Provider, ref string, rs []provider.Result) {
	had := map[string]bool{}
	for _, v := range keyValues(saved) {
		had[provider.KeyID(v.Key)] = true
	}
	var keys []string
	for _, x := range rs {
		if !x.OK || x.Queued != "" || x.Model == "" {
			continue
		}
		var key string
		if tested.Account != nil {
			if x.Account == "" || saved.Account == nil {
				continue
			}
			key = saved.ID + "@" + strings.ToLower(x.Account)
		} else {
			id := ref
			if vs := keyValues(tested); id == "" && x.Account == "" && len(vs) == 1 {
				// one key: the result names none (testedAccount)
				id = provider.KeyID(vs[0].Key)
			} else if id == "" {
				id = keyNamed(tested, x.Account)
			}
			if id == "" || !had[id] || !slices.ContainsFunc(keyValues(tested), func(k provider.KeyAccount) bool { return provider.KeyID(k.Key) == id }) {
				continue
			}
			key = saved.RestKey(provider.KeyInfo{ID: id})
		}
		for _, k := range []string{key, key + "/" + x.Model} {
			_, resting := keyRestOf(k)
			_, noted := limitNoticeOf(k)
			if (resting || noted) && !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	if len(keys) > 0 {
		liftTested(keys)
	}
}

// keyValues are p's keys, the one in use first.
func keyValues(p provider.Provider) []provider.KeyAccount {
	var out []provider.KeyAccount
	if p.Key != "" {
		out = append(out, provider.KeyAccount{Name: p.KeyName, Key: p.Key})
	}
	for _, k := range p.Keys {
		if k.Key != "" {
			out = append(out, k)
		}
	}
	return out
}

// keyNamed is the fingerprint of p's one key shown as name (a result's
// Account), "" when none or more than one is.
func keyNamed(p provider.Provider, name string) string {
	if name == "" {
		return ""
	}
	id := ""
	for _, k := range keyValues(p) {
		if provider.KeyShown(k.Name, k.Key) != name {
			continue
		}
		if kid := provider.KeyID(k.Key); id != "" && id != kid {
			return ""
		} else {
			id = kid
		}
	}
	return id
}

// liftTested lifts each key's rest and notice, its models' left as they
// are, in the gateway this magpie serves or the magpie on this computer
// that serves it, as Try now does. Swapped in tests.
var liftTested = func(keys []string) {
	gw := served.Load()
	for _, k := range keys {
		if gw != nil {
			gw.Unrest(k)
		} else if _, err := ownerUnrest(context.Background(), k, false); err != nil {
			log.Printf("tested: its rest kept: %v", err)
		}
	}
}
