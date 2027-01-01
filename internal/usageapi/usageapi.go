// Package usageapi builds what magpie tells of its usage log: the Usage
// page's summary and its requests, a page at a time. The GUI's /api/usage
// and the gateway's /v1/magpie/usage answer the same JSON from here, so an
// app reading one reads the other.
package usageapi

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Client is an agent as the usage JSON names it.
type Client struct{ ID, Name, Icon string }

// Clients are the agents magpie knows, for their names and logos, then
// the clients the user named (settings.ClientLooks): set by the GUI
// (internal/agent imports the gateway, which imports this). Unset, an
// agent is named by its id.
var Clients func() []Client

// clients are Clients by id. The first of an id is kept, so a name the
// user gave never stands over an agent magpie knows.
func clients() map[string]*Named {
	out := map[string]*Named{}
	if Clients == nil {
		return out
	}
	for _, c := range Clients() {
		if out[c.ID] == nil {
			out[c.ID] = &Named{ID: c.ID, Name: c.Name, Icon: c.Icon}
		}
	}
	return out
}

// lookOf is how the client id is named and drawn, nil for one not known.
// An agent in a WSL distro (codex@wsl:Ubuntu) is not among clients, as
// agent.Clients leaves the distros unasked: it is named by usage.ShownBy
// and drawn as its kind.
func lookOf(agents map[string]*Named, id string) *Named {
	known, name := usage.ShownBy(id, func(id string) string {
		if a := agents[id]; a != nil {
			return a.Name
		}
		return ""
	})
	if known == "" {
		return nil
	}
	return &Named{ID: id, Name: name, Icon: agents[known].Icon}
}

// Tilde is p with the home folder written ~.
func Tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

// Group is a usage.Group with what the UI needs to draw it.
type Group struct {
	usage.Group
	// CacheHitRate is cache_read / (input + cache_read + cache_write -
	// cache_unknown), 0 to 1 (usage.Totals.HitRate); left out when no
	// call's vendor counted its prompt (#10921)
	CacheHitRate *float64 `json:"cache_hit_rate,omitempty"`
	Name         string   `json:"name"`
	Sub          string   `json:"sub,omitempty"`  // models: the provider's name
	Icon         string   `json:"icon,omitempty"` // a real logo, or "generic" for an unknown client
	// Asked is the router a model's calls asked for when the model is the
	// one it picked (usage.Picked): Name says both, "auto → …", and the
	// row's price and clear act on the router's calls, which is what they
	// were made under
	Asked string `json:"asked,omitempty"`
	// Named says an account's Name is the one the user gave it
	// (provider.AccountNameOf), not the vendor's: the page shows the
	// vendor's beside it (quentin_hsu on X).
	Named bool `json:"named,omitempty"`
}

type Usage struct {
	usage.Summary
	// CacheHitRate is the period's, as Group's is
	CacheHitRate *float64 `json:"cache_hit_rate,omitempty"`
	Agents       []Group  `json:"agents"`
	Models       []Group  `json:"models"`
	Accounts     []Group  `json:"accounts"`
	CallerKeys   []Group  `json:"callerKeys"`
	Path         string   `json:"path"`
	// Unread is the log's file that couldn't be read when it was last
	// looked at ("" when all of it could): calls may be missing (#11204)
	Unread string `json:"unread,omitempty"`
	// Providers are the period's calls by the provider set up for them,
	// for the Overview's card of a provider with no balance or plan to
	// read (a pay-as-you-go DashScope key, Puremilk_chun on X): only
	// providers set up now and switched on, with a call in the period.
	Providers []Group `json:"providers"`
}

// State is the Usage page's gateway summary of a period: what /api/usage
// and the gateway's GET /v1/magpie/usage answer. Calls read from agents'
// own session files are in the request ledger instead (LedgerPage).
func State(p usage.Period) Usage { return stateOf(usage.Summarize(p)) }

