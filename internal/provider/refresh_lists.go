package provider

// The refresh of every model list: the round button on Providers (POST
// /api/sync) and `magpie sync`. models.dev's catalog is read again, then
// each provider's own list, asked of its vendor.
//
// The button used to stop at models.dev: where that couldn't be reached,
// or took the connection and said nothing for the whole 30 seconds, no
// provider was asked, while each one's own Fetch models worked
// (linxiazhixi, #7026). And the providers were asked one after another,
// so a few that never answered took the turn of all after them, and it
// said the lists were refreshed all the same. Now models.dev only has a
// head start, a few providers are asked at once, and each list that
// wasn't read is told, with why.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
)

var (
	// refreshFor is how long the whole refresh is given.
	refreshFor = 30 * time.Second
	// catalogFirst is how long the providers wait for models.dev, whose
	// catalog some of their lists take names and windows from.
	catalogFirst = 8 * time.Second
	// refreshEach is how long each provider's list is waited for.
	refreshEach = 8 * time.Second
)

// refreshAtOnce is how many providers are asked at once.
const refreshAtOnce = 4

// RefreshTimesForTest has a refresh keep these times in place of
// refreshFor, catalogFirst and refreshEach.
func RefreshTimesForTest(whole, first, each time.Duration) (restore func()) {
	w, f, e := refreshFor, catalogFirst, refreshEach
	refreshFor, catalogFirst, refreshEach = whole, first, each
	return func() { refreshFor, catalogFirst, refreshEach = w, f, e }
}

// RefreshAll fetches models.dev's catalog and every provider's list
// (RefreshLists), in refreshFor. catalogErr is why the catalog wasn't
// read; the lists are asked for all the same, once it is known or after
// catalogFirst, and the catalog may still come while they are.
func RefreshAll(ctx context.Context) (lists []Listed, catalogErr error) {
	ctx, cancel := context.WithTimeout(ctx, refreshFor)
	defer cancel()
	synced := make(chan error, 1)
	go func() { synced <- catalog.Sync(ctx) }()
	first := time.NewTimer(catalogFirst)
	defer first.Stop()
	select {
	case err := <-synced:
		return RefreshLists(ctx), err
	case <-first.C:
	}
	lists = RefreshLists(ctx)
	return lists, <-synced
}

// Listed is a provider RefreshLists was to ask: how many models it listed,
// and how its list differs from the one before (nil on a first fetch), or
// why its list wasn't read (Err), which leaves it the list it had. With
// Unread, the lists of that many of its Keys keys weren't, for Err, and the
// others' were (#9997).
type Listed struct {
	ID, Name     string
	Models       int
	Change       *ListChange
	Keys, Unread int
	Err          error
}

// errNoTurn is a provider's whose turn didn't come before the time was
// over.
var errNoTurn = errors.New("not asked: the time was over before its turn")

// RefreshLists asks every provider that is ready, and not switched off,
// for its model list, each for at most refreshEach, and answers how each
// went, in order: the Refresh of every list (the GUI's, `magpie sync`).
// refreshAtOnce are asked at once, and never two at one host. One switched
// off is asked nothing and keeps the list it had (ChangQiu on Discord: Off
// means no request goes to it). It is the user's own refresh, so a plugin
// that keeps its list is told to ask its vendor again
// (plugin.UserRefresh).
func RefreshLists(ctx context.Context) []Listed {
	ctx = plugin.UserRefresh(ctx)
	ps := slices.DeleteFunc(All(), func(p Provider) bool { return !p.Ready() || p.Off || p.ListsOff() })
	hosts := make([][]string, len(ps))
	for i, p := range ps {
		hosts[i] = p.listHosts()
	}
	out := make([]Listed, len(ps))
	eachApart(hosts, refreshAtOnce, func(i int) { out[i] = refreshList(ctx, ps[i]) })
	return out
}

func refreshList(ctx context.Context, p Provider) Listed {
	l := Listed{ID: p.ID, Name: p.Name}
	if l.Name == "" {
		l.Name = p.ID
	}
	if ctx.Err() != nil {
		l.Err = errNoTurn
		return l
	}
	before, had := p.ListedIDs()
	c, cancel := context.WithTimeout(ctx, refreshEach)
	defer cancel()
	c, keys := CountKeysRead(c)
	began := time.Now()
	ms, err := p.Fetch(c)
	if err == nil {
		l.Models, l.Change = len(ms), p.ListChangeSince(before, had)
		if err = keys.Err; err != nil {
			l.Keys, l.Unread = keys.Keys, keys.Unread
		}
	}
	if err != nil && c.Err() != nil {
		err = fmt.Errorf("no answer in %s", time.Since(began).Round(time.Second/10))
	}
	l.Err = err
	return l
}

// listHosts are the hosts a fetch of p's list may ask: its own endpoints',
// its keys' plans' among them, and its models URL's. A plugin's is the
// plugin, which alone knows whom it asks.
func (p *Provider) listHosts() []string {
	if p.IsPlugin() {
		return []string{"plugin:" + p.Account.plugin.Spec}
	}
	urls := append(p.UncheckedHosts(), p.ModelsURL, p.Base(CodeAssist), p.Base(Gemini))
	for _, k := range p.KeysOn() {
		urls = append(urls, ptrTo(p.WithKey(k)).UncheckedHosts()...)
	}
	var out []string
	for _, u := range urls {
		if h := listHostOf(u); h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// listHostOf is the host of the URL u, without the port its scheme has
// anyway, which names no other host.
func listHostOf(u string) string {
	return strings.TrimSuffix(strings.TrimSuffix(hostOf(strings.TrimSpace(u)), ":443"), ":80")
}

// eachApart runs do for each index of keys, in order, atOnce at a time and
// never two that share a key: one whose key is taken waits, and the ones
// after it go ahead.
func eachApart(keys [][]string, atOnce int, do func(int)) {
	var mu sync.Mutex // guards waiting and busy
	freed := sync.NewCond(&mu)
	busy := map[string]bool{}
	waiting := make([]int, len(keys))
	for i := range waiting {
		waiting[i] = i
	}
	free := func(i int) bool {
		return !slices.ContainsFunc(keys[i], func(k string) bool { return busy[k] })
	}
	// next is the first waiting one that may go, its keys taken; -1 when
	// none waits any more
	next := func() int {
		mu.Lock()
		defer mu.Unlock()
		for len(waiting) > 0 {
			at := slices.IndexFunc(waiting, free)
			if at < 0 {
				freed.Wait()
				continue
			}
			i := waiting[at]
			waiting = slices.Delete(waiting, at, at+1)
			for _, k := range keys[i] {
				busy[k] = true
			}
			return i
		}
		return -1
	}
	var wg sync.WaitGroup
	for range min(atOnce, len(keys)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := next(); i >= 0; i = next() {
				do(i)
				mu.Lock()
				for _, k := range keys[i] {
					delete(busy, k)
				}
				mu.Unlock()
				freed.Broadcast()
			}
		}()
	}
	wg.Wait()
}
