package gateway

// GET /v1/magpie/doctor: what `magpie doctor` asks the magpie that serves
// the gateway, since only that one knows who is resting and why (#10922).
// It reads what magpie already holds: no model is asked, no list or usage
// is read again and nothing is written. The one thing that leaves the
// computer is a connection to each provider's address, closed before a
// request is put on it (netproxy.Connect).
//
// One account resting or used up while another can serve is as it should
// be. It is a problem when a provider, or a model magpie lists, has nobody
// left. What magpie can't tell is "unknown", never counted as fine.

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

// DoctorPath is where it is read, by this computer alone: it names every
// provider and account, and why each can't serve.
const DoctorPath = "/v1/magpie/doctor"

// doctorHeader marks every answer of doctor's own, a refusal too.
const doctorHeader = "X-Magpie-Doctor"

// DoctorAnswered is whether res, to DoctorPath, is doctor's own answer: not
// an older magpie's, nor of another program that holds its address.
func DoctorAnswered(res *http.Response) bool { return res.Header.Get(doctorHeader) == "1" }

// A Finding's State.
const (
	DoctorOK      = "ok"
	DoctorProblem = "problem"
	DoctorUnknown = "unknown"
)

// Finding is what one check found of one thing.
type Finding struct {
	Check string `json:"check"`           // gateway, reach, accounts, models, agents, effort, usage or config
	About string `json:"about,omitempty"` // the provider's, model's, group's or agent's id
	Name  string `json:"name,omitempty"`  // as the user knows it
	State string `json:"state"`
	Why   string `json:"why,omitempty"` // in a sentence; a fine one's is a note
	// Until is when it is over by itself, when that is known
	Until    *time.Time       `json:"until,omitempty"`
	Accounts []FindingAccount `json:"accounts,omitempty"`
}

// FindingAccount is one account or key of a provider: whether it can serve
// a request now, by what magpie last read.
type FindingAccount struct {
	Account string     `json:"account"`        // its pin, "<provider>/<id>"
	Name    string     `json:"name,omitempty"` // when names were asked for
	Can     string     `json:"can"`            // yes, no or unknown
	Why     string     `json:"why,omitempty"`
	Until   *time.Time `json:"until,omitempty"`
}

// seatState is whether someone can serve, and why not.
type seatState struct {
	can   string
	why   string
	until time.Time
}

const (
	seatYes     = "yes"
	seatNo      = "no"
	seatUnknown = "unknown"
)

// or is the better of the two for someone to be served by: one that can,
// then one that isn't known, then the one back first.
func (s seatState) or(x seatState) seatState {
	rank := func(s seatState) int { return slices.Index([]string{"", seatNo, seatUnknown, seatYes}, s.can) }
	switch {
	case rank(x) > rank(s):
		return x
	case rank(x) == rank(s) && x.can == seatNo && !x.until.IsZero() && (s.until.IsZero() || x.until.Before(s.until)):
		return x
	}
	return s
}

func (s seatState) state() string {
	switch s.can {
	case seatYes:
		return DoctorOK
	case seatUnknown:
		return DoctorUnknown
	}
	return DoctorProblem
}

func timeOr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// doctorLook is one reading, with what is the same for every account of it
// read once.
type doctorLook struct {
	now    time.Time
	out    *provider.SignInsGone // signed out (provider.SignedOut)
	claude map[string]bool       // Claude's accounts signed out, which out leaves to Claude's own code
	unread map[string]string     // by pin, why its usage couldn't be read last
	groups func(id string) (provider.Group, []provider.Member, bool)
	fell   map[string][]fellSeat
}

func newDoctorLook(now time.Time) *doctorLook {
	d := &doctorLook{now: now, out: provider.SignedOut(), claude: map[string]bool{}, unread: map[string]string{},
		groups: provider.GroupFinder(), fell: map[string][]fellSeat{}}
	for _, l := range provider.Logins("claude") {
		if l.Lapsed != "" {
			d.claude[strings.ToLower(l.User)] = true
		}
	}
	for _, q := range provider.KeptQuotaLines(now) {
		if why := cmp.Or(q.ReadError, q.Error); q.Pin != "" && why != "" {
			d.unread[q.Pin] = why
		}
	}
	return d
}