// StateWhere is State of the calls f keeps (usage.SummarizeWhere): the
// gateway's summary of one agent's calls with one key, say (#10921).
func StateWhere(p usage.Period, f usage.Filter) Usage { return stateOf(usage.SummarizeWhere(p, f)) }

// PageSessions is how many sessions Page lists: the Usage page draws none of
// them, and SessionCount says how many there are.
const PageSessions = 100

// Page is State with the top PageSessions sessions only, which is what the
// Usage page asks for: over a long history (Vantiboo1ean, ~750k requests)
// State sent the page every one of ~84k sessions (22 MB) and worked the
// summary out again for each refresh.
func Page(p usage.Period) Usage { return PageIn(p, nil) }

// PageIn is Page with the period's days and the chart's hours in zone, the
// reader's (ZoneOf); nil is this computer's.
func PageIn(p usage.Period, zone *time.Location) Usage {
	return stateOf(pageSummary(p, zone))
}

// PageAllIn is PageIn with this computer's local agent session calls (not
// through magpie) merged in, matching the Requests tab's scope.
func PageAllIn(p usage.Period, zone *time.Location) Usage {
	return stateOf(pageSummaryWith(p, zone, true))
}

// ZoneOf is the reader's time zone, which the Usage page names in ?tz= (its
// browser's IANA name, as Intl gives it) for its days and hours to be the
// reader's: magpie web may be read from another zone than the computer's
// (Outvi V on Discord). This computer's when it names none or one unknown
// here.
func ZoneOf(r *http.Request) *time.Location { return usage.Zone(r.URL.Query().Get("tz")) }

// FilterIn is FilterOf with the reader's zone, ZoneOf(r), which its Day and
// the period's days are read in.
func FilterIn(r *http.Request) usage.Filter {
	f := FilterOf(r.URL.Query())
	f.Zone = ZoneOf(r)
	return f
}

// unread is the usage log's file that couldn't be read, "" when it could.
func unread() string {
	if f := usage.LogUnread(); f != nil {
		return f.Where()
	}
	return ""
}

func stateOf(s usage.Summary) Usage {
	out := Usage{Summary: s, Agents: []Group{}, Models: []Group{}, Accounts: []Group{}, Providers: []Group{}, Path: Tilde(usage.Path()), Unread: unread()}
	agents := clients()
	for _, g := range s.Agents {
		ug := Group{Group: g, Name: g.ID, Icon: "generic"}
		if a := lookOf(agents, g.ID); a != nil {
			ug.Name, ug.Icon = a.Name, a.Icon
		}
		out.Agents = append(out.Agents, ug)
	}
	all := provider.All()
	which := providerFaces(all)
	names := newModelNames()
	out.Providers = providerGroups(s.Models, all)
	for _, g := range s.Models {
		p := which(g.Provider)
		ug := Group{Group: g, Name: g.PickedName(), Sub: p.Name, Icon: p.Icon, Asked: g.Asked()}
		// as the Providers page names the model; a router's pick after
		// the router as it was asked for
		if name := names.of(g.Provider, g.Model); name != "" {
			ug.Name = name
			if ug.Asked != "" {
				ug.Name = ug.Asked + " → " + name
			}
		}
		if g.Host != "" {
			// an account by the name the user gave it; a host as it is
			ug.Sub += " · " + provider.AccountShownOf(g.Provider, g.Host)
		}
		out.Models = append(out.Models, ug)
	}
	// each subscription account's share, by the account that answered
	// (#557), named as the user named it now (provider.AccountShownOf,
	// plugins#310): the record keeps the vendor's name, which the user's
	// is kept by; Name "" is the calls whose record names none, the page
	// saying "account not recorded"
	for _, g := range s.Accounts {
		p := which(g.Provider)
		ug := Group{Group: g, Name: provider.AccountShownOf(g.Provider, g.Account), Sub: p.Name, Icon: p.Icon}
		ug.Named = provider.AccountNameOf(g.Provider, g.Account) != ""
		out.Accounts = append(out.Accounts, ug)
	}
	out.CallerKeys = callerGroups(s)
	out.CacheHitRate = HitRate(s.Totals)
	for _, gs := range [][]Group{out.Agents, out.Models, out.Accounts, out.CallerKeys, out.Providers} {
		for i := range gs {
			gs[i].CacheHitRate = HitRate(gs[i].Totals)
		}
	}
	return out
}

