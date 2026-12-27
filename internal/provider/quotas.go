package provider

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Quotas is what is left everywhere magpie can ask: the signed-in
// subscriptions' windows, the plans bought with a key, and the keys'
// balances, as the Usage page shows them. The vendors are asked at once;
// what doesn't answer before ctx ends comes back with an error. A read on
// a timer (ReadEvery) another read has covered, or one kept only
// (KeptOnly), gives what was read last instead (quota_clock.go).
func Quotas(ctx context.Context) []SubscriptionQuota {
	subs, plans, balances := quotas(timedRead(ctx, time.Now()))
	return withSignInEnds(cardsServed(subs, plans, balances, LastServed()), time.Now())
}

// InProviderOrder is qs in the order the user put the providers in on the
// Providers page (SetOrder), each provider's cards as they came; a card of
// no provider here (a remote magpie's) after them all. The window's Usage
// page and the tray panel's Allowances tab draw them so, where the user
// hasn't arranged the cards themselves (Zhenbao TONG on Discord: the
// providers moved in the window, the tray kept its own order).
func InProviderOrder(qs []SubscriptionQuota) []SubscriptionQuota {
	at := map[string]int{}
	for i, p := range All() {
		at[p.ID] = i
	}
	rank := func(q SubscriptionQuota) int {
		if i, ok := at[q.Provider]; ok {
			return i
		}
		return len(at)
	}
	out := slices.Clone(qs)
	slices.SortStableFunc(out, func(a, b SubscriptionQuota) int { return rank(a) - rank(b) })
	return out
}

// Allotted is Quotas without the keys' balances: the accounts and plans
// whose allowance runs out and starts again, which is what magpie quota
// wait waits on; no key's balance is asked for.
func Allotted(ctx context.Context) []SubscriptionQuota {
	plans, subs := seatCards(PlanQuotas(ctx), SubscriptionUsage(ctx))
	return append(withAccountNames(subs), withKeyNames(plans)...)
}

func quotas(ctx context.Context) (subs, plans, balances []SubscriptionQuota) {
	b := make(chan []SubscriptionQuota, 1)
	p := make(chan []SubscriptionQuota, 1)
	r := make(chan []SubscriptionQuota, 1)
	go func() { b <- KeyBalances(ctx) }()
	go func() { p <- PlanQuotas(ctx) }()
	go func() { r <- RemoteCards(ctx) }()
	plans, subs = seatCards(<-p, SubscriptionUsage(ctx))
	subs, balances = WithImageLane(withAccountNames(subs), time.Now()), withKeyNames(<-b)
	plans = withKeyNames(plans)
	// a remote magpie's cards, each after this computer's of its kind
	for _, q := range <-r {
		switch q.Kind {
		case "plan":
			plans = append(plans, q)
		case "balance":
			balances = append(balances, q)
		default:
			subs = append(subs, q)
		}
	}
	return subs, plans, balances
}