func seatPinOf(p provider.Provider) string {
	if id := p.AccountID(); id != "" {
		return p.ID + "/" + id
	}
	return p.ID
}

// seat is whether c can serve now, for its model, or for any when it names
// none: what the gateway would weigh of it before a try.
func (d *doctorLook) seat(c candidate) seatState {
	if c.capped != nil {
		return d.left(barredOf([]candidate{c}, &c.p, false, planFrom, nil)[0])
	}
	if a := c.p.Account; d.out.Out(&c.p) || a != nil && a.Agent == "claude" && d.claude[strings.ToLower(a.User)] {
		return seatState{can: seatNo, why: "signed out: sign in to it again"}
	}
	ids := []string{c.restKey()}
	if c.model != "" {
		ids = append(ids, c.restID())
	}
	for _, id := range ids {
		if r, ok := restOf(id); ok {
			s := seatState{can: seatNo, why: "resting", until: r.Until}
			if w := FailWords(r.Why); w != "" {
				s.why += ", " + w
			}
			if r.By == "disabled" || r.By == "ineligible" {
				s.until = time.Time{} // until the user does something, not a time
			}
			return s
		}
	}
	if c.model != "" && lacksModel(&c, d.now) {
		return seatState{can: seatNo, why: "it said lately that it has no such model"}
	}
	if c.usedUp(d.now) {
		return seatState{can: seatNo, why: "its allowance is used up", until: c.full(d.now)}
	}
	if why := d.unread[seatPinOf(c.p)]; why != "" {
		return seatState{can: seatUnknown, why: "its usage couldn't be read: " + why}
	}
	if c.noURL != "" {
		return seatState{can: seatUnknown, why: fmt.Sprintf("its keys are set to the %s API, which it has no URL for, so they are tried on those it has", c.noURL)}
	}
	return seatState{can: seatYes}
}

// left is one routing leaves out before anyone is tried. One held because
// what it used or spent can't be read is held all the same: no request goes
// to it, so it is a no with that said, not an unknown.
func (d *doctorLook) left(w Weighed) seatState {
	s := seatState{can: seatNo, why: LeftWords(leftWhy(w))}
	if w.CapBack != nil {
		s.until = *w.CapBack
	}
	return s
}

// seats are p's accounts or keys that are on, for no one model.
func (d *doctorLook) seats(p provider.Provider) []candidate {
	if p.Account != nil {
		cs := accountsOn(p, "")
		for i := range cs {
			cs[i].capped = capHeld(&p, &cs[i].p, "", d.now)
		}
		return cs
	}
	if h := budgetHeld(&p, d.now); h != nil {
		return []candidate{{p: p, rest: p.ID, capped: h}}
	}
	keys := p.KeysOn()
	if len(keys) == 0 {
		return []candidate{{p: p, rest: p.ID}}
	}
	var cs []candidate
	for i, k := range keys {
		h := spendHeld(&p, k, d.now)
		if h == nil {
			h = keyCapHeld(&p, k, "", d.now)
		}
		cs = withKeyOn(cs, &p, &provider.KeyOn{KeyAccount: k, Rank: i, Of: len(keys)}, "", h, false)
	}
	return cs
}

