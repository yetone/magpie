package plugin

import (
	"strings"
	"sync"
	"time"
)

// LoadFresh is how long a model's load counts from the plugin's call that
// reported it (magpie.load in host.js). Past it the load is unknown: a
// plugin that stopped reporting says nothing of how busy the vendor is
// now, and routing never takes its silence for idle.
const LoadFresh = 5 * time.Minute

// LoadMost caps a reported load, as host.js's LOAD_MOST does: a vendor
// that queues reports past 100 (200 is twice what it serves at once,
// axelburks on Discord), and 100 times full is past any real queue.
const LoadMost = 10000

// loadModels caps the models one provider, or one of its accounts, keeps
// a load for, as host.js caps one call's; a plugin reporting new ids
// every call can't grow it.
const loadModels = 1000

// loadAccounts caps the accounts of one provider that keep loads of their
// own: a plugin naming a new account every call can't grow it either.
const loadAccounts = 200

type modelLoad struct {
	pct float64
	at  time.Time
}

// loadOf is whose loads they are: a plugin provider's, and one of its
// accounts' (its key in plugin-auth.json, provider or provider#slot) when
// the plugin named the account, "" when it reported for the provider as a
// whole. The provider's first account is keyed by the provider's own id,
// so the two are told apart by account, not by the key alone.
type loadOf struct{ provider, account string }

// loads are the models' loads the plugins reported, by whose and then by
// the model id lowercased.
var loads = struct {
	sync.Mutex
	m map[loadOf]map[string]modelLoad
}{m: map[loadOf]map[string]modelLoad{}}

// noteLoads keeps a "load" event's models: each a percent from 0 up to
// LoadMost, -1 clearing it. account is the account the plugin reported
// them for (magpie.load's {account}), "" for the provider as a whole.
// Models the event doesn't name keep theirs, each till its own LoadFresh
// runs out, and one account's report leaves every other's as it was
// (Axel Burks on Discord: an account's plan, permissions and pool make
// its load its own, and one account's report overwrote another's).
func noteLoads(provider, account string, got map[string]float64, now time.Time) {
	if provider == "" || len(got) == 0 {
		return
	}
	if account != "" && account != provider && !strings.HasPrefix(account, provider+"#") {
		return // another provider's account: not this one's to say
	}
	loads.Lock()
	defer loads.Unlock()
	who := loadOf{provider, account}
	m := loads.m[who]
	if m == nil {
		if account != "" && accountsKept(provider, now) >= loadAccounts {
			return
		}
		m = map[string]modelLoad{}
		loads.m[who] = m
	}
	for id, v := range got {
		k := strings.ToLower(id)
		if v < 0 || v != v {
			delete(m, k)
			continue
		}
		m[k] = modelLoad{pct: min(v, LoadMost), at: now}
	}
	if len(m) > loadModels {
		for k, l := range m {
			if now.Sub(l.at) > LoadFresh || len(m) > loadModels {
				delete(m, k)
			}
		}
	}
	if len(m) == 0 {
		delete(loads.m, who)
	}
}

// accountsKept is how many of provider's accounts keep loads of their
// own, under loads' lock; an account whose every load went stale is
// dropped as it is counted, so the cap holds the accounts reporting now.
func accountsKept(provider string, now time.Time) int {
	n := 0
	for k, m := range loads.m {
		if k.provider != provider || k.account == "" {
			continue
		}
		fresh := false
		for _, l := range m {
			if now.Sub(l.at) <= LoadFresh {
				fresh = true
				break
			}
		}
		if !fresh {
			delete(loads.m, k)
			continue
		}
		n++
	}
	return n
}

