package provider

// A plugin's list can be narrower for a while with nothing wrong on the
// user's side. Kiro answers its list by where the request comes from:
// asked from China it lists no Claude model. A relist made while the
// user's VPN was off kept that list, set the Claude picks aside
// (Delisted), and once the VPN was on again every request for one was
// refused as an unknown model until the next hourly relist, or until the
// user pressed Fetch models (ajyxqo8 on Discord). So a request that
// names a model a plugin provider's list had and left, or a pick set
// aside, has that provider's list read again before it is refused
// (RelistForMissing). The list is read as the user's Fetch models reads
// it, so a pick that is listed again comes back.
//
// It is read at most once a minute for each provider, and when a read
// didn't bring the model back the next one waits twice as long, up to
// five minutes: a model the vendor took off for good, which an agent
// keeps asking for, costs no more than that. Requests that arrive while
// a read runs wait for it rather than starting another. A provider that
// acts only when asked (AskedOnly) is never read this way.

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
)

// leftFor is how long a model a plugin's list left is remembered as one
// a request may bring back (leftLists).
const leftFor = 24 * time.Hour

// missingGap is how long after a read for a missing model the next one
// may start, doubled after each read that didn't bring it back, up to
// missingMost; missingWait is how long a request waits for one.
var (
	missingGap  = time.Minute
	missingMost = 5 * time.Minute
	missingWait = 30 * time.Second
)

// listPluginAgain reads a plugin provider's list again and keeps it, as
// Fetch models does: a pick it lists again goes back among the picks.
// Tests replace it.
var listPluginAgain = func(ctx context.Context, p Provider) error {
	_, _, err := p.Refetch(ctx)
	return err
}

// leftLists are the models each plugin provider (by magpie's id for it)
// listed and then left out of a list that was read, and when: kept in
// memory alone, as the picks set aside (Delisted) are on disk.
var leftLists struct {
	sync.Mutex
	of map[string]map[string]time.Time
}

// noteLeftList records the models was had and now hasn't as left the
// provider id's list, and forgets those now has.
func noteLeftList(id string, was, now map[string]bool) {
	leftLists.Lock()
	defer leftLists.Unlock()
	m := leftLists.of[id]
	for k := range now {
		delete(m, k)
	}
	for k := range was {
		if now[k] {
			continue
		}
		if m == nil {
			if leftLists.of == nil {
				leftLists.of = map[string]map[string]time.Time{}
			}
			m = map[string]time.Time{}
			leftLists.of[id] = m
		}
		if _, ok := m[k]; !ok {
			m[k] = time.Now()
		}
	}
	if len(m) == 0 {
		delete(leftLists.of, id)
	}
}

