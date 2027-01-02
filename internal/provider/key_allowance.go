package provider

// A key's own usage windows, for routing, as Allowances is a subscription
// account's: a sub2api key its owner gave a 5-hour, day or 7-day limit
// tells what it has spent of each, as a plan bought with a key (Kimi
// Code, the GLM Coding Plan, MiniMax's, OpenCode Go, Command Code's:
// planquota.go) tells its plan's windows, and routing weighs and rests it
// by them (#1016). They are read behind the request, never waited for, and read
// again once a minute has passed; until the first reading is back, the
// one last shown on the key's card stands in for it. A reading that finds
// a window the key was out of no longer full — its limit raised in the
// panel, or its usage reset — tells OnRenewed's hooks, as a Codex reset
// spent does an account's, so what sat out for it comes back.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

var keyAllowances struct {
	sync.Mutex
	m map[string]*keyAllowance // provider id#key id
	// gen is bumped as they are all forgotten: a reading begun before
	// says nothing of the keys as they are now
	gen int
}

type keyAllowance struct {
	a       Allowance
	aAt     time.Time // when a was read, for a window that started again
	at      time.Time // when last read, either way; zero to read again at the next ask
	loading bool
	// stale: made stale (StaleKeyAllowance) while a reading was out, which
	// was asked before the key said it was out and is followed by another
	stale bool
	// refused: the key said it was out (StaleKeyAllowance), so it is read
	// again even while allowances are read only when asked (#1518)
	refused bool
	// read is what routing last read of the key, for its card
	// (withKeyReadings), which only the Usage page reads
	read keyReading
}

// keyAllowanceAge is how long a key's windows as read go unasked again;
// keyNoWindowsAge one's that was read and has none — a pay-as-you-go key
// at a vendor that sells plans too — which is asked again only now and
// then, in case a plan was bought since.
const (
	keyAllowanceAge = time.Minute
	keyNoWindowsAge = 30 * time.Minute
)

// readsKeyWindows says p is a key whose own usage windows magpie reads:
// one whose Balance URL is a sub2api panel's query for a key, or one at a
// vendor whose keys tell their plan's windows (planQuotaSourceOf). Said
// without asking anything, so any other key costs nothing here.
func readsKeyWindows(p Provider) bool {
	if p.Account != nil || p.Key == "" {
		return false
	}
	if sub2APIKeyLimits(p) {
		return true
	}
	// a quota group that holds the key when used up (quota_groups.go)
	if blocksByGroups(p) {
		return true
	}
	if _, ok := planQuotaSourceOf(p); ok {
		return true
	}
	// a Cline API key's ClinePass limits, which its card has read since
	// #79 while routing knew nothing of them: the Routing page showed a
	// ClinePass seat with no bar and no reset (xzhih on X)
	if clineKeyCard(p) {
		return true
	}
	// an OpenRouter key's free models' requests a day, which its card has
	// shown since #4599 while no cap could hold them (#12243)
	if openRouterFreeKey(p) {
		return true
	}
	return accountPlanOf(p) != ""
}

// accountPlanOf is which plan p's key is on whose windows the key's
// account tells, not the key: Volcengine Ark's Coding and Agent Plans and
// Tencent Cloud's Token Plan Enterprise and Alibaba Cloud's Token Plan, read
// with the account's access key (volcengine_usage.go, tencent_usage.go,
// alibaba_usage.go), StepFun's Step Plan, read with the key or magpie's
// sign-in to the platform (stepfun_plan.go), and the Qwen AI platform's
// Token Plan and Baidu Qianfan's Token Plan Personal, read with magpie's
// sign-in to the platform (qianwen_plan.go, qianfan_plan.go). The
// Usage page had their windows while routing had none, and the Routing
// page said "one key" of a plan with them (chen on Discord). "" for any
// other key, or one whose access key magpie isn't given; said without
// asking anything or reading a file, as a request routes by it.
func accountPlanOf(p Provider) string {
	if p.Account != nil || p.Key == "" {
		return ""
	}
	keyed := p.AccessKeyID != "" && p.SecretAccessKey != ""
	if _, _, _, ok := volcPlanOf(&p); ok {
		// the key's own account's access key, else the provider's
		// (key_access_key.go)
		if v := withKeyAccessKey(p); v.AccessKeyID != "" && v.SecretAccessKey != "" {
			return "volc"
		}
	}
	if _, ok := tencentPlanRegion(p); ok && keyed {
		return "tencent"
	}
	if _, ok := aliPlanSite(p); ok && keyed {
		return "alibaba"
	}
	if StepFunSite(p) != "" {
		return "stepfun"
	}
	if QianwenPlan(p) {
		return "qianwen"
	}
	if QianfanPlan(p) {
		return "qianfan"
	}
	return ""
}

