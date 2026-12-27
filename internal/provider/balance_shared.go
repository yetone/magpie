package provider

// One account's balance read through several of its keys (mimi on
// Discord: a site's three keys each showed its $8.39 and its own curve;
// #4413: two keys of one relay account read $14.74 each and the head added
// them up to $29.48). A key's balance query often tells its account's, so
// the same money is shown once a key, and counted once a key in a sum.
//
// Whether two keys are one account's is never told by their amounts being
// the same: two accounts with a fresh grant each, or both topped up with
// the same sum, read alike. What tells it, best first:
//
//   - the reply names the account (balanceAccount): one id is one account,
//     two ids are two, whatever they hold. The id is only compared, never
//     shown, written down or logged.
//   - the two balances' histories (balancesKin): both keys left one amount
//     and came to rest at another at the same time, by an odd enough step
//     (tells) that two accounts wouldn't. It stays true while they rest,
//     through a call made between the two keys' readings, and through a
//     reading that fails, until the histories say otherwise: a while in
//     which the two can't have held the same (balanceApartFor).
//
// A key's own quota (new-api's /api/usage/token, a sub2api key with limits,
// balanceKeysOwn) is never shared. What can't be told is not guessed: the
// cards stay apart, and two that hold about the same are marked
// (MaybeShared), so nothing adds them up as if they were two accounts'.
//
// Each key is still read, kept and drawn over time on its own; the keys
// found to be one account are told by SharedBalance, the first one's
// name, for the Usage page, `magpie quota` and the alerts to tell their
// balance once (FoldShared).

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// balanceApartFor is how long two keys' balances must have been
	// different for them to be two accounts': one reading can be off, a
	// request in flight holding part of the balance back
	balanceApartFor = 15 * time.Minute
	// balanceKinEnough is what two histories must tell (tells) for the
	// keys to be one account's: a step of $2.96 told in cents, one of a
	// few cents told with a relay's fractions of them, or some smaller
	balanceKinEnough = 5
	// balanceKinPoints is how far back the histories are gone through
	balanceKinPoints = 300
	// balanceKinPairs is how many histories one key's is compared with, the
	// nearest amounts first: a provider given a thousand keys would else be
	// half a million comparisons a reading. What is past it isn't known
	balanceKinPairs = 32
)

// balanceKin is what is known of two keys' balances: nothing, that they
// are one account's, or two's.
type balanceKin int

const (
	kinUnknown balanceKin = iota
	kinSame
	kinApart
)

// whoseBalance is what a key's balance query told besides the amount shown
// (balanceWhose). It is of the reading, in memory only.
type whoseBalance struct {
	// wide marks a balance known to be the account's, not the key's own
	// (balanceAccountWide)
	wide bool
	// own marks a balance known to be the key's own quota (balanceKeysOwn)
	own bool
	// account names the account in the reply, hashed; "" when it isn't told
	account string
	// figure is the amount as the vendor gave it, before it was rounded to
	// be shown; nil when that isn't known
	figure *float64
}

// balanceWhose is what the query seen told of whose the balance is, wide
// as balanceRead found it.
func balanceWhose(seen balanceSeen, wide bool) whoseBalance {
	w := whoseBalance{wide: wide, account: seen.account}
	if !seen.set || seen.body == nil {
		return w
	}
	w.wide = wide || balanceAboutAccount(seen.p, seen.src)
	w.own = !w.wide && balanceKeysOwn(seen.p, seen.src, seen.body)
	if !w.own {
		w.account = balanceAccount(seen.p, seen.src, seen.body)
	}
	if n, ok := balanceExact(seen.p, seen.src, seen.body); ok {
		w.figure = &n
	}
	return w
}

// balanceKeysOwn says what a balance query told is the asking key's own
// quota: AiHubMix's query for a key, new-api's (/api/usage/token) unless
// the account's user_quota is what was read of it, and sub2api's /v1/usage
// for a key with a quota or limits of its own. Another query the user
// named may tell either, and is neither here nor balanceAccountWide.
func balanceKeysOwn(p Provider, src balanceSource, body []byte) bool {
	if src.token != "" {
		return false
	}
	if p.BalanceURL == "" {
		return src.url == aiHubMixKeyRemain
	}
	if sub2APIKeyLimits(p) {
		var r struct {
			Mode  string          `json:"mode"`
			Quota json.RawMessage `json:"quota"`
		}
		return json.Unmarshal(body, &r) == nil && (r.Mode == "quota_limited" || r.Mode != "unrestricted" && len(r.Quota) > 0 && string(r.Quota) != "null")
	}
	if balanceURLPath(p.BalanceURL) != newAPIKeyUsage {
		return false
	}
	path := strings.TrimSpace(p.BalancePath)
	if path == "" {
		_, wide, err := newAPIKeyField(body)
		return err != nil || !wide
	}
	return !strings.Contains(path, "user_quota")
}