// accounts is the finding of p's accounts and keys: a problem when none of
// them can serve.
func (d *doctorLook) accounts(p provider.Provider, seats []candidate, named bool) Finding {
	f := Finding{Check: "accounts", About: p.ID, Name: p.Name}
	names := map[string]string{}
	if named {
		for _, a := range p.AccountIDs() {
			names[p.ID+"/"+a.ID] = a.Shown(p)
		}
	}
	best := seatState{}
	can := 0
	for _, c := range seats {
		s := d.seat(c)
		best = best.or(s)
		if s.can == seatYes {
			can++
		}
		pin := seatPinOf(c.p)
		f.Accounts = append(f.Accounts, FindingAccount{Account: pin, Name: names[pin], Can: s.can, Why: s.why, Until: timeOr(s.until)})
	}
	if best.can == "" {
		best = seatState{can: seatNo, why: "it has no account or key that is on"}
	}
	f.State = best.state()
	kind := "keys"
	if p.Account != nil {
		kind = "accounts"
	}
	switch {
	case best.can == seatNo && len(seats) > 1:
		f.Why, f.Until = "none of its "+kind+" can serve now", timeOr(best.until)
	case best.can == seatNo:
		f.Why, f.Until = best.why, timeOr(best.until)
	case best.can == seatUnknown:
		f.Why = best.why
	case can < len(seats):
		f.Why = fmt.Sprintf("%d of its %d %s can serve now", can, len(seats), kind)
	}
	if p.KeptToSome() {
		f.Why = strings.TrimPrefix(f.Why+"; only "+strings.Join(p.OnlyAgents, ", ")+" may use it", "; ")
	}
	return f
}

// fellSeat is one a provider's fallback reaches.
type fellSeat struct {
	standIn bool // may take another model's request (not provider.NoStandIn)
	seatState
}

// fallback are those the fallback entry id reaches, in the order they are
// tried. A fallback's own fallbacks are never followed.
func (d *doctorLook) fallback(id string) []fellSeat {
	if had, ok := d.fell[id]; ok {
		return had
	}
	var out []fellSeat
	put := func(cs []candidate) {
		for _, c := range cs {
			out = append(out, fellSeat{!c.p.NoStandIn, d.seat(c)})
		}
	}
	if g, ms, ok := provider.FallbackGroup(id); ok {
		ms, _ = provider.PausedOut(g, ms, "", "", d.now, amountUsed)
		ms, _ = provider.RuleOnlyOut(g, ms, provider.NoRules)
		pl := planned{dry: true}
		put(planFallbackGroup(g, ms, planFrom, &pl))
	} else if p, model, ok := provider.ResolveRoute(id); ok {
		on, aside, _, _ := perKeyEvery(&p, model, planFrom)
		put(on)
		put(aside)
	}
	d.fell[id] = out
	return out
}

// model is whether someone can serve a request for p's model: its own
// accounts or keys, else its fallbacks (fell).
func (d *doctorLook) model(p provider.Provider, model string) (best seatState, fell bool) {
	on, aside, unlisted, barred := perKeyEvery(&p, model, planFrom)
	for _, c := range append(on, aside...) {
		if best = best.or(d.seat(c)); best.can == seatYes {
			return best, false
		}
	}
	atCap := false
	for _, c := range barred {
		atCap = atCap || c.capped != nil
		best = best.or(d.left(barredOf([]candidate{c}, &p, false, planFrom, nil)[0]))
	}
	for _, c := range unlisted {
		if d.seat(c).can == seatYes {
			best = best.or(seatState{can: seatUnknown, why: "no account or key that can serve lists it, so it is tried on one that doesn't"})
		}
	}
	if best.can == "" {
		best = seatState{can: seatNo, why: "it has no account or key for it"}
	}
	if p.CapStop && len(on) == 0 && atCap {
		return best, false // the user ends it there
	}
	other := !p.NoStandIn
	for _, id := range provider.Fallbacks(p) {
		for _, s := range d.fallback(id) {
			if s.standIn {
				other = true
			} else if other {
				continue // standInsOut
			}
			if s.can == seatYes {
				return s.seatState, true
			}
			if s.can == seatUnknown {
				best = best.or(s.seatState)
			}
		}
	}
	return best, false
}