// leftOf is what the provider id's list left out lately, and the picks
// set aside from it: the models a request may name that a read of its
// list could bring back.
func leftOf(id string, aside []string) []string {
	out := slices.Clone(aside)
	leftLists.Lock()
	for k, at := range leftLists.of[id] {
		if time.Since(at) < leftFor && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	leftLists.Unlock()
	return out
}

// missingIn are the plugin providers whose list left out a model asked
// names: by its id, as provider/model, as the group magpie finds for it
// (spelled any way: claude-sonnet-4.5 is claude-sonnet-4-5), or as a
// member of the user's group asked.
func missingIn(asked string) []string {
	asked = strings.TrimSuffix(strings.TrimSpace(asked), "[1m]")
	if asked == "" {
		return nil
	}
	gid, isGroup := GroupIDOf(asked)
	if isGroup {
		if i := strings.LastIndex(gid, ":"); i > 0 && slices.Contains(MemberEfforts, gid[i+1:]) {
			gid = gid[:i]
		}
	}
	// the members of a group of the user's own, each provider/model
	var members []string
	if isGroup {
		for _, g := range storedFile().Groups {
			if g.ID == gid || slices.Contains(g.Former, gid) {
				for _, m := range g.Members {
					m, _ = MemberEffort(m)
					members = append(members, m)
				}
			}
		}
	}
	saved := storedFile().Providers
	var out []string
	for _, pp := range heldPlugins() {
		if AskedOnly(pp.ID) {
			continue
		}
		id := PluginID(pp.ID)
		var aside []string
		if i := slices.IndexFunc(saved, func(q Provider) bool { return q.ID == id }); i >= 0 {
			aside = saved[i].Delisted
		}
		if slices.ContainsFunc(leftOf(id, aside), func(m string) bool {
			if isGroup {
				return AutoGroupOf(id, m) == gid || AutoGroupID(m) == gid || slices.Contains(members, id+"/"+m)
			}
			if asked == m || asked == id+"/"+m {
				return true
			}
			// another provider's model, or an id with a slash in it,
			// is that one's alone
			bare, own := strings.CutPrefix(asked, id+"/")
			if !own && strings.Contains(asked, "/") {
				return false
			}
			return AutoGroupID(bare) == AutoGroupOf(id, m) || AutoGroupID(bare) == AutoGroupID(m)
		}) {
			out = append(out, id)
		}
	}
	return out
}

// missingRead is a provider's reads for missing models: when the next
// may start, how long the one after a fruitless read waits, and the one
// running now, closed when it is done.
type missingRead struct {
	next    time.Time
	gap     time.Duration
	running chan struct{}
}

var missingReads struct {
	sync.Mutex
	of map[string]*missingRead
	// waiting counts the requests that waited on a read another started,
	// for a test to know they have joined it before it ends
	waiting int
}

// RelistForMissing reads again the list of each plugin provider whose
// list left out a model asked names (missingIn), and says whether a list
// was read, for the caller to resolve asked again. It waits for the
// reads up to missingWait, or until ctx is done.
func RelistForMissing(ctx context.Context, asked string) bool {
	ids := missingIn(asked)
	if len(ids) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, missingWait)
	defer cancel()
	read := false
	for _, id := range ids {
		if relistMissing(ctx, id, asked) {
			read = true
		}
	}
	return read
}

// relistMissing reads the provider id's list again for asked, or waits
// for the read running, and says whether one was read. A read is its
// own, not the request's: a client that goes away doesn't end it for
// the requests waiting on it.
func relistMissing(ctx context.Context, id, asked string) bool {
	missingReads.Lock()
	if missingReads.of == nil {
		missingReads.of = map[string]*missingRead{}
	}
	s := missingReads.of[id]
	if s == nil {
		s = &missingRead{}
		missingReads.of[id] = s
	}
	if c := s.running; c != nil {
		missingReads.waiting++
		missingReads.Unlock()
		select {
		case <-c:
			return true
		case <-ctx.Done():
			return false
		}
	}
	if time.Now().Before(s.next) {
		missingReads.Unlock()
		return false
	}
	c := make(chan struct{})
	s.running = c
	missingReads.Unlock()
	go func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), missingWait)
		defer cancel()
		if p, err := Find(id); err == nil && p.IsPlugin() && p.On() {
			if err := listPluginAgain(rctx, *p); err != nil {
				log.Printf("%s: reading its list again for %s: %s", id, asked, err)
			}
		}
		// brought back, the next read may come at the shortest gap;
		// not, each waits twice as long as the one before
		back := !slices.Contains(missingIn(asked), id)
		missingReads.Lock()
		switch {
		case back:
			s.gap = missingGap
		case s.gap < missingGap:
			s.gap = missingGap
		default:
			s.gap = min(2*s.gap, missingMost)
		}
		s.next = time.Now().Add(s.gap)
		s.running = nil
		missingReads.Unlock()
		close(c)
	}()
	select {
	case <-c:
		return true
	case <-ctx.Done():
		return false
	}
}

// MissingReadSoonForTest lets the next read of the provider id's list
// for a missing model come at once, as if its gap had gone by.
func MissingReadSoonForTest(id string) {
	missingReads.Lock()
	if s := missingReads.of[id]; s != nil {
		s.next = time.Time{}
	}
	missingReads.Unlock()
}
