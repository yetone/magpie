package gui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// spendCap is a spend cap set on an API key, or a provider's budget, as the
// tray panel's Allowances tab and the menu bar show it beside the
// subscriptions' allowances (Goodwu on Discord): what magpie counted spent
// of it in its period, and when that renews. The Providers page shows the
// same figures (providerJSON's Spend and Budgets), and the gateway holds the
// key or the provider at them by the same count.
type spendCap struct {
	// ID names it for settings.TrayUsages: traySpend, then the provider and
	// "budget|<period>", "budget|<period>|tokens" or "key|<key's
	// fingerprint>".
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"` // the provider's
	Icon     string `json:"icon,omitempty"`
	// Key is the key's name, or the key masked; "" on a budget.
	Key string `json:"key,omitempty"`
	provider.SpendCap
	Spent float64 `json:"spent"`
	// Used is, for a budget of tokens, the tokens it counts used
	Used  int64      `json:"used,omitempty"`
	Reset *time.Time `json:"reset,omitempty"` // none for a cap in all
	Held  bool       `json:"held,omitempty"`
	// Unknown: magpie's usage can't be read, nor was it since the period
	// began, so what was spent isn't known (the gateway holds the key or
	// the provider then).
	Unknown    bool                 `json:"unknown,omitempty"`
	UnreadFile *provider.UnreadFile `json:"unreadFile,omitempty"` // which file that is of
}

// traySpend starts the id of a spend cap's or a budget's card (spendCap),
// as trayTotal does magpie's totals: a provider's id has no ":", so no
// subscription's card is taken for one, and no vendor is asked for it.
const traySpend = "spend:"

// trayOwn is whether a card's id is magpie's own count, a total or a spend
// cap, which no vendor is asked for.
func trayOwn(id string) bool {
	return strings.HasPrefix(id, trayTotal) || strings.HasPrefix(id, traySpend)
}

// spendCapsVia is where spendCaps reads the providers; a var for tests.
var spendCapsVia = provider.All

// spendCaps are the spend caps and budgets set on the providers that are
// on, in the providers' order, each provider's budgets (a day, a week, a
// month) before its keys' caps; only the ones whose id want says yes to
// are counted (nil for all).
func spendCaps(now time.Time, want func(id string) bool) []spendCap {
	var out []spendCap
	for _, p := range spendCapsVia() {
		if !p.On() {
			continue
		}
		icon := p.Icon
		if icon == "" {
			icon = "generic"
		}
		base := spendCap{Provider: p.ID, Name: p.Shown(), Icon: icon}
		for _, b := range p.BudgetsOn() {
			c := base
			c.ID = traySpend + p.ID + "|budget|" + b.Period
			if b.IsTokens() {
				c.ID += "|tokens"
			}
			if want != nil && !want(c.ID) {
				continue
			}
			start, reset := b.Window(now)
			use, err := usage.ProviderUsed(p.ID, start, reset)
			c.SpendCap, c.Spent, c.Held, c.Unknown, c.UnreadFile = b, use.USD, err != nil || use.USD >= b.USD, err != nil, usage.UnreadFileOf(err)
			if b.IsTokens() {
				c.Spent, c.Used = 0, use.Tokens(b.CacheReads)
				c.Held = err != nil || c.Used >= b.Tokens
			}
			if !reset.IsZero() {
				c.Reset = &reset
			}
			out = append(out, c)
		}
		for _, k := range p.KeyList() {
			sc, ok := p.KeySpendCap(k.ID)
			if !ok || !k.On {
				continue
			}
			c := base
			c.ID = traySpend + p.ID + "|key|" + k.ID
			if want != nil && !want(c.ID) {
				continue
			}
			c.Key = k.Name
			if c.Key == "" {
				c.Key = k.Masked
			}
			start, reset := sc.Window(now)
			spent, err := usage.KeySpent(k.ID, start, reset)
			c.SpendCap, c.Spent, c.Held, c.Unknown, c.UnreadFile = sc, spent, err != nil || spent >= sc.USD, err != nil, usage.UnreadFileOf(err)
			if !reset.IsZero() {
				c.Reset = &reset
			}
			out = append(out, c)
		}
	}
	return out
}

// figures are its amounts in its own currency, as the Providers page's
// pill says them: one typed in yuan tells what was spent in yuan at the
// rate it was set at. share is the part of it spent, 0 to 1 or past it.
func (c spendCap) figures() (spent, limit, left string, share float64) {
	if c.IsTokens() {
		return provider.TokensText(c.Used), provider.TokensText(c.Tokens), provider.TokensText(max(c.Tokens-c.Used, 0)), float64(c.Used) / float64(c.Tokens)
	}
	amount, cur := c.Amount()
	used := c.Spent
	if cur == "cny" {
		used *= c.Rate
	}
	money := func(v float64) string {
		sign := "$"
		if cur == "cny" {
			sign = "¥"
		}
		// Match toFixed(2) on exact half cents. Multiplying by 100
		// can manufacture a tie (2.675); leave those to the formatter.
		cents := v * 100
		if math.Abs(v) < .005 {
			v = 0
		} else if math.Abs(cents-math.Trunc(cents)) == .5 && math.FMA(v, 100, -cents) == 0 {
			v = math.Round(cents) / 100
		}
		if v < 0 {
			return "-" + sign + fmt.Sprintf("%.2f", -v)
		}
		return sign + fmt.Sprintf("%.2f", v)
	}
	if amount > 0 {
		share = used / amount
	}
	return money(used), money(amount), money(math.Max(amount-used, 0)), share
}