// models is what can be said of the models magpie lists: one finding for a
// provider whose every model someone can serve, and one for each that
// nobody can, unless none of them can.
func (d *doctorLook) models(entries []provider.Entry) []Finding {
	if provider.DisabledUnknown() {
		return []Finding{{Check: "models", State: DoctorProblem, Why: "settings.json can't be read, so magpie refuses every model until it can: any of them may be one you turned off"}}
	}
	type mine struct {
		p              *provider.Provider
		ok, fell       int
		bad, uncertain []Finding
	}
	var order []string
	by := map[string]*mine{}
	for _, e := range entries {
		if e.Provider == nil || e.Group != "" {
			continue
		}
		m := by[e.Provider.ID]
		if m == nil {
			m = &mine{p: e.Provider}
			by[e.Provider.ID], order = m, append(order, e.Provider.ID)
		}
		s, fell := d.model(*e.Provider, e.Model)
		f := Finding{Check: "models", About: e.ID, Name: e.Name, State: s.state(), Why: s.why, Until: timeOr(s.until)}
		switch s.can {
		case seatYes:
			m.ok++
			if fell {
				m.fell++
			}
		case seatUnknown:
			m.uncertain = append(m.uncertain, f)
		default:
			m.bad = append(m.bad, f)
		}
	}
	var out []Finding
	for _, id := range order {
		m := by[id]
		n := m.ok + len(m.bad) + len(m.uncertain)
		f := Finding{Check: "models", About: id, Name: m.p.Name}
		same := func(fs []Finding) bool {
			return len(fs) == n && n > 1 && !slices.ContainsFunc(fs, func(x Finding) bool { return x.Why != fs[0].Why })
		}
		switch {
		case same(m.bad):
			f.State, f.Why, f.Until = DoctorProblem, fmt.Sprintf("none of its %d models can be served: %s", n, m.bad[0].Why), m.bad[0].Until
			out = append(out, f)
			continue
		case same(m.uncertain):
			f.State, f.Why = DoctorUnknown, fmt.Sprintf("its %d models: %s", n, m.uncertain[0].Why)
			out = append(out, f)
			continue
		}
		out = append(append(out, m.bad...), m.uncertain...)
		if m.ok == 0 {
			continue
		}
		f.State = DoctorOK
		if m.ok < n || m.fell > 0 {
			f.Why = fmt.Sprintf("%d of its %d models can be served", m.ok, n)
		}
		if m.fell > 0 {
			f.Why += fmt.Sprintf(", %d by a fallback alone", m.fell)
		}
		out = append(out, f)
	}
	return out
}

// routingGroups is the finding of each routing group that is on: whether
// someone can serve it, and which of its members are gone.
func (d *doctorLook) routingGroups() []Finding {
	unserved := map[string]string{}
	for _, u := range provider.UnservedGroups("") {
		unserved[u.Ref] = u.Why
	}
	all := provider.Groups()
	known := map[string]bool{}
	for _, g := range all {
		known[g.Ref()] = true
	}
	var out []Finding
	for _, g := range all {
		if g.Disabled || g.Hidden {
			continue
		}
		f := Finding{Check: "models", About: g.Ref(), Name: g.Name, State: DoctorOK}
		found, ms, ok := d.groups(g.Ref())
		if !ok {
			continue // one that answers System One alone, or not served now
		}
		s := d.group(found.Live(), ms)
		switch {
		case len(ms) > 0:
			f.State, f.Why, f.Until = s.state(), s.why, timeOr(s.until)
		case GroupMakesMedia(g.Ref()):
		case unserved[g.Ref()] == provider.WhyGroupNoServer:
			f.State, f.Why = DoctorProblem, unserved[g.Ref()]
		default:
			f.Why = unserved[g.Ref()] // the user's own doing: a note
		}
		if note := goneMembers(g, known); note != "" && !g.Auto {
			f.Why = strings.TrimPrefix(f.Why+"; "+note, "; ")
		}
		out = append(out, f)
	}
	return out
}

