package gui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// savedProof is the evidence of what one routing group saved over a
// period (the owner, 12-05: "每一个组节省钱的证据也要列出来"): the member each
// call went to, with its calls, tokens, list price and what they cost,
// beside what the same tokens would have cost on the group's priciest
// member, whose price is named; the calls of no known price, counted and
// in neither sum; and the latest calls one by one. It is read in the same
// pass as the group's row (savedLocked), so its members add up to the
// row's figure exactly. The row's own Own and dearerCalls say which calls
// saved nothing, or cost more, and why.
type savedProof struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Period string `json:"period"`
	groupSaving
	// MemberName and MemberProvider name Member, the priciest member, and
	// Price is its list price per million tokens, which Alone is at
	MemberName     string     `json:"memberName,omitempty"`
	MemberProvider string     `json:"memberProvider,omitempty"`
	Price          proofPrice `json:"price"`
	// PeakCalls are the calls made in the peak hours (catalog.Peak) of the
	// member that answered or of the one they are weighed against (dear.at),
	// and PeakMembers those members: at twice their list price then, so a
	// cost can't be worked out from the prices here without it
	PeakCalls   int          `json:"peakCalls,omitempty"`
	PeakMembers []peakMember `json:"peakMembers,omitempty"`
	// Members are the members that answered a call, the most of Alone
	// first; Recent the latest calls, the newest first
	Members []proofMember `json:"members"`
	Recent  []proofCall   `json:"recent"`
}

// proofRecent is how many of a group's latest calls its evidence lists.
const proofRecent = 20

// proofPrice is a list price per million tokens. CacheWrite1h is what a
// 1-hour cache write is billed at (catalog.Price.OneHour: the 5-minute
// rate when the model has none of its own), so a call's cost can be
// worked out again from what the proof says (ManTouMT, #9328).
type proofPrice struct {
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cache_read"`
	CacheWrite   float64 `json:"cache_write"`
	CacheWrite1h float64 `json:"cache_write_1h,omitempty"`
}

func priceOf(p catalog.Price) proofPrice {
	return proofPrice{Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite: p.CacheWrite, CacheWrite1h: p.OneHour()}
}

// peakMember is a member billed at its peak price in the period.
type peakMember struct {
	Member   string `json:"member"` // "provider/model"
	Name     string `json:"name,omitempty"`
	Provider string `json:"provider,omitempty"`
}

// proofMember is one member's calls in the period: Cost what they cost at
// its price, Alone the same tokens at the priciest member's, or at its own
// where that was dearer (dear.weigh). Price is its price on its latest
// priced call; nil when none of its calls had one.
type proofMember struct {
	Member       string      `json:"member"` // "provider/model"
	Name         string      `json:"name,omitempty"`
	Provider     string      `json:"provider,omitempty"`
	Calls        int         `json:"calls"`
	Unpriced     int         `json:"unpriced,omitempty"`
	Input        int         `json:"in"`
	Output       int         `json:"out"`
	CacheRead    int         `json:"cache_read"`
	CacheWrite   int         `json:"cache_write"`
	CacheWrite1h int         `json:"cache_write_1h,omitempty"` // of CacheWrite
	Cost         float64     `json:"cost"`
	Alone        float64     `json:"alone"`
	Price        *proofPrice `json:"price"`
	last         time.Time   // of Price
}

// proofCall is one call: Priced false for one of no known price, which
// has neither cost.
type proofCall struct {
	Time         time.Time `json:"t"`
	Agent        string    `json:"agent,omitempty"`
	AgentName    string    `json:"agentName,omitempty"`
	Member       string    `json:"member"`
	Name         string    `json:"name,omitempty"`
	Input        int       `json:"in"`
	Output       int       `json:"out"`
	CacheRead    int       `json:"cache_read"`
	CacheWrite   int       `json:"cache_write"`
	CacheWrite1h int       `json:"cache_write_1h,omitempty"` // of CacheWrite
	Priced       bool      `json:"priced"`
	Cost         float64   `json:"cost"`
	Alone        float64   `json:"alone"`
}

// add counts a call savedWeigh gave the group: p is its price, nil for
// none. A nil proof is a new one.
func (pr *savedProof) add(r usage.Record, p *catalog.Price, cost, alone float64) *savedProof {
	if pr == nil {
		pr = &savedProof{}
	}
	// found by its parts: the week's every call made its "provider/model"
	// again each minute the groups were summed
	i := -1
	for j := range pr.Members {
		if memberIs(pr.Members[j].Member, r.Provider, r.Model) {
			i = j
			break
		}
	}
	if i < 0 {
		pr.Members = append(pr.Members, proofMember{Member: r.Provider + "/" + r.Model})
		i = len(pr.Members) - 1
	}
	m := &pr.Members[i]
	// the 1-hour writes as CostSplit bills them: no more than the writes
	w1h := min(max(r.CacheWrite1h, 0), max(r.CacheWrite, 0))
	if p == nil {
		m.Unpriced++
	} else {
		m.Calls++
		m.Input += r.Input
		m.Output += r.Output
		m.CacheRead += r.CacheRead
		m.CacheWrite += r.CacheWrite
		m.CacheWrite1h += w1h
		m.Cost += cost
		m.Alone += alone
		if m.Price == nil {
			pp := priceOf(*p)
			m.Price, m.last = &pp, r.Time
		} else if !r.Time.Before(m.last) {
			// in its own place: a new one for every later call was the
			// rest of what a week's calls made each minute; no one reads
			// a proof until it is done
			*m.Price, m.last = priceOf(*p), r.Time
		}
	}
	pr.Recent = append(pr.Recent, proofCall{Time: r.Time, Agent: r.Agent, Member: m.Member,
		Input: r.Input, Output: r.Output, CacheRead: r.CacheRead, CacheWrite: r.CacheWrite,
		CacheWrite1h: w1h, Priced: p != nil, Cost: cost, Alone: alone})
	if len(pr.Recent) >= 4*proofRecent {
		// keeps the slice small over a long period, in the room it has:
		// cut to its length alone, the next calls fill it again where
		// latest's cut to its room made a new one each time
		pr.newest()
		pr.Recent = pr.Recent[:proofRecent]
	}
	return pr
}

