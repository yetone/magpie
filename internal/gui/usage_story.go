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
	Activity     sessions.YearActivity  `json:"activity"`
	Memory       []memory.StatDay       `json:"memory"`
	MemoryUnread bool                   `json:"memoryUnread,omitempty"`
	Partial      bool                   `json:"partial,omitempty"`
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
	ledger, err := usage.YearThrough(ctx, through)
	if err != nil {
		if errors.Is(err, usage.ErrQueryBusy) {
			usageUnread(rw, err)
		} else if ctx.Err() == nil {
			http.Error(rw, "usage unavailable", http.StatusServiceUnavailable)
		}
		return
	}
	out := usageStory{YearLedger: ledger, Year: year, Current: now.Year(), To: through.Format(time.DateOnly), Partial: usage.Missing() != nil}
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