func (d *doctorLook) group(g provider.Group, ms []provider.Member) seatState {
	kept, paused := provider.PausedOut(g, ms, "", "", d.now, amountUsed)
	if len(kept) == 0 && len(paused) > 0 {
		return seatState{can: seatNo, why: "a rule of its own pauses every model in it now"}
	}
	kept, reserved := provider.RuleOnlyOut(g, kept, provider.NoRules)
	if len(kept) == 0 && len(reserved) > 0 {
		return seatState{can: seatNo, why: "every model in it now takes only what a rule sends it"}
	}
	cs, pl := planGroupAs(g, kept, planFrom, true)
	best := seatState{}
	for _, c := range cs {
		if best = best.or(d.seat(c)); best.can == seatYes {
			return best
		}
	}
	for _, c := range pl.unlisted {
		if d.seat(c).can == seatYes {
			return seatState{can: seatUnknown, why: "no account or key that can serve lists its models, so they are tried on one that doesn't"}
		}
	}
	for _, w := range pl.left {
		best = best.or(d.left(w))
	}
	if best.can == "" {
		best = seatState{can: seatNo, why: "it has no account or key to go to"}
	}
	return best
}

// goneMembers names the members of g that lead nowhere any more, as the
// Routing page tells them: a provider removed, or one that no longer has
// the model. One switched off, or whose provider is, is the user's doing.
func goneMembers(g provider.Group, known map[string]bool) string {
	ids := g.Members
	if g.Routing == provider.Manual {
		ids = []string{g.Picked()} // the one asked
	}
	var gone []string
	for _, id := range ids {
		if id == "" || g.IsOff(id) || !memberGone(id, known) {
			continue
		}
		gone = append(gone, id)
	}
	switch len(gone) {
	case 0:
		return ""
	case 1:
		return gone[0] + " in it is gone"
	}
	return strings.Join(gone, ", ") + " in it are gone"
}

func memberGone(id string, known map[string]bool) bool {
	if provider.IsGroupRef(id) {
		return !known[id]
	}
	of, _ := provider.MemberEffort(id)
	if _, _, ok := provider.ResolveRoute(of); ok {
		return false
	}
	pid, model, ok := strings.Cut(of, "/")
	if !ok {
		return true
	}
	p, err := provider.Find(pid)
	if err != nil {
		return true
	}
	if !p.On() || drawsModel(*p, model) || p.DecidesModel(model) {
		return false
	}
	if _, off := provider.ModelDisabled(p, model); off {
		return false
	}
	_, _, _, ok = MediaMember(of)
	return !ok
}

// picks are the models and proxies the user's settings name that magpie
// can't find any more, and the fallbacks of a provider that lead nowhere.
func (d *doctorLook) picks(ps []provider.Provider) []Finding {
	var out []Finding
	for _, s := range []struct{ name, gone string }{
		{"Image recognition", VisionMissing()}, {"Images", DrawerMissing()}, {"Videos", VideomakerMissing()},
		{"Speech", AudioMissing(catalog.ServesSpeech)}, {"Dictation", AudioMissing(catalog.ServesTranscription)},
	} {
		if s.gone != "" {
			out = append(out, Finding{Check: "models", About: s.gone, Name: s.name, State: DoctorProblem, Why: "picked in Settings, and no provider has it any more"})
		}
	}
	for _, p := range ps {
		if n := provider.ProxyGone(p); n != "" {
			out = append(out, Finding{Check: "reach", About: p.ID, Name: p.Name, State: DoctorProblem, Why: "it is set to go through the proxy " + n + ", which isn't saved on this computer"})
		}
		for _, id := range p.Fallback {
			if _, _, ok := provider.FallbackGroup(id); ok {
				continue
			}
			if _, _, ok := provider.ResolveRoute(id); !ok {
				out = append(out, Finding{Check: "models", About: p.ID, Name: p.Name, State: DoctorOK, Why: "its fallback " + id + " can't be reached now, and is passed over"})
			}
		}
	}
	return out
}