// accountPlanWindows reads q's account's plan windows, as its card on the
// Usage page reads them. A Tencent account with several team plans has
// no windows here: which one a key is of isn't told.
func accountPlanWindows(ctx context.Context, q Provider) (keyReading, error) {
	var c SubscriptionQuota
	switch accountPlanOf(q) {
	case "volc":
		action, plan, region, _ := volcPlanOf(&q)
		q = withKeyAccessKey(q) // the key's own account's, if it has one
		c = volcPlanQuota(q.Via(ctx), q, action, plan, region)
	case "tencent":
		region, _ := tencentPlanRegion(q)
		cs := tencentPlanCards(ctx, q, region, time.Now)
		if len(cs) != 1 {
			return keyReading{}, nil
		}
		c = cs[0]
	case "alibaba":
		site, _ := aliPlanSite(q)
		c = aliPlanQuota(q.Via(ctx), q, site)
	case "stepfun":
		if !stepPlanReadable(q) {
			return keyReading{}, nil
		}
		c = stepPlanQuota(q.Via(ctx), q, stepPlanSessionFor(q))
	case "qianwen":
		// the key's own account's sign-in, else the provider's
		if _, _, ok := qianwenSessionOf(q); !ok {
			return keyReading{}, nil
		}
		c = qianwenPlanQuota(q.Via(ctx), q)
	case "qianfan":
		// the key's own account's sign-in, else the provider's
		if _, _, ok := qianfanSessionOf(q); !ok {
			return keyReading{}, nil
		}
		c = qianfanPlanQuota(q.Via(ctx), q)
	}
	if c.Error != "" {
		return keyReading{}, errors.New(c.Error)
	}
	return keyReading{ws: c.Windows, plan: c.Plan}, nil
}

func keyAllowanceID(p Provider) string { return p.ID + "#" + keyID(p.Key) }

// KeyAllowanceID is what OnRenewed's hooks are told, as the user of agent
// "", of a key whose own windows magpie reads; empty for any other.
func KeyAllowanceID(p Provider) string {
	if !readsKeyWindows(p) {
		return ""
	}
	return keyAllowanceID(p)
}

// KeyAllowance is the provider's key in use's own usage windows as last
// read, asked for again in the background when that was over a minute
// ago; ok is false for a key without any, or one not read yet. It never
// waits: a key not read yet goes by the last reading on its card, else
// counts as not known.
func KeyAllowance(p Provider) (Allowance, bool) {
	if !readsKeyWindows(p) {
		return nil, false
	}
	id := keyAllowanceID(p)
	c := &keyAllowances
	c.Lock()
	_, had := c.m[id]
	c.Unlock()
	var seed Allowance
	if !had {
		seed = lastKeyAllowance(p) // read before the lock: it takes the cards'
	}
	c.Lock()
	defer c.Unlock()
	if c.m == nil {
		c.m = map[string]*keyAllowance{}
	}
	e := c.m[id]
	if e == nil {
		e = &keyAllowance{a: seed}
		c.m[id] = e
	}
	age := keyAllowanceAge
	if len(e.a) == 0 && !e.at.IsZero() {
		age = keyNoWindowsAge
	}
	// with allowances read only when asked, routing goes by what was read
	// last till the user asks, or the key says it is out (#1518)
	if !e.loading && time.Since(e.at) > age && (e.refused || !readsAsked()) {
		e.loading = true
		gen := c.gen
		asked := p // a copy of its own: p itself, some 3 KB, would be made on the heap by every call
		goRead(func() { readKeyAllowance(asked, id, gen) })
	}
	return e.a, len(e.a) > 0
}