// balanceAccount is the account a balance query's reply names, with the
// host it is on, hashed; "" when it names none. An id alone is the
// account's only in a reply that is about the account (new-api's
// /api/user/self, a sub2api panel's profile, SiliconFlow's /user/info);
// anywhere else it may be the key's, and only a field that says "user"
// counts.
func balanceAccount(p Provider, src balanceSource, body []byte) string {
	var r map[string]any
	u, err := url.Parse(strings.TrimSpace(src.url))
	if err != nil || json.Unmarshal(body, &r) != nil {
		return ""
	}
	data, _ := r["data"].(map[string]any)
	ofData, _ := data["user"].(map[string]any)
	of, _ := r["user"].(map[string]any)
	ids := []any{data["user_id"], ofData["id"], r["user_id"], of["id"]}
	if balanceAboutAccount(p, src) {
		ids = append([]any{data["id"]}, ids...)
	}
	for _, v := range ids {
		if s := accountIDText(v); s != "" {
			return keyTag("account", strings.ToLower(u.Host)+" "+s)
		}
	}
	return ""
}

// balanceAboutAccount says a balance query's reply is about the account
// itself, whoever asks.
func balanceAboutAccount(p Provider, src balanceSource) bool {
	switch path := balanceURLPath(src.url); path {
	case newAPIUserSelf, sub2APIProfile:
		return true
	default:
		return p.BalanceURL == "" && strings.HasSuffix(path, "/user/info")
	}
}

// accountIDText is an id in a reply as text; "" for none, or 0.
func accountIDText(v any) string {
	switch x := v.(type) {
	case string:
		if x = strings.TrimSpace(x); x != "0" {
			return x
		}
	case float64:
		if x > 0 {
			b, _ := json.Marshal(x)
			return string(b)
		}
	}
	return ""
}

// balanceFigures is where the amount is in the reply of a vendor magpie
// knows, for those that give more of it than the cents shown.
var balanceFigures = map[string]string{
	"https://api.moonshot.cn/v1/users/me/balance": "data.available_balance",
	"https://api.moonshot.ai/v1/users/me/balance": "data.available_balance",
	"https://api.stepfun.com/v1/accounts":         "balance",
	"https://api.stepfun.ai/v1/accounts":          "balance",
	"https://aihubmix.com/api/user/self":          newAPIQuotaPath,
	openRouterCredits:                             "data.total_credits - data.total_usage",
	vercelCreditsURL:                              "balance",
}

// balanceExact is the one amount a balance query told, before it was
// rounded to be shown; false when it told several, a share, or no number.
func balanceExact(p Provider, src balanceSource, body []byte) (float64, bool) {
	path := balanceFigures[src.url]
	if p.BalanceURL != "" {
		if path = balancePathOf(p); strings.TrimSpace(p.BalancePath) == "" && balanceURLPath(p.BalanceURL) == newAPIKeyUsage {
			path, _, _ = newAPIKeyField(body)
		}
	}
	if path == "" || strings.ContainsAny(path, ";:@") {
		return 0, false
	}
	n, _, percent, err := readBalanceNumber(body, path)
	return n, err == nil && !percent
}

// balanceHeld is the amount q's balance is of: as the vendor gave it
// (figure) when that is what is shown, rounded, else as shown.
func balanceHeld(q SubscriptionQuota) (float64, bool) {
	n, ok := BalanceNumber(q.Balance)
	if ok && q.whose.figure != nil && math.Abs(*q.whose.figure-n) <= balanceCent/2+1e-9 {
		// a millionth is the finest a relay's units go ($1 is 500000)
		n = roundTo(*q.whose.figure, 1e6)
	}
	return n, ok
}

// balanceCent is the finest amount a balance is shown to.
const balanceCent = 0.01

// sameCents is whether two amounts are shown alike.
func sameCents(a, b float64) bool {
	return a == b || math.Round(a/balanceCent) == math.Round(b/balanceCent)
}

