package gui

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The player receives only counts and names suitable for a public card.
// Its request is separate from the compact sheet and from every poll.
type usageStory struct {
	usage.YearLedger
	Year         int                    `json:"year"`
	Current      int                    `json:"current"`
	To           string                 `json:"to"`
	Models       usageapi.YearDimension `json:"models"`
	Agents       usageapi.YearDimension `json:"agents"`
	Providers    usageapi.YearDimension `json:"providers"`
	Routing      map[int]*storySaving   `json:"routing,omitempty"`
	Activity     sessions.YearActivity  `json:"activity"`
	Memory       []memory.StatDay       `json:"memory"`
	MemoryUnread bool                   `json:"memoryUnread,omitempty"`
	// ActivityPending: the sessions are still being read, and Activity is
	// empty until a later request.
	ActivityPending bool `json:"activityPending,omitempty"`
	Partial         bool `json:"partial,omitempty"`
}

// Only days with a routing comparison need an entry. Neither the group
// names nor the calls and member IDs in the Routing page's proof belong
// in the player.
type storySaving struct {
	Calls    int     `json:"calls"`
	Unpriced int     `json:"unpriced,omitempty"`
	Cost     float64 `json:"cost"`
	Alone    float64 `json:"alone"`
}

func (s *usageStory) compareRoutes(now time.Time) func(int, usage.Record) {
	if settings.Shared().NoSavings {
		return nil
	}
	dearest, own := dearOwnNow(now)
	if len(dearest) == 0 {
		return nil
	}
	w := savedWeigh{dearest: dearest, own: own, group: groupsOf{}}
	s.Routing = map[int]*storySaving{}
	return func(day int, r usage.Record) {
		c := w.compare(r)
		if c.id == "" {
			return
		}
		d := s.Routing[day]
		if d == nil {
			d = &storySaving{}
			s.Routing[day] = d
		}
		if c.price == nil {
			d.Unpriced++
			return
		}
		d.Calls++
		d.Cost += c.cost
		d.Alone += c.alone
	}
}

func storyModel(id string) string {
	if name := catalog.NameOf(id); name != "" {
		return name
	}
	if catalog.ListsWhole(id) {
		return id
	}
	return ""
}

func storyProvider(id string) string {
	if id == usage.UnknownProvider || id == "" {
		return ""
	}
	if name, _ := provider.KnownFace(id); name != "" {
		return name
	}
	if p, ok := provider.PluginOf(id); ok && plugin.Official(p.Spec) {
		return p.Name
	}
	return catalog.ProviderName(id)
}

// storyActivityMost is how long the recap waits for the year's sessions. The
// first read of a long history can take many minutes; past this the recap
// opens with what the ledger says, and the read goes on behind it.
var storyActivityMost = time.Minute

// storySlow is when a recap still being read says in the log which step it is
// at, so a report of one that never opens shows where it stood.
var storySlow = time.Minute

// storyActivity reads the year's sessions. A test holds it back.
var storyActivity = sessions.ActivityThrough

// storyReads are the reads going on, by their last day: a page opened again
// waits for the one already running.
var storyReads = struct {
	sync.Mutex
	by map[string]*storyRead
}{by: map[string]*storyRead{}}

type storyRead struct {
	done chan struct{}
	out  sessions.YearActivity
	err  error
}

// readStoryActivity joins or starts the read of the year through a day. It
// outlives the request that asked: what it reads is kept, so the next one is
// quick.
func readStoryActivity(ctx context.Context, through time.Time) *storyRead {
	day := through.Format(time.DateOnly)
	storyReads.Lock()
	defer storyReads.Unlock()
	if r := storyReads.by[day]; r != nil {
		return r
	}
	r := &storyRead{done: make(chan struct{})}
	storyReads.by[day] = r
	ctx, read := context.WithoutCancel(ctx), storyActivity
	go func() {
		defer sessions.OneListing()()
		r.out, r.err = read(ctx, through)
		storyReads.Lock()
		delete(storyReads.by, day)
		storyReads.Unlock()
		close(r.done)
	}()
	return r
}

// storyWatch logs the step a slow recap is at: a count of files and bytes,
// never a name.
func storyWatch(year int) (at func(step string), stop func() bool) {
	var step atomic.Value
	step.Store("")
	slow := storySlow
	t := time.AfterFunc(slow, func() {
		p := sessions.Indexing()
		log.Printf("year in review %d: still reading %s after %s (session files being read: %d of %d, %d of %d bytes)",
			year, step.Load(), slow, p.Done, p.Files, p.Read, p.Bytes)
	})
	return func(s string) { step.Store(s) }, t.Stop
}

func serveUsageStory(rw http.ResponseWriter, r *http.Request, year int) {
	ctx := r.Context()
	zone := usageapi.ZoneOf(r)
	now := usage.Clock().In(zone)
	if year < 1 || year > now.Year() {
		year = now.Year()
	}
	through := now
	if year < now.Year() {
		through = time.Date(year, 12, 31, 12, 0, 0, 0, zone)
	}
	defer sessions.OneListing()()
	out := usageStory{Year: year, Current: now.Year(), To: through.Format(time.DateOnly)}
	at, stop := storyWatch(year)
	defer stop()
	at("the usage records")
	ledger, err := usage.YearThrough(ctx, through, out.compareRoutes(now))
	if err != nil {
		if errors.Is(err, usage.ErrQueryBusy) {
			usageUnread(rw, err)
		} else if ctx.Err() == nil {
			http.Error(rw, "usage unavailable", http.StatusServiceUnavailable)
		}
		return
	}
	out.YearLedger, out.Partial = ledger, usage.Missing() != nil
	// An agent profile, an app discovered by its connection and a name
	// the reader gave a client need not be public. Use the base agent.
	agents := map[string]string{}
	for _, a := range agent.Clients() {
		if (a.Plugin == "" || plugin.Official(a.Plugin)) && !strings.ContainsAny(a.ID, "#@:/") {
			agents[a.ID] = a.Name
		}
	}
	out.Models = usageapi.RankYear(ledger.Models, storyModel)
	out.Providers = usageapi.RankYear(ledger.Providers, storyProvider)
	out.Agents = usageapi.RankYear(ledger.Agents, func(id string) string {
		base, _, _ := strings.Cut(id, "#")
		return agents[base]
	})
	at("the sessions")
	activity := readStoryActivity(ctx, through)
	most := time.NewTimer(storyActivityMost)
	defer most.Stop()
	select {
	case <-activity.done:
		if activity.err != nil {
			http.Error(rw, "session activity unavailable", http.StatusServiceUnavailable)
			return
		}
		out.Activity = activity.out
	case <-most.C:
		out.Activity, out.ActivityPending = sessions.NoActivity(through), true
	case <-ctx.Done():
		return
	}
	at("the memories")
	out.Memory, err = memory.ActivityBetween(out.To[:4]+"-01-01", out.To)
	out.MemoryUnread = err != nil
	rw.Header().Set("Cache-Control", "no-store")
	writeJSON(rw, out)
}