// HitRate is the share of the prompt read from the cache, 0 to 1, as the
// Usage page and magpie usage show it (usage.Totals.HitRate):
//
//	cache_read / (input + cache_read + cache_write - cache_unknown)
//
// input is the prompt's tokens neither read from nor written to the
// cache, as magpie records them for every vendor, so the three are the
// whole prompt; cache_unknown is the prompt of calls with no cache to
// count, left out of both sides: their vendor didn't say what it cached,
// or no vendor caches their kind (an embedding, usage.Uncached, #12099).
// nil when nothing else is left (#10921, jinpwng on X).
func HitRate(t usage.Totals) *float64 {
	h, ok := t.HitRate()
	if !ok {
		return nil
	}
	return &h
}

// providerGroups sums models' calls by provider, for the providers set up
// in all and switched on, in the order all gives them.
func providerGroups(models []usage.Group, all []provider.Provider) []Group {
	sums := map[string]*usage.Group{}
	for _, g := range models {
		if g.Provider == "" {
			continue
		}
		sum := sums[g.Provider]
		if sum == nil {
			sum = &usage.Group{ID: g.Provider, Provider: g.Provider}
			sums[g.Provider] = sum
		}
		sum.Totals.Plus(g.Totals)
	}
	out := []Group{}
	for _, p := range all {
		sum := sums[p.ID]
		if sum == nil || sum.Calls == 0 || p.Off || p.Hidden {
			continue
		}
		delete(sums, p.ID) // an id set up twice is counted once
		icon := p.Icon
		if icon == "" {
			icon = "generic"
		}
		name := p.Shown()
		if name == "" {
			name = p.ID
		}
		out = append(out, Group{Group: *sum, Name: name, Icon: icon})
	}
	return out
}

// providerFaces names a provider id from the usage log as the Usage page
// shows it: by the provider set up under it (all), by the name magpie
// knows it by when none is (a Claude Code subscription signed out of, a
// preset's removed since: provider.KnownFace), and by the id itself only
// when neither knows it. A session file without route evidence is a local
// source, not a supplier.
func providerFaces(all []provider.Provider) func(id string) Named {
	set := map[string]provider.Provider{}
	for _, p := range all {
		set[p.ID] = p
	}
	renames := provider.UsageRenames()
	return func(id string) Named {
		a := Named{ID: id}
		if p, ok := set[id]; ok && p.Name != "" {
			a.Name, a.Icon = p.Shown(), p.Icon
		} else if d, ok := renames.Gone(id); ok {
			at := d.At
			a.Name, a.Icon, a.Deleted = d.Shown(), d.Icon, &at
		} else if id == usage.UnknownProvider {
			a.Name = "Local session"
		} else {
			a.Name, a.Icon = provider.KnownFace(id)
		}
		if a.Name == "" {
			a.Name = id
		}
		if a.Icon == "" {
			a.Icon = "generic"
		}
		// the deleted providers the user merged into it, so the page can
		// part them again
		for _, m := range renames.Merged(id) {
			if d, ok := renames.Gone(m); ok {
				a.Merged = append(a.Merged, Merged{ID: m, Name: d.Shown()})
			}
		}
		return a
	}
}

func callerGroups(s usage.Summary) []Group {
	keys := []Group{}
	current, _ := access.List()
	names := map[string]string{}
	for _, k := range current {
		names[k.ID] = k.Name
	}
	for _, g := range s.CallerKeys {
		n := names[g.CallerKeyID]
		if n == "" {
			n = g.CallerKeyName
		}
		if n == "" {
			n = g.CallerKeyID
		}
		keys = append(keys, Group{Group: g, Name: n, Icon: "generic"})
	}
	return keys
}