// readKeyAllowance reads p's key's windows into the cache. A reading that
// fails keeps what was known, and is tried again a minute later: a failed
// read is not known, never empty.
func readKeyAllowance(p Provider, id string, gen int) {
	ctx := context.Background()
	c := &keyAllowances
	c.Lock()
	if e := c.m[id]; e != nil && e.refused {
		e.refused, ctx = false, unheld(ctx)
	}
	c.Unlock()
	ctx, seq := quotaReading(ctx)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := keyWindows(ctx, p)
	now := time.Now()
	var a Allowance
	if err == nil {
		a = keyAllowanceRead(p, SubscriptionQuota{Windows: r.ws}, now, true) // before the lock: it reads p's list
	}
	c.Lock()
	e := c.m[id]
	if e == nil || c.gen != gen {
		c.Unlock()
		return // forgotten while it was read: read again
	}
	e.loading, e.at = false, now
	var renewed, started, eased bool
	if err == nil {
		renewed, started, eased = e.keep(a, SpentShareOf(p.Routing), now)
	}
	if err == nil {
		r.at, r.seq = now, seq
		e.read = r
	} else {
		e.a = e.a.unread() // held by its pace no longer than an hour
	}
	if e.stale {
		e.stale, e.loading, e.at = false, true, time.Time{}
		goRead(func() { readKeyAllowance(p, id, gen) })
	}
	c.Unlock()
	if renewed {
		tellRenewed("", id)
	}
	if started {
		tellStarted("", id)
	}
	if eased {
		tellEased("", id, a.roomFor(SpentShareOf(p.Routing), now))
	}
}

// keep has the key go by a, read at now, and says whether a window it
// was full in (at share, as routing counts it full) is full no more, or
// till sooner (by more than resetDrift, a reset read a little off) — its
// limit raised, its usage reset, or the window started again — and whether one stands started again in fact, its reset gone
// by or a new, later cycle (what the vendor itself timed waits for,
// #2718); and, when not renewed, whether one reads clearly roomier than
// before (Allowance.eased).
func (e *keyAllowance) keep(a Allowance, share float64, now time.Time) (renewed, started, eased bool) {
	old, wasAt := e.a, e.aAt
	was := old.Full("", share, now)
	e.a, e.aAt = a, now
	if was.Sub(a.Full("", share, now)) > resetDrift {
		renewed = true
	}
	started = a.startedAgain(old, wasAt, share, now)
	eased = !renewed && a.eased(old, now)
	return renewed, started, eased
}

// keyWindows asks the vendor for p's key's windows, as the key's card
// is asked (KeyBalances, PlanQuotas): the provider as saved, with the key,
// rather than as a request has it, which leaves out the base URLs of the
// protocols a key isn't made for.
func keyWindows(ctx context.Context, p Provider) (keyReading, error) {
	q := p
	if saved, err := Find(p.ID); err == nil {
		// at the endpoints of the plan the key is for (KeyAccount.Plan),
		// as its card is read: a Step Plan key beside pay-as-you-go ones
		// is asked its plan where the plan is told, not at the provider's
		q = saved.atKeyPlan(keyPlanOf(*saved, p))
		q.Key = p.Key
	}
	var r keyReading
	var err error
	if accountPlanOf(q) != "" && !sub2APIKeyLimits(q) {
		if _, ok := planQuotaSourceOf(q); !ok {
			return accountPlanWindows(ctx, q)
		}
	}
	if src, ok := planQuotaSourceOf(q); ok && !sub2APIKeyLimits(q) {
		r.plan, r.ws, _, err = planKeyWindows(q.Via(ctx), q, src, q.Key)
		return r, err
	}
	if clineKeyCard(q) {
		// as its card reads them (KeyBalances): the limits failing
		// beside a balance read is a failed read, never "no windows"
		r.ws, r.balance, err = clineKeyUsage(ctx, q)
		if err != nil {
			return keyReading{}, err
		}
		return r, nil
	}
	if openRouterFreeKey(q) {
		// its /key alone: the credits are the card's to ask (KeyBalances)
		r.ws, err = openRouterFreeWindows(ctx, q)
		return r, err
	}
	var parts []BalancePart
	r.balance, parts, r.split, r.ws, _, _, err = balanceRead(ctx, q)
	r.parts = cardParts(parts)
	return r, err
}