// tells is how much a figure says by itself: the log of its digits as a
// whole number, less the zeros they end in. 5.00 says next to nothing,
// 0.41 some, 8.391277 a lot.
func tells(v float64) float64 {
	m := math.Abs(math.Round(v * 1e6))
	for m > 0 && math.Mod(m, 10) == 0 {
		m /= 10
	}
	return math.Log1p(m / 2)
}

// balancesKin is what two keys' histories tell of their balances, from the
// latest back: two accounts' once they were different for balanceApartFor;
// one account's once the steps they made together say enough.
//
// Between two readings a balance that isn't topped up is somewhere from
// the one to the other, so at any time the two are different only when
// those ranges are clear of each other: a call made between the two keys'
// readings, or a point left out of one history and not of the other
// (addBalancePoint), never tells them apart.
func balancesKin(a, b []BalancePoint) balanceKin {
	a, b = a[max(0, len(a)-balanceKinPoints):], b[max(0, len(b)-balanceKinPoints):]
	since, apart := lastApart(a, b)
	if told := 0.0; !apart || len(a) > 0 && len(b) > 0 && a[len(a)-1].At.After(since) && b[len(b)-1].At.After(since) {
		var counted []float64 // the same step again says nothing new: a fixed price a call
		next := math.NaN()    // the level after, seen before it here
		for _, level := range sharedLevels(a, b, since) {
			// what is told is the step and where it led, whichever says
			// less: both accounts of one top-up used up to 0 tell nothing
			if step := math.Round((level-next)*1e6) / 1e6; step > 0 && !slices.Contains(counted, step) {
				counted = append(counted, step)
				says := min(tells(step), tells(next))
				if step < balanceCent {
					// one tiny request sent through both keys, a check of
					// each, takes the same from two accounts
					says = min(says, 1)
				}
				if told += says; told >= balanceKinEnough {
					return kinSame
				}
			}
			next = level
		}
	}
	if apart {
		return kinApart
	}
	return kinUnknown
}

// lastApart is when two histories were last different for balanceApartFor
// (the end of that while), nothing between saying they may be the same.
func lastApart(a, b []BalancePoint) (time.Time, bool) {
	var end time.Time
	var apart time.Duration
	for i, j := len(a)-1, len(b)-1; i > 0 && j > 0; {
		from, to := a[i-1].At, a[i].At
		if b[j-1].At.After(from) {
			from = b[j-1].At
		}
		if b[j].At.Before(to) {
			to = b[j].At
		}
		aTopUp, bTopUp := a[i].Amount > a[i-1].Amount, b[j].Amount > b[j-1].Amount
		if to.After(from) && !aTopUp && !bTopUp {
			if a[i].Amount > b[j-1].Amount || b[j].Amount > a[i-1].Amount {
				if apart == 0 {
					end = to
				}
				if apart += to.Sub(from); apart >= balanceApartFor {
					return end, true
				}
			} else {
				apart = 0
			}
		}
		// the one whose readings began later is gone through first
		if a[i-1].At.Before(b[j-1].At) {
			j--
		} else {
			i--
		}
	}
	return time.Time{}, false
}

// sharedLevels are the amounts both histories were at, at the same time,
// after since: the latest first, none twice in a row.
func sharedLevels(a, b []BalancePoint, since time.Time) []float64 {
	var out []float64
	ra, rb := balanceRest(a, len(a)-1), balanceRest(b, len(b)-1)
	for ra.at >= 0 && rb.at >= 0 && ra.last.After(since) && rb.last.After(since) {
		near := !ra.first.After(rb.last.Add(balanceHistGap)) && !rb.first.After(ra.last.Add(balanceHistGap))
		if near && ra.amount == rb.amount && (len(out) == 0 || out[len(out)-1] != ra.amount) {
			out = append(out, ra.amount)
		}
		if ra.first.Before(rb.first) {
			rb = balanceRest(b, rb.at-1)
		} else {
			ra = balanceRest(a, ra.at-1)
		}
	}
	return out
}

// balanceRests is a while a balance read the same: from first to last,
// at the point it began with (at, -1 for none).
type balanceRests struct {
	at          int
	amount      float64
	first, last time.Time
}

// balanceRest is the one that ends at pts[i].
func balanceRest(pts []BalancePoint, i int) balanceRests {
	if i < 0 {
		return balanceRests{at: -1}
	}
	r := balanceRests{at: i, amount: pts[i].Amount, first: pts[i].At, last: pts[i].At}
	for r.at > 0 && pts[r.at-1].Amount == r.amount {
		r.at--
		r.first = pts[r.at].At
	}
	return r
}