// inKeyOrder puts the Gateway key filter's keys in the order the user
// gave the keys on the Gateway page (alextjy on Discord), not by what each
// used: a key removed since, which the store no longer lists, goes after
// them, in the order it came. The Overview's list stays a ranking.
func inKeyOrder(groups []Group) []Group {
	current, err := access.List()
	if err != nil {
		return groups
	}
	place := make(map[string]int, len(current))
	for i, k := range current {
		place[k.ID] = i
	}
	at := func(g Group) int {
		if i, ok := place[g.CallerKeyID]; ok {
			return i
		}
		return len(current)
	}
	slices.SortStableFunc(groups, func(a, b Group) int { return at(a) - at(b) })
	return groups
}

// PeriodOf is the period a ?period= names: a preset, or days picked as
// "2026-10-01..2026-10-07" (#1492); 30 days for anything else.
func PeriodOf(s string) usage.Period {
	if p := usage.Period(s); p.Known() {
		return p
	}
	return usage.Month
}

// FilterOf is the filter a request's query names. A found routing group's
// model is taken as magpie keeps it (group/auto-…), as the menu offers it
// by its public auto/<model>, so either id picks the group's calls.
func FilterOf(q url.Values) usage.Filter {
	id, _ := strconv.ParseInt(q.Get("route"), 10, 64)
	return usage.Filter{Day: q.Get("day"), RouteID: id, Model: canonicalPicks(q.Get("model")), Agent: q.Get("agent"), Provider: q.Get("provider"), Purpose: q.Get("purpose"), Account: q.Get("account"), CallerKey: q.Get("callerKey"), Failed: yes(q.Get("failed")), Retried: yes(q.Get("retried")), Query: q.Get("q"), Computer: q.Get("computer"), Through: viaOf(q.Get("via"))}
}

// yes is a yes/no filter's yes: 1, or true as the gateway's reads take it
// too (flagParam).
func yes(s string) bool { return s == "1" || s == "true" }

// canonicalPicks is each of a filter's models, PickSep apart, by the id it
// is kept by.
func canonicalPicks(s string) string {
	ms := strings.Split(s, usage.PickSep)
	for i, m := range ms {
		ms[i] = provider.CanonicalRef(m)
	}
	return strings.Join(ms, usage.PickSep)
}

// viaOf is the source a request's ?via= names, "" for both.
func viaOf(s string) string {
	switch s {
	case usage.SourceGateway, usage.SourceSession, usage.SourceReported:
		return s
	}
	return ""
}

// Row is a usage.Row with the names the page shows it by.
type Row struct {
	usage.Row
	// what the gateway's line tells beside its record (usage.Extra,
	// #6060): a 200 that counted nothing, the effort asked, the vendor's
	// status and whether a stream was asked; zero for every other row
	usage.Extra
	CallerKeyLabel string `json:"callerKeyLabel,omitempty"`
	AgentName      string `json:"agentName"`
	Icon           string `json:"icon"` // the agent's
	ProviderName   string `json:"providerName"`
	Access         string `json:"access,omitempty"` // known account/route type, independent of model maker
	PricingModel   string `json:"pricing_model,omitempty"`
	// ModelName and ReqName are the names the Providers page shows the
	// model and the model asked for by, when they have one beside their id
	// (modelNames)
	ModelName string `json:"model_name,omitempty"`
	ReqName   string `json:"req_name,omitempty"`
	// ComputerName is the other computer a call was made on, shared through sync (#542)
	ComputerName string `json:"computerName,omitempty"`
	// Canceled: its agent canceled it before it was answered
	// (usage.Record.Canceled), which the page shows as no failure
	Canceled bool `json:"canceled,omitempty"`
	// SignedIn is the provider whose sign-in agy's own call was made on,
	// when magpie's record of its switches names the account
	// (SessionAccount) the call was made on (agySignedIn)
	SignedIn *Named `json:"signed_in,omitempty"`
	// Labels are the user's own labels on its session, which the page's
	// server puts on (internal/labels)
	Labels []string `json:"labels,omitempty"`
	// Title is its session's, for a call made on another computer that
	// shares its sessions' titles (usage.SharedTitlesOf), masked there
	Title string `json:"title,omitempty"`
}