// spendLines are the words the Providers page says a cap or a budget in
// (keyspend.js's pill, budget.js's budgetText), by period: a key's cap
// has no week, a budget no "in all".
var spendLines = map[bool]map[string]string{
	false: {provider.SpendDay: "{spent} of {cap} today", provider.SpendMonth: "{spent} of {cap} this month", provider.SpendTotal: "{spent} of {cap} in all"},
	true:  {provider.SpendDay: "{spent} of {cap} today · {left} left", provider.SpendWeek: "{spent} of {cap} this week · {left} left", provider.SpendMonth: "{spent} of {cap} this month · {left} left"},
}

// spendUnknownLines are the words when what was spent can't be read.
var spendUnknownLines = map[string]string{
	provider.SpendDay: "{cap} a day · spend unknown", provider.SpendWeek: "{cap} a week · spend unknown", provider.SpendMonth: "{cap} a month · spend unknown", provider.SpendTotal: "{cap} in all · spend unknown",
}

// tokenLines and tokenUnknownLines are a budget of tokens' words
// (budget.js's), by period.
var tokenLines = map[string]string{
	provider.SpendDay: "{spent} of {cap} tokens today · {left} left", provider.SpendWeek: "{spent} of {cap} tokens this week · {left} left", provider.SpendMonth: "{spent} of {cap} tokens this month · {left} left",
}
var tokenUnknownLines = map[string]string{
	provider.SpendDay: "{cap} tokens a day · use unknown", provider.SpendWeek: "{cap} tokens a week · use unknown", provider.SpendMonth: "{cap} tokens a month · use unknown",
}

// trayCard is the menu bar's card of it: the provider's logo, named in
// the tooltip by the provider and the key, or "Budget"; its one window the
// share spent, in the page's words in lang (trayCardText's traySpend
// branch says it).
func (c spendCap) trayCard(lang string) provider.SubscriptionQuota {
	budget := c.Key == ""
	who := c.Key
	if budget {
		who = pageWord(lang, "Budget")
	}
	spent, limit, left, share := c.figures()
	line := spendLines[budget][c.Period]
	if line == "" {
		line = spendLines[budget][provider.SpendDay]
	}
	if c.Unknown {
		line = spendUnknownLines[c.Period]
	}
	if c.IsTokens() {
		line = tokenLines[c.Period]
		if c.Unknown {
			line = tokenUnknownLines[c.Period]
		}
	}
	text := strings.NewReplacer("{spent}", spent, "{cap}", limit, "{left}", left).Replace(pageWord(lang, line))
	w := provider.QuotaWindow{Name: text, Used: math.Max(0, math.Min(100, share*100)), ResetsAt: c.Reset}
	if c.Unknown {
		w.Text = true // no share to say: "—" in the menu bar
	}
	return provider.SubscriptionQuota{Provider: c.ID, Name: c.Name + " · " + who, Icon: c.Icon, Windows: []provider.QuotaWindow{w}}
}

// traySpendText is trayCardText of a spend cap's card: the share spent, or
// what is left of it, and the tooltip that says the amounts as the
// Providers page does and when it renews.
func traySpendText(lang string, q provider.SubscriptionQuota, now time.Time, left bool) (label, tip string) {
	if len(q.Windows) == 0 {
		return "", ""
	}
	w := q.Windows[0]
	line := w.Name
	if w.Text {
		return "—", q.Name + "\n" + line
	}
	n, word := int(math.Round(w.Used)), "%s used"
	if left {
		n, word = 100-n, "%s left"
	}
	pct := fmt.Sprintf("%d%%", n)
	line += " · " + trayText(lang, word, pct)
	if w.ResetsAt != nil && w.ResetsAt.After(now) {
		line += " · " + trayText(lang, "resets in %s", until(lang, w.ResetsAt.Sub(now)))
	}
	return pct, q.Name + "\n" + line
}

// traySpendCards are the cards of the spend caps ids names, in no order
// (trayPick puts them in ids').
func traySpendCards(lang string, ids []string, now time.Time) []provider.SubscriptionQuota {
	want := map[string]bool{}
	for _, id := range ids {
		if strings.HasPrefix(id, traySpend) {
			want[id] = true
		}
	}
	if len(want) == 0 {
		return nil
	}
	var out []provider.SubscriptionQuota
	for _, c := range spendCaps(now, func(id string) bool { return want[id] }) {
		out = append(out, c.trayCard(lang))
	}
	return out
}