// keyWindowsOfPlan is whether keyWindows weighs p's key by its plan's
// windows (a plan source's, or its account's plan's) rather than by
// what its balance tells.
func keyWindowsOfPlan(p Provider) bool {
	if sub2APIKeyLimits(p) {
		return false
	}
	if _, ok := planQuotaSourceOf(p); ok {
		return true
	}
	return accountPlanOf(p) != ""
}

// keyPlanOf is the plan (KeyAccount.Plan) saved, a provider as saved, has
// p's key in use on: that key's own, else p's (a key not saved yet).
func keyPlanOf(saved, p Provider) string {
	if saved.Key == p.Key {
		return saved.KeyPlan
	}
	for _, k := range saved.Keys {
		if k.Key == p.Key {
			return k.Plan
		}
	}
	return p.KeyPlan
}

// keyCardTag is what p's key's card is kept on disk by (keepLast): its
// plan's card, or its balance's.
func keyCardTag(p Provider) string {
	if _, ok := planQuotaSourceOf(p); !ok && !sub2APIKeyLimits(p) {
		// an account's plan is its own card, never a key's
		// (withKeyReadings): Volcengine's the access key's plan's
		// (volcPlanQuotas), named for the first provider on it
		switch accountPlanOf(p) {
		case "volc":
			// the access key it is read with: its own account's, if it
			// has one (key_access_key.go)
			action, _, _, _ := volcPlanOf(&p)
			return keyTag("volc "+action, withKeyAccessKey(p).AccessKeyID)
		case "tencent":
			return keyTag("tencent", p.AccessKeyID)
		case "alibaba":
			site, _ := aliPlanSite(p)
			return keyTag("alibaba "+site.region, p.AccessKeyID)
		case "stepfun":
			if stepPlanByKey(p) {
				// each key's plan its own card (stepPlanQuotas)
				return keyTag("plan", p.Key)
			}
			return keyTag("stepfun", p.ID)
		case "qianwen":
			// the sign-in it is read with: its own account's, if it has
			// one (qianwenPlanQuotas)
			account, _, _ := qianwenSessionOf(p)
			return qianwenCardTag(account)
		case "qianfan":
			// the sign-in it is read with: its own account's, if it has
			// one (qianfanPlanQuotas)
			entry, _, _ := qianfanSessionOf(p)
			return qianfanCardTag(entry)
		}
	}
	if _, ok := planQuotaSourceOf(p); ok && !sub2APIKeyLimits(p) {
		return keyTag("plan", p.Key)
	}
	return keyTag("balance", p.Key)
}

// keyAllowanceOf is the allowance routing goes by from ws, p's key's
// windows read at now: each counts the models that draw on it (paidOnly).
func keyAllowanceOf(p Provider, ws []QuotaWindow, now time.Time) Allowance {
	return keyAllowanceRead(p, SubscriptionQuota{Windows: ws}, now, false)
}

// keyAllowanceRead is keyAllowanceOf of q, a reading of p's key: with
// keep one just made, kept for the next to be judged by (aheadWindows).
func keyAllowanceRead(p Provider, q SubscriptionQuota, now time.Time, keep bool) Allowance {
	ws := aheadWindows(q, paceWho(p.ID, keyID(p.Key)), now, keep)
	return allowanceOf(p.paidOnly(ws), now)
}

// paidOnly is ws, p's key's plan windows, each made to count only the
// models that draw on it where the vendor serves models free of them:
// OpenCode Go's 5 hours, week and month count none of its free models
// (its list's "monthly_usage": null; beam-free, hy4-flash-free), which it
// serves with every window used up ("If you reach the usage limit, you
// can continue using the free models"). Read as the whole key's, a full
// window held them too: ordered last, held at the key's cap, shown used
// up on the Routing page (Winnie7572 on X, #7496). The free models are
// p's list's as it is now (costsNothing); ws as it is at any other
// vendor, or with none free. A window still counts model "", the key.
func (p *Provider) paidOnly(ws []QuotaWindow) []QuotaWindow {
	if len(ws) > 0 && clineKeyCard(*p) {
		return clinePassOnly(ws)
	}
	if len(ws) > 0 && openRouterFreeKey(*p) {
		return openRouterFreeOnly(ws)
	}
	if len(ws) == 0 || !p.atOpenCodeGo() {
		return ws
	}
	free := map[string]bool{}
	for _, m := range p.Available() {
		if p.costsNothing(m) {
			free[strings.ToLower(m.ID)] = true
		}
	}
	if len(free) == 0 {
		return ws
	}
	paid := func(model string) bool { return !free[model] }
	out := slices.Clone(ws)
	for i, w := range out {
		if w.Model == "" && w.Family == "" && w.matches == nil {
			out[i].matches = paid
		}
	}
	return out
}