// lookup is who's load of model (lowercased), a model@size falling back
// to its model, if it is fresh at now; under loads' lock.
func lookup(who loadOf, model string, now time.Time) (modelLoad, bool) {
	l, ok := loads.m[who][model]
	if i := strings.LastIndexByte(model, '@'); !ok && i > 0 {
		// grok-4.7@256k is the model grok-4.7 at a context size: as busy
		l, ok = loads.m[who][model[:i]]
	}
	if !ok || now.Sub(l.at) > LoadFresh {
		return modelLoad{}, false
	}
	return l, true
}

// ModelLoad is how busy the plugin provider's model is, a percent from
// 0 up to LoadMost as its plugin last reported it for the provider as a
// whole, and when (a model@size has its model's load unless reported
// itself); ok is false when the plugin never reported it, cleared it, or
// reported it more than LoadFresh before now. A load reported for one
// account is AccountLoad's.
func ModelLoad(provider, model string, now time.Time) (pct float64, at time.Time, ok bool) {
	return AccountLoad(provider, "", model, now)
}

// AccountLoad is ModelLoad for one of the provider's accounts (its key,
// provider or provider#slot): the load its plugin reported for that
// account, else the one it reported for the provider as a whole, so a
// plugin that names no account keeps every account on its one figure.
// account "" is the provider's figure alone.
func AccountLoad(provider, account, model string, now time.Time) (pct float64, at time.Time, ok bool) {
	if provider == "" || model == "" {
		return 0, time.Time{}, false
	}
	k := strings.ToLower(model)
	loads.Lock()
	defer loads.Unlock()
	var l modelLoad
	if account != "" {
		l, ok = lookup(loadOf{provider, account}, k, now)
	}
	if !ok {
		l, ok = lookup(loadOf{provider, ""}, k, now)
	}
	if !ok {
		return 0, time.Time{}, false
	}
	return l.pct, l.at, true
}

// FreshLoads is every load reported for a provider as a whole less than
// LoadFresh before now, by plugin provider id and then the model id
// lowercased, as ModelLoad answers each: nil when none is (a magpie with
// no plugin reporting). One account's loads are AccountLoad's.
func FreshLoads(now time.Time) map[string]map[string]float64 {
	loads.Lock()
	defer loads.Unlock()
	var out map[string]map[string]float64
	for k, m := range loads.m {
		if k.account != "" {
			continue
		}
		for model, l := range m {
			if now.Sub(l.at) > LoadFresh {
				continue
			}
			if out == nil {
				out = map[string]map[string]float64{}
			}
			if out[k.provider] == nil {
				out[k.provider] = map[string]float64{}
			}
			out[k.provider][model] = l.pct
		}
	}
	return out
}

// LoadedModels is, by plugin provider id, every model with a load reported
// less than LoadFresh before now, for the provider as a whole or for any
// of its accounts, lowercased: what a reader then asks AccountLoad about,
// account by account. nil when none is.
func LoadedModels(now time.Time) map[string][]string {
	loads.Lock()
	defer loads.Unlock()
	var out map[string][]string
	seen := map[loadOf]bool{}
	for k, m := range loads.m {
		for model, l := range m {
			if now.Sub(l.at) > LoadFresh || seen[loadOf{k.provider, model}] {
				continue
			}
			seen[loadOf{k.provider, model}] = true
			if out == nil {
				out = map[string][]string{}
			}
			out[k.provider] = append(out[k.provider], model)
		}
	}
	return out
}

// NoteLoadsForTest is a "load" event's loads reported at at for the
// provider as a whole, for a test.
func NoteLoadsForTest(provider string, got map[string]float64, at time.Time) {
	noteLoads(provider, "", got, at)
}

// NoteAccountLoadsForTest is a "load" event's loads reported at at for
// one of provider's accounts (its key), for a test.
func NoteAccountLoadsForTest(provider, account string, got map[string]float64, at time.Time) {
	noteLoads(provider, account, got, at)
}

// ForgetLoads drops every load reported, for a test.
func ForgetLoads() {
	loads.Lock()
	loads.m = map[loadOf]map[string]modelLoad{}
	loads.Unlock()
}