// Quota is one account's or key's allowance as magpie quota --json and
// the gateway's GET /v1/magpie/quotas tell it, for an agent choosing
// where to send its work: Provider is the first part of the models'
// ids (provider/model) for a key's plan or balance, the agent for a
// subscription.
type Quota struct {
	Provider string      `json:"provider"`
	Name     string      `json:"name"`
	Kind     string      `json:"kind"` // subscription, plan (bought with a key) or balance (a key's money)
	Plan     string      `json:"plan,omitempty"`
	User     string      `json:"user,omitempty"`
	Windows  []QuotaSpan `json:"windows"`
	Balance  string      `json:"balance,omitempty"`
	// BalanceSplit is what the Balance is made of, when the vendor tells
	// it (SubscriptionQuota's)
	BalanceSplit []BalancePart `json:"balanceSplit,omitempty"`
	// SharedBalance is the first of the keys whose Balance is this key's
	// account's too (SubscriptionQuota's)
	SharedBalance string `json:"sharedBalance,omitempty"`
	// MaybeShared says the Balance may be the same account's as another
	// card's of the provider (SubscriptionQuota's): don't add them up
	MaybeShared bool `json:"maybeShared,omitempty"`
	// CreditsPool is the first of the ChatGPT accounts whose workspace's
	// credits this Balance is (SubscriptionQuota's): add it up once
	CreditsPool string     `json:"creditsPool,omitempty"`
	Error       string     `json:"error,omitempty"`
	AsOf        *time.Time `json:"asOf,omitempty"` // the cached reading's time, nil for a new one
	// ReadDeferred says no request was made this time, rather than one failed.
	ReadDeferred bool `json:"readDeferred,omitempty"`
	// ReadWhenAsked: AsOf is the reading the user last asked for
	// (SubscriptionQuota's)
	ReadWhenAsked bool `json:"readWhenAsked,omitempty"`
	// ReadError is why the reading AsOf stands in for failed.
	ReadError string `json:"readError,omitempty"`
	// ReadAt is when the windows or balance shown were read, nil when not
	// known; a Claude account's can be well before now (claudeReadAt).
	ReadAt *time.Time `json:"readAt,omitempty"`
	// Until is when the plan's paid time ends, renewed then when Renew is
	// "auto", over when "off", either when "".
	Until *time.Time `json:"until,omitempty"`
	Renew string     `json:"renew,omitempty"`
	// SignInEnds is SubscriptionQuota's: when a Claude account's sign-in
	// ends, set only within a week of it or past it.
	SignInEnds *time.Time `json:"signInEnds,omitempty"`
	// Resets are a Codex account's rate-limit resets, when it holds any.
	Resets *ResetCredits `json:"resets,omitempty"`
	// ResetsUsed are the Codex account's resets magpie spent, newest
	// first, by itself or by hand (codex_resets_used.go)
	ResetsUsed []ResetUse `json:"resetsUsed,omitempty"`
	// Actions are the buttons a plugin's card names, which `magpie quota
	// action` runs (SubscriptionQuota.Actions).
	Actions []plugin.UsageAction `json:"actions,omitempty"`
	// LastServedAt is when the account, plan or key last answered a
	// request through the gateway, nil when it hasn't in the last 30 days
	// (served.go); Last is on the latest of them (#570).
	LastServedAt *time.Time `json:"lastServedAt,omitempty"`
	Last         bool       `json:"last,omitempty"`
	// From is the remote magpie whose account this is, by its name here
	// (remote_quotas.go); "" for this computer's own.
	From string `json:"from,omitempty"`
	// Alias is the account's name of the user's own, else Seat: the name
	// of the key plan whose card this account's stands in for (#1515).
	Alias string `json:"alias,omitempty"`
	Seat  string `json:"seat,omitempty"`
	// Wallet is SubscriptionQuota's: the plugin provider whose vendor
	// bills the account's wallet past its plan
	Wallet string `json:"wallet,omitempty"`
	// Pin is the account or key the card is of, "<provider>/<id>", as GET
	// /v1/magpie/accounts names it (pin) and X-Magpie-Account takes it:
	// what a client matches a model's accounts to their cards by (#9883).
	// "" when no one account of this computer's is known to be it
	// (quota_pin.go).
	Pin string `json:"pin,omitempty"`
}

// QuotaSpan is one window of an allowance: how much of it is used and
// left, in percent, and when it starts again.
type QuotaSpan struct {
	Unlimited bool       `json:"unlimited,omitempty"`
	Name      string     `json:"name"`
	Used      float64    `json:"used"`
	Remaining float64    `json:"remaining"`
	ResetsAt  *time.Time `json:"resetsAt,omitempty"`
	// NotReadSince: the window has started again at this reset since the
	// reading kept for it was made, and nothing has read it since
	// (QuotaWindow.NotReadSince). Used is then 0 and Remaining 100 as
	// routing goes by, not a reading.
	NotReadSince *time.Time `json:"notReadSince,omitempty"`
	Display      string     `json:"display,omitempty"` // the vendor's own count, "1.2k / 3k"
	// Text: the window is its Display alone, Used and Remaining no
	// reading (QuotaWindow.Text)
	Text bool `json:"text,omitempty"`
	// Lane names an allowance apart from the account's own (QuotaWindow.Lane)
	Lane string `json:"lane,omitempty"`
	// Amount of Limit in Unit: the window's count, used, when the vendor
	// counts it so ("credits")
	Amount float64 `json:"amount,omitempty"`
	Limit  float64 `json:"limit,omitempty"`
	Unit   string  `json:"unit,omitempty"`
	Pool   string  `json:"pool,omitempty"` // the shared pool the window draws on ("Gemini")
	// RunsOutAt is when the soonest of what is left is lost, apart from
	// the reset, and RunsOut how much (QuotaWindow.RunsOutAt): WorkBuddy's
	// credits come in packages that each end on their own day, and a free
	// account's have no reset at all (#3762).
	RunsOutAt *time.Time `json:"runsOutAt,omitempty"`
	RunsOut   float64    `json:"runsOut,omitempty"`
	// Outlasts is how much of what is left outlasts the reset
	// (QuotaWindow.Outlasts)
	Outlasts float64 `json:"outlasts,omitempty"`
	// Free: what is left was given for nothing (QuotaWindow.Free)
	Free bool `json:"free,omitempty"`
	// Balance is how much is left in Unit, a prepaid wallet's reading
	// (QuotaWindow.Balance, #3950): Used and Remaining are then no share.
	Balance *float64 `json:"balance,omitempty"`
	// BalanceText is the plugin's own words for Balance
	// (QuotaWindow.BalanceText, #9532)
	BalanceText string `json:"balanceText,omitempty"`
	// Marker is where the meter draws its plugin's line
	// (QuotaWindow.Marker, #9314)
	Marker *float64 `json:"marker,omitempty"`
	// Spent is what magpie counted such a wallet spending since
	// SpentSince, its period's first reading (QuotaWindow.Spent, #5770).
	Spent      *float64   `json:"spent,omitempty"`
	SpentSince *time.Time `json:"spentSince,omitempty"`
	// Holds and HoldsWhy are the window's whole as the Usage page's card
	// tells it (QuotaWindow.Holds, #2333): reckoned when ReckonHolds is
	// set, else left out.
	Holds    *WindowHolds `json:"holds,omitempty"`
	HoldsWhy string       `json:"holdsWhy,omitempty"`
	// Spend and SpendWhy are its whole in money from magpie's spend
	// against the share's fall (QuotaWindow.Spend)
	Spend    *WindowSpend `json:"spend,omitempty"`
	SpendWhy string       `json:"spendWhy,omitempty"`
	// Aside: using the window up doesn't stop the account
	// (QuotaWindow.Aside): WorkBuddy's plan and extra credits beside its
	// Total credits, which does
	Aside bool `json:"aside,omitempty"`
	// Apart: the window's money is not the card's balance, though in the
	// same currency (QuotaWindow.Apart): Vercel's Token Pass beside its
	// AI Gateway credits. Its left is never the balance told twice.
	Apart bool `json:"apart,omitempty"`
	// Credits: the account goes on past the window once it is used up, on
	// credits it holds (QuotaWindow.Credits): a ChatGPT account's bought
	// credits, a Kiro account's bonus credits. Used at 100 then doesn't
	// mean the account has stopped.
	Credits bool `json:"credits,omitempty"`
	// Group: a quota group the user named on a custom provider
	// (QuotaWindow.Group); its name is theirs, not a window's to translate
	Group bool `json:"group,omitempty"`
}