// clinePassOnly is ws, a Cline key's ClinePass limits, each made to count
// only the plan's models (cline-pass/…): Cline serves its free models
// apart from the plan's quota ("separate from ClinePass quota", its
// recommended-models feed) and its other models from the account's
// credits, so a week used up holds neither. A window still counts model
// "", the key.
func clinePassOnly(ws []QuotaWindow) []QuotaWindow {
	out := slices.Clone(ws)
	for i, w := range out {
		if w.Model == "" && w.Family == "" && w.matches == nil {
			out[i].matches = clinePassModel
		}
	}
	return out
}

// clinePassModel says model, as routing asks for it, draws on ClinePass's
// limits: one of the plan's, or "" for the key itself.
func clinePassModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return m == "" || strings.HasPrefix(m, clinePassPrefix) || strings.Contains(m, "/"+clinePassPrefix)
}

// keyCardTags is the tags p's key's plan card may be kept under: a
// Volcengine Agent Plan's card is kept by its API key (a team seat is
// bound to one, and an individual plan is not known to be another key's),
// never read back from another key's card.
func keyCardTags(p Provider) []string {
	if action, _, _, ok := volcPlanOf(&p); ok && action == "GetAFPUsage" {
		return []string{keyTag("volc "+action+" key", p.Key)}
	}
	return []string{keyCardTag(p)}
}

// lastKeyAllowance is p's key's windows as its card last read them, kept
// on disk (keepLast), each started again whose reset has passed.
func lastKeyAllowance(p Provider) Allowance {
	c := &lastQuotas
	c.Lock()
	c.load()
	var q SubscriptionQuota
	ok := false
	for _, tag := range keyCardTags(p) {
		if q, ok = c.reading(p.ID + "/" + strings.ToLower(tag)); ok {
			break
		}
	}
	c.Unlock()
	if !ok || len(q.Windows) == 0 {
		return nil
	}
	return keyAllowanceRead(p, q, time.Now(), false)
}

// noteKeyAllowance keeps the windows the key's card just read, for
// routing to go by at once.
func noteKeyAllowance(p Provider, ws []QuotaWindow, now time.Time) {
	if !readsKeyWindows(p) {
		return
	}
	a := keyAllowanceRead(p, SubscriptionQuota{Windows: ws}, now, true)
	c := &keyAllowances
	c.Lock()
	if c.m == nil {
		c.m = map[string]*keyAllowance{}
	}
	id := keyAllowanceID(p)
	e := c.m[id]
	if e == nil {
		e = &keyAllowance{}
		c.m[id] = e
	}
	renewed, started, eased := e.keep(a, SpentShareOf(p.Routing), now)
	e.at = now
	c.Unlock()
	if renewed {
		tellRenewed("", id)
	}
	if started {
		tellStarted("", id)
	}
	if eased {
		tellEased("", id, a.roomFor(SpentShareOf(p.Routing), now))
	}
}

// StaleKeyAllowance has the next KeyAllowance ask the vendor again for
// p's key's windows rather than trust what it last said: the key just
// answered that it is out of them.
func StaleKeyAllowance(p Provider) {
	if !readsKeyWindows(p) {
		return
	}
	c := &keyAllowances
	c.Lock()
	if e := c.m[keyAllowanceID(p)]; e != nil {
		e.at, e.stale = time.Time{}, e.loading
		e.refused = readsAsked()
	}
	c.Unlock()
}

// forgetKeyAllowances has every key's windows read again at its next ask:
// a key or its Balance URL changed (ForgetBalances). What was read stands
// until then — fresher than its card's, which routing's reads never write
// (they are laid over it only for another magpie, withKeyReadings) — and
// a key changed is another key, with windows of its own.
func forgetKeyAllowances() {
	c := &keyAllowances
	c.Lock()
	for _, e := range c.m {
		e.at, e.loading, e.stale = time.Time{}, false, false
	}
	c.gen++
	c.Unlock()
}