// sharesAccountBalance says q is a key's card with one amount that may be
// its account's: not one known to be the key's own, nor one typed by
// hand. A reading kept from before (AsOf) counts: the key is still the
// account's when a read of it fails.
func sharesAccountBalance(q SubscriptionQuota) bool {
	return q.User != "" && q.Balance != "" && q.Error == "" && q.Estimate == nil && !q.whose.own &&
		len(q.BalanceParts) == 0 && balanceCurrencies(q.Balance) == nil
}

// sharedBalanceHist is the balances' history shareBalances goes by, read
// before the cards' lock is taken; nil when no two of cards may be of one
// account.
func sharedBalanceHist(cards []SubscriptionQuota) balanceHist {
	first := map[string]string{}
	for _, q := range cards {
		if !sharesAccountBalance(q) {
			continue
		}
		if u, ok := first[q.Provider]; ok && u != q.User {
			balanceHistMu.Lock()
			defer balanceHistMu.Unlock()
			return balanceHistShared() // shareBalances only reads it
		}
		first[q.Provider] = q.User
	}
	return nil
}

// kinOf is what is known of two cards of one provider that hold na and nb:
// by the accounts their replies name, else by their histories in h, while
// pairs of them are left to compare.
func kinOf(a, b SubscriptionQuota, na, nb float64, h balanceHist, pairs *int) balanceKin {
	if a.whose.account != "" && b.whose.account != "" {
		if a.whose.account != b.whose.account {
			return kinApart
		}
		if a.whose.wide && b.whose.wide {
			return kinSame
		}
		// one account's keys, but maybe each one's own quota
	}
	ka, kb := quotaHistKey(a.Provider, a.User), quotaHistKey(b.Provider, b.User)
	if ka == kb {
		// two keys named alike are kept as one history (#9103), which
		// says nothing of either
		return kinUnknown
	}
	if a.AsOf == nil && b.AsOf == nil {
		// read just now, and further from each other than a call or two
		// made between the readings takes: not shown as one, whatever
		// they were (a key replaced under the same name)
		if math.Abs(na-nb) > max(0.5, 0.1*max(math.Abs(na), math.Abs(nb))) {
			return kinApart
		}
	}
	if *pairs == 0 {
		return kinUnknown
	}
	*pairs--
	return balancesKin(h[ka], h[kb])
}

// aboutTheSame says two balances are near enough to be one account's read
// a moment apart, and there is something in them to count twice.
func aboutTheSame(a, b float64) bool {
	most := max(math.Abs(a), math.Abs(b))
	return most >= balanceCent && math.Abs(a-b) <= max(5*balanceCent, 0.01*most)
}

// shareBalances sets SharedBalance on the keys of qs found to read one
// account's balance (see above) by their history h, and MaybeShared on
// those that may and can't be told, afresh each time, in place: qs is a
// copy of the caller's.
func shareBalances(qs []SubscriptionQuota, h balanceHist) []SubscriptionQuota {
	for i := range qs {
		qs[i].SharedBalance, qs[i].MaybeShared = "", false
	}
	if h == nil {
		return qs
	}
	// a card with windows is one with others only when they are the
	// account's as well: the page shows one card's for all
	folds := func(q SubscriptionQuota) bool { return q.whose.wide || len(q.Windows) == 0 }
	var accounts [][]int // the cards of each, by their place in qs
	held := make([]float64, len(qs))
	for i := range qs {
		if !sharesAccountBalance(qs[i]) {
			continue
		}
		n, ok := balanceHeld(qs[i])
		if held[i] = n; !ok {
			held[i] = math.NaN() // about the same as none
		}
		mine, pairs := -1, balanceKinPairs
		look := func(n int, near bool) {
			of := accounts[n]
			kin, asked := kinUnknown, 0
			for _, j := range of {
				k := kinOf(qs[j], qs[i], held[j], held[i], h, &pairs)
				if k == kinApart {
					return // of one of them is of the account
				}
				if k == kinSame {
					// a few of its keys say it for a thousand
					if kin, asked = k, asked+1; asked == 4 {
						break
					}
				}
			}
			switch {
			case kin == kinSame && mine < 0 && folds(qs[i]) && folds(qs[of[0]]):
				mine = n
			case kin == kinSame || near:
				qs[i].MaybeShared = true
				for _, j := range of {
					qs[j].MaybeShared = true
				}
			}
		}
		var others []int // whose amount is another
		for n, of := range accounts {
			if a := qs[of[0]]; a.Provider != qs[i].Provider || a.From != qs[i].From {
				continue
			}
			if slices.ContainsFunc(of, func(j int) bool { return aboutTheSame(held[j], held[i]) }) {
				look(n, true)
			} else {
				others = append(others, n)
			}
		}
		for _, n := range others {
			look(n, false)
		}
		if mine < 0 {
			accounts = append(accounts, []int{i})
			continue
		}
		accounts[mine] = append(accounts[mine], i)
	}
	for _, of := range accounts {
		if len(of) < 2 {
			continue
		}
		maybe := slices.ContainsFunc(of, func(i int) bool { return qs[i].MaybeShared })
		for _, i := range of {
			qs[i].SharedBalance, qs[i].MaybeShared = qs[of[0]].User, maybe
		}
	}
	return qs
}