// ModelSpeed is a usage.ModelSpeed with the name the page shows the model by.
type ModelSpeed struct {
	usage.ModelSpeed
	Name string `json:"name"`
}

// ProviderSpeed is a usage.ProviderSpeed with the names the page shows
// the model and provider by, and the provider's icon.
type ProviderSpeed struct {
	usage.ProviderSpeed
	Name         string `json:"name"`
	ProviderName string `json:"provider_name"`
	Icon         string `json:"icon,omitempty"`
}

type Ledger struct {
	CallerKeys []Group      `json:"callerKeys"`
	Period     usage.Period `json:"period"`
	Rows       []Row        `json:"rows"`
	Offset     int          `json:"offset"`
	Total      int          `json:"total"` // the rows the filter keeps, on every page
	// Series: the period by hour, day or week (Bucket), before the day filter
	Bucket string              `json:"bucket"`
	Series []usage.SeriesPoint `json:"series"`
	// By: the rows told apart by provider, agent, model and model at each
	// provider ("modelAt", named "model · provider"), the most tokens
	// first. The one by a dimension the filter has picked is of the rows
	// without that pick, so the others are still there to switch to.
	By      map[string][]Share `json:"by"`
	ChartBy map[string][]Share `json:"chartBy,omitempty"`
	Day     string             `json:"day,omitempty"`
	// Unread is Usage's
	Unread string `json:"unread,omitempty"`
	// Provider is the one provider the filter keeps, if any: every cost
	// of the page is of its calls alone, so a page whose currency is "by
	// provider" shows them in what that provider sells in
	Provider string `json:"provider,omitempty"`
	usage.Totals
	// CacheHitRate is the rows the filter keeps', as Group's is
	CacheHitRate *float64 `json:"cache_hit_rate,omitempty"`
	// Through and Direct: the rows the gateway served, and the rows read
	// from the agents' own session files, which it never saw. Totals is
	// the two together, so the page can show all three (#the usage report).
	Through usage.Totals `json:"through"`
	Direct  usage.Totals `json:"direct"`
	// Reported: the calls a client told magpie of through POST
	// /v1/magpie/usage/requests (#1874), which went straight to their vendor
	Reported usage.Totals `json:"reported"`
	// Agents, Providers and Purposes: those with calls in the period, for the filters
	Agents    []Named  `json:"agents"`
	Providers []Named  `json:"providers"`
	Purposes  []string `json:"purposes"`
	// Labels are every label in use on a session, for the page's filter
	Labels []labels.Count `json:"labels,omitempty"`
	// Accounts: the subscription accounts that answered calls in the
	// period, for the Account filter (#557)
	Accounts []Account `json:"accounts"`
	// Computers: this one ("this", no name) and the others whose usage
	// sync brought (#542), for the filter; none while there are none
	Computers []Share `json:"computers,omitempty"`
	// Speeds: the models of the rows the filter keeps by the median speed
	// of their requests and of their wait for the first token (usage.ModelSpeed)
	Speeds []ModelSpeed `json:"speeds"`
	// ProviderSpeeds: the same models on each provider they were tried
	// on, with how the tries went (usage.ProviderSpeed)
	ProviderSpeeds []ProviderSpeed `json:"provider_speeds"`
	// SpeedMin is the fewest output tokens a request wrote to count in it
	SpeedMin int `json:"speed_min"`
	// BigWrite: the request that wrote the most to the cache, of the rows
	// the filter keeps
	BigWrite usage.BigWrite `json:"big_write"`
	// Tools: the MCP tool calls of the rows the filter keeps, by server
	// and tool, the most called first, while it keeps those alone (the
	// MCP tool purpose)
	Tools []usage.ToolCalls `json:"tools,omitempty"`
}