// ReckonHolds is usage.WithWindowHolds, which package usage sets: it reads
// the usage log, which this package can't import. QuotaReport,
// KeptQuotaReport and RefreshReport tell each window's whole by it, as the
// Usage page does (#2333); nil, where usage isn't linked in, leaves it out.
var ReckonHolds func(qs []SubscriptionQuota, now time.Time) []SubscriptionQuota

// QuotaReport is Quotas as Quota, the reset times made absolute from now.
func QuotaReport(ctx context.Context, now time.Time) []Quota {
	subs, plans, balances := quotas(ctx)
	return withServed(quotaReport(withSignInEnds(subs, now), plans, balances, now), LastServed())
}

// KeptQuotaReport is QuotaReport from what was last read (CachedCards),
// asking no vendor: for a status line, which Claude Code runs again on
// every message (#1997), so it must neither wait for a read nor start one.
func KeptQuotaReport(now time.Time) []Quota { return keptQuotaReport(now, true) }

// KeptQuotaLines is KeptQuotaReport without each window's whole
// (ReckonHolds): what a status line draws. The whole is a pass over a
// week of the usage log, priced call by call: 37 ms and 3 MB on Windows
// for 60k calls. Codex reads its shown thread's status line every second,
// and magpie's server asks again every 5 seconds, for figures it never
// shows.
func KeptQuotaLines(now time.Time) []Quota { return keptQuotaReport(now, false) }

func keptQuotaReport(now time.Time, holds bool) []Quota {
	var subs, plans, balances []SubscriptionQuota
	for _, q := range CachedCards(now) {
		switch q.Kind {
		case "plan":
			plans = append(plans, q)
		case "balance":
			balances = append(balances, q)
		default:
			subs = append(subs, q)
		}
	}
	subs, plans, balances = withKeyNames(subs), withKeyNames(plans), withKeyNames(balances)
	return withServed(cardsReport(subs, plans, balances, now, holds), LastServed())
}

// quotaReport assembles the cards from readings the tests feed directly.
func quotaReport(subs, plans, balances []SubscriptionQuota, now time.Time) []Quota {
	return cardsReport(subs, plans, balances, now, true)
}

// quotaKind is declared when it is one of Quota.Kind's known values
// ("subscription", "plan" or "balance"), else fallback (#10794).
func quotaKind(declared, fallback string) string {
	switch declared {
	case "subscription", "plan", "balance":
		return declared
	}
	return fallback
}