// doctorEfforts is where a reasoning level magpie lists for a model isn't the one
// it would send (#10878): reckoned from the levels it knows, never asked.
func (s *Server) doctorEfforts(entries []provider.Entry) []Finding {
	var out []Finding
	var mixed []string
	n := 0
	sent := func(p provider.Provider, model, level string) string {
		return s.fitTaken(p, model, fitFor(p, model, level))
	}
	finder := provider.GroupFinder()
	for _, e := range entries {
		if e.Provider == nil || len(e.Efforts) == 0 {
			continue
		}
		n++
		if e.Group != "" {
			_, ms, _ := finder(provider.GroupPrefix + e.Group)
			if slices.ContainsFunc(ms, func(m provider.Member) bool {
				return m.Effort == "" && len(m.Provider.Efforts(m.Model)) > 0 && slices.ContainsFunc(e.Efforts, func(l string) bool { return sent(m.Provider, m.Model, l) != l })
			}) {
				mixed = append(mixed, e.Name)
			}
			continue
		}
		var differ, refused []string
		var accounts []candidate
		if e.Provider.Account != nil {
			accounts, _, _, _ = perKeyEvery(e.Provider, e.Model, planFrom)
		}
		for _, l := range e.Efforts {
			if offEffort(l) {
				continue
			}
			if to := sent(*e.Provider, e.Model, l); to != l {
				differ = append(differ, l+" as "+to)
			} else if len(accounts) > 0 && !someOf(accounts, func(c *candidate) bool { return takesEffort(c, l) }) {
				refused = append(refused, l)
			}
		}
		var why []string
		if len(differ) > 0 {
			why = append(why, "it lists levels it sends as another: "+strings.Join(differ, ", "))
		}
		if len(refused) > 0 {
			why = append(why, "it lists "+strings.Join(refused, ", ")+", which none of its accounts takes")
		}
		if len(why) > 0 {
			out = append(out, Finding{Check: "effort", About: e.ID, Name: e.Name, State: DoctorProblem, Why: strings.Join(why, "; ")})
		}
	}
	f := Finding{Check: "effort", State: DoctorOK, Why: fmt.Sprintf("%d models list reasoning levels", n)}
	if len(out) == 0 {
		f.Why += ", and each is sent as asked"
	} else {
		f.Why += fmt.Sprintf(", %d of them one it isn't sent at", len(out))
	}
	if len(mixed) > 0 {
		f.Why += fmt.Sprintf("; in %d groups some models have fewer levels, and are sent their nearest (%s)", len(mixed), strings.Join(mixed, ", "))
	}
	return append(out, f)
}

// How a provider's addresses are tried: reachAtOnce at a time, reachEach
// long at most, and reachAll for them all.
const (
	reachAtOnce = 6
	reachEach   = 6 * time.Second
	reachAll    = 25 * time.Second
)

// connectTo is netproxy.Connect, for a test to stand in for.
var connectTo = netproxy.Connect

// reachWay is one address asked by one route: an account can have a proxy
// of its own.
type reachWay struct {
	origin string
	proxy  string // its choice (ProxyChoice)
	err    string
	state  string
	note   string
}

type reachOf struct {
	p    provider.Provider
	why  string // why it isn't tried
	ways []*reachWay
	do   []func(ctx context.Context)
}

// reachPlan is what to try of p.
func reachPlan(p provider.Provider, seats []candidate) reachOf {
	r := reachOf{p: p}
	switch {
	case p.IsPlugin():
		r.why = "its plugin makes its requests, and magpie doesn't know where to"
		return r
	case p.Account != nil && p.Account.Agent == "claude":
		r.why = "Claude Code makes its requests"
		return r
	}
	for _, c := range seats {
		for _, base := range c.p.SendsTo() {
			origin, choice := provider.OriginOf(base), c.p.ProxyChoice()
			if slices.ContainsFunc(r.ways, func(w *reachWay) bool { return w.origin == origin && w.proxy == choice }) {
				continue
			}
			w := &reachWay{origin: origin, proxy: choice, state: DoctorUnknown, note: "not tried in time"}
			r.ways = append(r.ways, w)
			p := c.p
			r.do = append(r.do, func(ctx context.Context) { w.try(ctx, p, base) })
		}
	}
	if len(r.ways) == 0 {
		r.why = "it has no address magpie knows"
	}
	return r
}