// Share is a usage.Share with the name and logo the page shows it by.
type Share struct {
	usage.Share
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

// Account is a subscription account the Account filter offers: its
// name, as the record keeps it and the filter asks by, the name the user
// gave it in magpie when there is one (plugins#310), and the providers it
// answered for, by name.
type Account struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Providers []string `json:"providers"`
}

type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
	// Deleted is when the provider was deleted, for one whose calls are
	// kept apart from a provider's added under its id since
	Deleted *time.Time `json:"deleted,omitempty"`
	// Merged are the deleted providers whose calls the user merged into
	// this one (provider.MergeDeleted), by the ids they are kept apart by
	Merged []Merged `json:"merged,omitempty"`
}

// Merged is a deleted provider merged into another.
type Merged struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// namer gives a usage.Row the names the page shows it by: its agent and
// provider, the account type, and a routing group's public model.
type namer struct {
	agents map[string]*Named
	which  func(string) Named
	access map[string]string
	// pub: a group magpie found is named as agents pick it, auto/<model>;
	// the ledger keeps group/auto-<slug> (provider.CanonicalRef)
	pub func(string) string
	agy agySignIns
	// extra: a row's usage.Extra, read from the log's index
	extra func(usage.Row) usage.Extra
	// models: the names the Providers page shows models by
	models modelNames
}

func newNamer() namer {
	all := provider.All()
	n := namer{agents: clients(), which: remoteFaces(providerFaces(all)), access: map[string]string{}, pub: provider.PublicRefs(), agy: readAgySignIns(), models: newModelNames(), extra: usage.ExtraLookup()}
	for _, pr := range all {
		if pr.Account != nil {
			n.access[pr.ID] = "subscription"
		} else if pr.Key != "" {
			n.access[pr.ID] = "api"
		}
	}
	return n
}

func (n namer) who(id string) Named {
	if a := lookOf(n.agents, id); a != nil {
		return Named{ID: id, Name: a.Name, Icon: a.Icon}
	}
	return Named{ID: id, Name: id, Icon: "generic"}
}

func (n namer) row(r usage.Row, callerLabels, computerNames map[string]string) Row {
	a := n.who(r.Agent)
	lr := Row{Row: r, AgentName: a.Name, Icon: a.Icon, ProviderName: n.which(r.Provider).Name, Canceled: r.Canceled()}
	if n.extra != nil {
		lr.Extra = n.extra(r)
		lr.AskedEffort = usage.AskedLevel(r.Record, lr.AskedEffort)
	}
	lr.Effort = usage.SentLevel(r.Record)
	if n.pub != nil {
		lr.Model, lr.Requested = n.pub(r.Model), n.pub(r.Requested)
	}
	lr.ModelName, lr.ReqName = n.models.of(r.Provider, r.Model), n.models.asked(r.Requested, r.Provider, r.Model)
	if r.Source != "log" && r.Source != usage.SourceReported {
		lr.Access = n.access[r.Provider]
	}
	if r.Priced && r.OwnCost == nil {
		if model := provider.PricedNameFor(r.Provider, r.Model); model != r.Model {
			lr.PricingModel = model
		}
	}
	lr.CallerKeyLabel = callerLabels[r.CallerKeyID]
	if r.Computer != "" {
		lr.ComputerName = computerNames[r.Computer]
		if lr.ComputerName == "" {
			lr.ComputerName = r.Computer
		}
	}
	n.agySignedIn(&lr)
	return lr
}

// LedgerPage is one page of the ledger: limit rows (100 when none is
// given, 500 at most) from offset.
func LedgerPage(p usage.Period, f usage.Filter, offset, limit int) Ledger {
	return ledgerOf(p, f, offset, usage.QueryPage(p, f, offset, limit))
}