// cardsReport is quotaReport, each window's whole told only with holds.
func cardsReport(subs, plans, balances []SubscriptionQuota, now time.Time, holds bool) []Quota {
	if holds && ReckonHolds != nil { // one pass over the log for every card
		all := ReckonHolds(slices.Concat(subs, plans, balances), now)
		ns, np := len(subs), len(plans)
		subs, plans, balances = all[:ns], all[ns:ns+np], all[ns+np:]
	}
	out := []Quota{}
	var pins cardPins
	for _, g := range []struct {
		kind string
		qs   []SubscriptionQuota
	}{{"subscription", subs}, {"plan", plans}, {"balance", balances}} {
		for _, q := range g.qs {
			r := Quota{Provider: q.Provider, Name: q.Name, Kind: quotaKind(q.Kind, g.kind), Plan: q.Plan, User: q.User, AsOf: q.AsOf, ReadAt: q.ReadAt, ReadDeferred: q.ReadDeferred, ReadWhenAsked: q.ReadWhenAsked, ReadError: q.ReadError,
				Windows: []QuotaSpan{}, Balance: q.Balance, BalanceSplit: q.BalanceSplit, SharedBalance: q.SharedBalance, MaybeShared: q.MaybeShared, CreditsPool: q.CreditsPool, Error: q.Error, Until: q.Until, Renew: q.Renew, SignInEnds: q.SignInEnds, Resets: q.Resets, ResetsUsed: q.ResetsUsed, Actions: q.Actions, From: q.From, Alias: q.Alias, Seat: q.Seat, Wallet: q.Wallet, Pin: pins.pin(q)}
			// a pool's own windows stand in for the models' drawing on it,
			// as the usage page shows them
			for _, w := range PooledWindows(q.Windows) {
				s := QuotaSpan{Unlimited: w.Unlimited, Name: w.Name, Used: w.Used, Remaining: max(0, 100-w.Used), ResetsAt: w.ResetsAt, NotReadSince: w.NotReadSince, Display: w.Display, Text: w.Text, Lane: w.Lane,
					Amount: w.Amount, Limit: w.Limit, Unit: w.Unit, Pool: w.Pool, RunsOutAt: w.RunsOutAt, RunsOut: w.RunsOut, Outlasts: w.Outlasts, Free: w.Free, Balance: w.Balance, BalanceText: w.BalanceText, Marker: w.Marker,
					Spent: w.Spent, SpentSince: w.SpentSince, Holds: w.Holds, HoldsWhy: w.HoldsWhy, Spend: w.Spend, SpendWhy: w.SpendWhy, Aside: w.Aside, Apart: w.Apart, Credits: w.Credits, Group: w.Group}
				if s.ResetsAt == nil && w.ResetSecs > 0 {
					t := now.Add(time.Duration(w.ResetSecs) * time.Second)
					s.ResetsAt = &t
				}
				r.Windows = append(r.Windows, s)
			}
			out = append(out, r)
		}
	}
	return out
}

// BalanceText is a wallet's balance as told, the figure in its unit:
// "6,291 points left" (QuotaWindow.Balance).
func BalanceText(b float64, unit string) string {
	s := strconv.FormatFloat(math.Round(b*100)/100, 'f', -1, 64)
	whole, frac, _ := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if frac != "" {
		whole += "." + frac
	}
	if b < 0 {
		whole = "-" + whole
	}
	return strings.TrimSpace(whole+" "+unit) + " left"
}

// WalletText is a wallet window's figure as it is said: the plugin's own
// words for it when it gave them (QuotaWindow.BalanceText, #9532), else
// BalanceText's.
func WalletText(b float64, unit, said string) string {
	if said = strings.TrimSpace(said); said != "" {
		return said
	}
	return BalanceText(b, unit)
}

// ResetClock is when a window starts again, on the clock: "14:30" today,
// "tomorrow 09:00", "Wed 14:30" within the week, else "Oct 3 14:30", in
// the time zone Settings names (the system's by default).
func ResetClock(at, now time.Time) string {
	loc := settings.Location()
	at, now = at.In(loc), now.In(loc)
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	switch days := int(math.Round(day(at).Sub(day(now)).Hours() / 24)); {
	case days <= 0:
		return at.Format("15:04")
	case days == 1:
		return "tomorrow " + at.Format("15:04")
	case days < 7:
		return at.Format("Mon 15:04")
	}
	return at.Format("Jan 2 15:04")
}

// PlanTerm says when a plan's paid time ends, "renews Oct 18", "expires
// Oct 18" or "until Oct 18" when the vendor doesn't say which; "" when
// it isn't known.
func PlanTerm(until *time.Time, renew string) string {
	if until == nil {
		return ""
	}
	d := until.Local().Format("Jan 2")
	switch renew {
	case "auto":
		return "renews " + d
	case "off":
		return "expires " + d
	}
	return "until " + d
}