// sharesAskedCard says the key user of provider shows its balance on the
// card a refresh asks for (another key's, SharedBalance): read again with
// it, so the card stays one.
func sharesAskedCard(ctx context.Context, kept []SubscriptionQuota, provider, user string) bool {
	r, ok := refreshing(ctx)
	if !ok || r.user == "" {
		return false
	}
	for _, q := range kept {
		if q.Provider == provider && strings.EqualFold(q.User, user) && q.SharedBalance != "" {
			return r.wants(provider, q.SharedBalance)
		}
	}
	return false
}

// FoldShared is cards with the keys found to read one account's balance
// (SharedBalance) as one, the first key's, with the balance as any of them
// last read it: what a list that tells each account's money once shows.
// more is, for each card, how many more keys it stands for.
func FoldShared(cards []SubscriptionQuota) (out []SubscriptionQuota, more []int) {
	return foldShared(cards, func(q SubscriptionQuota) sharedCard {
		return sharedCard{q.Provider, q.From, q.SharedBalance, q.AsOf, q.ReadAt}
	}, func(first *SubscriptionQuota, q SubscriptionQuota) {
		first.Balance, first.BalanceSplit, first.BalanceTrend = q.Balance, q.BalanceSplit, q.BalanceTrend
		first.AsOf, first.ReadAt, first.ReadError, first.ReadDeferred, first.ReadWhenAsked = q.AsOf, q.ReadAt, q.ReadError, q.ReadDeferred, q.ReadWhenAsked
	})
}

// FoldSharedReport is FoldShared for the cards of QuotaReport.
func FoldSharedReport(cards []Quota) (out []Quota, more []int) {
	return foldShared(cards, func(q Quota) sharedCard {
		return sharedCard{q.Provider, q.From, q.SharedBalance, q.AsOf, q.ReadAt}
	}, func(first *Quota, q Quota) {
		first.Balance, first.BalanceSplit = q.Balance, q.BalanceSplit
		first.AsOf, first.ReadAt, first.ReadError, first.ReadDeferred, first.ReadWhenAsked = q.AsOf, q.ReadAt, q.ReadError, q.ReadDeferred, q.ReadWhenAsked
	})
}

// sharedCard is what foldShared goes by: whose card it is, and when its
// balance was read (asOf set for one kept from before).
type sharedCard struct {
	provider, from, shared string
	asOf, readAt           *time.Time
}

// newer says s's balance was read well after o's: a reading made now is
// before one kept from earlier, then the later; the first of two alike
// stands.
func (s sharedCard) newer(o sharedCard) bool {
	if (s.asOf == nil) != (o.asOf == nil) {
		return s.asOf == nil
	}
	at := func(c sharedCard) time.Time {
		if c.readAt != nil {
			return *c.readAt
		}
		if c.asOf != nil {
			return *c.asOf
		}
		return time.Time{}
	}
	return at(s).After(at(o))
}

func foldShared[T any](cards []T, of func(T) sharedCard, take func(first *T, latest T)) (out []T, more []int) {
	type account struct{ provider, from, shared string }
	at := map[account]int{}
	latest := map[account]sharedCard{}
	for _, q := range cards {
		c := of(q)
		k := account{c.provider, c.from, c.shared}
		if i, ok := at[k]; ok && c.shared != "" {
			more[i]++
			if c.newer(latest[k]) {
				latest[k] = c
				take(&out[i], q)
			}
			continue
		}
		at[k], latest[k] = len(out), c
		out, more = append(out, q), append(more, 0)
	}
	return out, more
}