// LedgerPageContext is LedgerPage for a reader that may go away (an HTTP
// request): the page waits for its turn first (usage.QueryPageContext),
// and ctx's error or usage.ErrQueryBusy is answered without reading it.
func LedgerPageContext(ctx context.Context, p usage.Period, f usage.Filter, offset, limit int) (Ledger, error) {
	l, err := usage.QueryPageContext(ctx, p, f, offset, limit)
	if err != nil {
		return Ledger{}, err
	}
	return ledgerOf(p, f, offset, l), nil
}

func ledgerOf(p usage.Period, f usage.Filter, offset int, l usage.RequestPage) Ledger {
	offset = max(0, min(offset, l.Total))
	page := l.Rows
	names := newNamer()
	which, who, pub, models := names.which, names.who, names.pub, names.models
	out := Ledger{Period: p, Rows: make([]Row, 0, len(page)), Offset: offset, Total: l.Total, Totals: l.Sum, Agents: []Named{}, Providers: []Named{}, Accounts: []Account{}}
	out.Through, out.Direct, out.Reported = l.Through, l.Direct, l.Reported
	out.CacheHitRate = HitRate(l.Sum)
	out.Bucket, out.Series = l.Bucket, l.Series
	out.Purposes = l.Purposes
	out.BigWrite = l.Big
	out.Tools = l.Tools
	out.Day = f.Day
	out.Unread = unread()
	// one provider's currency for its costs; several have each their own
	if !strings.Contains(f.Provider, usage.PickSep) {
		out.Provider = f.Provider
	}
	out.CallerKeys = inKeyOrder(callerGroups(usage.Summary{CallerKeys: l.CallerKeys}))
	callerLabels := map[string]string{}
	for _, g := range out.CallerKeys {
		callerLabels[g.CallerKeyID] = g.Name
	}
	for _, r := range page {
		out.Rows = append(out.Rows, names.row(r, callerLabels, l.Names))
	}
	for _, id := range l.Agents {
		out.Agents = append(out.Agents, who(id))
	}
	for _, id := range l.Providers {
		out.Providers = append(out.Providers, which(id))
	}
	// one choice per account, most used first, with the providers it
	// answered for: the same email may be a Codex and a Claude account
	at := map[string]int{}
	for _, g := range l.Accounts {
		name := which(g.Provider).Name
		own := provider.AccountLabelOf(g.Provider, g.Account)
		if i, ok := at[g.Account]; ok {
			a := &out.Accounts[i]
			if !slices.Contains(a.Providers, name) {
				a.Providers = append(a.Providers, name)
			}
			a.Name = cmp.Or(a.Name, own)
			continue
		}
		at[g.Account] = len(out.Accounts)
		out.Accounts = append(out.Accounts, Account{ID: g.Account, Name: own, Providers: []string{name}})
	}
	// what each is of: the rows of the filter, or, for the dimension the
	// filter has picked, of the rows without that pick
	upstreams := provider.ShownUpstreams()
	sharesJSON := func(by map[string][]usage.Share) map[string][]Share {
		out := map[string][]Share{}
		for _, d := range usage.Dimensions {
			shares := []Share{}
			for _, s := range by[d] {
				ls := Share{Share: s, Name: s.ID}
				switch d {
				case "model":
					// as the Providers page names it, when every provider
					// naming it gives it one name
					ls.Name = cmp.Or(models.any[s.ID], s.ID)
				case "provider":
					a := which(s.ID)
					ls.Name, ls.Icon = a.Name, a.Icon
				case "agent":
					a := who(s.ID)
					ls.Name, ls.Icon = a.Name, a.Icon
				case "modelAt":
					// the model, and the provider it went to
					prov, model, _ := strings.Cut(s.ID, "/")
					a := which(prov)
					ls.Name, ls.Icon = models.or(prov, model)+" · "+a.Name, a.Icon
					if up := upstreams[s.ID]; up != "" {
						ls.Name += " › " + up
					}
				case "callerKey":
					// the key's own name, as the key filter says it; the
					// GUI translates the name of the calls with none
					ls.Name, ls.Icon = callerLabels[s.ID], "generic"
					if s.ID == usage.NoCallerKey {
						ls.Name = "No gateway key"
					} else if ls.Name == "" {
						ls.Name = s.ID
					}
				}
				shares = append(shares, ls)
			}
			out[d] = shares
		}
		return out
	}
	out.By = sharesJSON(l.By)
	if l.ChartBy != nil {
		out.ChartBy = sharesJSON(l.ChartBy)
	}
	out.Speeds = []ModelSpeed{}
	out.SpeedMin = usage.MinRankTokens
	// a router's pick after the router, as the Models list names it:
	// "auto → GLM 5.3"
	picked := func(s usage.ModelSpeed, name string) string {
		if s.Asked == "" {
			return name
		}
		asked := s.Asked
		if pub != nil {
			asked = pub(asked)
		}
		return asked + " → " + name
	}
	for _, s := range l.Speeds {
		name := s.Model
		if pub != nil {
			name = pub(name)
		}
		name = picked(s, cmp.Or(models.any[s.Model], name))
		out.Speeds = append(out.Speeds, ModelSpeed{ModelSpeed: s, Name: name})
	}
	out.ProviderSpeeds = []ProviderSpeed{}
	for _, s := range l.ProviderSpeeds {
		name := s.Model
		if pub != nil {
			name = pub(name)
		}
		name = picked(s.ModelSpeed, cmp.Or(models.of(s.Provider, s.Model), name))
		a := which(s.Provider)
		out.ProviderSpeeds = append(out.ProviderSpeeds, ProviderSpeed{ProviderSpeed: s, Name: name, ProviderName: a.Name, Icon: a.Icon})
	}
	for _, s := range l.Computers {
		ls := Share{Share: s, Name: l.Names[s.ID]}
		if s.ID != usage.ThisComputer && ls.Name == "" {
			ls.Name = s.ID
		}
		out.Computers = append(out.Computers, ls)
	}
	return out
}