// atPeak notes a call of price p made in its member's peak hours, or in
// those of the member of d it is weighed against.
func (pr *savedProof) atPeak(r usage.Record, p catalog.Price, d dear) {
	own := p.Peak.At(r.Time)
	member, _, peak := d.at(r.Time)
	if !own && !peak {
		return
	}
	pr.PeakCalls++
	if own && !slices.ContainsFunc(pr.PeakMembers, func(m peakMember) bool { return memberIs(m.Member, r.Provider, r.Model) }) {
		pr.PeakMembers = append(pr.PeakMembers, peakMember{Member: r.Provider + "/" + r.Model})
	}
	if peak && !slices.ContainsFunc(pr.PeakMembers, func(m peakMember) bool { return m.Member == member }) {
		pr.PeakMembers = append(pr.PeakMembers, peakMember{Member: member})
	}
}

// memberIs says member is provider + "/" + model.
func memberIs(member, provider, model string) bool {
	return len(member) == len(provider)+1+len(model) && member[len(provider)] == '/' &&
		member[:len(provider)] == provider && member[len(provider)+1:] == model
}

// latest keeps the newest proofRecent of Recent, the newest first.
func (pr *savedProof) latest() {
	pr.newest()
	if len(pr.Recent) > proofRecent {
		// in room of their own: what is kept of a group until its next
		// reading held the room of four times as many
		pr.Recent = slices.Clone(pr.Recent[:proofRecent])
	}
}

// clone is pr apart from it, for done, which cuts and sorts it.
func (pr *savedProof) clone() *savedProof {
	c := *pr
	c.Members, c.Recent, c.PeakMembers = slices.Clone(pr.Members), slices.Clone(pr.Recent), slices.Clone(pr.PeakMembers)
	for i := range c.Members {
		if p := c.Members[i].Price; p != nil {
			at := *p
			c.Members[i].Price = &at // add writes the next price in its place
		}
	}
	return &c
}

// newest puts the newest calls first.
func (pr *savedProof) newest() {
	slices.SortStableFunc(pr.Recent, func(a, b proofCall) int { return b.Time.Compare(a.Time) })
}

// done gives the proof its group's row: s is the group's sum, from the
// same calls as its members.
func (pr *savedProof) done(id string, p usage.Period, d dear, s groupSaving) {
	pr.ID, pr.Name, pr.Period, pr.groupSaving = id, d.name, string(p), s
	pr.Price = priceOf(d.price)
	pr.latest()
	slices.SortFunc(pr.PeakMembers, func(a, b peakMember) int { return cmp.Compare(a.Member, b.Member) })
	slices.SortStableFunc(pr.Members, func(a, b proofMember) int {
		return cmp.Or(cmp.Compare(b.Alone, a.Alone), cmp.Compare(b.Unpriced, a.Unpriced), cmp.Compare(a.Member, b.Member))
	})
}

// savedProofOf is the evidence of group id's row over p, named for the
// page: false when the group saved nothing to show in it (no priced call).
func savedProofOf(now time.Time, p usage.Period, id string) (savedProof, bool) {
	routingSaved.Lock()
	pr := savedLocked(now, p).proofs[id]
	var out savedProof
	if pr != nil && pr.Calls > 0 {
		out = *pr.clone() // the kept one is read by the next asker too
	}
	routingSaved.Unlock()
	if out.ID == "" {
		return out, false
	}
	names := provider.ShownNames()
	provs := map[string]string{}
	provName := func(id string) string {
		if n, ok := provs[id]; ok {
			return n
		}
		n := ""
		if pv, err := provider.Find(id); err == nil && pv != nil {
			n = pv.Name
		}
		provs[id] = n
		return n
	}
	split := func(ref string) (string, string) {
		pid, model, _ := strings.Cut(ref, "/")
		return cmp.Or(names[ref], model, ref), provName(pid)
	}
	out.MemberName, out.MemberProvider = split(out.Member)
	for i := range out.Members {
		out.Members[i].Name, out.Members[i].Provider = split(out.Members[i].Member)
	}
	for i := range out.PeakMembers {
		out.PeakMembers[i].Name, out.PeakMembers[i].Provider = split(out.PeakMembers[i].Member)
	}
	agents := map[string]string{}
	if usageapi.Clients != nil {
		for _, c := range usageapi.Clients() {
			agents[c.ID] = c.Name
		}
	}
	for i := range out.Recent {
		c := &out.Recent[i]
		c.Name, _ = split(c.Member)
		c.AgentName = cmp.Or(agents[c.Agent], c.Agent)
	}
	return out, true
}
