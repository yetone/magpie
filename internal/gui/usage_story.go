package gui

import (
	"errors"
	"net/http"
	"strings"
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
	Partial      bool                   `json:"partial,omitempty"`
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
	out.Activity, err = sessions.ActivityThrough(ctx, through)
	if err != nil {
		if ctx.Err() == nil {
			http.Error(rw, "session activity unavailable", http.StatusServiceUnavailable)
		}
		return
	}
	out.Memory, err = memory.ActivityBetween(out.To[:4]+"-01-01", out.To)
	out.MemoryUnread = err != nil
	rw.Header().Set("Cache-Control", "no-store")
	writeJSON(rw, out)
}