// OwnPage is l, a page filtered to the gateway key key's own calls, with
// its filter lists cut to what those calls had: they are drawn from every
// call in the period, and so would name the other keys, and the agents,
// providers and accounts only someone else's calls reached. The split by
// key is counted without the key's pick, so it is cut to the key's own
// share too, or it would tell a holder every other key's calls (#2521).
// The computers are every one of the user's that sync brings usage from,
// by name: those the key called on alone.
func OwnPage(l Ledger, key string) Ledger {
	l.CallerKeys = slices.DeleteFunc(l.CallerKeys, func(g Group) bool { return g.CallerKeyID != key })
	for _, by := range []map[string][]Share{l.By, l.ChartBy} {
		if by != nil {
			by["callerKey"] = slices.DeleteFunc(by["callerKey"], func(s Share) bool { return s.ID != key })
		}
	}
	l = PickedMenus(l)
	accounts := map[string]bool{}
	for _, r := range l.Rows {
		accounts[r.Account()] = true
	}
	l.Accounts = slices.DeleteFunc(l.Accounts, func(a Account) bool { return !accounts[a.ID] })
	l.Computers = slices.DeleteFunc(l.Computers, func(s Share) bool { return s.Calls == 0 })
	return l
}

// PickedMenus is l with its agents and providers cut to those of the calls
// it is filtered to: the lists are drawn from every call in the period.
func PickedMenus(l Ledger) Ledger {
	had := func(d string) map[string]bool {
		m := map[string]bool{}
		for _, s := range l.By[d] {
			m[s.ID] = true
		}
		return m
	}
	agents, providers := had("agent"), had("provider")
	l.Agents = slices.DeleteFunc(l.Agents, func(a Named) bool { return !agents[a.ID] })
	l.Providers = slices.DeleteFunc(l.Providers, func(a Named) bool { return !providers[a.ID] })
	return l
}