func (w *reachWay) try(ctx context.Context, p provider.Provider, base string) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		w.note = "its address can't be read"
		return
	}
	ctx, cancel := context.WithTimeout(ctx, reachEach)
	defer cancel()
	via, err := connectTo(p.Via(ctx), u)
	w.note = "directly"
	if via != nil {
		w.note = "through the proxy " + cmp.Or(provider.ProxyNamed(w.proxy), provider.OriginOf(via.String()), "it is set to")
	}
	switch {
	case err != nil:
		w.state, w.err = DoctorProblem, netproxy.ConnectError(via, err)
	case netproxy.ProxyOnly(u, via):
		w.state, w.note = DoctorUnknown, w.note+", which took the connection: whether it gets there only a request can tell"
	default:
		w.state = DoctorOK
	}
}

// finding is what its ways came to: a problem when an address was reached
// by none of the routes to it.
func (r reachOf) finding() Finding {
	f := Finding{Check: "reach", About: r.p.ID, Name: r.p.Name, State: DoctorUnknown, Why: r.why}
	if r.why != "" {
		return f
	}
	f.State = DoctorOK
	var said []string
	for i, w := range r.ways {
		if slices.ContainsFunc(r.ways[:i], func(x *reachWay) bool { return x.origin == w.origin }) {
			continue
		}
		best := DoctorProblem
		for _, x := range r.ways {
			if x.origin == w.origin && (x.state == DoctorOK || x.state == DoctorUnknown && best == DoctorProblem) {
				best = x.state
			}
		}
		if best == DoctorProblem || best == DoctorUnknown && f.State == DoctorOK {
			f.State = best
		}
		for _, x := range r.ways {
			if x.origin != w.origin {
				continue
			}
			s := x.origin + " " + x.note
			if x.err != "" {
				s = x.origin + " can't be reached " + x.note + ": " + x.err
			}
			said = append(said, s)
		}
	}
	f.Why = strings.Join(said, "; ")
	return f
}

func reach(ctx context.Context, plans []reachOf) []Finding {
	ctx, cancel := context.WithTimeout(ctx, reachAll)
	defer cancel()
	slots := make(chan struct{}, reachAtOnce)
	var wg sync.WaitGroup
	for _, r := range plans {
		for _, do := range r.do {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				continue // left "not tried in time"
			}
			wg.Go(func() {
				defer func() { <-slots }()
				defer contained("a doctor's try")
				do(ctx)
			})
		}
	}
	wg.Wait()
	var out []Finding
	for _, r := range plans {
		out = append(out, r.finding())
	}
	return out
}

// Doctor is everything the serving magpie can tell, its accounts' names
// with it when named.
func (s *Server) Doctor(ctx context.Context, named bool) []Finding {
	var out []Finding
	var plans []reachOf
	func() {
		defer provider.Hold()() // one reading of the providers and settings
		d := newDoctorLook(time.Now())
		on := slices.DeleteFunc(slices.Clone(provider.All()), func(p provider.Provider) bool { return !p.On() })
		for _, p := range on {
			seats := d.seats(p)
			out = append(out, d.accounts(p, seats, named))
			plans = append(plans, reachPlan(p, seats))
		}
		entries := provider.Catalog()
		out = append(out, d.models(entries)...)
		out = append(out, d.routingGroups()...)
		out = append(out, d.picks(on)...)
		out = append(out, s.doctorEfforts(entries)...)
		if DoctorAgents != nil {
			out = append(out, DoctorAgents()...)
		}
		out = append(out, DoctorUsage(), doctorConfig(on, entries))
	}()
	out = append(out, reach(ctx, plans)...)
	if !named {
		// a vendor's words, a name and an id can hold a person's email or a
		// key; the setup's fingerprint doesn't look like one, and stays
		for i, f := range out {
			out[i] = ForReport(f)
		}
	}
	return out
}

func (s *Server) doctor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(doctorHeader, "1") // DoctorAnswered
	if refused := profileRefused(r, "check of its setup", "magpie doctor"); refused != "" {
		writeError(w, provider.Chat, http.StatusForbidden, refused)
		return
	}
	if refuseHeld(w, r, heldRefused) {
		return
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": s.Doctor(r.Context(), queryYes(r.URL.Query().Get("accounts"))), "pid": os.Getpid(), "serves": Serves})
}
